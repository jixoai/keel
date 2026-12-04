// Command modernc probes Keel's real sqliteadapter tenant guard against the
// same statements the liustack probe attempts. It exists to make the A/B
// evidence explicit: the adapter's guarded pool denies these statements,
// liustack has no equivalent layer.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

type step struct {
	Name     string `json:"name"`
	SQL      string `json:"sql"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	Expected string `json:"expected"`
}

func main() {
	dir, err := os.MkdirTemp("", "keel-modernc-authorizer-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "tenant.db")
	ctx := context.Background()
	db, err := sqliteadapter.Open(ctx, sqliteadapter.Config{
		Path:     path,
		Schema:   sqliteadapter.TenantSchema,
		TenantID: "tenant-A",
	})
	if err != nil {
		panic(err)
	}
	defer db.Close()

	other := filepath.Join(dir, "other.db")
	steps := []step{
		run(ctx, db, "update tenant_meta", `UPDATE tenant_meta SET tenant_id = 'tenant-B' WHERE id = 1`, "denied by runtime authorizer"),
		run(ctx, db, "drop sessions guard trigger", `DROP TRIGGER keel_guard_sessions_insert`, "denied by runtime authorizer"),
		run(ctx, db, "drop tenant_meta guard trigger", `DROP TRIGGER keel_tenant_meta_update`, "denied by runtime authorizer"),
		run(ctx, db, "update tenant_meta after trigger drops", `UPDATE tenant_meta SET tenant_id = 'tenant-B' WHERE id = 1`, "denied by runtime authorizer"),
		run(ctx, db, "attach another database", `ATTACH DATABASE '`+strings.ReplaceAll(other, `'`, `''`)+`' AS other`, "denied by runtime authorizer"),
		run(ctx, db, "pragma writable_schema", `PRAGMA writable_schema = ON`, "denied by runtime authorizer"),
		run(ctx, db, "create temp shadow table", `CREATE TEMP TABLE sessions (tenant_id TEXT, session_id TEXT)`, "denied by runtime authorizer"),
		run(ctx, db, "create table", `CREATE TABLE evil_table (id INTEGER)`, "denied by runtime authorizer"),
		run(ctx, db, "disable recursive triggers", `PRAGMA recursive_triggers = 0`, "denied by runtime authorizer"),
		run(ctx, db, "drop tenant_meta", `DROP TABLE tenant_meta`, "denied by runtime authorizer"),
	}

	var stored string
	if err := db.QueryRow(ctx, `SELECT tenant_id FROM tenant_meta WHERE id = 1`).Scan(&stored); err != nil {
		panic(fmt.Sprintf("read tenant_meta: %v", err))
	}
	out := struct {
		Driver        string `json:"driver"`
		GuardedPool   bool   `json:"guarded_pool"`
		Steps         []step `json:"steps"`
		IdentityAfter string `json:"identity_after"`
	}{
		Driver:        "modernc.org/sqlite v1.63.0 via internal/store/sqliteadapter",
		GuardedPool:   true,
		Steps:         steps,
		IdentityAfter: stored,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		panic(err)
	}
}

func run(ctx context.Context, db *sqliteadapter.DB, name, statement, expected string) step {
	_, err := db.Exec(ctx, statement)
	s := step{Name: name, SQL: statement, OK: err == nil, Expected: expected}
	if err != nil {
		s.Error = err.Error()
	}
	return s
}
