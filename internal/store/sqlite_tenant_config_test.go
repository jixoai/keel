//go:build sqlite

package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// TestSQLiteTenantConfigDocument pins the control-file tenant document: the
// board switch gate and the settings surfaces read/write the same JSON
// document and revision PostgreSQL stores. A restart keeps both.
func TestSQLiteTenantConfigDocument(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "config.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	tenant, _ := mustCreateSQLiteScope(t, st)

	initial, err := st.GetTenantConfig(ctx, tenant)
	if err != nil {
		t.Fatalf("get default config: %v", err)
	}
	if string(initial.Config) != "{}" || initial.Revision != 1 {
		t.Fatalf("default config = %+v, want {} at revision 1", initial)
	}
	document := json.RawMessage(`{"board":{"enabled":true}}`)
	revision, err := st.SetTenantConfig(ctx, tenant, document)
	if err != nil || revision != 2 {
		t.Fatalf("set config = rev %d err=%v, want rev 2", revision, err)
	}
	got, err := st.GetTenantConfig(ctx, tenant)
	if err != nil || string(got.Config) != string(document) || got.Revision != 2 {
		t.Fatalf("config after write = %+v err=%v", got, err)
	}
	if current, err := st.GetTenantRevision(ctx, tenant); err != nil || current != 2 {
		t.Fatalf("revision = %d err=%v, want 2", current, err)
	}
	if _, err := st.GetTenantConfig(ctx, uuid.New()); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("missing tenant config = %v, want ErrNoTenant", err)
	}

	// Restart durability: the control file keeps the document.
	st.Close()
	if err := st.CloseError(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(reopened.Close)
	got, err = reopened.GetTenantConfig(ctx, tenant)
	if err != nil || string(got.Config) != string(document) || got.Revision != 2 {
		t.Fatalf("config after restart = %+v err=%v", got, err)
	}
}
