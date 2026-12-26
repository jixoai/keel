package hostexec

// The session host-exec policy evaluation and command view (tasks 2.2 and 2.6).
//
// One evaluator: the effective `shell.host_exec` chain is loaded live through
// internal/access (subjects session → bot → account → tenant; deployment
// default all-open only when no scope has a row). Every decision (allow, deny,
// guardian or the default) comes from that chain; this file does not implement
// a second rule engine.
//
// The command view: the session's AllowedCommands is the virtual gbash registry
// names + the injected job commands + the slice-1b `keel` command (when present)
// + the host executable names from the deployment roots that the effective
// policy does not remove (a deny rule/pattern, or a whitelist that does not name
// them). A name that is a virtual registry command or an injected command keeps
// precedence: a host wrapper is never built for it.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/hostcmd"
)

// PolicySource is the policy read seam (the store-backed adapter is wired in
// cmd/keel; nil fails closed to the deployment default all-open? No: a nil
// source is treated as "no rows exist", which IS the documented all-open
// deployment default when the deployment has no policy table. A source error
// is fail closed: a command is refused rather than silently allowed.)
type PolicySource interface {
	GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind string, subject access.PolicySubject) (access.PermissionPolicy, bool, error)
}

// SessionPrincipal is the identity chain of a session (from ownership).
type SessionPrincipal struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	BotID     string
	AccountID uuid.UUID
	JobID     string
	CallID    string
}

// PrincipalResolver resolves a session's policy chain from durable ownership.
// A missing session row returns the zero principal; permission_policy lookup
// for a zero owner chain evaluates the tenant scope only.
type PrincipalResolver interface {
	SessionPrincipal(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionPrincipal, bool, error)
}

// Chain returns the access.PolicyChain for the session principal.
func (p SessionPrincipal) Chain() access.PolicyChain {
	return access.PolicyChain{
		TenantID:  p.TenantID,
		AccountID: p.AccountID,
		BotID:     p.BotID,
		SessionID: p.SessionID,
	}
}

// View is the resolved session host-exec view: the command view names and the
// wrappers the assembly layer injects.
type View struct {
	// TenantID/SessionID identify the session the view was built for.
	TenantID  uuid.UUID
	SessionID uuid.UUID
	// Principal is the session's identity chain.
	Principal SessionPrincipal
	// Effective is the loaded chain at build time. It is refreshed at every
	// command start (live rows), so a mid-session policy change applies to the
	// next command.
	Effective access.EffectivePolicyChain
	// AllowedCommands is the session command view (virtual + injected + permitted
	// host names + permitted alias names).
	AllowedCommands []string
	// HostNames are the permitted host executable names (sorted).
	HostNames []string
	// HostCandidates are every resolvable host executable name not shadowed by a
	// virtual/injected command. A wrapper is registered for every candidate so a
	// policy refusal reaches the shell's structural policy gate; AllowedCommands
	// is the truth of what may execute.
	HostCandidates []string
	// Aliases are the policy allow-rule aliases (the bridge registers them; the
	// alias resolves to its target identity at the hook).
	Aliases []Alias
	// hostSubjects are names that resolve to a host executable (candidates or
	// aliases): the policy default and pattern rules govern these. Virtual
	// registry commands, injected commands and shell builtins are governed by
	// explicit exact-name rules only.
	hostSubjects map[string]bool
}

// IsHostSubject reports whether name resolves to a host executable (candidate
// or alias): the full policy (default + rules) applies. Virtual registry
// commands, injected commands and shell builtins only honour explicit
// exact-name rules.
func (v View) IsHostSubject(name string) bool {
	return v.hostSubjects[strings.TrimSpace(name)]
}

// Alias is one policy allow-rule alias registered in the session registry.
type Alias struct {
	Name   string
	Target string
}

// injectedReservedNames are the keel-injected command names that keep
// precedence over host executables: the bridge-level job view (registered by
// the bridge configuration) and the `keel` command (slice 1b, registered when
// supplied as an ExtraCommand). They are never host wrappers. Only names that
// are actually registered enter the session's AllowedCommands: bashbridge
// refuses a view naming an unregistered command.
var injectedReservedNames = map[string]bool{
	"jobs": true, "ps": true, "nohup": true, "keel": true,
}

// baseInjectedNames returns the names registered by the bridge configuration
// itself (the job view). `keel` is added only when an ExtraCommand supplies it.
func baseInjectedNames() []string { return []string{"jobs", "ps", "nohup"} }

// BuildView builds the session host-exec view:
//
//   - the effective policy chain is loaded live (session → bot → account →
//     tenant); a source error fails closed and returns it;
//   - the host names are the deployment host executables filtered by the
//     chain's decision for that name (allow runs; deny and guardian-guarded
//     names: guardian stays in view and is intercepted; deny is removed);
//   - virtual registry names and injected names keep precedence and are never
//     host names.
//
// The virtual registry vocabulary is supplied by the caller
// (bashbridge.DefaultCommandNames()); the injected baseline is
// bashbridge.JobCommandNames() plus the optional slice-1b `keel` command.
func BuildView(ctx context.Context, source PolicySource, resolver PrincipalResolver, resolverRoots hostcmd.Resolver,
	principal SessionPrincipal, virtualCommands []string, extraInjected []string) (View, error) {
	return buildViewWithCandidates(ctx, source, resolver, resolverRoots, principal, virtualCommands, extraInjected, nil)
}

// buildViewWithCandidates is BuildView with a pre-scanned candidate name list
// (nil scans the deployment roots). The builder caches the scan per deployment
// so a session build does not walk the host PATH directories every time.
func buildViewWithCandidates(ctx context.Context, source PolicySource, resolver PrincipalResolver, resolverRoots hostcmd.Resolver,
	principal SessionPrincipal, virtualCommands []string, extraInjected []string, candidates []string) (View, error) {
	if principal.TenantID == uuid.Nil || principal.SessionID == uuid.Nil {
		return View{}, errors.New("hostexec: session view needs a tenant and session id")
	}
	if resolver != nil {
		resolved, found, err := resolver.SessionPrincipal(ctx, principal.TenantID, principal.SessionID)
		if err != nil {
			return View{}, fmt.Errorf("hostexec: resolve session principal: %w", err)
		}
		if found {
			resolved.JobID = principal.JobID
			resolved.CallID = principal.CallID
			principal = resolved
		}
	}
	view := View{TenantID: principal.TenantID, SessionID: principal.SessionID, Principal: principal}
	effective, err := loadEffective(ctx, source, principal)
	if err != nil {
		return View{}, err
	}
	view.Effective = effective

	virtual := make(map[string]bool, len(virtualCommands))
	for _, name := range virtualCommands {
		if name = strings.TrimSpace(name); name != "" {
			virtual[name] = true
		}
	}
	reserved := make(map[string]bool, len(injectedReservedNames))
	for name := range injectedReservedNames {
		reserved[name] = true
	}
	viewNames := make(map[string]bool, len(injectedReservedNames))
	for _, name := range baseInjectedNames() {
		viewNames[name] = true
	}
	for _, name := range extraInjected {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		reserved[name] = true
		viewNames[name] = true
	}
	// Host executable names from the deployment roots. A name that is a virtual
	// gbash registry command or a keel-injected command keeps precedence: a host
	// wrapper is never built for it.
	candidateNames := candidates
	if candidateNames == nil {
		candidateNames = resolverRoots.CommandNames()
	}
	hostCandidates := make([]string, 0, len(candidateNames))
	hostNames := make([]string, 0, len(candidateNames))
	for _, name := range candidateNames {
		if virtual[name] || reserved[name] {
			continue
		}
		hostCandidates = append(hostCandidates, name)
		if deniedByView(effective, name) {
			continue
		}
		hostNames = append(hostNames, name)
	}
	sort.Strings(hostCandidates)
	sort.Strings(hostNames)
	view.HostCandidates = hostCandidates
	view.HostNames = hostNames

	allowed := make([]string, 0, len(virtual)+len(viewNames)+len(hostNames))
	for name := range virtual {
		allowed = append(allowed, name)
	}
	for name := range viewNames {
		allowed = append(allowed, name)
	}
	allowed = append(allowed, hostNames...)
	view.AllowedCommands = dedupeSorted(allowed)

	// Policy aliases (allow-rule alias -> target). Only aliases whose target is in
	// the view can be registered; an alias to a denied/non-view name is dropped
	// (the hook's raw-name evaluation would deny it anyway; dropping keeps the
	// view truthful).
	seenAliases := make(map[string]bool)
	allowedSet := make(map[string]bool, len(view.AllowedCommands))
	for _, name := range view.AllowedCommands {
		allowedSet[name] = true
	}
	for name := range virtual {
		allowedSet[name] = true
	}
	for name := range viewNames {
		allowedSet[name] = true
	}
	for _, policy := range effective.Policies {
		for _, rule := range policy.Rules {
			if rule.Mode != execpolicy.ModeAllow || rule.Alias == "" || rule.Name == "" {
				continue
			}
			if seenAliases[rule.Alias] || !allowedSet[rule.Name] {
				continue
			}
			// A name that is already a virtual/injected command cannot be re-aliased
			// silently; the bridge registers aliases by replacing a registry name.
			if virtual[rule.Alias] || reserved[rule.Alias] {
				continue
			}
			// A stricter scope may deny the alias name itself or its target; the alias
			// is then not in the view (the shell's command -v stays truthful).
			if deniedByView(effective, rule.Alias) {
				continue
			}
			seenAliases[rule.Alias] = true
			view.Aliases = append(view.Aliases, Alias{Name: rule.Alias, Target: rule.Name})
			if !allowedSet[rule.Alias] {
				allowedSet[rule.Alias] = true
				view.AllowedCommands = append(view.AllowedCommands, rule.Alias)
			}
		}
	}
	view.AllowedCommands = dedupeSorted(view.AllowedCommands)
	// Host candidates that are alias names are covered by the alias (the bridge
	// registers aliases after session commands, replacing a same-name wrapper).
	// The alias name is a host subject too (it resolves to a host target).
	hostSubjects := make(map[string]bool, len(hostCandidates)+len(seenAliases))
	for _, name := range hostCandidates {
		hostSubjects[name] = true
	}
	for alias := range seenAliases {
		hostSubjects[alias] = true
	}
	view.hostSubjects = hostSubjects
	sort.Slice(view.Aliases, func(i, j int) bool { return view.Aliases[i].Name < view.Aliases[j].Name })
	return view, nil
}

// loadEffective loads the effective chain for the session principal. A nil
// source is the deployment default (no rows: all-open). A source error fails
// closed.
func loadEffective(ctx context.Context, source PolicySource, principal SessionPrincipal) (access.EffectivePolicyChain, error) {
	if source == nil {
		return access.EffectivePolicyChain{
			Chain:    principal.Chain(),
			Kind:     access.PolicyKindShellHostExec,
			Policies: nil,
		}, nil
	}
	effective, err := access.LoadEffectivePolicies(ctx, source, principal.Chain(), access.PolicyKindShellHostExec)
	if err != nil {
		return access.EffectivePolicyChain{}, fmt.Errorf("hostexec: load effective policy: %w", err)
	}
	return effective, nil
}

// deniedByView reports whether the effective chain removes the name from the
// host view: a deny decision (rule or default) removes it; guardian and allow
// keep it visible (guardian intercepts at execution).
func deniedByView(effective access.EffectivePolicyChain, name string) bool {
	return effective.Evaluate(name).Mode == execpolicy.ModeDeny
}

// ScopeOf returns the deciding scope of an evaluation. A policy whose default
// decided (a tenant/bot/account/session whitelist default-deny, for example) is
// still the deciding authority: the audit names that scope, not "deployment".
// "deployment" is reserved for the no-policy all-open default (PolicyIndex -1).
func ScopeOf(effective access.EffectivePolicyChain, evaluation execpolicy.Evaluation) (string, string) {
	if evaluation.PolicyIndex >= 0 && evaluation.PolicyIndex < len(effective.Policies) {
		subject := effective.Policies[evaluation.PolicyIndex].Subject
		if subject.Kind != "" {
			return subject.Kind, subject.ID
		}
	}
	if subject, ok := effective.DecidingScope(evaluation); ok {
		return subject.Kind, subject.ID
	}
	return "deployment", ""
}

// RuleLabel renders the matched rule's audit identity (never a host path).
func RuleLabel(evaluation execpolicy.Evaluation) string {
	if !evaluation.Matched || evaluation.RuleIndex < 0 {
		return ""
	}
	rule := evaluation.Rule
	switch {
	case rule.Name != "" && evaluation.Pattern:
		return fmt.Sprintf("pattern:%s name:%s", rule.Pattern, rule.Name)
	case rule.Name != "":
		return "name:" + rule.Name
	case rule.Pattern != "":
		return "pattern:" + rule.Pattern
	case rule.Executable != "":
		return "executable:" + hostcmd.DescribeExecutable(rule.Executable)
	}
	return ""
}

func dedupeSorted(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Snapshotter refreshes the effective chain on each call and returns the live
// chain. It serializes source reads per evaluation batch and is safe for
// concurrent use by concurrent subshells.
type snapshotter struct {
	source    PolicySource
	principal SessionPrincipal
	mu        sync.Mutex
	cached    access.EffectivePolicyChain
	loadedAt  time.Time
	cacheFor  time.Duration
}

func newSnapshotter(source PolicySource, principal SessionPrincipal) *snapshotter {
	return &snapshotter{source: source, principal: principal}
}

// current reloads the live chain (every command start; rows may change
// mid-session). A source error returns it (fail closed).
func (s *snapshotter) current(ctx context.Context) (access.EffectivePolicyChain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	effective, err := loadEffective(ctx, s.source, s.principal)
	if err != nil {
		return access.EffectivePolicyChain{}, err
	}
	s.cached = effective
	s.loadedAt = time.Now()
	return effective, nil
}

// evaluateFor resolves one intercepted name against the live chain. A host
// subject (a host executable candidate or a policy alias resolving to one) uses
// the full policy (default + rules); a virtual registry command, injected
// command or shell builtin honours explicit exact-name rules only (the
// deployment all-open default and pattern rules govern host binaries, never the
// virtual shell).
func (v View) evaluateFor(effective access.EffectivePolicyChain, name string) execpolicy.Evaluation {
	name = strings.TrimSpace(name)
	if v.IsHostSubject(name) {
		return effective.Evaluate(name)
	}
	// Exact-name rules across the chain for a non-host subject (deny > guardian >
	// allow). Default and pattern rules do not apply.
	raw := execpolicy.NormalizeNameForMatch(name)
	best := execpolicy.Evaluation{
		Decision:    execpolicy.Decision{Mode: execpolicy.ModeAllow, Identity: raw, RuleIndex: -1},
		PolicyIndex: -1, DecidingDefault: true,
	}
	bestRank := execpolicy.Strictness(execpolicy.ModeAllow)
	for index, policy := range effective.Policies {
		for ruleIndex, rule := range policy.Rules {
			if rule.Name == "" || rule.Name != raw {
				continue
			}
			rank := execpolicy.Strictness(rule.Mode)
			if rank > bestRank {
				best = execpolicy.Evaluation{
					Decision:    execpolicy.Decision{Mode: rule.Mode, Identity: raw, RuleIndex: ruleIndex, Rule: rule, Matched: true},
					PolicyIndex: index, DecidingDefault: false,
				}
				bestRank = rank
			}
		}
	}
	return best
}
