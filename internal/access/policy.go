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
	// CheckExecutable validates one executable path and returns the canonical
	// path to store. Nil refuses any executable selector.
	CheckExecutable func(index int, path string) (string, error)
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
// or false when the deployment default decided.
func (e EffectivePolicyChain) DecidingScope(evaluation execpolicy.Evaluation) (PolicySubject, bool) {
	if evaluation.DecidingDefault {
		return PolicySubject{}, false
	}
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

// replaceSubjectPolicy returns policies with subject's row replaced by
// candidate (or removed when candidate is nil), preserving chain order.
// Subject comparison canonicalizes UUID ids, so an uppercase request id
// replaces the same row the store holds lowercase.
func replaceSubjectPolicy(policies []PermissionPolicy, subject PolicySubject, candidate *PermissionPolicy) []PermissionPolicy {
	out := make([]PermissionPolicy, 0, len(policies)+1)
	replaced := false
	for _, policy := range policies {
		if CanonicalPolicySubject(policy.Subject).Equal(subject) {
			if candidate != nil {
				out = append(out, candidate.Clone())
			}
			replaced = true
			continue
		}
		out = append(out, policy)
	}
	if !replaced && candidate != nil {
		out = append(out, candidate.Clone())
	}
	return out
}

// DescribeLoosening lists the ways a candidate policy write (or a nil candidate
// = row deletion) makes the subject's effective chain strictly looser than the
// current chain, over the resolvable executable names. It returns the
// deterministic sorted reasons; empty means the write is neutral or tightening.
//
// A command name is a loosening when its effective mode across the chain
// becomes less restrictive (allow < guardian < deny). An unchanged name is not
// a loosening. The comparison is over the provided resolvable names; when the
// default mode itself widens from deny to allow and no name covers it (an empty
// list), the default change is reported so a deployment default write can never
// slip through unseen.
func DescribeLoosening(ctx context.Context, source PolicySource, chain PolicyChain, kind string,
	replaceSubject PolicySubject, candidate *PermissionPolicy, resolvableNames []string) ([]string, error) {
	before, err := LoadEffectivePolicies(ctx, source, chain, kind)
	if err != nil {
		return nil, err
	}
	afterPolicies := replaceSubjectPolicy(before.Policies, replaceSubject, candidate)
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
			}
		}
	}
	addRules(before.Policies)
	if candidate != nil {
		addRules([]PermissionPolicy{*candidate})
	}
	var reasons []string
	for name := range names {
		beforeDecision := before.Evaluate(name).Mode
		afterDecision := after.Evaluate(name).Mode
		if execpolicy.Strictness(afterDecision) < execpolicy.Strictness(beforeDecision) {
			reasons = append(reasons, fmt.Sprintf("command %s moves from %s to %s",
				name, modeLabel(beforeDecision), modeLabel(afterDecision)))
		}
	}
	// A new alias is an added command name callers can type (mirrors the sandbox
	// loosening detector's "new alias" rule). Report every alias the write adds
	// or retargets, even when a stricter-scope pattern also denies it, so an
	// alias never becomes reachable without consent.
	beforeAliases := map[string]string{}
	for _, policy := range before.Policies {
		for _, rule := range policy.Rules {
			if rule.Alias != "" {
				beforeAliases[rule.Alias] = rule.Name
			}
		}
	}
	if candidate != nil {
		for _, rule := range candidate.Rules {
			if rule.Alias == "" {
				continue
			}
			previous, existed := beforeAliases[rule.Alias]
			if !existed || previous != rule.Name {
				reasons = append(reasons, fmt.Sprintf("alias %s is added for %s", rule.Alias, rule.Name))
			}
		}
	}
	// Pattern rules cover names no rule mentions, so a broadened pattern can
	// widen the view even when the resolvable-name set is empty or incomplete
	// (for example a handler without configured host roots). Compare the chain's
	// pattern rule sets conservatively: a new or changed allow/guardian pattern,
	// or a removed deny/guardian pattern, is reported (mirrors the sandbox
	// loosening detector's fail-closed stance).
	reasons = append(reasons, patternLooseningReasons(before.Policies, afterPolicies)...)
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

// patternLooseningReasons compares the pattern-rule sets of the before and
// after chains per subject scope. It reports added or changed allow/guardian
// patterns and removed or changed deny/guardian patterns; an unchanged pattern
// is neutral. A pattern-rule change is conservative (may report an equivalent
// reorganisation) but never misses growth.
func patternLooseningReasons(before, after []PermissionPolicy) []string {
	type scopeKey struct{ kind, id string }
	patternsOf := func(policies []PermissionPolicy) map[scopeKey]map[execpolicy.RuleMode]map[string]bool {
		out := make(map[scopeKey]map[execpolicy.RuleMode]map[string]bool, len(policies))
		for _, policy := range policies {
			key := CanonicalPolicySubject(policy.Subject)
			byMode := out[scopeKey{key.Kind, key.ID}]
			if byMode == nil {
				byMode = map[execpolicy.RuleMode]map[string]bool{}
				out[scopeKey{key.Kind, key.ID}] = byMode
			}
			for _, rule := range policy.Rules {
				if rule.Pattern == "" {
					continue
				}
				set := byMode[rule.Mode]
				if set == nil {
					set = map[string]bool{}
					byMode[rule.Mode] = set
				}
				set[rule.Pattern] = true
			}
		}
		return out
	}
	beforePatterns := patternsOf(before)
	afterPatterns := patternsOf(after)
	var reasons []string
	labelScope := func(key scopeKey) string { return key.kind + ":" + key.id }
	// Added/changed patterns grant reach: a new allow pattern or a new guardian
	// pattern (guardian can approve a previously denied command).
	for key, byMode := range afterPatterns {
		beforeModes := beforePatterns[key]
		for _, mode := range []execpolicy.RuleMode{execpolicy.ModeAllow, execpolicy.ModeGuardian} {
			for pattern := range byMode[mode] {
				if beforeModes[mode][pattern] {
					continue
				}
				reasons = append(reasons, fmt.Sprintf("pattern rule %q (%s) is added or changed for %s",
					pattern, mode, labelScope(key)))
			}
		}
	}
	// Removed/changed restrictions loosen: a deny pattern that is gone from its
	// scope, or a guardian pattern that is gone (widening to allow/default).
	for key, byMode := range beforePatterns {
		afterModes := afterPatterns[key]
		for pattern := range byMode[execpolicy.ModeDeny] {
			if !afterModes[execpolicy.ModeDeny][pattern] {
				reasons = append(reasons, fmt.Sprintf("deny pattern %q is removed or changed for %s",
					pattern, labelScope(key)))
			}
		}
		for pattern := range byMode[execpolicy.ModeGuardian] {
			if !afterModes[execpolicy.ModeGuardian][pattern] {
				reasons = append(reasons, fmt.Sprintf("guardian pattern %q is removed or changed for %s",
					pattern, labelScope(key)))
			}
		}
	}
	return reasons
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
