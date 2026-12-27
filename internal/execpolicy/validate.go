package execpolicy

import (
	"errors"
	"fmt"
	"strings"
)

// ValidationCode is the machine-readable reason a policy document was refused.
// Callers (sandbox, access, the HTTP handler) map it to their own error
// vocabulary; the evaluator itself never formats a legacy message.
type ValidationCode string

// Validation failure codes.
const (
	InvalidDefault       ValidationCode = "invalid_default"
	TooManyRules         ValidationCode = "too_many_rules"
	DefaultDenyNeedsRule ValidationCode = "default_deny_needs_rule"
	InvalidMode          ValidationCode = "invalid_mode"
	MissingSelector      ValidationCode = "missing_selector"
	InvalidName          ValidationCode = "invalid_name"
	InvalidPattern       ValidationCode = "invalid_pattern"
	InvalidAliasMode     ValidationCode = "invalid_alias_mode"
	InvalidAlias         ValidationCode = "invalid_alias"
	AliasRepeatsName     ValidationCode = "alias_repeats_name"
	AliasConflict        ValidationCode = "alias_conflict"
	DuplicateName        ValidationCode = "duplicate_name"
	DuplicatePattern     ValidationCode = "duplicate_pattern"
	DenyExecutable       ValidationCode = "deny_executable"
	ExecutableRefused    ValidationCode = "executable_refused"
	ExecutableNeedsName  ValidationCode = "executable_needs_name"
	TenantGuardian       ValidationCode = "tenant_guardian"
	AliasTargetIsAlias   ValidationCode = "alias_target_is_alias"
)

// Validation refuse causes shared by both callers so a caller can map a
// structural failure (duplicate name, alias shape) to its own message without
// re-implementing the rule checks.
var (
	errInvalidName         = errors.New("invalid command name")
	errDuplicateName       = errors.New("duplicate rule name")
	errInvalidAlias        = errors.New("invalid alias")
	errAliasConflict       = errors.New("alias conflict")
	errAliasOnDeny         = errors.New("deny rule cannot alias")
	errAliasOnGuardian     = errors.New("guardian rule cannot alias")
	errAliasRepeats        = errors.New("alias repeats the command name")
	errAliasUsed           = errors.New("alias is already used")
	errAliasShadows        = errors.New("alias shadows a reserved name")
	errAliasTargetAlias    = errors.New("alias targets another alias")
	errInvalidMode         = errors.New("invalid rule mode")
	errMissingName         = errors.New("rule name is empty")
	errDenyExecutable      = errors.New("deny rule maps an executable")
	errExecutableNeedsName = errors.New("executable mapping needs a command name")
)

// Cause helpers for callers that map a rule-language refusal onto their own
// error vocabulary. These match the Cause of a *ValidationError.
var (
	ErrInvalidName         = errInvalidName
	ErrDuplicateName       = errDuplicateName
	ErrInvalidAlias        = errInvalidAlias
	ErrAliasConflict       = errAliasConflict
	ErrAliasOnDenyRule     = errAliasOnDeny
	ErrAliasOnGuardian     = errAliasOnGuardian
	ErrAliasRepeatsName    = errAliasRepeats
	ErrAliasAlreadyUsed    = errAliasUsed
	ErrAliasShadows        = errAliasShadows
	ErrAliasTargetsAlias   = errAliasTargetAlias
	ErrInvalidRuleMode     = errInvalidMode
	ErrMissingRuleName     = errMissingName
	ErrDenyRuleExecutable  = errDenyExecutable
	ErrExecutableNeedsName = errExecutableNeedsName
)

// ValidationError is the structured refusal of one rule (or the policy header
// when Index is -1).
type ValidationError struct {
	Code  ValidationCode
	Index int
	// Subject is the offending token (name, alias or pattern) when one exists.
	Subject string
	Detail  string
	// Cause is the underlying error for an injected checker refusal
	// (CheckExecutable / CheckName / CheckAlias), so a caller can map its own
	// typed code.
	Cause error
}

// Unwrap exposes the injected checker error.
func (e *ValidationError) Unwrap() error { return e.Cause }

func (e *ValidationError) Error() string {
	if e.Index >= 0 {
		return fmt.Sprintf("execpolicy: rule %d: %s (%s)", e.Index, e.Detail, e.Code)
	}
	return fmt.Sprintf("execpolicy: %s (%s)", e.Detail, e.Code)
}

// ValidateOptions carries the caller's domain constraints into the shared
// validator. Zero value is the strict session-policy profile: tenant subject
// kinds refuse guardian rules, every rule token must be a valid command token,
// no executable rule is accepted without a containment checker.
type ValidateOptions struct {
	// SubjectKind is tenant/account/bot/session when known. A guardian rule on
	// SubjectTenant is refused (no concrete declaring authority). Empty means
	// the caller applies no subject restriction.
	SubjectKind string
	// AllowPatterns enables pattern selectors and alias rules with a pattern
	// name (session policies). False keeps the sandbox shape: every rule names a
	// command.
	AllowPatterns bool
	// RequireToken enforces the lowercase command-token grammar on Name/Alias.
	// Sandbox leaves it false because the gbash registry vocabulary includes
	// names like "[" and "__jb_cd_resolve"; session policies set it true.
	RequireToken bool
	// RequireName requires every rule to carry an exact command name (the
	// sandbox shape: a host executable mapping is still named in the view).
	RequireName bool
	// AllowExecutable permits Executable selectors (sandbox host mappings and
	// session explicit mappings). CheckExecutable is required when true and a
	// rule uses Executable.
	AllowExecutable bool
	// CheckExecutable validates one executable path (absolute, regular,
	// executable, canonical, inside a host root, outside forbidden roots) and
	// returns the canonical path to store. It is injected so this package stays
	// filesystem-free.
	CheckExecutable func(index int, path string) (string, error)
	// CheckName validates a rule's Name beyond the token grammar. Sandbox uses it
	// for the gbash registry vocabulary (and host command token grammar).
	CheckName func(index int, name string, executable string) error
	// CheckAlias validates an alias token beyond RequireToken. Sandbox uses it
	// for its narrower name grammar (no dots).
	CheckAlias func(index int, alias string) error
	// ReservedNames are names an alias may not shadow or reuse (the gbash
	// registry command vocabulary for sandbox definitions).
	ReservedNames []string
}

// Validate checks a policy document under the default strict session profile.
func Validate(policy Policy) error {
	_, err := NormalizeAndValidate(policy, ValidateOptions{RequireToken: true, AllowPatterns: true})
	return err
}

// ValidateWith checks a policy document against opts.
func ValidateWith(policy Policy, opts ValidateOptions) error {
	_, err := NormalizeAndValidate(policy, opts)
	return err
}

// NormalizeAndValidate validates a policy document against opts and returns
// the normalized copy (trimmed fields, canonical executables) that may be
// stored. It returns a *ValidationError for the first violated rule in
// document order.
func NormalizeAndValidate(policy Policy, opts ValidateOptions) (Policy, error) {
	if policy.Default != ModeAllow && policy.Default != ModeDeny {
		return Policy{}, &ValidationError{
			Code: InvalidDefault, Index: -1,
			Detail: fmt.Sprintf("default must be allow or deny, got %q", policy.Default),
		}
	}
	if len(policy.Rules) > MaxRules {
		return Policy{}, &ValidationError{
			Code: TooManyRules, Index: -1,
			Detail: fmt.Sprintf("at most %d rules are allowed, got %d", MaxRules, len(policy.Rules)),
		}
	}
	if policy.Default == ModeDeny {
		usable := false
		for _, rule := range policy.Rules {
			if rule.Mode != ModeDeny {
				usable = true
				break
			}
		}
		if !usable {
			return Policy{}, &ValidationError{
				Code: DefaultDenyNeedsRule, Index: -1,
				Detail: "a default-deny policy needs at least one allow or guardian rule",
			}
		}
	}
	reserved := make(map[string]bool, len(opts.ReservedNames))
	for _, name := range opts.ReservedNames {
		reserved[strings.TrimSpace(name)] = true
	}
	names := make(map[string]int, len(policy.Rules))
	seenNames := make(map[string]bool, len(policy.Rules))
	aliases := make(map[string]int, len(policy.Rules))
	for _, rule := range policy.Rules {
		if name := strings.TrimSpace(rule.Name); name != "" {
			names[name] = 0
		}
	}
	patterns := make(map[string]int, len(policy.Rules))
	out := Policy{Default: policy.Default}
	if policy.Rules != nil {
		out.Rules = make([]Rule, 0, len(policy.Rules))
	}
	for index, rule := range policy.Rules {
		if !ValidMode(rule.Mode) {
			return Policy{}, &ValidationError{
				Code: InvalidMode, Index: index, Subject: string(rule.Mode),
				Detail: fmt.Sprintf("mode %q is not allow, deny or guardian", rule.Mode),
				Cause:  errInvalidMode,
			}
		}
		name := strings.TrimSpace(rule.Name)
		pattern := strings.TrimSpace(rule.Pattern)
		executable := strings.TrimSpace(rule.Executable)
		resolvedExecutable := executable
		if name == "" && pattern == "" && executable == "" {
			return Policy{}, &ValidationError{
				Code: MissingSelector, Index: index,
				Detail: "a rule needs a name, pattern or executable",
			}
		}
		if opts.RequireName && name == "" {
			return Policy{}, &ValidationError{
				Code: MissingSelector, Index: index,
				Detail: "a rule needs a name",
				Cause:  errMissingName,
			}
		}
		if executable != "" && name == "" {
			// Executable is a mapping for a named rule, not a selector on its own.
			// An executable-only rule would otherwise never match and silently fall
			// through to the policy default (including a guardian rule).
			return Policy{}, &ValidationError{
				Code: ExecutableNeedsName, Index: index, Subject: executable,
				Detail: "an executable mapping needs an exact command name",
				Cause:  errExecutableNeedsName,
			}
		}
		if opts.AllowPatterns {
			if pattern != "" {
				if reason := ValidatePattern(pattern); reason != "" {
					return Policy{}, &ValidationError{
						Code: InvalidPattern, Index: index,
						Detail: fmt.Sprintf("pattern %q: %s", pattern, reason),
					}
				}
				if other, duplicate := patterns[pattern]; duplicate {
					return Policy{}, &ValidationError{
						Code: DuplicatePattern, Index: index,
						Detail: fmt.Sprintf("duplicate pattern %q (already at rule %d)", pattern, other),
					}
				}
				patterns[pattern] = index
			}
		} else if pattern != "" {
			return Policy{}, &ValidationError{
				Code: InvalidPattern, Index: index,
				Detail: "pattern selectors are not supported in this policy shape",
			}
		}
		if name != "" {
			if opts.RequireToken && !ValidToken(name) {
				return Policy{}, &ValidationError{
					Code: InvalidName, Index: index, Subject: name,
					Detail: fmt.Sprintf("name %q is not a valid command name", name),
					Cause:  errInvalidName,
				}
			}
			if seenNames[name] {
				return Policy{}, &ValidationError{
					Code: DuplicateName, Index: index, Subject: name,
					Detail: fmt.Sprintf("duplicate rule for %q", name),
					Cause:  errDuplicateName,
				}
			}
			seenNames[name] = true
		}
		if opts.CheckName != nil {
			if err := opts.CheckName(index, name, executable); err != nil {
				return Policy{}, &ValidationError{
					Code: InvalidName, Index: index, Subject: name,
					Detail: err.Error(), Cause: err,
				}
			}
		}
		if executable != "" {
			if !opts.AllowExecutable {
				return Policy{}, &ValidationError{
					Code: ExecutableRefused, Index: index,
					Detail: "this policy shape cannot map a host executable",
				}
			}
			if rule.Mode == ModeDeny {
				return Policy{}, &ValidationError{
					Code: DenyExecutable, Index: index,
					Detail: "a deny rule does not map a host executable",
				}
			}
			if opts.CheckExecutable == nil {
				return Policy{}, &ValidationError{
					Code: ExecutableRefused, Index: index,
					Detail: "no executable containment checker is configured",
				}
			}
			canonical, err := opts.CheckExecutable(index, executable)
			if err != nil {
				return Policy{}, &ValidationError{
					Code: ExecutableRefused, Index: index,
					Detail: err.Error(), Cause: err,
				}
			}
			resolvedExecutable = canonical
		}
		if rule.Mode == ModeGuardian && opts.SubjectKind == SubjectTenant {
			return Policy{}, &ValidationError{
				Code: TenantGuardian, Index: index,
				Detail: "a tenant-scope policy cannot declare a guardian rule: a guardian needs a concrete bot, account or session authority",
			}
		}
		alias := strings.TrimSpace(rule.Alias)
		out.Rules = append(out.Rules, Rule{
			Mode: rule.Mode, Name: name, Pattern: pattern,
			Alias: alias, Executable: resolvedExecutable,
		})
		if alias == "" {
			continue
		}
		if rule.Mode != ModeAllow {
			cause := errAliasConflict
			if rule.Mode == ModeDeny {
				cause = errAliasOnDeny
			} else if rule.Mode == ModeGuardian {
				cause = errAliasOnGuardian
			}
			return Policy{}, &ValidationError{
				Code: InvalidAliasMode, Index: index, Subject: alias,
				Detail: fmt.Sprintf("a %s rule cannot alias %q", rule.Mode, name),
				Cause:  cause,
			}
		}
		if name == "" {
			return Policy{}, &ValidationError{
				Code: InvalidAlias, Index: index, Subject: alias,
				Detail: "an alias needs a name rule to target",
				Cause:  errInvalidAlias,
			}
		}
		if opts.RequireToken && !ValidToken(alias) {
			return Policy{}, &ValidationError{
				Code: InvalidAlias, Index: index, Subject: alias,
				Detail: fmt.Sprintf("alias %q is not a valid command name", alias),
				Cause:  errInvalidAlias,
			}
		}
		if opts.CheckAlias != nil {
			if err := opts.CheckAlias(index, alias); err != nil {
				return Policy{}, &ValidationError{
					Code: InvalidAlias, Index: index, Subject: alias,
					Detail: fmt.Sprintf("alias %q is not a valid command name", alias),
					Cause:  err,
				}
			}
		}
		if alias == name {
			return Policy{}, &ValidationError{
				Code: AliasRepeatsName, Index: index, Subject: alias,
				Detail: fmt.Sprintf("alias %q repeats the command name", alias),
				Cause:  errAliasRepeats,
			}
		}
		if _, isRuleName := names[alias]; isRuleName {
			return Policy{}, &ValidationError{
				Code: AliasConflict, Index: index, Subject: alias,
				Detail: fmt.Sprintf("alias %q collides with a command name", alias),
				Cause:  errAliasUsed,
			}
		}
		if reserved[alias] {
			return Policy{}, &ValidationError{
				Code: AliasConflict, Index: index, Subject: alias,
				Detail: fmt.Sprintf("alias %q collides with a command name", alias),
				Cause:  errAliasShadows,
			}
		}
		if other, duplicate := aliases[alias]; duplicate {
			return Policy{}, &ValidationError{
				Code: AliasConflict, Index: index, Subject: alias,
				Detail: fmt.Sprintf("alias %q is already used (rule %d)", alias, other),
				Cause:  errAliasUsed,
			}
		}
		aliases[alias] = index
	}
	// An alias may not target another alias (no aliasing a name that does not
	// exist as a command identity).
	for alias, index := range aliases {
		target := ""
		for _, rule := range policy.Rules {
			if rule.Mode == ModeAllow && strings.TrimSpace(rule.Alias) == alias {
				target = strings.TrimSpace(rule.Name)
				break
			}
		}
		if _, isAlias := aliases[target]; isAlias {
			return Policy{}, &ValidationError{
				Code: AliasTargetIsAlias, Index: index, Subject: alias,
				Detail: fmt.Sprintf("alias %q targets another alias %q", alias, target),
				Cause:  errAliasTargetAlias,
			}
		}
	}
	return out, nil
}

// NameSets returns the exact-name rule sets a sandbox command/builtin view
// derives from the policy: Denied names have a deny rule; Named names have a
// non-deny rule. A name in both sets is denied (deny beats allow/guardian).
type NameSets struct {
	Denied map[string]bool
	Named  map[string]bool
}

// ExactNameSets computes the exact-name rule sets of p.
func (p Policy) ExactNameSets() NameSets {
	sets := NameSets{
		Denied: make(map[string]bool, len(p.Rules)),
		Named:  make(map[string]bool, len(p.Rules)),
	}
	for _, rule := range p.Rules {
		if rule.Name == "" {
			continue
		}
		if rule.Mode == ModeDeny {
			sets.Denied[rule.Name] = true
			continue
		}
		sets.Named[rule.Name] = true
	}
	return sets
}

// View is the command view derived purely from the rule language: exactly the
// names the view admits under the policy's default and rules. The caller
// (sandbox) projects it onto its registry vocabulary; it is computed from the
// rules, not from a callback, so the view stays truthful.
type View struct {
	// DefaultAllow reports whether the policy default is allow (blacklist).
	DefaultAllow bool
	// Whitelisted names under a default-deny policy (allow/guardian exact rules
	// and pattern-matched candidates that are not denied).
	Allowed []string
	// Denied names explicitly removed by a deny rule.
	Denied []string
}

// CommandView computes the exact-name view of policy over candidate names: in
// whitelist (default deny) mode the names with a non-deny exact rule (and
// names matched by an allow/guardian pattern if patterns are supplied by the
// caller), minus every denied name; in blacklist (default allow) mode every
// candidate minus denied/removed names. This is the shared commandView half of
// the sandbox definition and of the session host view.
func (p Policy) CommandView(candidates []string) []string {
	sets := p.ExactNameSets()
	seen := make(map[string]bool, len(candidates)+len(sets.Named))
	out := make([]string, 0, len(candidates)+len(sets.Named))
	add := func(name string) {
		if name == "" || sets.Denied[name] || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	if p.Default == ModeDeny {
		for name := range sets.Named {
			add(name)
		}
		for _, name := range candidates {
			if sets.Named[name] {
				add(name)
			}
		}
		return out
	}
	for _, name := range candidates {
		add(name)
	}
	for _, rule := range p.Rules {
		if rule.Mode == ModeDeny || rule.Executable == "" {
			continue
		}
		add(rule.Name)
	}
	return out
}

// ModeOf returns the mode of the exact-name rule for name in policy, or "".
func ModeOf(policy Policy, name string) RuleMode {
	mode, _ := policy.RuleModeFor(name)
	return mode
}

// IsAlias reports whether name is an allow-rule alias in policy.
func (p Policy) IsAlias(name string) bool {
	_, ok := p.AliasTarget(name)
	return ok
}

// Aliases returns the (alias -> target name) map of the policy's allow rules.
func (p Policy) Aliases() map[string]string {
	out := make(map[string]string, len(p.Rules))
	for _, rule := range p.Rules {
		if rule.Alias == "" || rule.Mode != ModeAllow {
			continue
		}
		out[rule.Alias] = rule.Name
	}
	return out
}

// HostExecutables returns the (name -> executable) map the policy maps.
func (p Policy) HostExecutables() map[string]string {
	out := make(map[string]string, len(p.Rules))
	for _, rule := range p.Rules {
		if rule.Mode == ModeDeny || rule.Executable == "" || rule.Name == "" {
			continue
		}
		out[rule.Name] = rule.Executable
	}
	return out
}

// GuardianCommands returns the set of exact names with a guardian rule.
func (p Policy) GuardianCommands() map[string]bool {
	out := make(map[string]bool, len(p.Rules))
	for _, rule := range p.Rules {
		if rule.Mode == ModeGuardian && rule.Name != "" {
			out[rule.Name] = true
		}
	}
	return out
}

// Visible reports whether name is in the policy's command view in whitelist
// (default deny) mode: an allow/guardian rule names it and no deny rule
// removes it. Under default allow every non-denied name is visible. This is the
// rule-language half of the sandbox commandView; the caller supplies its
// registry vocabulary and builtins.
func (p Policy) Visible(name string) bool {
	if name == "" {
		return false
	}
	decision := p.Decide(name)
	return decision.Mode != ModeDeny
}

// WhitelistNames returns the exact names a default-deny policy admits (allow
// or guardian rules) in document order, deduplicated. It returns nil under
// default allow (the whole catalog is visible).
func (p Policy) WhitelistNames() []string {
	if p.Default != ModeDeny {
		return nil
	}
	out := make([]string, 0, len(p.Rules))
	seen := make(map[string]bool, len(p.Rules))
	for _, rule := range p.Rules {
		if rule.Mode == ModeDeny || rule.Name == "" || seen[rule.Name] {
			continue
		}
		seen[rule.Name] = true
		out = append(out, rule.Name)
	}
	return out
}
