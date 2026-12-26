package access

import (
	"testing"
)

// TestShellExecPolicyKeyPresence pins the keel-bash-host-exec key profile
// (#621): shell.exec.policy is a tenant-level, high-risk key distinct from
// shell.exec; tenant-admin holds it at tenant scope through allKeysAt and
// bot-operator does not hold it (its preset omits management keys).
func TestShellExecPolicyKeyPresence(t *testing.T) {
	t.Parallel()
	spec, ok := Lookup(KeyShellExecPolicy)
	if !ok {
		t.Fatal("shell.exec.policy is missing from the registry")
	}
	if spec.Key != "shell.exec.policy" || spec.Domain != "shell" {
		t.Fatalf("spec = %+v", spec)
	}
	if spec.Risk != RiskHigh {
		t.Fatalf("risk = %q, want high", spec.Risk)
	}
	if spec.RequiresRelation() || spec.Relation != RelationNone {
		t.Fatalf("relation = %q, want none", spec.Relation)
	}
	if !spec.AllowsScope(ScopeTenant) || !spec.AllowsScope(ScopeAll) {
		t.Fatalf("scopes = %v, want tenant and all", spec.AllowedScopes)
	}
	if spec.AllowsScope(ScopeOwn) || spec.AllowsScope(ScopeTeam) {
		t.Fatalf("scopes = %v, a tenant-level key cannot allow own/team", spec.AllowedScopes)
	}

	// tenant-admin: every tenant-scope key at tenant scope, including the new one.
	admin, ok := LookupBuiltinGroup("tenant-admin")
	if !ok {
		t.Fatal("tenant-admin preset missing")
	}
	foundAdmin := false
	for _, grant := range admin.Grants {
		if grant.Key == KeyShellExecPolicy {
			foundAdmin = true
			if grant.Scope != ScopeTenant {
				t.Fatalf("tenant-admin shell.exec.policy scope = %q, want tenant", grant.Scope)
			}
		}
	}
	if !foundAdmin {
		t.Fatal("tenant-admin does not hold shell.exec.policy")
	}

	// bot-operator: must NOT hold shell.exec.policy (nor gain it by accident).
	operator, ok := LookupBuiltinGroup("bot-operator")
	if !ok {
		t.Fatal("bot-operator preset missing")
	}
	operatorGrants := make(map[string]Scope, len(operator.Grants))
	for _, grant := range operator.Grants {
		operatorGrants[grant.Key] = grant.Scope
	}
	if _, held := operatorGrants[KeyShellExecPolicy]; held {
		t.Fatal("bot-operator must not hold shell.exec.policy")
	}
	if operatorGrants[KeyShellExec] != ScopeTeam {
		t.Fatalf("bot-operator shell.exec = %q, want team (unchanged)", operatorGrants[KeyShellExec])
	}
}
