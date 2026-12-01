//go:build sqlite

package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLitePluginInventoryAndAuditSurviveRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	open := func() *Store {
		st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		return st
	}
	st := open()
	tenant := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	record := PluginRecord{
		TenantID:    tenant,
		ID:          "vendor.metadata",
		Version:     "1.0.0",
		Kind:        "webview",
		State:       PluginStateInstalled,
		Bundled:     false,
		Source:      json.RawMessage(`{"type":"local"}`),
		Manifest:    json.RawMessage(`{"metadata":{"lens.fde2e.com/apps":[{"id":"geo"}]}}`),
		ContentHash: "abc123",
		Path:        "/tmp/plugins/vendor.metadata",
		Diagnostics: []string{"one"},
		InstalledAt: now,
		UpdatedAt:   now,
	}
	if err := st.UpsertPlugin(ctx, record); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, found, err := st.GetPlugin(ctx, tenant, "vendor.metadata")
	if err != nil || !found {
		t.Fatalf("get = %+v found=%v err=%v", got, found, err)
	}
	if got.TenantID != tenant || got.Version != "1.0.0" || got.ContentHash != "abc123" || !got.InstalledAt.Equal(now) {
		t.Fatalf("record = %+v", got)
	}
	if string(got.Manifest) != string(record.Manifest) || len(got.Diagnostics) != 1 {
		t.Fatalf("json/diagnostics = %s / %v", got.Manifest, got.Diagnostics)
	}
	list, err := st.ListPlugins(ctx, tenant)
	if err != nil || len(list) != 1 || list[0].ID != "vendor.metadata" {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if other, err := st.ListPlugins(ctx, uuid.New()); err != nil || len(other) != 0 {
		t.Fatalf("other tenant list = %+v err=%v", other, err)
	}
	first, err := st.AppendPluginAudit(ctx, PluginAuditEntry{
		TenantID: tenant, Actor: "tester", PluginID: "vendor.metadata",
		Version: "1.0.0", Action: PluginActionInstall, Result: PluginResultOK,
		Detail: json.RawMessage(`{"hash":"abc123"}`),
	})
	if err != nil || first.AuditID == 0 {
		t.Fatalf("audit = %+v err=%v", first, err)
	}
	second, err := st.AppendPluginAudit(ctx, PluginAuditEntry{
		TenantID: tenant, Actor: "tester", PluginID: "vendor.metadata",
		Version: "1.0.0", Action: PluginActionEnable, Result: PluginResultOK,
	})
	if err != nil || second.AuditID <= first.AuditID {
		t.Fatalf("second audit = %+v err=%v (first %d)", second, err, first.AuditID)
	}
	audit, err := st.ListPluginAudit(ctx, tenant, "vendor.metadata", first.AuditID, 10)
	if err != nil || len(audit) != 1 || audit[0].Action != PluginActionEnable || audit[0].Actor != "tester" {
		t.Fatalf("audit page = %+v err=%v", audit, err)
	}

	st.Close()
	st = open()
	defer st.Close()
	got, found, err = st.GetPlugin(ctx, tenant, "vendor.metadata")
	if err != nil || !found || got.State != PluginStateInstalled || got.Path != record.Path {
		t.Fatalf("after restart = %+v found=%v err=%v", got, found, err)
	}
	audit, err = st.ListPluginAudit(ctx, tenant, "", 0, 10)
	if err != nil || len(audit) != 2 {
		t.Fatalf("audit after restart = %+v err=%v", audit, err)
	}
	deleted, err := st.DeletePlugin(ctx, tenant, "vendor.metadata")
	if err != nil || !deleted {
		t.Fatalf("delete = %v err=%v", deleted, err)
	}
	if _, found, err := st.GetPlugin(ctx, tenant, "vendor.metadata"); err != nil || found {
		t.Fatalf("get after delete found=%v err=%v", found, err)
	}
}
