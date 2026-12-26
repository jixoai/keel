package execpolicy

// RuleMode is one rule's effect on a command. Precedence across matching rules
// is deny > guardian > allow; when no rule matches, the policy's default
// decides.
type RuleMode string

// Rule modes.
const (
	ModeAllow    RuleMode = "allow"
	ModeDeny     RuleMode = "deny"
	ModeGuardian RuleMode = "guardian"
)

// ValidMode reports whether mode is allow, deny or guardian.
func ValidMode(mode RuleMode) bool {
	switch mode {
	case ModeAllow, ModeDeny, ModeGuardian:
		return true
	}
	return false
}

// Subject kinds a policy can be attached to. A guardian rule needs a concrete
// declaring authority, so a tenant subject cannot declare one.
const (
	SubjectTenant  = "tenant"
	SubjectAccount = "account"
	SubjectBot     = "bot"
	SubjectSession = "session"
)

// ValidSubjectKind reports whether kind is one of the four subject scopes.
func ValidSubjectKind(kind string) bool {
	switch kind {
	case SubjectTenant, SubjectAccount, SubjectBot, SubjectSession:
		return true
	}
	return false
}

// Rule is one command rule. A rule selects commands by exact Name or bounded
// shell-glob Pattern over the basename; Executable maps the named rule to an
// explicit host path (an executable-only rule is refused at validation).
// Alias is allowed on allow rules only:
// a deny or guardian alias would create a second name the interception could
// miss.
type Rule struct {
	Mode       RuleMode `json:"mode"`
	Name       string   `json:"name,omitempty"`
	Pattern    string   `json:"pattern,omitempty"`
	Alias      string   `json:"alias,omitempty"`
	Executable string   `json:"executable,omitempty"`
}

// Policy is one executable policy document: the decision for an unmatched
// command (Default allow|deny) plus the rules.
type Policy struct {
	Default RuleMode `json:"default"`
	Rules   []Rule   `json:"rules,omitempty"`
}

// Clone returns an independent copy of p.
func (p Policy) Clone() Policy {
	out := Policy{Default: p.Default}
	if p.Rules != nil {
		out.Rules = append([]Rule(nil), p.Rules...)
	}
	return out
}

// Strictness orders modes by how restrictive they are: allow < guardian <
// deny. Empty (an unknown mode) ranks with deny so it can never look like a
// loosening. This is the ordering the cross-scope strictest-wins rule and
// loosening detection use.
func Strictness(mode RuleMode) int {
	switch mode {
	case ModeAllow:
		return 1
	case ModeGuardian:
		return 2
	case ModeDeny:
		return 3
	}
	return 3
}

// Decision is the answer for one command under one policy.
type Decision struct {
	// Mode is the effective decision mode: deny, guardian or allow.
	Mode RuleMode
	// Identity is the command identity after alias resolution (the target name
	// of an allow rule whose alias was invoked).
	Identity string
	// RuleIndex is the index of the matching rule in Policy.Rules, or -1 when
	// the policy default decided.
	RuleIndex int
	// Rule is the matching rule (zero value when the default decided).
	Rule Rule
	// Matched reports whether a rule matched (false => Default applied).
	Matched bool
	// Pattern reports whether the matched rule selected by glob pattern rather
	// than exact name.
	Pattern bool
}

// Allowed reports whether this decision permits the command to run without an
// additional guardian answer.
func (d Decision) Allowed() bool { return d.Mode == ModeAllow }

// Guarded reports whether this decision requires a guardian decision before
// the command runs.
func (d Decision) Guarded() bool { return d.Mode == ModeGuardian }

// DefaultPolicy is the deployment default when no scope carries a policy:
// all-open, zero rules.
func DefaultPolicy() Policy { return Policy{Default: ModeAllow} }

// AliasTarget resolves alias to the target name of the allow rule that
// declares it. A deny or guardian rule never registers an alias (validation
// refuses it); Lookup ignores non-allow rules defensively.
func (p Policy) AliasTarget(alias string) (string, bool) {
	if alias == "" {
		return "", false
	}
	for _, rule := range p.Rules {
		if rule.Mode == ModeAllow && rule.Alias == alias && rule.Name != "" {
			return rule.Name, true
		}
	}
	return "", false
}

// ExactRule returns the exact-name rule for name (alias not resolved). Rules
// are validated to have at most one exact rule per name, so the first match is
// the only match.
func (p Policy) ExactRule(name string) (Rule, int, bool) {
	if name == "" {
		return Rule{}, -1, false
	}
	for index, rule := range p.Rules {
		if rule.Name == name {
			return rule, index, true
		}
	}
	return Rule{}, -1, false
}

// RuleModeFor returns the mode of the exact-name rule for name, if any.
func (p Policy) RuleModeFor(name string) (RuleMode, bool) {
	rule, _, ok := p.ExactRule(name)
	return rule.Mode, ok
}

// ResolveIdentity maps name through this policy's allow-rule aliases after
// normalizing it to its command basename.
func (p Policy) ResolveIdentity(name string) string {
	base := commandBasename(name)
	if target, ok := p.AliasTarget(base); ok {
		return target
	}
	return base
}

// aliasRuleOf returns the allow rule declaring alias (index and rule).
func (p Policy) aliasRuleOf(alias string) (Rule, int, bool) {
	if alias == "" {
		return Rule{}, -1, false
	}
	for index, rule := range p.Rules {
		if rule.Mode == ModeAllow && rule.Alias == alias && rule.Name != "" {
			return rule, index, true
		}
	}
	return Rule{}, -1, false
}

// decideCandidate matches one concrete candidate name against this policy's
// rules. When implicitRule is non-nil (the alias declaration itself), that
// allow rule participates as an exact allow for the alias name so the policy's
// default cannot deny an alias it declares; explicit deny/guardian rules on
// the raw name still win by precedence (deny > guardian > allow).
func (p Policy) decideCandidate(candidate string, implicitRule *Rule, implicitIndex int) Decision {
	var (
		bestRule  Rule
		bestIndex = -1
		bestRank  = -1
		bestExact bool
		matched   bool
	)
	if implicitRule != nil {
		bestRule = *implicitRule
		bestIndex = implicitIndex
		bestRank = Strictness(implicitRule.Mode)
		bestExact = true
		matched = true
	}
	for index, rule := range p.Rules {
		exact := rule.Name != "" && rule.Name == candidate
		glob := !exact && rule.Pattern != "" && MatchPattern(rule.Pattern, candidate)
		if !exact && !glob {
			continue
		}
		rank := Strictness(rule.Mode)
		// Strictest mode wins; at equal strictness an exact-name rule names the
		// audit rule ahead of a pattern rule, then the earlier rule wins.
		if !matched || rank > bestRank || (rank == bestRank && exact && !bestExact) {
			bestRule = rule
			bestIndex = index
			bestRank = rank
			bestExact = exact
			matched = true
		}
	}
	if matched {
		return Decision{
			Mode: bestRule.Mode, Identity: candidate, RuleIndex: bestIndex,
			Rule: bestRule, Matched: true, Pattern: !bestExact,
		}
	}
	return Decision{Mode: p.Default, Identity: candidate, RuleIndex: -1}
}

// stricterDecision picks the more restrictive of two decisions (deny >
// guardian > allow). On equal strictness the preferred (second) decision wins
// only when it reflects an explicit rule match; otherwise the first stays.
func stricterDecision(first, second Decision) Decision {
	firstRank, secondRank := Strictness(first.Mode), Strictness(second.Mode)
	if secondRank > firstRank || (secondRank == firstRank && second.Matched && !first.Matched) {
		return second
	}
	return first
}

// decideResolved evaluates one command name against this policy, taking the
// strictest result over the raw command name and the resolved alias target
// identity. An alias declaration cannot bypass a deny/guardian rule written
// against the name the caller typed (for example a deny pattern "n*" when the
// alias is "node"): both candidates are evaluated and the strictest wins.
func (p Policy) decideResolved(raw, resolvedIdentity string) Decision {
	if aliasRule, aliasIndex, ok := p.aliasRuleOf(raw); ok {
		target := aliasRule.Name
		rawDecision := p.decideCandidate(raw, &aliasRule, aliasIndex)
		targetDecision := p.decideCandidate(target, nil, -1)
		best := stricterDecision(rawDecision, targetDecision)
		best.Identity = target
		if resolvedIdentity != "" && resolvedIdentity != target && resolvedIdentity != raw {
			other := p.decideCandidate(resolvedIdentity, nil, -1)
			if Strictness(other.Mode) > Strictness(best.Mode) {
				best = other
				best.Identity = resolvedIdentity
			}
		}
		return best
	}
	rawDecision := p.decideCandidate(raw, nil, -1)
	if resolvedIdentity != "" && resolvedIdentity != raw {
		targetDecision := p.decideCandidate(resolvedIdentity, nil, -1)
		best := targetDecision
		if rawDecision.Matched {
			// An explicit rule for the typed alias name (a deny pattern "n*", for
			// example) still restricts the alias. A policy that simply does not
			// name the alias lets the resolved target decide, so a tenant
			// whitelist default-deny does not reject an alias a more specific
			// scope declared for a target the whitelist allows.
			best = stricterDecision(rawDecision, targetDecision)
		}
		best.Identity = resolvedIdentity
		return best
	}
	return rawDecision
}

// Decide evaluates one command name under this policy: alias resolution and
// raw-name restriction together, then deny > guardian > allow across matching
// exact-name and pattern rules (exact wins over pattern only for naming the
// matched rule), then Default.
func (p Policy) Decide(name string) Decision {
	return p.decideResolved(commandBasename(name), "")
}

// Evaluation is the combined decision over a scope chain. PolicyIndex names
// the policy in the input slice that produced the strictest decision (-1 when
// the input had no policy and the deployment all-open default applied).
type Evaluation struct {
	Decision
	// PolicyIndex is the index of the deciding policy in the chain, or -1 for
	// the deployment default.
	PolicyIndex int
	// DecidingDefault reports whether the deciding policy's default (not a
	// rule) produced the final decision.
	DecidingDefault bool
}

// Evaluate resolves a command name over a chain of policies ordered from the
// most specific scope to the least specific (session → bot → account →
// tenant). Alias resolution uses the nearest scope that declares an allow-rule
// alias; each policy decides over both the raw command name and the resolved
// target identity (so a stricter-scope deny/guardian on either the typed name
// or the target can never be bypassed by an alias), and the strictest decision
// across the chain wins (deny > guardian > allow), ties stay with the more
// specific scope. An empty chain is the deployment default all-open (allow).
// A policy with no rule matching and default allow never loosens a stricter
// decision from another scope.
func Evaluate(policies []Policy, commandName string) Evaluation {
	raw := commandBasename(commandName)
	identity := raw
	for _, policy := range policies {
		if target, ok := policy.AliasTarget(identity); ok {
			identity = target
			break
		}
	}
	if len(policies) == 0 {
		return Evaluation{
			Decision:    Decision{Mode: ModeAllow, Identity: identity, RuleIndex: -1},
			PolicyIndex: -1, DecidingDefault: true,
		}
	}
	var (
		best     Evaluation
		haveBest bool
		bestRank = -1
	)
	for index, policy := range policies {
		decision := policy.decideResolved(raw, identity)
		decision.Identity = identity
		rank := Strictness(decision.Mode)
		if !haveBest || rank > bestRank {
			best = Evaluation{Decision: decision, PolicyIndex: index, DecidingDefault: !decision.Matched}
			bestRank = rank
			haveBest = true
		}
	}
	return best
}

// NormalizeNameForMatch returns the command basename normalized the same way
// the evaluator matches rules (trimmed, backslashes folded, directory prefix
// dropped). Exported for callers that evaluate non-host subjects (builtins,
// virtual commands) against exact-name rules.
func NormalizeNameForMatch(name string) string { return commandBasename(name) }
