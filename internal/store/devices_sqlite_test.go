package store

// SQLite coverage for the device store surface (change keel-work-ia slice C;
// issue #195 Q1): create, read by id, list, duplicate address refusal,
// probe-fact updates, tenant isolation and the root-address contract.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestSQLiteDeviceCreateGetListAndProbe(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "devices.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	created, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-1", Name: "  生产机  ",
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
		t.Fatalf("created = %+v, want probed=true online", created)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not read back: %+v", created)
	}
	if created.RootAddress != "device://prod-1" {
		t.Fatalf("rootAddress = %q", created.RootAddress)
	}

	got, err := st.GetDevice(ctx, tenant, "prod-1")
	if err != nil || got.SSHAddress != "ssh://deploy@10.0.4.21:22" {
		t.Fatalf("get = %+v err=%v", got, err)
	}

	// A skipped probe is stored as the deliberate unverified state.
	skipped, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "staging", Name: "Staging",
		SSHAddress: "ssh://deploy@10.0.4.31:22", RootAddress: "device://staging",
		Probed: false, Status: "unverified",
	})
	if err != nil {
		t.Fatal(err)
	}
	if skipped.Probed || skipped.Status != "unverified" {
		t.Fatalf("skipped row = %+v, want probed=false unverified", skipped)
	}

	// A second name that slugs to the same device id would claim the same
	// `device://<id>` address even though the SSH target differs. That is a
	// distinct conflict from a duplicate address, and it must not arrive as a
	// raw primary-key error.
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-1", Name: "Prod One",
		SSHAddress: "ssh://deploy@10.0.4.25:22", RootAddress: "device://prod-1",
	}); !errors.Is(err, ErrDeviceIDExists) {
		t.Fatalf("duplicate device id err = %v, want ErrDeviceIDExists", err)
	}

	// The duplicate address is a product answer, not a raw constraint error.
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-2", Name: "Prod two",
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://prod-2",
	}); !errors.Is(err, ErrDeviceExists) {
		t.Fatalf("duplicate address err = %v, want ErrDeviceExists", err)
	}

	list, err := st.ListDevices(ctx, tenant, 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %d err=%v", len(list), err)
	}

	// An explicit probe rewrites the recorded fact without touching admission.
	if err := st.SetDeviceProbe(ctx, tenant, "staging", "online"); err != nil {
		t.Fatal(err)
	}
	after, err := st.GetDevice(ctx, tenant, "staging")
	if err != nil || !after.Probed || after.Status != "online" {
		t.Fatalf("after probe = %+v err=%v", after, err)
	}
	if err := st.SetDeviceProbe(ctx, tenant, "missing-device", "online"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("probe on a missing device err = %v", err)
	}

	// Another tenant sees nothing, even by id.
	otherTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, otherTenant, "other-"+otherTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	if _, err := st.GetDevice(ctx, otherTenant, "prod-1"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("foreign get err = %v", err)
	}
	if list, err := st.ListDevices(ctx, otherTenant, 0); err != nil || len(list) != 0 {
		t.Fatalf("foreign list = %+v err=%v", list, err)
	}
}

// TestSQLiteDeviceRefusesAnInconsistentRootAddress pins the CHECK that keeps
// `device://<id>` tied to the id: a device whose root address names another
// device is not a row with a typo, it is two identities in one.
func TestSQLiteDeviceRefusesAnInconsistentRootAddress(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "devices-root.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	_, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-1", Name: "Prod",
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://other",
		Status: "online",
	})
	if err == nil {
		t.Fatal("store accepted a root address that does not match the device id")
	}
}

// TestSQLiteDeviceRefusesAnUnknownStatus pins the status vocabulary as data,
// not as a comment: only the three product states are storable.
func TestSQLiteDeviceRefusesAnUnknownStatus(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "devices-status.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	_, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod-1", Name: "Prod",
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://prod-1",
		Status: "probing",
	})
	if err == nil {
		t.Fatal("store accepted an undefined device status")
	}
	if err := st.SetDeviceProbe(ctx, tenant, "prod-1", "probing"); err == nil {
		t.Fatal("SetDeviceProbe accepted an undefined status")
	}
}
