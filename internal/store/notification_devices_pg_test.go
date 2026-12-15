package store

// PostgreSQL wrappers for the notification device store exercises (change
// keel-notify-devices, #349 stage 1). They run only when KEEL_TEST_DSN names a
// database, like the rest of the store's PG suite. The shared body lives in
// notification_devices_test.go so both dialects answer the same contract.

import (
	"context"
	"testing"
)

func TestPGNotificationDeviceUpsertBranches(t *testing.T) {
	st := readyTestStore(t)
	exerciseNotificationDeviceUpsertBranches(t, st)
}

func TestPGNotificationDeviceListPagination(t *testing.T) {
	st := readyTestStore(t)
	exerciseNotificationDeviceListPagination(t, st)
}

func TestPGNotificationDeviceDisableIdempotence(t *testing.T) {
	st := readyTestStore(t)
	exerciseNotificationDeviceDisableIdempotence(t, st)
}

func TestPGNotificationDeviceTouchThrottle(t *testing.T) {
	st := readyTestStore(t)
	exerciseNotificationDeviceTouchThrottle(t, st)
}

func TestPGNotificationDeviceConcurrentUpsert(t *testing.T) {
	st := readyTestStore(t)
	exerciseNotificationDeviceConcurrentUpsert(t, st)
}

func TestPGNotificationDeviceActiveAndGone(t *testing.T) {
	st := readyTestStore(t)
	exerciseNotificationDeviceActiveAndGone(t, st)
}

// TestPGNotificationDeviceSchemaAndRLS pins the integration points of the
// table: the ordinary migration creates it, it carries ENABLE + FORCE row level
// security with the tenant_isolation policy, and it is registered in
// rlsTenantTables. A table dropped from that list would silently become
// cross-tenant readable and no other device test would go red.
func TestPGNotificationDeviceSchemaAndRLS(t *testing.T) {
	st := tenancyStore(t)
	ctx := context.Background()
	var exists bool
	if err := st.pool.QueryRow(ctx,
		`SELECT to_regclass('notification_devices') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatalf("notification_devices catalog row: %v", err)
	}
	if !exists {
		t.Fatal("notification_devices table missing after migrate")
	}
	var enabled, forced bool
	if err := st.pool.QueryRow(ctx,
		`SELECT c.relrowsecurity, c.relforcerowsecurity
		   FROM pg_class c
		   JOIN pg_namespace n ON n.oid = c.relnamespace
		  WHERE n.nspname = current_schema() AND c.relname = 'notification_devices'`).
		Scan(&enabled, &forced); err != nil {
		t.Fatalf("notification_devices row security: %v", err)
	}
	if !enabled || !forced {
		t.Fatalf("notification_devices row security: enabled=%v forced=%v, want both true", enabled, forced)
	}
	var policies int
	if err := st.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_policies WHERE schemaname = current_schema()
		    AND tablename = 'notification_devices' AND policyname = 'tenant_isolation'`).Scan(&policies); err != nil {
		t.Fatalf("notification_devices policies: %v", err)
	}
	if policies != 1 {
		t.Fatalf("notification_devices tenant_isolation policies = %d, want 1", policies)
	}
}
