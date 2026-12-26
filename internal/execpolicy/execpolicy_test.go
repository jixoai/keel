package execpolicy

import (
	"errors"
	"strings"
	"testing"
)

func validOptions() ValidateOptions {
	return ValidateOptions{
		SubjectKind:     SubjectBot,
		AllowPatterns:   true,
		RequireToken:    true,
		AllowExecutable: false,
	}
}

func TestValidateAcceptsEachPolicyShape(t *testing.T) {
	t.Parallel()
	valid := []Policy{
		{Default: ModeAllow},
		{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "vite"}}},
		{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: "vite*"}}},
		{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "n"}}},
		{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "git"}, {Mode: ModeGuardian, Name: "rm"}}},
		{Default: ModeAllow, Rules: []Rule{{Mode: ModeGuardian, Name: "node"}}},
		// A rule may carry an exact name and a pattern; the name is the rule
		// identity and the pattern broadens it.
		{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "vite", Pattern: "vite*"}}},
	}
	for index, policy := range valid {
		if err := ValidateWith(policy, validOptions()); err != nil {
			t.Fatalf("policy %d: %v", index, err)
		}
	}
}

func TestValidateRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		policy Policy
		opts   ValidateOptions
		code   ValidationCode
		substr string
	}{
		{
			name:   "default must be allow or deny",
			policy: Policy{Default: ModeGuardian},
			opts:   validOptions(),
			code:   InvalidDefault,
		},
		{
			name:   "default deny needs a non-deny rule",
			policy: Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeDeny, Name: "node"}}},
			opts:   validOptions(),
			code:   DefaultDenyNeedsRule,
			substr: "needs at least one allow or guardian rule",
		},
		{
			name:   "default deny with no rules",
			policy: Policy{Default: ModeDeny},
			opts:   validOptions(),
			code:   DefaultDenyNeedsRule,
		},
		{
			name:   "unknown mode",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: RuleMode("maybe"), Name: "node"}}},
			opts:   validOptions(),
			code:   InvalidMode,
		},
		{
			name:   "rule needs a selector",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny}}},
			opts:   validOptions(),
			code:   MissingSelector,
		},
		{
			name:   "invalid name token",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "Node"}}},
			opts:   validOptions(),
			code:   InvalidName,
		},
		{
			name:   "invalid pattern with separator",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: "bin/node"}}},
			opts:   validOptions(),
			code:   InvalidPattern,
		},
		{
			name:   "invalid pattern unclosed class",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: "vite["}}},
			opts:   validOptions(),
			code:   InvalidPattern,
		},
		{
			name:   "too long pattern",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: strings.Repeat("a", 65)}}},
			opts:   validOptions(),
			code:   InvalidPattern,
		},
		{
			name:   "alias on deny rule refused",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "node", Alias: "n"}}},
			opts:   validOptions(),
			code:   InvalidAliasMode,
			substr: "cannot alias",
		},
		{
			name:   "alias on guardian rule refused",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeGuardian, Name: "node", Alias: "n"}}},
			opts:   validOptions(),
			code:   InvalidAliasMode,
			substr: "cannot alias",
		},
		{
			name:   "alias repeats name",
			policy: Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "node"}}},
			opts:   validOptions(),
			code:   AliasRepeatsName,
		},
		{
			name:   "alias collides with another rule name",
			policy: Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "git"}, {Mode: ModeAllow, Name: "git"}}},
			opts:   validOptions(),
			code:   AliasConflict,
		},
		{
			name:   "alias reused",
			policy: Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "x"}, {Mode: ModeAllow, Name: "git", Alias: "x"}}},
			opts:   validOptions(),
			code:   AliasConflict,
		},
		{
			name:   "alias shadows a reserved registry name",
			policy: Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "ls"}}},
			opts: func() ValidateOptions {
				o := validOptions()
				o.ReservedNames = []string{"ls", "cat"}
				return o
			}(),
			code:   AliasConflict,
			substr: "collides",
		},
		{
			name:   "duplicate rule name",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "node"}, {Mode: ModeAllow, Name: "node"}}},
			opts:   validOptions(),
			code:   DuplicateName,
		},
		{
			name:   "duplicate pattern",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: "vite*"}, {Mode: ModeAllow, Pattern: "vite*"}}},
			opts:   validOptions(),
			code:   DuplicatePattern,
		},
		{
			name:   "tenant scope guardian refused",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeGuardian, Name: "node"}}},
			opts:   ValidateOptions{SubjectKind: SubjectTenant, RequireToken: true, AllowPatterns: true},
			code:   TenantGuardian,
		},
		{
			name:   "pattern selectors refused in the sandbox shape",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: "vite*"}}},
			opts:   ValidateOptions{RequireToken: false},
			code:   InvalidPattern,
		},
		{
			name:   "executable refused when not allowed",
			policy: Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Executable: "/bin/node"}}},
			opts:   validOptions(),
			code:   ExecutableRefused,
		},
		{
			name:   "deny cannot map an executable",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "node", Executable: "/bin/node"}}},
			opts:   ValidateOptions{AllowExecutable: true, RequireToken: true, CheckExecutable: func(int, string) (string, error) { return "", nil }},
			code:   DenyExecutable,
		},
		{
			name:   "executable-only allow rule is refused",
			policy: Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Executable: "/bin/node"}}},
			opts:   ValidateOptions{AllowExecutable: true, RequireToken: true, CheckExecutable: func(int, string) (string, error) { return "", nil }},
			code:   ExecutableNeedsName,
			substr: "exact command name",
		},
		{
			name:   "executable-only guardian rule is refused",
			policy: Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeGuardian, Executable: "/bin/node"}}},
			opts:   ValidateOptions{AllowExecutable: true, RequireToken: true, CheckExecutable: func(int, string) (string, error) { return "", nil }},
			code:   ExecutableNeedsName,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateWith(tc.policy, tc.opts)
			if err == nil {
				t.Fatal("policy was accepted, want refusal")
			}
			var validation *ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("error %v is not a *ValidationError", err)
			}
			if validation.Code != tc.code {
				t.Fatalf("code = %q, want %q (detail %q)", validation.Code, tc.code, validation.Detail)
			}
			if tc.substr != "" && !strings.Contains(validation.Detail, tc.substr) {
				t.Fatalf("detail = %q, want substring %q", validation.Detail, tc.substr)
			}
		})
	}
}

func TestValidateExecutableCheckerRefusal(t *testing.T) {
	t.Parallel()
	opts := ValidateOptions{
		AllowExecutable: true, RequireToken: true,
		CheckExecutable: func(_ int, path string) (string, error) { return "", errors.New("executable outside host roots") },
	}
	policy := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Executable: "/outside/node"}}}
	err := ValidateWith(policy, opts)
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Code != ExecutableRefused {
		t.Fatalf("err = %v, want ExecutableRefused", err)
	}
	if !strings.Contains(validation.Detail, "outside host roots") {
		t.Fatalf("detail = %q, want the checker reason", validation.Detail)
	}
	opts.CheckExecutable = func(_ int, p string) (string, error) { return "/canonical" + p, nil }
	normalized, err := NormalizeAndValidate(policy, opts)
	if err != nil {
		t.Fatalf("valid executable rule refused: %v", err)
	}
	if normalized.Rules[0].Executable != "/canonical/outside/node" {
		t.Fatalf("normalized executable = %q, want the canonical path", normalized.Rules[0].Executable)
	}
	if policy.Rules[0].Executable != "/outside/node" {
		t.Fatalf("caller's rule was mutated to %q", policy.Rules[0].Executable)
	}
}

func TestPolicyDecideModesAndPrecedence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		policy   Policy
		command  string
		wantMode RuleMode
		wantRule int
		matched  bool
		pattern  bool
	}{
		{"empty all-open", Policy{Default: ModeAllow}, "node", ModeAllow, -1, false, false},
		{"default deny", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}}}, "git", ModeDeny, -1, false, false},
		{"allow rule", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}}}, "node", ModeAllow, 0, true, false},
		{"deny rule", Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "vite"}}}, "vite", ModeDeny, 0, true, false},
		{"guardian rule", Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeGuardian, Name: "node"}}}, "node", ModeGuardian, 0, true, false},
		{"deny beats allow on the same name", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}, {Mode: ModeDeny, Name: "node"}}}, "node", ModeDeny, 1, true, false},
		{"deny beats guardian on the same name", Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeAllow, Name: "node"}, {Mode: ModeGuardian, Name: "node"}, {Mode: ModeDeny, Name: "node"}}}, "node", ModeDeny, 2, true, false},
		{"guardian beats allow on the same name", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}, {Mode: ModeGuardian, Name: "node"}}}, "node", ModeGuardian, 1, true, false},
		{"deny pattern beats allow exact", Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeAllow, Name: "vite"}, {Mode: ModeDeny, Pattern: "vite*"}}}, "vite", ModeDeny, 1, true, true},
		{"guardian pattern beats allow exact", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "vite"}, {Mode: ModeGuardian, Pattern: "vite*"}}}, "vite", ModeGuardian, 1, true, true},
		{"exact allow does not beat stricter pattern", Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeAllow, Name: "node"}, {Mode: ModeDeny, Pattern: "no*"}}}, "node", ModeDeny, 1, true, true},
		{"exact names the audit rule at equal strictness", Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: "*"}, {Mode: ModeDeny, Name: "node"}}}, "node", ModeDeny, 1, true, false},
		{"pattern matches a name with no exact rule", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Pattern: "vite*"}}}, "vitex", ModeAllow, 0, true, true},
		{"pattern does not match a prefix", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Pattern: "vite*"}}}, "ier", ModeDeny, -1, false, false},
		{"alias resolves to the target allow rule", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "n"}}}, "n", ModeAllow, 0, true, false},
		{"alias target identity reported", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "n"}}}, "n", ModeAllow, 0, true, false},
		{"explicit path matches by basename", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeDeny, Name: "node"}}}, "/usr/bin/node", ModeDeny, 0, true, false},
		{"relative path matches by basename", Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeDeny, Name: "node"}}}, "./node", ModeDeny, 0, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decision := tc.policy.Decide(tc.command)
			if decision.Mode != tc.wantMode {
				t.Fatalf("mode = %q, want %q (decision %+v)", decision.Mode, tc.wantMode, decision)
			}
			if decision.RuleIndex != tc.wantRule {
				t.Fatalf("rule index = %d, want %d", decision.RuleIndex, tc.wantRule)
			}
			if decision.Matched != tc.matched {
				t.Fatalf("matched = %v, want %v", decision.Matched, tc.matched)
			}
			if decision.Pattern != tc.pattern {
				t.Fatalf("pattern = %v, want %v", decision.Pattern, tc.pattern)
			}
			if tc.name == "alias target identity reported" && decision.Identity != "node" {
				t.Fatalf("identity = %q, want node", decision.Identity)
			}
			if decision.Allowed() != (decision.Mode == ModeAllow) {
				t.Fatalf("Allowed mismatch for %q", decision.Mode)
			}
			if decision.Guarded() != (decision.Mode == ModeGuardian) {
				t.Fatalf("Guarded mismatch for %q", decision.Mode)
			}
		})
	}
}

func TestEvaluateChainStrictestWins(t *testing.T) {
	t.Parallel()
	allow := Policy{Default: ModeAllow}
	denyNode := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "node"}}}
	guardianNode := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeGuardian, Name: "node"}}}
	whitelistNode := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}}}

	cases := []struct {
		name     string
		chain    []Policy
		command  string
		wantMode RuleMode
		wantIdx  int
	}{
		{"no policy is the all-open default", nil, "node", ModeAllow, -1},
		{"single all-open policy", []Policy{allow}, "node", ModeAllow, 0},
		{"empty chain with policy is allow", []Policy{}, "node", ModeAllow, -1},
		{"tenant deny holds for a session with no copy", []Policy{allow, allow, allow, denyNode}, "node", ModeDeny, 3},
		{"session allow does not loosen tenant deny", []Policy{allow, allow, allow, denyNode}, "node", ModeDeny, 3},
		{"session deny beats bot allow", []Policy{denyNode, allow}, "node", ModeDeny, 0},
		{"guardian beats allow", []Policy{allow, guardianNode, allow}, "node", ModeGuardian, 1},
		{"deny beats guardian", []Policy{guardianNode, allow, denyNode}, "node", ModeDeny, 2},
		{"whitelist default deny narrows a bot allow", []Policy{allow, allow, whitelistNode}, "git", ModeDeny, 2},
		{"whitelist allow lets node run", []Policy{allow, allow, whitelistNode}, "node", ModeAllow, 0},
		{"tightening a parent applies live", []Policy{allow, allow, allow, denyNode}, "vite", ModeAllow, 0},
		{"guardian from tenant is not constructed; bot guardian answers", []Policy{allow, allow, guardianNode, allow}, "node", ModeGuardian, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(tc.chain, tc.command)
			if got.Mode != tc.wantMode {
				t.Fatalf("mode = %q, want %q", got.Mode, tc.wantMode)
			}
			if got.PolicyIndex != tc.wantIdx {
				t.Fatalf("policy index = %d, want %d", got.PolicyIndex, tc.wantIdx)
			}
			if got.Identity != tc.command {
				t.Fatalf("identity = %q, want %q", got.Identity, tc.command)
			}
		})
	}
}

func TestEvaluateAliasAcrossChain(t *testing.T) {
	t.Parallel()
	allow := Policy{Default: ModeAllow}
	whitelistAlias := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "n"}}}
	got := Evaluate([]Policy{whitelistAlias}, "n")
	if got.Mode != ModeAllow || got.Identity != "node" || got.PolicyIndex != 0 {
		t.Fatalf("alias across chain = %+v", got)
	}
	got = Evaluate([]Policy{allow, whitelistAlias}, "n")
	if got.Mode != ModeAllow || got.Identity != "node" || got.PolicyIndex != 0 {
		t.Fatalf("alias across chain = %+v", got)
	}
	// A deny in a stricter scope still covers the alias target identity.
	denyNode := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "node"}}}
	got = Evaluate([]Policy{denyNode, whitelistAlias}, "n")
	if got.Mode != ModeDeny || got.Identity != "node" || got.PolicyIndex != 0 {
		t.Fatalf("deny vs alias = %+v", got)
	}
	// An exact alias name in a stricter scope does not dodge the resolution:
	// the chain resolves the alias first, so a deny on "node" wins either way.
	denyAliasName := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeAllow, Name: "n"}}}
	got = Evaluate([]Policy{denyAliasName, whitelistAlias}, "n")
	if got.Mode != ModeAllow || got.Identity != "node" || got.PolicyIndex != 0 {
		t.Fatalf("allow alias name = %+v", got)
	}
	// A specific scope's alias for a target the looser tenant whitelist allows
	// must resolve: the whitelist default-deny does not name the alias, so the
	// target decision governs (review B-P3 cross-scope alias).
	sessionAlias := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "n"}}}
	tenantWhitelist := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}}}
	got = Evaluate([]Policy{sessionAlias, tenantWhitelist}, "n")
	if got.Mode != ModeAllow || got.Identity != "node" || got.PolicyIndex != 0 {
		t.Fatalf("cross-scope alias = %+v, want allow node from the specific scope", got)
	}
	// An explicit deny of the alias name (or a deny pattern matching it) still
	// wins over the target allow.
	explicitAliasDeny := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "n"}}}
	got = Evaluate([]Policy{explicitAliasDeny, tenantWhitelist}, "n")
	if got.Mode != ModeDeny || got.PolicyIndex != 0 {
		t.Fatalf("explicit alias deny = %+v, want deny", got)
	}
	denyPattern := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Pattern: "n*"}}}
	got = Evaluate([]Policy{denyPattern, sessionAlias, tenantWhitelist}, "n")
	if got.Mode != ModeDeny || got.PolicyIndex != 0 {
		t.Fatalf("alias deny pattern = %+v, want deny", got)
	}
}

func TestEvaluateDecidingDefault(t *testing.T) {
	t.Parallel()
	got := Evaluate([]Policy{{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}}}}, "git")
	if got.Mode != ModeDeny || !got.DecidingDefault {
		t.Fatalf("deciding default = %+v, want deny from default", got)
	}
	got = Evaluate([]Policy{{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node"}}}}, "node")
	if got.Mode != ModeAllow || got.DecidingDefault {
		t.Fatalf("rule decision = %+v, want allow from rule", got)
	}
}

func TestGlobMatchingBounded(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pattern string
		name    string
		want    bool
	}{
		{"vite*", "vite", true},
		{"vite*", "vitex", true},
		{"vite*", "vite-tool", true},
		{"vite*", "vi", false},
		{"*", "node", true},
		{"*", "", true},
		{"no?e", "node", true},
		{"no?e", "noe", false},
		{"no?e", "node", true},
		{"v[a-i]te", "vite", true},
		{"v[ae]te", "vete", true},
		{"v[ae]te", "vote", false},
		{"v[!x]te", "vite", true},
		{"v[!x]te", "vxte", false},
		{"v[a-c]te", "vbte", true},
		{"v[a-c]te", "vdte", false},
		{"a*b*c", "abbc", true},
		{"a*b*c", "ab", false},
		{"a**b", "ab", true},
		{"*vite*", "my-vite-tool", true},
		{"", "node", false},
		{"bad/pattern", "node", false},
		{"bad\\pattern", "node", false},
		{"unclosed[", "node", false},
		{"node", "node", true},
		{"node", "no", false},
	}
	for _, tc := range cases {
		if got := MatchPattern(tc.pattern, tc.name); got != tc.want {
			t.Errorf("MatchPattern(%q, %q) = %v, want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
}

func TestValidatePatternGrammar(t *testing.T) {
	t.Parallel()
	valid := []string{"*", "vite*", "vite?", "v[ae]te", "v[!a-z]te", "a-b_c.d*", strings.Repeat("a", 64), "**"}
	for _, pattern := range valid {
		if reason := ValidatePattern(pattern); reason != "" {
			t.Errorf("pattern %q refused: %s", pattern, reason)
		}
	}
	invalid := []string{"", "/node", "a/b", "a\\b", "vite[", "vite]", "v[]", "Vite*", "vite+", strings.Repeat("a", 65), "a\u00e9*"}
	for _, pattern := range invalid {
		if reason := ValidatePattern(pattern); reason == "" {
			t.Errorf("pattern %q accepted, want refusal", pattern)
		}
	}
}

func TestHelperViews(t *testing.T) {
	t.Parallel()
	policy := Policy{Default: ModeDeny, Rules: []Rule{
		{Mode: ModeAllow, Name: "node", Alias: "n", Executable: "/host/bin/node"},
		{Mode: ModeGuardian, Name: "rm"},
		{Mode: ModeDeny, Name: "vite"},
	}}
	if aliases := policy.Aliases(); len(aliases) != 1 || aliases["n"] != "node" {
		t.Fatalf("aliases = %+v", aliases)
	}
	if targets := policy.HostExecutables(); len(targets) != 1 || targets["node"] != "/host/bin/node" {
		t.Fatalf("host executables = %+v", targets)
	}
	if guardians := policy.GuardianCommands(); len(guardians) != 1 || !guardians["rm"] {
		t.Fatalf("guardian commands = %+v", guardians)
	}
	if ModeOf(policy, "vite") != ModeDeny || ModeOf(policy, "missing") != "" {
		t.Fatalf("ModeOf mismatch")
	}
	if !policy.IsAlias("n") || policy.IsAlias("node") {
		t.Fatal("IsAlias mismatch")
	}
	if got := policy.WhitelistNames(); len(got) != 2 || got[0] != "node" || got[1] != "rm" {
		t.Fatalf("whitelist names = %v, want [node rm]", got)
	}
	if got := (Policy{Default: ModeAllow}).WhitelistNames(); got != nil {
		t.Fatalf("blacklist whitelist names = %v, want nil", got)
	}
	if policy.Visible("vite") || !policy.Visible("node") || !policy.Visible("n") || !policy.Visible("rm") {
		t.Fatal("Visible mismatch")
	}
	if Strictness(ModeAllow) >= Strictness(ModeGuardian) || Strictness(ModeGuardian) >= Strictness(ModeDeny) {
		t.Fatal("strictness ordering is not allow < guardian < deny")
	}
	if Strictness("") != Strictness(ModeDeny) {
		t.Fatal("empty mode must rank with deny")
	}
}

func TestBasenameNormalization(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]string{
		"node":            "node",
		" /usr/bin/node ": "node",
		"./node":          "node",
		"bin\\node":       "node",
		"":                "",
		"/":               "",
	} {
		if got := Basename(input); got != want {
			t.Errorf("Basename(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestStrictnessAndDefaults(t *testing.T) {
	t.Parallel()
	defaults := DefaultPolicy()
	if defaults.Default != ModeAllow || len(defaults.Rules) != 0 {
		t.Fatalf("default policy = %+v", defaults)
	}
	clone := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "vite"}}}
	copied := clone.Clone()
	copied.Rules[0].Name = "other"
	if clone.Rules[0].Name != "vite" {
		t.Fatal("Clone aliased the rules slice")
	}
	if ValidMode(ModeAllow) && ValidMode(ModeDeny) && ValidMode(ModeGuardian) && ValidMode("other") {
		t.Fatal("ValidMode accepted an unknown mode")
	}
	for _, kind := range []string{SubjectTenant, SubjectAccount, SubjectBot, SubjectSession} {
		if !ValidSubjectKind(kind) {
			t.Fatalf("ValidSubjectKind(%q) = false", kind)
		}
	}
	if ValidSubjectKind("global") {
		t.Fatal("ValidSubjectKind accepted an unknown kind")
	}
	if ValidToken("node") != true || ValidToken("Node") || ValidToken("-n") || ValidToken(strings.Repeat("a", 65)) {
		t.Fatal("ValidToken grammar mismatch")
	}
}

// TestAliasCannotBypassStricterScope pins the reviewer's two alias reprinders:
// an alias declared in a looser scope cannot route around a deny/guardian rule
// in a stricter scope (either on the typed name or the target), and an alias
// inside one policy cannot shadow a deny/guardian pattern on its own name.
func TestAliasCannotBypassStricterScope(t *testing.T) {
	t.Parallel()
	// Repro 1: Evaluate([session deny git, account allow node alias git], "git").
	sessionDenyGit := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "git"}}}
	accountAlias := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "git"}}}
	got := Evaluate([]Policy{sessionDenyGit, accountAlias}, "git")
	if got.Mode != ModeDeny || got.PolicyIndex != 0 {
		t.Fatalf("alias to allow in looser scope bypassed stricter deny: %+v", got)
	}
	// A stricter-scope deny on the alias TARGET also holds when the caller typed
	// the alias name declared in a looser scope.
	sessionDenyNode := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeDeny, Name: "node"}}}
	got = Evaluate([]Policy{sessionDenyNode, accountAlias}, "git")
	if got.Mode != ModeDeny || got.PolicyIndex != 0 {
		t.Fatalf("alias target deny bypassed: %+v", got)
	}
	// A stricter-scope guardian on the alias target holds as well.
	accountGuardian := Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeGuardian, Name: "node"}}}
	got = Evaluate([]Policy{accountGuardian, Policy{Default: ModeAllow, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "git"}}}}, "git")
	if got.Mode != ModeGuardian {
		t.Fatalf("guardian on alias target bypassed: %+v", got)
	}

	// Repro 2: within one policy {allow git alias node, deny pattern "n*"},
	// invoking "node" must not shadow the deny pattern on the typed name.
	shadow := Policy{Default: ModeAllow, Rules: []Rule{
		{Mode: ModeAllow, Name: "git", Alias: "node"},
		{Mode: ModeDeny, Pattern: "n*"},
	}}
	decision := shadow.Decide("node")
	if decision.Mode != ModeDeny {
		t.Fatalf("alias shadowed deny pattern on typed name: %+v", decision)
	}
	if decision.Identity != "git" {
		t.Fatalf("identity = %q, want git (the resolved target)", decision.Identity)
	}
	// A deny on the alias target still wins when invoking the alias.
	targetDeny := Policy{Default: ModeAllow, Rules: []Rule{
		{Mode: ModeAllow, Name: "node", Alias: "n"},
		{Mode: ModeDeny, Name: "node"},
	}}
	if got := targetDeny.Decide("n"); got.Mode != ModeDeny {
		t.Fatalf("target deny bypassed by alias invocation: %+v", got)
	}
	// An explicit allow alias in a whitelist still admits the alias name and the
	// target when no stricter rule exists.
	whitelist := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "n"}}}
	if got := Evaluate([]Policy{whitelist}, "n"); got.Mode != ModeAllow || got.Identity != "node" {
		t.Fatalf("plain whitelist alias = %+v, want allow identity=node", got)
	}
}

// TestEvaluateAliasNotDoubleResolvedAcrossScopes pins the reviewer's second
// finding: a chain alias from a looser scope (tenant allow node alias n) must
// not be re-resolved as a different scope's alias (session allow git alias
// node), so invoking "n" is denied by the session exactly like "node".
func TestEvaluateAliasNotDoubleResolvedAcrossScopes(t *testing.T) {
	t.Parallel()
	tenant := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "node", Alias: "n"}}}
	session := Policy{Default: ModeDeny, Rules: []Rule{{Mode: ModeAllow, Name: "git", Alias: "node"}}}
	// The session has no allow for node (node is its alias name for git, and the
	// chain resolved "n" to "node"); the command must be denied by the session.
	for _, command := range []string{"n", "node"} {
		got := Evaluate([]Policy{session, tenant}, command)
		if got.Mode != ModeDeny {
			t.Fatalf("command %q = %+v, want deny (no scope allows the resolved identity)", command, got)
		}
	}
	// Typing "n" resolves once to node (tenant alias) and is denied by the
	// session: "node" is not re-aliased into the session's git target.
	got := Evaluate([]Policy{session, tenant}, "n")
	if got.Identity != "node" || got.PolicyIndex != 0 {
		t.Fatalf("command n decided by %d identity %q, want deny by session identity node", got.PolicyIndex, got.Identity)
	}
	// Without the tenant alias, the session's own alias still admits node/git.
	got = Evaluate([]Policy{session}, "node")
	if got.Mode != ModeAllow || got.Identity != "git" {
		t.Fatalf("session alias node->git = %+v, want allow identity git", got)
	}
	// And the tenant target node itself is admitted when no session policy exists.
	if got := Evaluate([]Policy{tenant}, "n"); got.Mode != ModeAllow || got.Identity != "node" {
		t.Fatalf("tenant alias n->node = %+v, want allow identity node", got)
	}
}

// TestSampleMatches pins the bounded concrete sample helper used by loosening
// detection: every sample matches its pattern, names are bounded, and an
// invalid pattern yields nil.
func TestSampleMatches(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{"*", "vite*", "node*", "no?e", "v[ae]te", "v[a-c]te", "v[!x]te", "a*b*c"} {
		samples := SampleMatches(pattern)
		if len(samples) == 0 {
			t.Fatalf("SampleMatches(%q) is empty", pattern)
		}
		for _, sample := range samples {
			if !MatchPattern(pattern, sample) {
				t.Errorf("sample %q does not match %q", sample, pattern)
			}
			if len(sample) == 0 || len(sample) > MaxNameBytes {
				t.Errorf("sample length out of bounds: %q", sample)
			}
		}
		if again := SampleMatches(pattern); len(again) != len(samples) || again[0] != samples[0] {
			t.Errorf("SampleMatches(%q) is not deterministic", pattern)
		}
	}
	if samples := SampleMatches("bad/pattern"); len(samples) != 0 {
		t.Fatalf("invalid pattern sampled %v", samples)
	}
	if got := SampleMatches("vite*"); len(got) < 1 || got[0] != "vite" {
		t.Fatalf("SampleMatches(vite*) = %v, want vite first", got)
	}
}

// TestPatternDifferenceWitnesses pins the product-automota language-difference
// helper: each result matches want and not notWant; subset relationships yield
// no witness; invalid patterns yield nil.
func TestPatternDifferenceWitnesses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		want, notWant string
		witness       bool
	}{
		{"[a-z]", "[a-c]", true},
		{"[a-c]", "[a-z]", false},
		{"[a-c][a-c]", "[a-b][a-b]", true},
		{"[a-b][a-b]", "[a-c][a-c]", false},
		{"*", "a*", true},
		{"a*", "*", false},
		{"foo[a-z]", "foo[a-c]", true},
		{"foo[a-c]", "foo[a-z]", false},
		{"x[a-b]", "x[a-c]", false},
		{"x[a-c]", "x[a-b]", true},
		{"v[!a]te", "v[!a-z]te", true},
		{"v[!a-z]te", "v[!a]te", false},
		{"?", "a?", true},
		{"a?", "?", true},
		{"[b-c]", "[a-b]", true},
		{"[a-b]", "[b-c]", true},
		{"n*", "n*e", true},
		{"n*e", "n*", false},
		{"*", "node*", true},
		{"node*", "*", false},
		{"absolutely*nomatch", "*", false},
		{"*", "*[a-z]", true},
		{"*[a-z]", "*", false},
		{"*", "*[a-z]*", true},
		{"*", "*[ab]", true},
		{"*", "*b", true},
		{"*[0-9]", "*", false},
		{"bad/pattern", "*", false},
	}
	for _, tc := range cases {
		got := PatternDifference(tc.want, tc.notWant)
		if tc.witness && len(got) == 0 {
			t.Errorf("PatternDifference(%q, %q) = empty, want a witness", tc.want, tc.notWant)
		}
		if !tc.witness && len(got) != 0 {
			t.Errorf("PatternDifference(%q, %q) = %v, want none (subset)", tc.want, tc.notWant, got)
		}
		for _, name := range got {
			if !MatchPattern(tc.want, name) {
				t.Errorf("witness %q does not match %q", name, tc.want)
			}
			if tc.notWant != "" && ValidatePattern(tc.notWant) == "" && MatchPattern(tc.notWant, name) {
				t.Errorf("witness %q unexpectedly matches %q", name, tc.notWant)
			}
			if name == "" || len(name) > MaxNameBytes {
				t.Errorf("witness %q out of bounds", name)
			}
		}
	}
}
