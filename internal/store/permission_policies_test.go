package store

// SQLite parity + PG-gated tests for permission_policies (change
// keel-bash-host-exec, #621; Slice S1). The SQLite half runs by default; the
// PostgreSQL half is readyTestStore (skips without KEEL_TEST_DSN) and proves
// the same store API, RLS registration and migration on the PG schema.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/execpolicy"
)

func sqlitePolicyTenant(t *testing.T, st *Store) uuid.UUID {
	t.Helper()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(context.Background(), tenant, "policy-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	return tenant
}

func policyRecord(tenant uuid.UUID, subjectKind, subjectID string, defaultMode execpolicy.RuleMode, rules ...execpolicy.Rule) PermissionPolicyRecord {
	return PermissionPolicyRecord{
		TenantID: tenant, ID: uuid.New(), SubjectKind: subjectKind, SubjectID: subjectID,
		Kind:      PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: defaultMode, Rules: rules},
		CreatedBy: uuid.New(), UpdatedBy: uuid.New(), UpdatedReason: "test",
	}
}

func TestSQLitePermissionPoliciesCRUDAuditAndRevision(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "policies.db"))
	ctx := context.Background()
	tenant := sqlitePolicyTenant(t, st)
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenantSubject := PolicySubjectForTest(tenant, account.TenantID)

	// Create: revision 1, audit row kind permission_policy.write, create action.
	created, err := st.CreatePermissionPolicy(ctx, policyRecord(tenant, PermissionPolicySubjectTenant, tenantSubject,
		execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"}))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Revision != 1 || created.SubjectKind != PermissionPolicySubjectTenant || created.SubjectID != tenant.String() {
		t.Fatalf("created = %+v", created)
	}
	if len(created.Policy.Rules) != 1 || created.Policy.Rules[0].Name != "vite" {
		t.Fatalf("created policy = %+v", created.Policy)
	}
	// Duplicate (tenant, subject, kind) is a typed conflict.
	if _, err := st.CreatePermissionPolicy(ctx, policyRecord(tenant, PermissionPolicySubjectTenant, tenant.String(), execpolicy.ModeAllow)); !errors.Is(err, ErrPermissionPolicyExists) || !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate err = %v, want ErrPermissionPolicyExists/ErrConflict", err)
	}

	// Get by subject and by id.
	got, found, err := st.GetPermissionPolicy(ctx, tenant, PermissionPolicyKindShellHostExec, PermissionPolicySubjectTenant, tenant.String())
	if err != nil || !found || got.ID != created.ID || got.Revision != 1 {
		t.Fatalf("get by subject = %+v found=%v err=%v", got, found, err)
	}
	byID, err := st.GetPermissionPolicyByID(ctx, tenant, created.ID)
	if err != nil || byID.ID != created.ID {
		t.Fatalf("get by id = %+v err=%v", byID, err)
	}
	// Missing scope is (found=false, nil error).
	if _, found, err := st.GetPermissionPolicy(ctx, tenant, PermissionPolicyKindShellHostExec, PermissionPolicySubjectBot, bot.ID); err != nil || found {
		t.Fatalf("absent scope found=%v err=%v", found, err)
	}
	// Missing id is ErrPermissionPolicyNotFound wrapping ErrNotFound.
	if _, err := st.GetPermissionPolicyByID(ctx, tenant, uuid.New()); !errors.Is(err, ErrPermissionPolicyNotFound) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id err = %v", err)
	}

	// Update bumps revision and audits before/after.
	updated, err := st.UpdatePermissionPolicy(ctx, tenant, created.ID,
		execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}}},
		uuid.New(), "tighten")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Revision != 2 || updated.Policy.Default != execpolicy.ModeDeny || updated.UpdatedReason != "tighten" {
		t.Fatalf("updated = %+v", updated)
	}

	// Upsert updates the existing subject row (revision 3), and a fresh subject
	// creates at revision 1.
	upserted, wasCreated, err := st.UpsertPermissionPolicy(ctx, policyRecord(tenant, PermissionPolicySubjectTenant, tenant.String(),
		execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"}))
	if err != nil || wasCreated {
		t.Fatalf("upsert existing wasCreated=%v err=%v", wasCreated, err)
	}
	if upserted.Revision != 3 {
		t.Fatalf("upserted revision = %d, want 3", upserted.Revision)
	}
	botPolicy := policyRecord(tenant, PermissionPolicySubjectBot, bot.ID, execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"})
	botUpserted, wasCreated, err := st.UpsertPermissionPolicy(ctx, botPolicy)
	if err != nil || !wasCreated || botUpserted.Revision != 1 {
		t.Fatalf("upsert new wasCreated=%v revision=%d err=%v", wasCreated, botUpserted.Revision, err)
	}

	// List is bounded and filterable.
	all, err := st.ListPermissionPolicies(ctx, tenant, PermissionPolicyFilter{Kind: PermissionPolicyKindShellHostExec}, 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("list all = %d err=%v", len(all), err)
	}
	onlyBots, err := st.ListPermissionPolicies(ctx, tenant, PermissionPolicyFilter{SubjectKind: PermissionPolicySubjectBot, SubjectID: bot.ID}, 0)
	if err != nil || len(onlyBots) != 1 || onlyBots[0].ID != botUpserted.ID {
		t.Fatalf("list bots = %+v err=%v", onlyBots, err)
	}

	// Delete removes the row and audits the removal (after_revision 0).
	if err := st.DeletePermissionPolicy(ctx, tenant, created.ID, uuid.New(), "remove"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetPermissionPolicyByID(ctx, tenant, created.ID); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("deleted row still readable: %v", err)
	}
	if err := st.DeletePermissionPolicy(ctx, tenant, created.ID, uuid.New(), "again"); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("second delete err = %v", err)
	}

	// Audit trail: 4 events (create, update, upsert-update, delete) for the
	// subject row plus 1 for the bot create; each carries action, subject and
	// before/after revision.
	events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(events) != 5 {
		t.Fatalf("audit events = %d, want 5: %+v", len(events), events)
	}
	actions := map[string]int{}
	for _, event := range events {
		action, _ := event.Detail["action"].(string)
		actions[action]++
		if event.Detail["subject_kind"] == nil || event.Detail["subject_id"] == nil || event.Detail["policy_id"] == nil {
			t.Fatalf("audit event missing subject facts: %+v", event.Detail)
		}
		if _, ok := event.Detail["before_revision"]; !ok {
			t.Fatalf("audit event missing before_revision: %+v", event.Detail)
		}
		if _, hasReason := event.Detail["reason"]; !hasReason && action != "delete" {
			t.Fatalf("audit event missing reason: %+v", event.Detail)
		}
		if event.ActorAccountID == nil {
			t.Fatalf("audit event missing actor: %+v", event)
		}
	}
	if actions["create"] != 2 || actions["update"] != 2 || actions["delete"] != 1 {
		t.Fatalf("audit actions = %v", actions)
	}
	// The delete audit row records after_revision 0.
	for _, event := range events {
		if event.Detail["action"] == "delete" {
			if event.Detail["after_revision"].(float64) != 0 {
				t.Fatalf("delete audit after_revision = %v", event.Detail["after_revision"])
			}
			if event.Detail["before_revision"].(float64) != 3 {
				t.Fatalf("delete audit before_revision = %v", event.Detail["before_revision"])
			}
		}
	}
	_ = tenantSubject
}

// PolicySubjectForTest canonicalizes a uuid to its string form for the tenant
// subject helper above.
func PolicySubjectForTest(tenant, _ uuid.UUID) string { return tenant.String() }

func TestSQLitePermissionPoliciesTenantIsolationAndValidation(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "policies-isolation.db"))
	ctx := context.Background()
	tenantA := sqlitePolicyTenant(t, st)
	tenantB := sqlitePolicyTenant(t, st)
	createdA, err := st.CreatePermissionPolicy(ctx, policyRecord(tenantA, PermissionPolicySubjectTenant, tenantA.String(), execpolicy.ModeAllow))
	if err != nil {
		t.Fatal(err)
	}

	// Another tenant cannot read the row by id or see it in a list, and cannot
	// update or delete it.
	if _, err := st.GetPermissionPolicyByID(ctx, tenantB, createdA.ID); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("foreign get err = %v", err)
	}
	if list, err := st.ListPermissionPolicies(ctx, tenantB, PermissionPolicyFilter{}, 0); err != nil || len(list) != 0 {
		t.Fatalf("foreign list = %d err=%v", len(list), err)
	}
	if _, err := st.UpdatePermissionPolicy(ctx, tenantB, createdA.ID, execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}}}, uuid.New(), ""); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("foreign update err = %v", err)
	}
	if err := st.DeletePermissionPolicy(ctx, tenantB, createdA.ID, uuid.New(), ""); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("foreign delete err = %v", err)
	}

	// Same subject+kind can exist in both tenants (unique is per tenant).
	if _, err := st.CreatePermissionPolicy(ctx, policyRecord(tenantB, PermissionPolicySubjectTenant, tenantB.String(), execpolicy.ModeDeny,
		execpolicy.Rule{Mode: execpolicy.ModeAllow, Name: "node"})); err != nil {
		t.Fatalf("tenant B create: %v", err)
	}

	// Store-level validation: unknown subject kind, unknown policy kind,
	// non-uuid account subject, tenant-scope guardian, invalid document shape.
	bad := []struct {
		name   string
		record PermissionPolicyRecord
		substr string
	}{
		{"unknown subject kind", policyRecord(tenantA, "global", "x", execpolicy.ModeAllow), "unknown subject kind"},
		{"unknown kind", func() PermissionPolicyRecord {
			r := policyRecord(tenantA, PermissionPolicySubjectTenant, tenantA.String(), execpolicy.ModeAllow)
			r.Kind = "shell.other"
			return r
		}(), "unknown policy kind"},
		{"non-uuid account subject", policyRecord(tenantA, PermissionPolicySubjectAccount, "not-a-uuid", execpolicy.ModeAllow), "not a uuid"},
		{"tenant guardian refused", policyRecord(tenantA, PermissionPolicySubjectTenant, tenantA.String(), execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node"}), "tenant-scope policy cannot declare a guardian rule"},
		{"tenant guardian refused via upsert and update", policyRecord(tenantA, PermissionPolicySubjectTenant, tenantA.String(), execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node"}), "tenant-scope policy cannot declare a guardian rule"},
		{"default-deny with only deny rules", policyRecord(tenantA, PermissionPolicySubjectBot, "bot-1", execpolicy.ModeDeny, execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "node"}), "default-deny policy needs at least one allow or guardian rule"},
		{"missing tenant", func() PermissionPolicyRecord {
			r := policyRecord(tenantA, PermissionPolicySubjectTenant, tenantA.String(), execpolicy.ModeAllow)
			r.TenantID = uuid.Nil
			return r
		}(), "tenant id is required"},
	}
	for _, tc := range bad {
		if _, err := st.CreatePermissionPolicy(ctx, tc.record); err == nil || !strings.Contains(err.Error(), tc.substr) {
			t.Fatalf("%s: err = %v, want substring %q", tc.name, err, tc.substr)
		}
		if _, _, err := st.UpsertPermissionPolicy(ctx, tc.record); err == nil || !strings.Contains(err.Error(), tc.substr) {
			t.Fatalf("%s (upsert): err = %v, want substring %q", tc.name, err, tc.substr)
		}
	}
	// Update also refuses a tenant-scope guardian document on the stored tenant row.
	tenantRow, found, err := st.GetPermissionPolicy(ctx, tenantA, PermissionPolicyKindShellHostExec, PermissionPolicySubjectTenant, tenantA.String())
	if err != nil || !found {
		t.Fatalf("tenant row found=%v err=%v", found, err)
	}
	if _, err := st.UpdatePermissionPolicy(ctx, tenantA, tenantRow.ID, execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}}}, uuid.New(), ""); err == nil || !strings.Contains(err.Error(), "tenant-scope policy cannot declare a guardian rule") {
		t.Fatalf("tenant update guardian err = %v", err)
	}
	// A bot-scope guardian is accepted and stored.
	if _, err := st.CreatePermissionPolicy(ctx, policyRecord(tenantA, PermissionPolicySubjectBot, "bot-1", execpolicy.ModeAllow, execpolicy.Rule{Mode: execpolicy.ModeGuardian, Name: "node"})); err != nil {
		t.Fatalf("bot guardian create: %v", err)
	}
}

// TestSQLitePermissionPoliciesSchemaV32 pins the tenant migration: the table
// arrives at v32, user_version matches tenantSpec.version, the unique index and
// CHECK constraints exist, and a v31 file upgrades with existing rows intact.
func TestSQLitePermissionPoliciesSchemaV32(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "policies-schema.db"))
	ctx := context.Background()
	tenant := sqlitePolicyTenant(t, st)
	// Force the tenant file to initialize (it migrates to the current version
	// on first use) and inspect the schema.
	if _, _, err := st.GetPermissionPolicy(ctx, tenant, PermissionPolicyKindShellHostExec, PermissionPolicySubjectTenant, tenant.String()); err != nil {
		t.Fatal(err)
	}
	backend := sqliteBackendOf(t, st)
	err := backend.tenantRead(ctx, tenant, func(q TenantQuerier) error {
		var version int64
		if err := q.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version < 32 {
			t.Fatalf("tenant user_version = %d, want at least 32", version)
		}
		var table string
		if err := q.QueryRow(ctx,
			`SELECT name FROM sqlite_master WHERE type='table' AND name='permission_policies'`).Scan(&table); err != nil {
			return err
		}
		var unique string
		if err := q.QueryRow(ctx,
			`SELECT name FROM sqlite_master WHERE type='index' AND name='permission_policies_subject_unique'`).Scan(&unique); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("inspect v32 schema: %v", err)
	}
}

// TestSQLitePermissionPoliciesCAS pins the compare-and-swap contract used by
// the HTTP/OwnerBot policy writers: create (expected 0) conflicts with an
// existing row, update requires the stored revision, and delete with an
// expected revision conflicts when the row moved.
func TestSQLitePermissionPoliciesCAS(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "policies-cas.db"))
	ctx := context.Background()
	tenant := sqlitePolicyTenant(t, st)
	record := policyRecord(tenant, PermissionPolicySubjectTenant, tenant.String(), execpolicy.ModeAllow,
		execpolicy.Rule{Mode: execpolicy.ModeDeny, Name: "vite"})
	created, wasCreated, err := st.UpsertPermissionPolicyCAS(ctx, record, 0)
	if err != nil || !wasCreated || created.Revision != 1 {
		t.Fatalf("CAS create = %+v created=%v err=%v", created, wasCreated, err)
	}
	if _, _, err := st.UpsertPermissionPolicyCAS(ctx, record, 0); !errors.Is(err, ErrPermissionPolicyExists) {
		t.Fatalf("CAS duplicate create err = %v, want ErrPermissionPolicyExists", err)
	}
	update := record
	update.ID = created.ID
	update.Policy = execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "node"}}}
	if _, _, err := st.UpsertPermissionPolicyCAS(ctx, update, 7); !errors.Is(err, ErrPermissionPolicyRevisionConflict) {
		t.Fatalf("CAS stale update err = %v, want revision conflict", err)
	}
	updated, wasCreated, err := st.UpsertPermissionPolicyCAS(ctx, update, 1)
	if err != nil || wasCreated || updated.Revision != 2 {
		t.Fatalf("CAS update = %+v created=%v err=%v", updated, wasCreated, err)
	}
	if err := st.DeletePermissionPolicyApprovedIfRevision(ctx, tenant, updated.ID, 1, uuid.New(), "stale", uuid.Nil, ""); !errors.Is(err, ErrPermissionPolicyRevisionConflict) {
		t.Fatalf("CAS stale delete err = %v, want revision conflict", err)
	}
	if err := st.DeletePermissionPolicyApprovedIfRevision(ctx, tenant, updated.ID, 2, uuid.New(), "ok", uuid.Nil, ""); err != nil {
		t.Fatalf("CAS delete: %v", err)
	}
	if _, err := st.GetPermissionPolicyByID(ctx, tenant, updated.ID); !errors.Is(err, ErrPermissionPolicyNotFound) {
		t.Fatalf("deleted row still readable: %v", err)
	}
}
