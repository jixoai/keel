package store

// PostgreSQL parity for permission_policies (change keel-bash-host-exec, #621):
// the same store API, revision/audit semantics and tenant isolation as the
// SQLite twin, plus the PG-side schema contract: the table exists after
// Migrate, is ENABLE+FORCE row-secured with the tenant_isolation policy, and
// is registered in rlsTenantTables. Runs only with KEEL_TEST_DSN.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/execpolicy"
)

// TestPGPermissionPoliciesSchemaAndRLS pins the PG integration points modelled
// on TestDeviceSchemaAndRLS: permission_policies exists after the ordinary
// migration, carries ENABLE + FORCE row level security with the
// tenant_isolation policy, and is a member of rlsTenantTables.
func TestPGPermissionPoliciesSchemaAndRLS(t *testing.T) {
	st := tenancyStore(t)
	ctx := context.Background()
	var exists bool
	if err := st.pool.QueryRow(ctx,
		`SELECT to_regclass('permission_policies') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatalf("probe permission_policies: %v", err)
	}
	if !exists {
		t.Fatal("permission_policies is missing after migrate")
	}
	registered := false
	for _, table := range rlsTenantTables {
		if table == "permission_policies" {
			registered = true
			break
		}
	}
	if !registered {
		t.Fatal("permission_policies is missing from rlsTenantTables")
	}
	if !st.RLSEnabled() {
		t.Skip("RLS is disabled for this store (KEEL_TEST_DSN cluster cannot create roles)")
	}
	var enabled, forced bool
	var policies int
	if err := st.pool.QueryRow(ctx,
		`SELECT c.relrowsecurity, c.relforcerowsecurity,
		        (SELECT count(*) FROM pg_policy p
		          WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation')
		   FROM pg_class c
		  WHERE c.oid = to_regclass('permission_policies')`).
		Scan(&enabled, &forced, &policies); err != nil {
		t.Fatalf("probe rls on permission_policies: %v", err)
	}
	if !enabled || !forced || policies != 1 {
		t.Fatalf("permission_policies rls enabled=%v forced=%v policies=%d, want true/true/1",
			enabled, forced, policies)
	}
}

// TestPGPermissionPoliciesCRUDAuditAndRevision is the PG parity twin of
// TestSQLitePermissionPoliciesCRUDAuditAndRevision.
func TestPGPermissionPoliciesCRUDAuditAndRevision(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	created, err := st.CreatePermissionPolicy(ctx, policyRecord(tenant, PermissionPolicySubjectTenant, tenant.String(),
		execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"}))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Revision != 1 || created.SubjectID != tenant.String() || len(created.Policy.Rules) != 1 {
		t.Fatalf("created = %+v", created)
	}
	if _, err := st.CreatePermissionPolicy(ctx, policyRecord(tenant, PermissionPolicySubjectTenant, tenant.String(), execpolicy.ModeAllow)); !errors.Is(err, ErrPermissionPolicyExists) {
		t.Fatalf("duplicate err = %v, want ErrPermissionPolicyExists", err)
	}
	got, found, err := st.GetPermissionPolicy(ctx, tenant, PermissionPolicyKindShellHostExec, PermissionPolicySubjectTenant, tenant.String())
	if err != nil || !found || got.ID != created.ID {
		t.Fatalf("get = %+v found=%v err=%v", got, found, err)
	}
	if _, found, err := st.GetPermissionPolicy(ctx, tenant, PermissionPolicyKindShellHostExec, PermissionPolicySubjectBot, bot.ID); err != nil || found {
		t.Fatalf("absent scope found=%v err=%v", found, err)
	}
	if _, err := st.GetPermissionPolicyByID(ctx, tenant, uuid.New()); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("missing id err = %v", err)
	}
	updated, err := st.UpdatePermissionPolicy(ctx, tenant, created.ID,
		execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}}},
		account.ID, "tighten")
	if err != nil || updated.Revision != 2 || updated.Policy.Default != execpolicy.ModeDeny {
		t.Fatalf("update = %+v err=%v", updated, err)
	}
	upserted, wasCreated, err := st.UpsertPermissionPolicy(ctx, policyRecord(tenant, PermissionPolicySubjectTenant, tenant.String(),
		execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"}))
	if err != nil || wasCreated || upserted.Revision != 3 {
		t.Fatalf("upsert wasCreated=%v revision=%d err=%v", wasCreated, upserted.Revision, err)
	}
	botCreated, wasCreated, err := st.UpsertPermissionPolicy(ctx, policyRecord(tenant, PermissionPolicySubjectBot, bot.ID, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"}))
	if err != nil || !wasCreated || botCreated.Revision != 1 {
		t.Fatalf("bot upsert wasCreated=%v err=%v", wasCreated, err)
	}
	all, err := st.ListPermissionPolicies(ctx, tenant, PermissionPolicyFilter{Kind: PermissionPolicyKindShellHostExec}, 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("list = %d err=%v", len(all), err)
	}
	if err := st.DeletePermissionPolicy(ctx, tenant, created.ID, account.ID, "remove"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetPermissionPolicyByID(ctx, tenant, created.ID); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("deleted row readable: %v", err)
	}
	events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatalf("audit list: %v", err)
	}
	if len(events) != 5 {
		t.Fatalf("audit events = %d, want 5", len(events))
	}
}

// TestPGPermissionPoliciesTenantIsolation is the PG parity twin of the SQLite
// isolation/validation case: another tenant cannot read, update or delete the
// row, and the same subject+kind is allowed per tenant.
func TestPGPermissionPoliciesTenantIsolation(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if err := st.CreateTenant(ctx, tenant, "policy-rls-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	createdA, err := st.CreatePermissionPolicy(ctx, policyRecord(tenantA, PermissionPolicySubjectTenant, tenantA.String(), execpolicy.ModeAllow))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPermissionPolicyByID(ctx, tenantB, createdA.ID); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("foreign get err = %v", err)
	}
	if list, err := st.ListPermissionPolicies(ctx, tenantB, PermissionPolicyFilter{}, 0); err != nil || len(list) != 0 {
		t.Fatalf("foreign list = %d err=%v", len(list), err)
	}
	if err := st.DeletePermissionPolicy(ctx, tenantB, createdA.ID, uuid.New(), ""); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("foreign delete err = %v", err)
	}
	if _, err := st.CreatePermissionPolicy(ctx, policyRecord(tenantB, PermissionPolicySubjectTenant, tenantB.String(), execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"})); err != nil {
		t.Fatalf("tenant B create: %v", err)
	}
	// Tenant-scope guardian is refused on the PG path too.
	if _, err := st.CreatePermissionPolicy(ctx, policyRecord(tenantA, PermissionPolicySubjectTenant, tenantA.String(), execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node"})); err == nil {
		t.Fatal("tenant-scope guardian accepted on PG")
	}
}
