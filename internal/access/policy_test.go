package access

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/execpolicy"
)

type fakePolicySource struct {
	policies map[string]PermissionPolicy
	reads    int
}

func policyKey(subject PolicySubject, kind string) string {
	return kind + "\x00" + subject.Kind + "\x00" + subject.ID
}

func newFakePolicySource(policies ...PermissionPolicy) *fakePolicySource {
	source := &fakePolicySource{policies: map[string]PermissionPolicy{}}
	for _, policy := range policies {
		source.policies[policyKey(policy.Subject, policy.Kind)] = policy
	}
	return source
}

func (f *fakePolicySource) GetPermissionPolicy(_ context.Context, _ uuid.UUID, kind string, subject PolicySubject) (PermissionPolicy, bool, error) {
	f.reads++
	policy, ok := f.policies[policyKey(subject, kind)]
	return policy, ok, nil
}

func testPolicy(tenant uuid.UUID, subject PolicySubject, defaultMode execpolicy.RuleMode, rules ...execpolicy.Rule) PermissionPolicy {
	return PermissionPolicy{
		ID: uuid.New(), TenantID: tenant, Kind: PolicyKindShellHostExec,
		Subject: subject, Default: defaultMode, Rules: rules,
	}
}

func TestValidatePermissionPolicyAcceptsShapes(t *testing.T) {
	t.Parallel()
	tenant := uuid.New()
	valid := []PermissionPolicy{
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}, execpolicy.ModeAllow),
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}, execpolicy.ModeAllow,
			execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"},
			execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "vite*"}),
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectBot, ID: "bot-1"}, execpolicy.ModeDeny,
			execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"}),
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectAccount, ID: uuid.NewString()}, execpolicy.ModeAllow,
			execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node"}),
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectSession, ID: uuid.NewString()}, execpolicy.ModeDeny,
			execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"}),
	}
	for index, policy := range valid {
		if _, err := ValidatePermissionPolicy(policy, PolicyValidationOptions{}); err != nil {
			t.Fatalf("valid policy %d refused: %v", index, err)
		}
	}
}

func TestValidatePermissionPolicyRefusals(t *testing.T) {
	t.Parallel()
	tenant := uuid.New()
	tenantSubject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	botSubject := PolicySubject{Kind: execpolicy.SubjectBot, ID: "bot-1"}
	cases := []struct {
		name   string
		policy PermissionPolicy
		opts   PolicyValidationOptions
		substr string
	}{
		{
			"unknown kind",
			testPolicy(tenant, tenantSubject, execpolicy.ModeAllow), PolicyValidationOptions{},
			"policy kind",
		},
		{
			"unknown subject kind",
			testPolicy(tenant, PolicySubject{Kind: "global", ID: "x"}, execpolicy.ModeAllow), PolicyValidationOptions{},
			"subject kind",
		},
		{
			"missing subject id",
			testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectBot}, execpolicy.ModeAllow), PolicyValidationOptions{},
			"needs an id",
		},
		{
			"non-uuid account subject",
			testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectAccount, ID: "not-a-uuid"}, execpolicy.ModeAllow), PolicyValidationOptions{},
			"not a uuid",
		},
		{
			"missing tenant",
			testPolicy(uuid.Nil, tenantSubject, execpolicy.ModeAllow), PolicyValidationOptions{},
			"needs a tenant",
		},
		{
			"alias on deny refused",
			testPolicy(tenant, botSubject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "node", Alias: "n"}),
			PolicyValidationOptions{}, "cannot alias",
		},
		{
			"alias on guardian refused",
			testPolicy(tenant, botSubject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node", Alias: "n"}),
			PolicyValidationOptions{}, "cannot alias",
		},
		{
			"tenant-scope guardian refused",
			testPolicy(tenant, tenantSubject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node"}),
			PolicyValidationOptions{}, "tenant-scope policy cannot declare a guardian rule",
		},
		{
			"default-deny without a non-deny rule refused",
			testPolicy(tenant, botSubject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "node"}),
			PolicyValidationOptions{}, "default-deny policy needs at least one allow or guardian rule",
		},
		{
			"pattern with separator refused",
			testPolicy(tenant, botSubject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "bin/node"}),
			PolicyValidationOptions{}, "path separator",
		},
		{
			"executable without checker refused",
			testPolicy(tenant, botSubject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Executable: "/host/node"}),
			PolicyValidationOptions{}, "no executable containment checker",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			policy := tc.policy
			policy.Kind = strings.TrimSpace(policy.Kind)
			if tc.name == "unknown kind" {
				policy.Kind = "shell.other"
			}
			_, err := ValidatePermissionPolicy(policy, tc.opts)
			if err == nil {
				t.Fatal("policy accepted, want refusal")
			}
			if !strings.Contains(err.Error(), tc.substr) {
				t.Fatalf("err = %v, want substring %q", err, tc.substr)
			}
		})
	}
}

func TestValidatePermissionPolicyRefusesExecutableOnly(t *testing.T) {
	t.Parallel()
	tenant := uuid.New()
	for _, mode := range []execpolicy.RuleMode{execpolicy.ModeAllow, execpolicy.ModeGuardian} {
		policy := testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectBot, ID: "bot-1"}, execpolicy.ModeAllow,
			execpolicy.Rule{Mode: mode, Executable: "/host/node"})
		_, err := ValidatePermissionPolicy(policy, PolicyValidationOptions{
			CheckExecutable: func(_ int, path string) (string, error) { return path, nil },
		})
		if err == nil {
			t.Fatalf("mode %s executable-only rule was accepted", mode)
		}
		if !errors.Is(err, execpolicy.ErrExecutableNeedsName) {
			t.Fatalf("mode %s err = %v, want ErrExecutableNeedsName", mode, err)
		}
	}
}

func TestValidatePermissionPolicyNormalizesExecutable(t *testing.T) {
	t.Parallel()
	tenant := uuid.New()
	policy := testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectBot, ID: "bot-1"}, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "  node ", Executable: " /host/node "})
	opts := PolicyValidationOptions{CheckExecutable: func(_ int, path string) (string, error) {
		return "/canonical" + path, nil
	}}
	normalized, err := ValidatePermissionPolicy(policy, opts)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if normalized.Rules[0].Name != "node" || normalized.Rules[0].Executable != "/canonical/host/node" {
		t.Fatalf("normalized rules = %+v", normalized.Rules)
	}
	if policy.Rules[0].Name != "  node " {
		t.Fatal("caller's rules were mutated")
	}
}

func TestLoadEffectivePoliciesOrderAndAbsence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()
	chain := PolicyChain{TenantID: tenant, AccountID: account, BotID: "bot-1", SessionID: session}
	got := chain.Subjects()
	wantKinds := []string{execpolicy.SubjectSession, execpolicy.SubjectBot, execpolicy.SubjectAccount, execpolicy.SubjectTenant}
	if len(got) != len(wantKinds) {
		t.Fatalf("subjects = %v", got)
	}
	for index, kind := range wantKinds {
		if got[index].Kind != kind {
			t.Fatalf("subject %d = %q, want %q", index, got[index].Kind, kind)
		}
	}

	// No rows: empty chain, evaluation is the deployment all-open default, and
	// no reads error.
	empty := newFakePolicySource()
	effective, err := LoadEffectivePolicies(ctx, empty, chain, PolicyKindShellHostExec)
	if err != nil {
		t.Fatalf("empty chain: %v", err)
	}
	if len(effective.Policies) != 0 {
		t.Fatalf("empty chain policies = %v", effective.Policies)
	}
	if evaluation := effective.Evaluate("node"); evaluation.Mode != execpolicy.ModeAllow || evaluation.PolicyIndex != -1 {
		t.Fatalf("empty chain evaluation = %+v, want all-open default", evaluation)
	}

	// Scopes are read in session→bot→account→tenant order and only present rows
	// are kept in that order.
	tenantPolicy := testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"})
	sessionPolicy := testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectSession, ID: session.String()}, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"})
	source := newFakePolicySource(tenantPolicy, sessionPolicy)
	effective, err = LoadEffectivePolicies(ctx, source, chain, PolicyKindShellHostExec)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(effective.Policies) != 2 {
		t.Fatalf("policies = %d, want 2", len(effective.Policies))
	}
	if effective.Policies[0].Subject.Kind != execpolicy.SubjectSession || effective.Policies[1].Subject.Kind != execpolicy.SubjectTenant {
		t.Fatalf("order = %s,%s", effective.Policies[0].Subject.Kind, effective.Policies[1].Subject.Kind)
	}
	// Session whitelist allows node; tenant deny refuses vite.
	if evaluation := effective.Evaluate("node"); evaluation.Mode != execpolicy.ModeAllow || evaluation.PolicyIndex != 0 {
		t.Fatalf("node = %+v", evaluation)
	}
	if evaluation := effective.Evaluate("vite"); evaluation.Mode != execpolicy.ModeDeny || evaluation.PolicyIndex != 1 {
		t.Fatalf("vite = %+v", evaluation)
	}
	if scope, ok := effective.DecidingScope(effective.Evaluate("vite")); !ok || scope.Kind != execpolicy.SubjectTenant {
		t.Fatalf("deciding scope = %+v ok=%v", scope, ok)
	}
	if scope, ok := effective.DecidingScope(effective.Evaluate("git")); !ok || scope.Kind != execpolicy.SubjectSession {
		t.Fatalf("scope-default deciding scope = %+v ok=%v, want session", scope, ok)
	}
}

func TestLoadEffectivePoliciesStrictestWinsAcrossScopes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()
	chain := PolicyChain{TenantID: tenant, AccountID: account, BotID: "bot-1", SessionID: session}

	// Bot allows node, account has a guardian on node, session has an open
	// policy: guardian is stricter than allow so the guardian wins.
	source := newFakePolicySource(
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectBot, ID: "bot-1"}, execpolicy.ModeAllow,
			execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"}),
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectAccount, ID: account.String()}, execpolicy.ModeAllow,
			execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node"}),
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectSession, ID: session.String()}, execpolicy.ModeAllow),
	)
	effective, err := LoadEffectivePolicies(ctx, source, chain, PolicyKindShellHostExec)
	if err != nil {
		t.Fatal(err)
	}
	evaluation := effective.Evaluate("node")
	if evaluation.Mode != execpolicy.ModeGuardian || evaluation.PolicyIndex != 2 {
		t.Fatalf("guardian vs allow = %+v", evaluation)
	}
	// Adding a deny at the session scope wins over the guardian.
	source.policies[policyKey(PolicySubject{Kind: execpolicy.SubjectSession, ID: session.String()}, PolicyKindShellHostExec)] =
		testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectSession, ID: session.String()}, execpolicy.ModeAllow,
			execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "node"})
	effective, err = LoadEffectivePolicies(ctx, source, chain, PolicyKindShellHostExec)
	if err != nil {
		t.Fatal(err)
	}
	if evaluation := effective.Evaluate("node"); evaluation.Mode != execpolicy.ModeDeny || evaluation.PolicyIndex != 0 {
		t.Fatalf("deny vs guardian = %+v", evaluation)
	}
}

func TestLoadEffectivePoliciesInheritanceAndLiveUpdate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	tenantSubject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	source := newFakePolicySource(testPolicy(tenant, tenantSubject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"}))
	effective, err := LoadEffectivePolicies(ctx, source, chain, PolicyKindShellHostExec)
	if err != nil {
		t.Fatal(err)
	}
	if evaluation := effective.Evaluate("vite"); evaluation.Mode != execpolicy.ModeDeny {
		t.Fatalf("inherited tenant deny = %+v", evaluation)
	}
	// Removing the tenant rule applies to the next read, with no stored child
	// copy: the live row is the only state.
	source.policies[policyKey(tenantSubject, PolicyKindShellHostExec)] =
		testPolicy(tenant, tenantSubject, execpolicy.ModeAllow)
	effective, err = LoadEffectivePolicies(ctx, source, chain, PolicyKindShellHostExec)
	if err != nil {
		t.Fatal(err)
	}
	if evaluation := effective.Evaluate("vite"); evaluation.Mode != execpolicy.ModeAllow {
		t.Fatalf("after removal = %+v", evaluation)
	}
}

func TestDescribeLooseningDetectsAndIgnoresNeutralWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	tenantSubject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	resolvable := []string{"node", "git", "vite"}
	denyDefault := testPolicy(tenant, tenantSubject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"},
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"})
	allOpen := testPolicy(tenant, tenantSubject, execpolicy.ModeAllow)

	cases := []struct {
		name      string
		current   PermissionPolicy
		candidate *PermissionPolicy
		loosening bool
		substr    string
	}{
		{
			"default deny to allow widens every name",
			denyDefault,
			&allOpen,
			true, "command vite moves from deny to allow",
		},
		{
			"adding a deny is tightening",
			allOpen,
			func() *PermissionPolicy {
				p := allOpen.Clone()
				p.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}}
				return &p
			}(),
			false, "",
		},
		{
			"same policy is neutral",
			denyDefault,
			func() *PermissionPolicy { p := denyDefault.Clone(); return &p }(),
			false, "",
		},
		{
			"removing a deny on a name is a loosening",
			func() PermissionPolicy {
				p := allOpen.Clone()
				p.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}}
				return p
			}(),
			&allOpen,
			true, "command vite moves from deny to allow",
		},
		{
			"deny to guardian is a loosening",
			func() PermissionPolicy {
				p := allOpen.Clone()
				p.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}}
				return p
			}(),
			func() *PermissionPolicy {
				p := allOpen.Clone()
				p.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "vite"}}
				return &p
			}(),
			true, "command vite moves from deny to guardian",
		},
		{
			"guardian to allow is a loosening",
			func() PermissionPolicy {
				p := allOpen.Clone()
				p.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}}
				return p
			}(),
			&allOpen,
			true, "command node moves from guardian to allow",
		},
		{
			"deletion from all-open is neutral",
			allOpen,
			nil,
			false, "",
		},
		{
			"deletion of a deny row is a loosening",
			func() PermissionPolicy {
				p := allOpen.Clone()
				p.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}}
				return p
			}(),
			nil,
			true, "command vite moves from deny to allow",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := newFakePolicySource(tc.current)
			reasons, err := DescribeLoosening(ctx, source, chain, PolicyKindShellHostExec, tenantSubject, tc.candidate, resolvable, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.loosening {
				if len(reasons) == 0 {
					t.Fatal("loosening not detected")
				}
				found := false
				for _, reason := range reasons {
					if strings.Contains(reason, tc.substr) {
						found = true
					}
				}
				if !found {
					t.Fatalf("reasons = %v, want substring %q", reasons, tc.substr)
				}
			} else if len(reasons) != 0 {
				t.Fatalf("unexpected loosening: %v", reasons)
			}
		})
	}
}

func TestDescribeLooseningScopedSubjectComparesEffectiveChain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	chain := PolicyChain{TenantID: tenant, SessionID: session}
	tenantSubject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	sessionSubject := PolicySubject{Kind: execpolicy.SubjectSession, ID: session.String()}
	// The tenant denies vite but allows node; the session row currently allows
	// node only (default deny). Removing the session row widens node to the
	// tenant default allow and vite to allow.
	tenantPolicy := testPolicy(tenant, tenantSubject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"})
	sessionPolicy := testPolicy(tenant, sessionSubject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"})
	source := newFakePolicySource(tenantPolicy, sessionPolicy)
	reasons, err := DescribeLoosening(ctx, source, chain, PolicyKindShellHostExec, sessionSubject, nil, []string{"node", "git", "vite"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(reasons) == 0 {
		t.Fatal("removing the narrowing session row was not detected as a loosening")
	}
	found := false
	for _, reason := range reasons {
		if strings.Contains(reason, "command git moves from deny to allow") {
			found = true
		}
	}
	if !found {
		t.Fatalf("reasons = %v, want git deny->allow", reasons)
	}
	// vite stays denied by the tenant rule, so it must not be reported.
	for _, reason := range reasons {
		if strings.Contains(reason, "command vite") {
			t.Fatalf("vite is still denied by the tenant rule: %v", reasons)
		}
	}
}

func TestDescribeLooseningRejectsNilSourceAndInvalidKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chain := PolicyChain{TenantID: uuid.New()}
	if _, err := LoadEffectivePolicies(ctx, nil, chain, PolicyKindShellHostExec); err == nil {
		t.Fatal("nil source accepted")
	}
	source := newFakePolicySource()
	if _, err := LoadEffectivePolicies(ctx, source, PolicyChain{}, PolicyKindShellHostExec); err == nil {
		t.Fatal("chain without tenant accepted")
	}
	if _, err := LoadEffectivePolicies(ctx, source, chain, "other.kind"); err == nil {
		t.Fatal("unknown policy kind accepted")
	}
	if _, err := ValidatePermissionPolicy(PermissionPolicy{}, PolicyValidationOptions{}); err == nil {
		t.Fatal("empty policy accepted")
	}
	// A tenant-less policy wraps ErrInvalidGrant so the identity vocabulary can
	// map it without parsing prose.
	_, err := ValidatePermissionPolicy(PermissionPolicy{
		Kind:    PolicyKindShellHostExec,
		Subject: PolicySubject{Kind: execpolicy.SubjectTenant, ID: uuid.NewString()},
		Default: execpolicy.ModeAllow,
	}, PolicyValidationOptions{})
	if !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("tenant-less policy err = %v, want ErrInvalidGrant", err)
	}
}

// TestDescribeLooseningAliasAndDefaultWidening pins the reviewer's four cases:
// alias additions can grant a path to an allowed target (must be a loosening),
// and default deny→allow is reported even when resolvable names exist.
func TestDescribeLooseningAliasAndDefaultWidening(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	tenantSubject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	resolvable := []string{"node", "git", "x1"}

	cases := []struct {
		name      string
		current   PermissionPolicy
		candidate PermissionPolicy
		want      string
	}{
		{
			name: "alias addition from default deny allow node",
			current: testPolicy(tenant, tenantSubject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"}),
			candidate: testPolicy(tenant, tenantSubject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "git"}),
			want: "command git moves from deny to allow",
		},
		{
			name: "default deny to allow with resolvable names present",
			current: testPolicy(tenant, tenantSubject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"},
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"}),
			candidate: testPolicy(tenant, tenantSubject, execpolicy.ModeAllow),
			want:      "policy default moves from deny to allow",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := newFakePolicySource(tc.current)
			reasons, err := DescribeLoosening(ctx, source, chain, PolicyKindShellHostExec,
				tenantSubject, &tc.candidate, resolvable, nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, reason := range reasons {
				if strings.Contains(reason, tc.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("reasons = %v, want %q", reasons, tc.want)
			}
		})
	}
}

func TestValidatePermissionPolicyCanonicalizesSubjectUUID(t *testing.T) {
	t.Parallel()
	tenant := uuid.New()
	botSubject := PolicySubject{Kind: execpolicy.SubjectBot, ID: "bot-1"}
	lower := testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectAccount, ID: uuid.NewString()}, execpolicy.ModeAllow)
	upper := testPolicy(tenant, PolicySubject{Kind: execpolicy.SubjectAccount, ID: strings.ToUpper(lower.Subject.ID)}, execpolicy.ModeAllow)

	lowerNorm, err := ValidatePermissionPolicy(lower, PolicyValidationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	upperNorm, err := ValidatePermissionPolicy(upper, PolicyValidationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if upperNorm.Subject.ID != strings.ToLower(upper.Subject.ID) {
		t.Fatalf("uppercase subject id not canonicalized: %q", upperNorm.Subject.ID)
	}
	if lowerNorm.Subject.ID != upperNorm.Subject.ID {
		t.Fatalf("lower %q != upper %q", lowerNorm.Subject.ID, upperNorm.Subject.ID)
	}
	if !lower.Subject.Equal(upper.Subject) {
		t.Fatal("PolicySubject.Equal must treat UUID case as equal")
	}
	_ = botSubject
}

// TestDescribeLooseningPatternRuleWidening pins the second reviewer's
// semantic direction: pattern and alias changes are judged by the before/after
// decision on matched names, never by rule presence alone. Tightening and
// neutral writes are accepted; widening ones are refused.
func TestDescribeLooseningPatternRuleWidening(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	subject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	cases := []struct {
		name      string
		current   *PermissionPolicy
		candidate PermissionPolicy
		want      string // empty means accepted (no loosening)
	}{
		{
			name: "allow pattern broadened with empty resolvable names",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny,
					execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "node*"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "*"}),
			want: "command a moves from deny to allow",
		},
		{
			name: "deny pattern removed",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow,
					execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "vite*"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow),
			want:      "command vite moves from deny to allow",
		},
		{
			name: "default deny to allow with empty resolvable names",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny,
					execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow),
			want:      "policy default moves from deny to allow",
		},
		{
			name: "allow pattern node* admits a previously denied name",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny,
					execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"},
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "node*"}),
			want: "command nodea moves from deny to allow",
		},
		{
			name:      "new deny pattern is tightening",
			current:   nil,
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "vite*"}),
		},
		{
			name: "new guardian pattern under default allow is tightening",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow)
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeGuardian, Pattern: "rm*"}),
		},
		{
			name: "deny pattern broadened is tightening",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "vite*"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "v*"}),
		},
		{
			name:      "whitelist with pattern creation from all-open",
			current:   nil,
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "node*"}),
		},
		{
			name: "neutral non-matching allow pattern under default allow",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow)
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "absolutely*nomatch"}),
		},
		{
			name: "deny to guardian pattern is loosening",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "rm*"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeGuardian, Pattern: "rm*"}),
			want:      "command rm moves from deny to guardian",
		},
		{
			name: "char class allow widened [a-c]->[a-z]",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "[a-c]"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "[a-z]"}),
			want:      "command d moves from deny to allow",
		},
		{
			name: "class pair allow widened [a-b][a-b]->[a-c][a-c]",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "[a-b][a-b]"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "[a-c][a-c]"}),
			want:      "command ac moves from deny to allow",
		},
		{
			name: "star after literal star allow widened a*->*",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "a*"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "*"}),
			want:      "command b moves from deny to allow",
		},
		{
			name: "class tail allow widened foo[a-c]->foo[a-z]",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "foo[a-c]"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "foo[a-z]"}),
			want:      "command food moves from deny to allow",
		},
		{
			name: "deny class narrowed x[a-c]->x[a-b]",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "x[a-c]"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "x[a-b]"}),
			want:      "command xc moves from deny to allow",
		},
		{
			name: "negated deny class narrowed v[!a]te->v[!a-z]te",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "v[!a]te"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "v[!a-z]te"}),
			want:      "command vbte moves from deny to allow",
		},
		{
			// A negated-class widen of a deny pattern is tightening (denies more
			// names) and MUST be accepted under shell.exec.policy.
			name: "negated deny class widened v[!a-z]te->v[!a]te is tightening",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "v[!a-z]te"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Pattern: "v[!a]te"}),
		},
		{
			name: "question widen a?->?",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "a?"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeAllow, Pattern: "?"}),
			want:      "command a moves from deny to allow",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var source *fakePolicySource
			if tc.current != nil {
				source = newFakePolicySource(*tc.current)
			} else {
				source = newFakePolicySource()
			}
			reasons, err := DescribeLoosening(ctx, source, chain, PolicyKindShellHostExec, subject, &tc.candidate, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(reasons) != 0 {
					t.Fatalf("unexpected loosening: %v", reasons)
				}
				return
			}
			if len(reasons) == 0 {
				t.Fatalf("loosening not reported, want %q", tc.want)
			}
			found := false
			for _, reason := range reasons {
				if strings.Contains(reason, tc.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("reasons = %v, want %q", reasons, tc.want)
			}
		})
	}
}

// TestDescribeLooseningAliasSemantics pins the alias direction: a whitelist
// with an alias created from all-open is accepted, alias addition under default
// allow is neutral, retargeting between two allowed names is neutral, and an
// alias that admits a previously denied name is a loosening.
func TestDescribeLooseningAliasSemantics(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	subject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	cases := []struct {
		name      string
		current   *PermissionPolicy
		candidate PermissionPolicy
		want      string
	}{
		{
			name:    "whitelist with alias creation from all-open",
			current: nil,
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"},
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"}),
		},
		{
			name: "alias addition under default allow is neutral",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow)
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"}),
		},
		{
			name: "alias retarget between two allowed names is neutral",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeAllow,
					execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeAllow,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"},
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Alias: "n"}),
		},
		{
			name: "alias admitting a previously denied name is a loosening",
			current: func() *PermissionPolicy {
				p := testPolicy(tenant, subject, execpolicy.ModeDeny,
					execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"})
				return &p
			}(),
			candidate: testPolicy(tenant, subject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "git"}),
			want: "command git moves from deny to allow",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var source *fakePolicySource
			if tc.current != nil {
				source = newFakePolicySource(*tc.current)
			} else {
				source = newFakePolicySource()
			}
			reasons, err := DescribeLoosening(ctx, source, chain, PolicyKindShellHostExec, subject, &tc.candidate, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(reasons) != 0 {
					t.Fatalf("unexpected loosening: %v", reasons)
				}
				return
			}
			found := false
			for _, reason := range reasons {
				if strings.Contains(reason, tc.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("reasons = %v, want %q", reasons, tc.want)
			}
		})
	}
}

// TestDescribeLooseningPatternRuleWidening pins the second reviewer's finding:
// a broadened pattern (allow node* -> allow *) is reported even when the
// resolvable-name list is empty, and a new deny pattern in a clean write is
// tightening (not a loosening).

// TestDescribeLooseningExecutableRemapIsLoosening pins the review A2 finding:
// an unchanged mode with a remapped rule executable widens the launch target,
// so it is a loosening (and an escalation for a child policy) unless the
// canonical target is unchanged.
func TestDescribeLooseningExecutableRemapIsLoosening(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	subject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	current := testPolicy(tenant, subject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"})
	remapped := testPolicy(tenant, subject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/bin/sh"})
	same := testPolicy(tenant, subject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"})
	reasons, err := DescribeLoosening(ctx, newFakePolicySource(current), chain,
		PolicyKindShellHostExec, subject, &remapped, []string{"git"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, reason := range reasons {
		if strings.Contains(reason, "launch target changes") && strings.Contains(reason, "sh") {
			found = true
		}
		if strings.Contains(reason, "/bin/sh") {
			t.Fatalf("reason leaked the absolute host path: %q", reason)
		}
	}
	if !found {
		t.Fatalf("remapped executable is not a loosening: %v", reasons)
	}
	if reasons, err := DescribeLoosening(ctx, newFakePolicySource(current), chain,
		PolicyKindShellHostExec, subject, &same, []string{"git"}, nil); err != nil || len(reasons) != 0 {
		t.Fatalf("identical target reported loosening: %v err=%v", reasons, err)
	}

	// Escalation: a child mapping the same allowed name to another binary is
	// wider than the caller's effective policy; an identical mapping is equal.
	callerPolicy := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"})
	childRemapped := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/bin/sh"})
	childSame := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"})
	escalation, err := DescribeEscalation(ctx, newFakePolicySource(callerPolicy), chain,
		PolicyKindShellHostExec, childRemapped, []string{"git"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	found = false
	for _, reason := range escalation {
		if strings.Contains(reason, "launch target") && strings.Contains(reason, "sh") {
			found = true
		}
		if strings.Contains(reason, "/bin/sh") {
			t.Fatalf("escalation reason leaked the absolute host path: %q", reason)
		}
	}
	if !found {
		t.Fatalf("remapped child executable is not an escalation: %v", escalation)
	}
	if same, err := DescribeEscalation(ctx, newFakePolicySource(callerPolicy), chain,
		PolicyKindShellHostExec, childSame, []string{"git"}, nil); err != nil || len(same) != 0 {
		t.Fatalf("identical child target reported escalation: %v err=%v", same, err)
	}
}

// TestDescribeLooseningMixedNamePatternExecutable pins the mixed-rule delta:
// a rule carrying both Name and Pattern matches another command (node16) by
// pattern; the launch target comparator must use the evaluated command
// identity (node16), not Rule.Name (node). A mixed allow rule without an
// executable is neutral from all-open (no false positive), while adding an
// executable to the same rule remaps node16 and requires consent.
func TestDescribeLooseningMixedNamePatternExecutable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	subject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	resolver := func(name, executable string) (string, bool) {
		executable = strings.TrimSpace(executable)
		if executable != "" {
			return executable, true
		}
		switch strings.TrimSpace(name) {
		case "node":
			return "/root1/node", true
		case "node16":
			return "/root1/node16", true
		}
		return "", false
	}
	mixedEmpty := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Pattern: "node*"})
	mixedPinned := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Pattern: "node*", Executable: "/root1/node"})
	// From all-open, creating the mixed allow rule without an executable is
	// neutral: node16 still resolves by its own name.
	reasons, err := DescribeLoosening(ctx, newFakePolicySource(), chain,
		PolicyKindShellHostExec, subject, &mixedEmpty, []string{"node", "node16"}, resolver)
	if err != nil {
		t.Fatal(err)
	}
	if len(reasons) != 0 {
		t.Fatalf("mixed all-open allow rule reported a false loosening: %v", reasons)
	}
	// Adding executable node to the same mixed rule remaps node16 (previously
	// PATH-resolved /root1/node16) to /root1/node: a loosening needing consent.
	reasons, err = DescribeLoosening(ctx, newFakePolicySource(mixedEmpty), chain,
		PolicyKindShellHostExec, subject, &mixedPinned, []string{"node", "node16"}, resolver)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, reason := range reasons {
		if strings.Contains(reason, "command node16") && strings.Contains(reason, "launch target changes") {
			found = true
		}
	}
	if !found {
		t.Fatalf("mixed rule executable remap for node16 not reported: %v", reasons)
	}
	// The exact-name branch still compares the rule's own exact match: pinning
	// node to the same/other binary reports node only.
	if reasons, err := DescribeEscalation(ctx, newFakePolicySource(mixedEmpty), chain,
		PolicyKindShellHostExec, mixedPinned, []string{"node", "node16"}, resolver); err != nil {
		t.Fatal(err)
	} else {
		found = false
		for _, reason := range reasons {
			if strings.Contains(reason, "command node16") && strings.Contains(reason, "launch target") {
				found = true
			}
			if strings.Contains(reason, "/root1/") {
				t.Fatalf("escalation reason leaked a host path: %q", reason)
			}
		}
		if !found {
			t.Fatalf("mixed rule remap escalation did not report node16: %v", reasons)
		}
	}
}

// TestDescribeLooseningCreateRemapUsesScopeOrder pins A-NEW-1: a newly created
// bot/account/session row must enter the after-chain at its true scope order
// (most-specific first), not appended after the tenant row. A builtin/append
// order hid a create remap from the loosening comparison when mode/name equaled
// an existing tenant allow rule (execpolicy.Evaluate breaks equal-strictness
// ties for the more specific scope).
func TestDescribeLooseningCreateRemapUsesScopeOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()
	tenantSubject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	cases := []struct {
		name    string
		chain   PolicyChain
		subject PolicySubject
	}{
		{
			"bot create remap",
			PolicyChain{TenantID: tenant, BotID: "bot-child"},
			PolicySubject{Kind: execpolicy.SubjectBot, ID: "bot-child"},
		},
		{
			"account create remap",
			PolicyChain{TenantID: tenant, AccountID: account},
			PolicySubject{Kind: execpolicy.SubjectAccount, ID: account.String()},
		},
		{
			"session create remap",
			PolicyChain{TenantID: tenant, AccountID: account, BotID: "bot-child", SessionID: session},
			PolicySubject{Kind: execpolicy.SubjectSession, ID: session.String()},
		},
	}
	tenantBases := []struct {
		name      string
		current   PermissionPolicy
		candidate func(subject PolicySubject) PermissionPolicy
	}{
		{
			"tenant default deny allows git",
			testPolicy(tenant, tenantSubject, execpolicy.ModeDeny,
				execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"}),
			func(subject PolicySubject) PermissionPolicy {
				return testPolicy(tenant, subject, execpolicy.ModeAllow,
					execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/bin/sh"})
			},
		},
		{
			"stored tenant default allow row",
			testPolicy(tenant, tenantSubject, execpolicy.ModeAllow),
			func(subject PolicySubject) PermissionPolicy {
				return testPolicy(tenant, subject, execpolicy.ModeAllow,
					execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/bin/sh"})
			},
		},
	}
	for _, base := range tenantBases {
		for _, tc := range cases {
			t.Run(base.name+"/"+tc.name, func(t *testing.T) {
				candidate := base.candidate(tc.subject)
				reasons, err := DescribeLoosening(ctx, newFakePolicySource(base.current),
					tc.chain, PolicyKindShellHostExec, tc.subject, &candidate, []string{"git"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, reason := range reasons {
					if strings.Contains(reason, "launch target changes") && strings.Contains(reason, "sh") {
						found = true
					}
					if strings.Contains(reason, "/bin/sh") {
						t.Fatalf("create remap reason leaked the absolute host path: %q", reason)
					}
				}
				if !found {
					t.Fatalf("create remap not reported as loosening (after-chain order?): %v", reasons)
				}
			})
		}
	}
}

// TestDescribeLooseningCanonicalLaunchTarget pins NEW-4: an empty executable
// resolves through the deployment PATH; an explicit executable pin to the same
// canonical binary is neutral/tightening, a pin to a different binary is a
// loosening, and dropping a pin is a loosening only when PATH lands elsewhere.
func TestDescribeLooseningCanonicalLaunchTarget(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenant := uuid.New()
	chain := PolicyChain{TenantID: tenant}
	subject := PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()}
	// Pure resolver model: PATH resolves git/node under /root1; an explicit
	// executable is already canonical.
	resolver := func(name, executable string) (string, bool) {
		executable = strings.TrimSpace(executable)
		if executable != "" {
			return executable, true
		}
		switch strings.TrimSpace(name) {
		case "git":
			return "/root1/git", true
		case "node":
			return "/root1/node", true
		}
		return "", false
	}
	emptyGit := testPolicy(tenant, subject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"})
	pinnedRoot1 := testPolicy(tenant, subject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/root1/git"})
	pinnedRoot2 := testPolicy(tenant, subject, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/root2/git"})
	cases := []struct {
		name      string
		current   PermissionPolicy
		candidate PermissionPolicy
		want      bool
	}{
		{"empty to same-root pin is neutral", emptyGit, pinnedRoot1, false},
		{"empty to other-root pin is loosening", emptyGit, pinnedRoot2, true},
		{"other-root pin to same-root pin is loosening", pinnedRoot2, pinnedRoot1, true},
		{"same-root pin to empty is neutral (PATH lands there)", pinnedRoot1, emptyGit, false},
		{"other-root pin to empty is loosening (PATH lands elsewhere)", pinnedRoot2, emptyGit, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reasons, err := DescribeLoosening(ctx, newFakePolicySource(tc.current), chain,
				PolicyKindShellHostExec, subject, &tc.candidate, []string{"git"}, resolver)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want {
				if len(reasons) == 0 || !strings.Contains(strings.Join(reasons, " "), "launch target") {
					t.Fatalf("reasons = %v, want launch target loosening", reasons)
				}
			} else if len(reasons) != 0 {
				t.Fatalf("unexpected loosening: %v", reasons)
			}
		})
	}

	// Escalation uses the same canonical comparison: a child pin matching the
	// PATH target the caller's empty rule already selects is equal; a pin
	// elsewhere is wider.
	callerEmpty := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git"})
	childSameRoot := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/root1/git"})
	childOtherRoot := testPolicy(tenant, subject, execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "git", Executable: "/root2/git"})
	if reasons, err := DescribeEscalation(ctx, newFakePolicySource(callerEmpty), chain,
		PolicyKindShellHostExec, childSameRoot, []string{"git"}, resolver); err != nil || len(reasons) != 0 {
		t.Fatalf("same canonical target escalation = %v err=%v", reasons, err)
	}
	if reasons, err := DescribeEscalation(ctx, newFakePolicySource(callerEmpty), chain,
		PolicyKindShellHostExec, childOtherRoot, []string{"git"}, resolver); err != nil || len(reasons) == 0 {
		t.Fatalf("other canonical target escalation = %v err=%v", reasons, err)
	}
}
