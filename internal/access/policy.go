package access

// The typed executable permission policy (change keel-bash-host-exec, #621).
//
// A PermissionPolicy is one typed executable-view document attached to a
// subject (tenant | account | bot | session) and kind (shell.host_exec). It is
// NOT a grant: Grant{Key, Scope} stays allow-only for permission keys, and a
// policy's deny rule never revokes a key grant; it only refuses a command
// inside the executable view (identity-access spec, "权限只做加法" scope note).
//
// Evaluation is the shared pure rule language in internal/execpolicy over a
// scope chain session → bot → account → tenant: each scope with a policy
// decides by its matching rule or default, and the strictest decision wins.
// Only when NO scope has a policy does the deployment default (all-open) apply.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/execpolicy"
)

// PolicyKindShellHostExec is the only policy kind in this slice: host
// executable rules for the session bash tool (shell.host_exec).
const PolicyKindShellHostExec = "shell.host_exec"

// ValidPolicyKind reports whether kind is a supported policy document kind.
func ValidPolicyKind(kind string) bool {
	return kind == PolicyKindShellHostExec
}

// PolicySubject names the subject a policy row belongs to. Kind is
// tenant|account|bot|session; ID is the subject identity (the tenant uuid, the
// account uuid, the Bot handle, or the session uuid).
type PolicySubject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// CanonicalPolicySubject returns subject with trimmed fields and, for
// non-bot kinds, the canonical lowercase UUID string. Equality, loosening
// replacement and store writes all use this form, so an uppercase UUID from a
// request cannot address a different row than the stored lowercase one.
func CanonicalPolicySubject(subject PolicySubject) PolicySubject {
	out := PolicySubject{Kind: strings.TrimSpace(subject.Kind), ID: strings.TrimSpace(subject.ID)}
	if out.Kind != execpolicy.SubjectBot && out.ID != "" {
		if parsed, err := uuid.Parse(out.ID); err == nil && parsed != uuid.Nil {
			out.ID = parsed.String()
		}
	}
	return out
}

// Equal reports whether two subjects name the same identity (canonicalized, so
// an uppercase UUID equals its lowercase form).
func (s PolicySubject) Equal(other PolicySubject) bool {
	a, b := CanonicalPolicySubject(s), CanonicalPolicySubject(other)
	return a.Kind == b.Kind && a.ID == b.ID
}

// ValidatePolicySubject checks one subject: a known kind and a non-empty id
// (a uuid for tenant/account/session, a non-empty handle for bot).
func ValidatePolicySubject(subject PolicySubject) error {
	subject = CanonicalPolicySubject(subject)
	if !execpolicy.ValidSubjectKind(subject.Kind) {
		return fmt.Errorf("access: policy subject kind %q is not tenant, account, bot or session", subject.Kind)
	}
	if subject.ID == "" {
		return fmt.Errorf("access: policy subject %s needs an id", subject.Kind)
	}
	if subject.Kind != execpolicy.SubjectBot {
		if parsed, err := uuid.Parse(subject.ID); err != nil || parsed == uuid.Nil {
			return fmt.Errorf("access: policy subject %s id %q is not a uuid", subject.Kind, subject.ID)
		}
	}
	return nil
}

// PermissionPolicy is one stored executable-view policy document. It mirrors
// the design §3.2 data structure: subject + kind + default + rules, with the
// revision and audit columns the store keeps.
type PermissionPolicy struct {
	ID            uuid.UUID           `json:"id"`
	TenantID      uuid.UUID           `json:"tenantId"`
	Kind          string              `json:"kind"`
	Subject       PolicySubject       `json:"subject"`
	Default       execpolicy.RuleMode `json:"default"`
	Rules         []execpolicy.Rule   `json:"rules,omitempty"`
	Revision      int64               `json:"revision"`
	CreatedBy     uuid.UUID           `json:"createdBy,omitempty"`
	UpdatedBy     uuid.UUID           `json:"updatedBy,omitempty"`
	UpdatedReason string              `json:"updatedReason,omitempty"`
	CreatedAt     time.Time           `json:"createdAt,omitempty"`
	UpdatedAt     time.Time           `json:"updatedAt,omitempty"`
}

// Policy returns the pure rule-language document the evaluator consumes.
func (p PermissionPolicy) Policy() execpolicy.Policy {
	return execpolicy.Policy{Default: p.Default, Rules: cloneRules(p.Rules)}
}

func cloneRules(rules []execpolicy.Rule) []execpolicy.Rule {
	if rules == nil {
		return nil
	}
	return append([]execpolicy.Rule(nil), rules...)
}

// Clone returns an independent copy of p.
func (p PermissionPolicy) Clone() PermissionPolicy {
	out := p
	out.Rules = cloneRules(p.Rules)
	return out
}

// PolicyValidationOptions carries the domain constraints validation needs.
// SubjectKind comes from p.Subject; CheckExecutable is the injected containment
// checker (the shared internal/hostcmd resolver in production), so this package
// stays free of filesystem and process access.
type PolicyValidationOptions struct {
	// CheckExecutable validates one executable selector (an absolute host path
	// or a basename/relative selector resolved inside the deployment's host
	// executable roots) and returns the canonical path to store. Nil refuses any
	// executable selector. The tenant-facing write surface accepts the same
	// basename projection the read surface publishes, so a GET document can be
	// written back unchanged.
	CheckExecutable func(index int, path string) (string, error)
}

// executableCoder is the typed-refusal interface of the injected containment
// checker (internal/hostcmd's Error) without importing that package here.
type executableCoder interface {
	ErrorCode() string
}

// ExecutableSelectorRefusal reports the typed executable-selector refusal that
// a policy validation error wraps: the offending rule index and a stable reason
// token (executable_ambiguous, executable_outside_root,
// executable_forbidden_root, executable_invalid, executable_unsupported). ok is
// false when err is not a typed selector refusal, so callers keep the generic
// validation shape for structural errors.
func ExecutableSelectorRefusal(err error) (index int, reason string, ok bool) {
	var validation *execpolicy.ValidationError
	if !errors.As(err, &validation) || validation.Index < 0 {
		return -1, "", false
	}
	var coded executableCoder
	if !errors.As(err, &coded) || coded.ErrorCode() == "" {
		return -1, "", false
	}
	return validation.Index, "executable_" + coded.ErrorCode(), true
}

// ValidatePermissionPolicy validates one policy document and returns its
// normalized copy (trimmed fields, canonical executables). The shared rule
// language (internal/execpolicy) checks modes, precedence-shape, alias rules
// (alias allowed only on allow; refused on deny and guardian), pattern grammar
// and the default-deny-needs-rule invariant; this function adds the policy
// document constraints (kind, subject, tenant-scope guardian refused).
func ValidatePermissionPolicy(policy PermissionPolicy, opts PolicyValidationOptions) (PermissionPolicy, error) {
	out := policy.Clone()
	out.Kind = strings.TrimSpace(out.Kind)
	if !ValidPolicyKind(out.Kind) {
		return PermissionPolicy{}, fmt.Errorf("access: policy kind %q is not %s", out.Kind, PolicyKindShellHostExec)
	}
	out.Subject = CanonicalPolicySubject(out.Subject)
	if err := ValidatePolicySubject(out.Subject); err != nil {
		return PermissionPolicy{}, err
	}
	if out.TenantID == uuid.Nil {
		return PermissionPolicy{}, fmt.Errorf("%w: permission policy needs a tenant", ErrInvalidGrant)
	}
	// A tenant-scope policy always belongs to the request's own tenant: a
	// foreign tenant UUID would create an orphan row that no chain can ever
	// resolve (and would look like a policy on another tenant).
	if out.Subject.Kind == execpolicy.SubjectTenant && out.Subject.ID != out.TenantID.String() {
		return PermissionPolicy{}, fmt.Errorf("%w: tenant subject id %q must equal the policy tenant %s", ErrInvalidGrant, out.Subject.ID, out.TenantID)
	}
	normalized, err := execpolicy.NormalizeAndValidate(out.Policy(), execpolicy.ValidateOptions{
		SubjectKind:     out.Subject.Kind,
		AllowPatterns:   true,
		RequireToken:    true,
		AllowExecutable: true,
		CheckExecutable: opts.CheckExecutable,
	})
	if err != nil {
		return PermissionPolicy{}, fmt.Errorf("access: invalid permission policy: %w", err)
	}
	out.Default = normalized.Default
	out.Rules = normalized.Rules
	out.UpdatedReason = strings.TrimSpace(out.UpdatedReason)
	return out, nil
}

// PolicyChain is the identity chain a policy evaluation walks, ordered from
// the most specific scope to the least: session → bot → account → tenant.
// Empty fields skip that scope.
type PolicyChain struct {
	TenantID  uuid.UUID
	AccountID uuid.UUID
	BotID     string
	SessionID uuid.UUID
}

// Subjects returns the chain's subjects in evaluation order (most specific
// first): session, bot, account, tenant.
func (c PolicyChain) Subjects() []PolicySubject {
	out := make([]PolicySubject, 0, 4)
	if c.SessionID != uuid.Nil {
		out = append(out, PolicySubject{Kind: execpolicy.SubjectSession, ID: c.SessionID.String()})
	}
	if bot := strings.TrimSpace(c.BotID); bot != "" {
		out = append(out, PolicySubject{Kind: execpolicy.SubjectBot, ID: bot})
	}
	if c.AccountID != uuid.Nil {
		out = append(out, PolicySubject{Kind: execpolicy.SubjectAccount, ID: c.AccountID.String()})
	}
	if c.TenantID != uuid.Nil {
		out = append(out, PolicySubject{Kind: execpolicy.SubjectTenant, ID: c.TenantID.String()})
	}
	return out
}

// PolicySource is the read seam for policy resolution. A source returns the
// stored row for one subject+kind; found=false with a nil error means the
// scope has no policy row. Implementations must scope reads by tenant.
type PolicySource interface {
	GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind string, subject PolicySubject) (PermissionPolicy, bool, error)
}

// EffectivePolicyChain is the resolved policy set of one subject chain, ordered
// most-specific to least-specific. Only scopes carrying a row appear.
type EffectivePolicyChain struct {
	Chain    PolicyChain
	Kind     string
	Policies []PermissionPolicy
}

// LoadEffectivePolicies reads the live policy row of every scope in
// session → bot → account → tenant order. Absent scopes are skipped without
// error; the returned Policies slice is ordered most specific first, so
// Evaluate resolves aliases from the nearest scope and lets the strictest
// decision win. A chain with no rows evaluates to the deployment default
// (all-open) — no child rows are ever copied or synthesized.
func LoadEffectivePolicies(ctx context.Context, source PolicySource, chain PolicyChain, kind string) (EffectivePolicyChain, error) {
	if source == nil {
		return EffectivePolicyChain{}, errors.New("access: policy source is nil")
	}
	if chain.TenantID == uuid.Nil {
		return EffectivePolicyChain{}, errors.New("access: policy chain needs a tenant id")
	}
	if !ValidPolicyKind(kind) {
		return EffectivePolicyChain{}, fmt.Errorf("access: unknown policy kind %q", kind)
	}
	result := EffectivePolicyChain{Chain: chain, Kind: kind}
	for _, subject := range chain.Subjects() {
		policy, found, err := source.GetPermissionPolicy(ctx, chain.TenantID, kind, subject)
		if err != nil {
			return EffectivePolicyChain{}, fmt.Errorf("access: load %s policy for %s %s: %w", kind, subject.Kind, subject.ID, err)
		}
		if !found {
			continue
		}
		if policy.Subject.Kind == "" {
			policy.Subject = subject
		}
		result.Policies = append(result.Policies, policy)
	}
	return result, nil
}

// EffectivePolicies returns the pure rule-language policies in chain order.
func (e EffectivePolicyChain) EffectivePolicies() []execpolicy.Policy {
	out := make([]execpolicy.Policy, 0, len(e.Policies))
	for _, policy := range e.Policies {
		out = append(out, policy.Policy())
	}
	return out
}

// Evaluate answers one command name over the chain: alias resolution, per-scope
// decisions and strictest-wins are the shared execpolicy.Evaluate semantics.
// The result reports the deciding policy's Subject through the PolicyIndex
// when the caller needs the matched scope.
func (e EffectivePolicyChain) Evaluate(commandName string) execpolicy.Evaluation {
	return execpolicy.Evaluate(e.EffectivePolicies(), commandName)
}

// DecidingScope returns the PolicySubject whose policy produced the decision,
// including when that policy's default (not a rule) decided. It returns false
// only for the no-policy deployment default (PolicyIndex -1). The evaluation's
// DecidingDefault remains available when the caller must distinguish a rule
// match from a scope default.
func (e EffectivePolicyChain) DecidingScope(evaluation execpolicy.Evaluation) (PolicySubject, bool) {
	if evaluation.PolicyIndex >= 0 && evaluation.PolicyIndex < len(e.Policies) {
		return e.Policies[evaluation.PolicyIndex].Subject, true
	}
	return PolicySubject{}, false
}

// policyForSubject returns the policy row of subject in policies (found=false
// when absent).
func policyForSubject(policies []PermissionPolicy, subject PolicySubject) (PermissionPolicy, bool) {
	for _, policy := range policies {
		if policy.Subject.Equal(subject) {
			return policy, true
		}
	}
	return PermissionPolicy{}, false
}

// LaunchTargetResolver resolves the canonical host binary a rule would launch
// for command name: an explicit executable is validated through the deployment
// executable roots, and an empty executable resolves name through the same
// roots in PATH order. It returns ok=false when the target is unresolvable or
// forbidden (fail-closed). The resolver is the same one policy validation uses,
// so an implicit PATH lookup and an explicit pin to the same binary compare
// equal (change keel-bash-host-exec, #621; S3 review round).
type LaunchTargetResolver func(name, executable string) (target string, ok bool)

// subjectScopeRank orders policy subject kinds from the most specific scope to
// the least specific, matching PolicyChain.Subjects().
func subjectScopeRank(kind string) int {
	switch strings.TrimSpace(kind) {
	case execpolicy.SubjectSession:
		return 0
	case execpolicy.SubjectBot:
		return 1
	case execpolicy.SubjectAccount:
		return 2
	case execpolicy.SubjectTenant:
		return 3
	default:
		return 4
	}
}

// replaceSubjectPolicy returns the candidate chain with subject's row replaced
// by candidate (or removed when candidate is nil), in true scope order
// (session -> bot -> account -> tenant) regardless of whether the subject row
// already existed. Chain order is load-bearing: execpolicy.Evaluate breaks an
// equal-strictness tie in favor of the more specific scope, so appending an
// absent create row at the end would evaluate it as less specific than a
// tenant row and hide a newly created launch-target change (A-NEW-1).
func replaceSubjectPolicy(chain PolicyChain, policies []PermissionPolicy,
	subject PolicySubject, candidate *PermissionPolicy) []PermissionPolicy {
	subject = CanonicalPolicySubject(subject)
	bySubject := make(map[string]PermissionPolicy, len(policies))
	for _, policy := range policies {
		canonical := CanonicalPolicySubject(policy.Subject)
		bySubject[canonical.Kind+"\x00"+canonical.ID] = policy
	}
	out := make([]PermissionPolicy, 0, len(policies)+1)
	replaced := false
	for _, scope := range chain.Subjects() {
		scope = CanonicalPolicySubject(scope)
		if scope.Equal(subject) {
			if candidate != nil {
				out = append(out, candidate.Clone())
			}
			replaced = true
			continue
		}
		if policy, ok := bySubject[scope.Kind+"\x00"+scope.ID]; ok {
			out = append(out, policy)
			delete(bySubject, scope.Kind+"\x00"+scope.ID)
		}
	}
	if !replaced && candidate != nil {
		// A subject outside the supplied chain is still placed by scope rank,
		// never blindly appended after a less-specific tenant row.
		inserted := false
		rank := subjectScopeRank(candidate.Subject.Kind)
		arranged := make([]PermissionPolicy, 0, len(out)+1)
		for _, policy := range out {
			if !inserted && rank < subjectScopeRank(policy.Subject.Kind) {
				arranged = append(arranged, candidate.Clone())
				inserted = true
			}
			arranged = append(arranged, policy)
		}
		if !inserted {
			arranged = append(arranged, candidate.Clone())
		}
		out = arranged
	}
	return out
}

// launchTarget is the effective launch target of one evaluation: the canonical
// resolved binary when resolution succeeded, otherwise the declared mapping
// (and resolved=false). A nil resolver compares declared strings, which keeps
// pure unit tests filesystem-free.
type launchTarget struct {
	target   string
	declared string
	resolved bool
}

// label renders the target for tenant-facing reasons using only the basename
// (never the absolute host path); the canonical path stays internal for
// comparison (design §3.5 / §6.7).
func (t launchTarget) label() string {
	if t.resolved {
		if base := HostExecutableDisplayName(t.target); base != "" {
			return base
		}
		return "(PATH lookup)"
	}
	if t.declared != "" {
		if base := HostExecutableDisplayName(t.declared); base != "" {
			return base + " (unresolved)"
		}
		return "(unresolved executable)"
	}
	return "(unresolved PATH lookup)"
}

func (t launchTarget) equal(other launchTarget) bool {
	if t.resolved && other.resolved {
		return t.target == other.target
	}
	if !t.resolved && !other.resolved {
		return t.declared == other.declared
	}
	return false
}

// launchTargetChange compares the effective launch targets of two chain
// states for one command name. When one side's plain PATH lookup for an
// unrelated command name is unresolvable but the other side resolved an alias
// to a concrete target identity, the unresolved side is re-evaluated on that
// target identity: adding alias n -> node under an all-open caller whose root
// contains node is not a target widening (node was already reachable), while a
// retarget n: node -> git still resolves both sides and is reported.
func launchTargetChange(before, after EffectivePolicyChain, name string, beforeEval, afterEval execpolicy.Evaluation,
	resolve LaunchTargetResolver) (launchTarget, launchTarget, bool) {
	beforeName := execpolicy.NormalizeNameForMatch(beforeEval.Identity)
	if beforeName == "" {
		beforeName = name
	}
	afterName := execpolicy.NormalizeNameForMatch(afterEval.Identity)
	if afterName == "" {
		afterName = name
	}
	beforeTarget := launchTargetOf(beforeEval, beforeName, resolve)
	afterTarget := launchTargetOf(afterEval, afterName, resolve)
	if !beforeTarget.resolved && afterTarget.resolved && afterName != beforeName {
		beforeTarget = launchTargetOf(before.Evaluate(afterName), afterName, resolve)
	}
	if !afterTarget.resolved && beforeTarget.resolved && beforeName != afterName {
		afterTarget = launchTargetOf(after.Evaluate(beforeName), beforeName, resolve)
	}
	return beforeTarget, afterTarget, !beforeTarget.equal(afterTarget)
}

// launchTargetOf returns the effective launch target the deciding match
// selects. An explicit executable mapping is resolved canonically; an empty
// mapping resolves the command's effective name through PATH (so a pin to the
// binary PATH already selects is neutral, while a pin elsewhere or an
// unresolvable/forbidden target is a target change).
func launchTargetOf(evaluation execpolicy.Evaluation, name string, resolver LaunchTargetResolver) launchTarget {
	declared := ""
	if evaluation.Matched {
		declared = strings.TrimSpace(evaluation.Rule.Executable)
	}
	if resolver == nil {
		return launchTarget{target: declared, declared: declared, resolved: true}
	}
	// Resolve the command the launch actually targets. For an exact-name match
	// the rule name is that command; for a pattern match (including a mixed
	// {name,pattern} rule matching another name such as node16) the evaluated
	// command identity is the runtime's command name. Using Rule.Name for a
	// pattern match would hide a real remap from consent (and report a false
	// loosening for a harmless mixed allow rule): internal/hostexec launches
	// Rule.Executable for any matched rule, while an empty executable resolves
	// the actual command name through PATH (hostcmd.Runner.resolveExecutable).
	resolveName := strings.TrimSpace(name)
	if evaluation.Identity != "" {
		resolveName = strings.TrimSpace(evaluation.Identity)
	}
	if evaluation.Matched && !evaluation.Pattern && strings.TrimSpace(evaluation.Rule.Name) != "" {
		resolveName = strings.TrimSpace(evaluation.Rule.Name)
	}
	if declared != "" {
		canonical, ok := resolver(resolveName, declared)
		if ok {
			return launchTarget{target: canonical, declared: declared, resolved: true}
		}
		return launchTarget{declared: declared}
	}
	canonical, ok := resolver(resolveName, "")
	if ok {
		return launchTarget{target: canonical, resolved: true}
	}
	return launchTarget{}
}

// DescribeLoosening lists the ways a candidate policy write (or a nil candidate
// = row deletion) makes the subject's effective chain strictly looser than the
// current chain, over the resolvable executable names. It returns the
// deterministic sorted reasons; empty means the write is neutral or tightening.
//
// A command name is a loosening when its effective mode across the chain
// becomes less restrictive (allow < guardian < deny). An unchanged name is not
// a loosening. The compared names are the provided resolvable names plus every
// rule Name, alias and a bounded concrete sample of every pattern in the before
// and after chains, so pattern-rule changes are judged semantically (direction
// follows from the before/after decision, never from rule presence alone). The
// chain's strictest default widening (deny -> allow) is reported
// unconditionally so a deployment default write can never slip through unseen.
func DescribeLoosening(ctx context.Context, source PolicySource, chain PolicyChain, kind string,
	replaceSubject PolicySubject, candidate *PermissionPolicy, resolvableNames []string,
	resolve LaunchTargetResolver) ([]string, error) {
	before, err := LoadEffectivePolicies(ctx, source, chain, kind)
	if err != nil {
		return nil, err
	}
	afterPolicies := replaceSubjectPolicy(chain, before.Policies, replaceSubject, candidate)
	after := EffectivePolicyChain{Chain: chain, Kind: kind, Policies: afterPolicies}
	// Names the chain cares about: every resolvable name plus any name a rule
	// explicitly mentions in either chain, so a rule with a name that is not
	// currently resolvable (for example an executable mapping) is still compared.
	names := make(map[string]bool, len(resolvableNames))
	for _, raw := range resolvableNames {
		name := strings.TrimSpace(raw)
		if name != "" {
			names[name] = true
		}
	}
	addRules := func(policies []PermissionPolicy) {
		for _, policy := range policies {
			for _, rule := range policy.Rules {
				if rule.Name != "" {
					names[rule.Name] = true
				}
				// An alias is a command name callers can type: adding one can grant a
				// previously default-denied or pattern-denied name a path to its
				// target, so every alias participates in the comparison.
				if rule.Alias != "" {
					names[rule.Alias] = true
				}
				for _, sample := range execpolicy.SampleMatches(rule.Pattern) {
					names[sample] = true
				}
			}
		}
	}
	addRules(before.Policies)
	addRules(afterPolicies)
	// Pattern language witnesses: samples can miss a difference in a character
	// class, a negated class or a star placement (for example [a-c] -> [a-z] or
	// a* -> *). For every before/after pattern pair, add concrete names matched
	// by one pattern and not the other in both directions, so the before/after
	// decision comparison below sees every real widening or deny narrowing.
	addPatternWitnesses := func() {
		collect := func(policies []PermissionPolicy) []string {
			seen := map[string]bool{}
			out := make([]string, 0, len(policies))
			for _, policy := range policies {
				for _, rule := range policy.Rules {
					if rule.Pattern == "" || seen[rule.Pattern] {
						continue
					}
					seen[rule.Pattern] = true
					out = append(out, rule.Pattern)
				}
			}
			return out
		}
		beforePatterns := collect(before.Policies)
		afterPatterns := collect(afterPolicies)
		added := 0
		addWitness := func(pattern, other string) {
			if len(names) > 1024 {
				return
			}
			for _, witness := range execpolicy.PatternDifference(pattern, other) {
				if _, exists := names[witness]; exists || added > 1024 {
					continue
				}
				names[witness] = true
				added++
			}
		}
		for _, beforePattern := range beforePatterns {
			for _, afterPattern := range afterPatterns {
				if beforePattern == afterPattern {
					continue
				}
				addWitness(afterPattern, beforePattern)
				addWitness(beforePattern, afterPattern)
			}
		}
	}
	addPatternWitnesses()
	// Alias declarations: a new or retargeted alias whose alias name was not
	// allowed before the write is conservatively reported (the sandbox detector
	// treats a new alias as new reach; a later change to the deny/guardian rules
	// would otherwise turn it into an allowed path with no loosening signal).
	// An alias whose name was already allowed (whitelist-with-alias from all-open,
	// alias addition under default allow, retarget between allowed names) is
	// neutral. Scoped by canonical subject.
	aliasKey := func(subject PolicySubject) string {
		canonical := CanonicalPolicySubject(subject)
		return canonical.Kind + "\x00" + canonical.ID
	}
	beforeAliases := map[string]map[string]string{}
	for _, policy := range before.Policies {
		scope := aliasKey(policy.Subject)
		if beforeAliases[scope] == nil {
			beforeAliases[scope] = map[string]string{}
		}
		for _, rule := range policy.Rules {
			if rule.Alias == "" || rule.Mode != execpolicy.ModeAllow {
				continue
			}
			beforeAliases[scope][rule.Alias] = rule.Name
		}
	}
	var reasons []string
	reportedAlias := map[string]bool{}
	if candidate != nil {
		scope := aliasKey(candidate.Subject)
		for _, rule := range candidate.Rules {
			if rule.Alias == "" || rule.Mode != execpolicy.ModeAllow {
				continue
			}
			previous, existed := beforeAliases[scope][rule.Alias]
			if existed && previous == rule.Name {
				continue
			}
			if before.Evaluate(rule.Alias).Mode == execpolicy.ModeAllow {
				continue
			}
			if reportedAlias[rule.Alias] {
				continue
			}
			reportedAlias[rule.Alias] = true
			reasons = append(reasons, fmt.Sprintf("alias %s is added for %s", rule.Alias, rule.Name))
		}
	}
	for name := range names {
		beforeEval := before.Evaluate(name)
		afterEval := after.Evaluate(name)
		beforeDecision, afterDecision := beforeEval.Mode, afterEval.Mode
		if execpolicy.Strictness(afterDecision) < execpolicy.Strictness(beforeDecision) {
			reasons = append(reasons, fmt.Sprintf("command %s moves from %s to %s",
				name, modeLabel(beforeDecision), modeLabel(afterDecision)))
			continue
		}
		// A remapped launch target widens reach even when the mode is unchanged:
		// an allow/guardian rule's explicit executable decides which binary runs
		// (internal/hostexec launches evaluation.Rule.Executable). A changed
		// effective target for a permitted command is therefore a loosening.
		if beforeDecision == afterDecision && afterDecision != execpolicy.ModeDeny {
			beforeTarget, afterTarget, changed := launchTargetChange(before, after, name, beforeEval, afterEval, resolve)
			if changed {
				reasons = append(reasons, fmt.Sprintf("command %s launch target changes from %q to %q",
					name, beforeTarget.label(), afterTarget.label()))
			}
		}
	}
	// Pattern rules cover names no rule mentions, so a broadened pattern can
	// widen the view even when the resolvable-name set is empty or incomplete
	// (for example a handler without configured host roots). Sample every
	// pattern in the before and after chains into concrete names and let the
	// same semantic before/after decision comparison decide: the direction is
	// then automatic (a broader deny pattern tightens, a guardian pattern under
	// default allow tightens, a broadened allow pattern that admits a previously
	// denied name loosens).
	// The chain's strictest default widening is always reported, independent of
	// the resolvable name set (mirrors internal/sandbox/loosening.go).
	beforeDefault, afterDefault := chainDefaultMode(before.Policies), chainDefaultMode(afterPolicies)
	if execpolicy.Strictness(afterDefault) < execpolicy.Strictness(beforeDefault) {
		reasons = append(reasons, fmt.Sprintf("policy default moves from %s to %s",
			modeLabel(beforeDefault), modeLabel(afterDefault)))
	}
	if len(reasons) == 0 {
		return nil, nil
	}
	sort.Strings(reasons)
	return reasons, nil
}

// chainDefaultMode is the strictest default across the chain; the deployment
// default (all-open) applies when the chain has no policy rows.
func chainDefaultMode(policies []PermissionPolicy) execpolicy.RuleMode {
	if len(policies) == 0 {
		return execpolicy.ModeAllow
	}
	strictest := execpolicy.ModeAllow
	best := execpolicy.Strictness(execpolicy.ModeAllow)
	for _, policy := range policies {
		mode := policy.Default
		if execpolicy.Strictness(mode) > best {
			strictest = mode
			best = execpolicy.Strictness(mode)
		}
	}
	return strictest
}

func modeLabel(mode execpolicy.RuleMode) string {
	if mode == "" {
		return "unknown"
	}
	return string(mode)
}

// EffectiveChainForSubject builds the chain for a policy subject using the
// ancestors the caller knows: a tenant subject is just the tenant; an account
// subject adds the account; a bot subject adds the account (when known) and
// the bot; a session subject adds every ancestor. The caller fills the ancestors
// from identity/session ownership; this helper only orders them.
func EffectiveChainForSubject(subject PolicySubject, ancestors PolicyChain) PolicyChain {
	chain := PolicyChain{TenantID: ancestors.TenantID}
	if subject.Kind == execpolicy.SubjectTenant && subject.ID != "" {
		if parsed, err := uuid.Parse(subject.ID); err == nil {
			chain.TenantID = parsed
		}
		return chain
	}
	switch subject.Kind {
	case execpolicy.SubjectSession:
		if parsed, err := uuid.Parse(subject.ID); err == nil {
			chain.SessionID = parsed
		}
		chain.BotID = ancestors.BotID
		chain.AccountID = ancestors.AccountID
	case execpolicy.SubjectBot:
		chain.BotID = subject.ID
		chain.AccountID = ancestors.AccountID
	case execpolicy.SubjectAccount:
		if parsed, err := uuid.Parse(subject.ID); err == nil {
			chain.AccountID = parsed
		}
	}
	if chain.AccountID == uuid.Nil {
		chain.AccountID = ancestors.AccountID
	}
	if chain.BotID == "" && chain.SessionID == uuid.Nil && chain.AccountID == uuid.Nil {
		chain.BotID = ancestors.BotID
	}
	return chain
}

// DescribeEscalation lists command names where a requested child policy
// candidate would be strictly less restrictive than the caller's effective
// policy chain (change keel-bash-host-exec, #621; S3 task 3.3). The comparison
// is per executable name over the caller's chain (caller's session/bot/account/
// tenant policies) versus the candidate policy document alone: a child policy
// MUST be narrower-or-equal, so a caller whose effective policy denies node
// cannot request a child policy allowing node. It returns deterministic sorted
// reasons; empty means the candidate is narrower-or-equal.
func DescribeEscalation(ctx context.Context, source PolicySource, callerChain PolicyChain, kind string,
	candidate PermissionPolicy, resolvableNames []string, resolve LaunchTargetResolver) ([]string, error) {
	if source == nil {
		return nil, errors.New("access: policy source is nil")
	}
	if !ValidPolicyKind(kind) {
		return nil, fmt.Errorf("access: unknown policy kind %q", kind)
	}
	caller, err := LoadEffectivePolicies(ctx, source, callerChain, kind)
	if err != nil {
		return nil, err
	}
	candidateChain := EffectivePolicyChain{Chain: callerChain, Kind: kind, Policies: []PermissionPolicy{candidate}}
	names := make(map[string]bool, len(resolvableNames))
	for _, raw := range resolvableNames {
		if name := strings.TrimSpace(raw); name != "" {
			names[name] = true
		}
	}
	addRules := func(policies []PermissionPolicy) {
		for _, policy := range policies {
			for _, rule := range policy.Rules {
				if rule.Name != "" {
					names[rule.Name] = true
				}
				if rule.Alias != "" {
					names[rule.Alias] = true
				}
				for _, sample := range execpolicy.SampleMatches(rule.Pattern) {
					names[sample] = true
				}
			}
		}
	}
	addRules(caller.Policies)
	addRules([]PermissionPolicy{candidate})
	collectPatterns := func(policies []PermissionPolicy) []string {
		seen := map[string]bool{}
		out := make([]string, 0, len(policies))
		for _, policy := range policies {
			for _, rule := range policy.Rules {
				if rule.Pattern == "" || seen[rule.Pattern] {
					continue
				}
				seen[rule.Pattern] = true
				out = append(out, rule.Pattern)
			}
		}
		return out
	}
	callerPatterns := collectPatterns(caller.Policies)
	candidatePatterns := collectPatterns([]PermissionPolicy{candidate})
	added := 0
	addWitness := func(pattern, other string) {
		if len(names) > 1024 {
			return
		}
		for _, witness := range execpolicy.PatternDifference(pattern, other) {
			if _, exists := names[witness]; exists || added > 1024 {
				continue
			}
			names[witness] = true
			added++
		}
	}
	for _, callerPattern := range callerPatterns {
		for _, candidatePattern := range candidatePatterns {
			if callerPattern == candidatePattern {
				continue
			}
			addWitness(candidatePattern, callerPattern)
			addWitness(callerPattern, candidatePattern)
		}
	}
	var reasons []string
	for name := range names {
		callerEval := caller.Evaluate(name)
		candidateEval := candidateChain.Evaluate(name)
		callerMode, candidateMode := callerEval.Mode, candidateEval.Mode
		if execpolicy.Strictness(candidateMode) < execpolicy.Strictness(callerMode) {
			reasons = append(reasons, fmt.Sprintf("command %s would move from %s to %s (wider than the caller's policy)",
				name, modeLabel(callerMode), modeLabel(candidateMode)))
			continue
		}
		// A different declared launch target for a permitted name is an
		// escalation even when the mode is equal: the child would launch a
		// binary the caller's effective policy did not select.
		if callerMode == candidateMode && candidateMode != execpolicy.ModeDeny {
			callerTarget, candidateTarget, changed := launchTargetChange(caller, candidateChain, name, callerEval, candidateEval, resolve)
			if changed {
				reasons = append(reasons, fmt.Sprintf("command %s would change launch target from %q to %q (wider than the caller's policy)",
					name, callerTarget.label(), candidateTarget.label()))
			}
		}
	}
	callerDefault := chainDefaultMode(caller.Policies)
	if execpolicy.Strictness(candidate.Default) < execpolicy.Strictness(callerDefault) {
		reasons = append(reasons, fmt.Sprintf("policy default %s is wider than the caller's effective default %s",
			modeLabel(candidate.Default), modeLabel(callerDefault)))
	}
	if len(reasons) == 0 {
		return nil, nil
	}
	sort.Strings(reasons)
	return reasons, nil
}
