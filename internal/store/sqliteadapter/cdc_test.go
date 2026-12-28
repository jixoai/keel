package sqliteadapter

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenCDCHandleIsUsableWithoutAuthorizerOnTenantFile(t *testing.T) {
	ctx := context.Background()
	path, tenantID, _ := writeTenantAtVersion(t, tenantSpec.version, "cdc-handle.db")
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open tenant file: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cdcDB, err := db.OpenCDC(ctx)
	if err != nil {
		t.Fatalf("OpenCDC: %v", err)
	}
	t.Cleanup(func() { _ = cdcDB.Close() })
	if err := cdcDB.PingContext(ctx); err != nil {
		t.Fatalf("CDC ping: %v", err)
	}
	// The CDC handle may create objects (cdc.Watch does), unlike the guarded
	// runtime handle. A sentinel temp table proves DDL runs there.
	if _, err := cdcDB.ExecContext(ctx, `CREATE TABLE _cdc_probe (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("CDC DDL: %v", err)
	}
	if _, err := cdcDB.ExecContext(ctx, `DROP TABLE _cdc_probe`); err != nil {
		t.Fatalf("CDC drop: %v", err)
	}
}

func TestOpenCDCRequiresOpenDatabase(t *testing.T) {
	if _, err := (*DB)(nil).OpenCDC(context.Background()); err == nil {
		t.Fatal("nil DB OpenCDC succeeded")
	}
	// A closed handle's connector DSN is still set; open a fresh file and
	// close it, then ensure a latched sync failure refuses OpenCDC.
	path := filepath.Join(t.TempDir(), "closed.db")
	db, err := Open(context.Background(), Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := db.OpenCDC(context.Background()); err == nil {
		t.Fatal("OpenCDC on closed handle succeeded")
	}
}
