package store

// PostgreSQL parity and RLS coverage for the device store surface (change
// keel-work-ia slice C; issue #195 Q1; issue #265).
//
// The SQLite test (devices_sqlite_test.go) proves the product answers: create,
// read by id, list, the two duplicate refusals, probe facts and tenant
// isolation. This file proves the same statements survive the PostgreSQL
// dialect seam (projectIDArg / projectTextID / projectTime / deviceNow), that
// the timestamps really round-trip through timestamptz, and that the table is
// registered with row-level security. Runs only with KEEL_TEST_DSN, like the
// other real-PG tests.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// assertDeviceTimeNearNow pins the timestamp round-trip. PostgreSQL stores
// timestamptz and the SELECT projects Unix microseconds with projectTime; a
// wrong EXTRACT(EPOCH ...) unit reads back as 1970 (seconds) or as a nonsense
// future (milliseconds), and no other device assertion would notice.
func assertDeviceTimeNearNow(t *testing.T, label string, at time.Time) {
	t.Helper()
	if at.IsZero() {
		t.Fatalf("%s is the zero time: the device timestamp was not read back", label)
	}
	if at.Year() < 2000 {
		t.Fatalf("%s = %s (year %d): the projectTime cast lost its microseconds", label, at, at.Year())
	}
	if delta := time.Since(at); delta > 5*time.Minute || delta < -5*time.Minute {
		t.Fatalf("%s = %s is %s away from now, want a value read at insert/update time", label, at, delta)
	}
}

// TestPGDeviceStoreCreateGetListAndProbe is the PostgreSQL parity run of the
// SQLite case set: trimmed name, `device://<id>` root address, the deliberate
// probed=false/unverified row, both duplicate refusals as typed errors, a probe
// on a missing device, and a probe that rewrites the recorded fact.
func TestPGDeviceStoreCreateGetListAndProbe(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	created, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-1", Name: "  生产机  ", OwnerBotID: bot.ID,
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://prod-1",
		Probed: true, Status: "online",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "生产机" {
		t.Fatalf("name = %q, want the trimmed value", created.Name)
	}
	if !created.Probed || created.Status != "online" {
		t.Fatalf("created = %+v, want probed=true online (PG boolean round-trip)", created)
	}
	if created.RootAddress != "device://prod-1" || created.DeviceID != "prod-1" {
		t.Fatalf("created = %+v, want root_address = device://<id>", created)
	}
	assertDeviceTimeNearNow(t, "createdAt", created.CreatedAt)
	assertDeviceTimeNearNow(t, "updatedAt", created.UpdatedAt)

	got, err := st.GetDevice(ctx, tenant, "prod-1")
	if err != nil || got.SSHAddress != "ssh://deploy@10.0.4.21:22" {
		t.Fatalf("get = %+v err=%v", got, err)
	}
	if got.DeviceID != created.DeviceID || got.Name != created.Name || got.Status != created.Status {
		t.Fatalf("get = %+v, want the created row %+v", got, created)
	}
	assertDeviceTimeNearNow(t, "get createdAt", got.CreatedAt)

	// A skipped probe is the deliberate unverified state, not a missing value:
	// the PG boolean must read as false, never as NULL or a zero integer.
	skipped, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "staging", Name: "Staging", OwnerBotID: bot.ID,
		SSHAddress: "ssh://deploy@10.0.4.31:22", RootAddress: "device://staging",
		Probed: false, Status: "unverified",
	})
	if err != nil {
		t.Fatal(err)
	}
	if skipped.Probed || skipped.Status != "unverified" {
		t.Fatalf("skipped row = %+v, want probed=false unverified", skipped)
	}
	reread, err := st.GetDevice(ctx, tenant, "staging")
	if err != nil || reread.Probed || reread.Status != "unverified" {
		t.Fatalf("reread skipped = %+v err=%v, want probed=false unverified", reread, err)
	}

	// A second name that slugs to the same device id claims the same
	// `device://<id>` address even though the SSH target differs. That is a
	// distinct conflict from a duplicate address, and it must not arrive as a
	// raw primary-key error.
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-1", Name: "Prod One", OwnerBotID: bot.ID,
		SSHAddress: "ssh://deploy@10.0.4.25:22", RootAddress: "device://prod-1",
	}); !errors.Is(err, ErrDeviceIDExists) {
		t.Fatalf("duplicate device id err = %v, want ErrDeviceIDExists", err)
	}

	// The duplicate address is a product answer, not a raw constraint error.
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-2", Name: "Prod two", OwnerBotID: bot.ID,
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://prod-2",
	}); !errors.Is(err, ErrDeviceExists) {
		t.Fatalf("duplicate address err = %v, want ErrDeviceExists", err)
	}

	list, err := st.ListDevices(ctx, tenant, 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %d err=%v, want the two admitted devices", len(list), err)
	}
	seen := map[string]bool{}
	for _, record := range list {
		seen[record.DeviceID] = true
		if record.RootAddress != "device://"+record.DeviceID {
			t.Fatalf("listed %+v, want root_address = device://<id>", record)
		}
		assertDeviceTimeNearNow(t, "listed createdAt", record.CreatedAt)
	}
	if !seen["prod-1"] || !seen["staging"] {
		t.Fatalf("list ids = %v, want prod-1 and staging", seen)
	}

	// An explicit probe rewrites the recorded fact without touching admission.
	if err := st.SetDeviceProbe(ctx, tenant, "staging", "online"); err != nil {
		t.Fatal(err)
	}
	after, err := st.GetDevice(ctx, tenant, "staging")
	if err != nil || !after.Probed || after.Status != "online" {
		t.Fatalf("after probe = %+v err=%v, want probed=true online", after, err)
	}
	assertDeviceTimeNearNow(t, "updatedAt after probe", after.UpdatedAt)
	if after.UpdatedAt.Before(after.CreatedAt) {
		t.Fatalf("updatedAt %s precedes createdAt %s: deviceNow() wrote a time in the past",
			after.UpdatedAt, after.CreatedAt)
	}
	if err := st.SetDeviceProbe(ctx, tenant, "missing-device", "online"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("probe on a missing device err = %v, want ErrDeviceNotFound", err)
	}
}

// TestPGDeviceStoreCrossTenantIsolation proves another tenant cannot see, read
// or rewrite a device. The tenant predicate is the first line; the RLS policy
// (TestDeviceSchemaAndRLS) is the second.
func TestPGDeviceStoreCrossTenantIsolation(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	owner := account.TenantID
	other := uuid.New()
	if err := st.CreateTenant(ctx, other, "devices-"+other.String()[:8]); err != nil {
		t.Fatalf("create tenant %s: %v", other, err)
	}
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: owner, DeviceID: "prod-1", Name: "Prod", OwnerBotID: bot.ID,
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://prod-1",
		Probed: true, Status: "online",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.GetDevice(ctx, other, "prod-1"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("foreign get err = %v, want ErrDeviceNotFound", err)
	}
	if list, err := st.ListDevices(ctx, other, 0); err != nil || len(list) != 0 {
		t.Fatalf("foreign list = %+v err=%v, want zero rows", list, err)
	}
	if err := st.SetDeviceProbe(ctx, other, "prod-1", "offline"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("foreign probe err = %v, want ErrDeviceNotFound", err)
	}
	// The refused probe must not have touched the owner's row.
	got, err := st.GetDevice(ctx, owner, "prod-1")
	if err != nil || got.Status != "online" || !got.Probed {
		t.Fatalf("owner row after a foreign probe = %+v err=%v, want online/probed unchanged", got, err)
	}
}

// TestDeviceSchemaAndRLS pins the integration points of the devices table,
// modelled on TestMCPAppContextSchemaAndRLS: the table exists after the ordinary
// migration, it carries ENABLE + FORCE row level security with the
// tenant_isolation policy, and it is a member of rlsTenantTables. A table
// dropped from rlsTenantTables would silently become cross-tenant readable and
// no other device test would go red.
func TestDeviceSchemaAndRLS(t *testing.T) {
	st := tenancyStore(t)
	ctx := context.Background()
	var enabled, forced bool
	if err := st.pool.QueryRow(ctx,
		`SELECT c.relrowsecurity, c.relforcerowsecurity
		   FROM pg_class c
		   JOIN pg_namespace n ON n.oid = c.relnamespace
		  WHERE n.nspname = current_schema() AND c.relname = 'devices'`).
		Scan(&enabled, &forced); err != nil {
		t.Fatalf("devices catalog row: %v", err)
	}
	if !enabled || !forced {
		t.Fatalf("devices row security: enabled=%v forced=%v, want both true", enabled, forced)
	}
	var policies int
	if err := st.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_policies WHERE schemaname = current_schema()
		    AND tablename = 'devices' AND policyname = 'tenant_isolation'`).Scan(&policies); err != nil {
		t.Fatalf("devices policies: %v", err)
	}
	if policies != 1 {
		t.Fatalf("devices tenant_isolation policies = %d, want 1", policies)
	}
	found := false
	for _, table := range rlsTenantTables {
		if table == "devices" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("devices is missing from rlsTenantTables")
	}
}
