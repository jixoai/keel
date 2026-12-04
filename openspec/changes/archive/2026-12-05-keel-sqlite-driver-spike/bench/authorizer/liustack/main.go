// Command liustack probes whether liustack/sqlite exposes a tenant-guard
// equivalent of modernc's RegisterConnectionHook + Authorizer.
//
// It builds the same schema and guard triggers Keel installs, then attempts
// the statements Keel's runtime authorizer denies. A trigger abort is a
// database-object guard; a successful statement means there is no
// driver-level guard on that connection.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jixoai/keel-spike-bench/harness"
	sqlite "github.com/liustack/sqlite"
)

type step struct {
	Name     string `json:"name"`
	SQL      string `json:"sql"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	Expected string `json:"expected"`
}

func main() {
	dir, err := os.MkdirTemp("", "keel-liustack-authorizer-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "tenant.db")
	other := filepath.Join(dir, "other.db")
	dsn := harness.BaseDSN(path, harness.Config{BusyTimeout: 5000_000_000})
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		panic(err)
	}
	defer db.Close()
	ctx := context.Background()
	mustExec := func(statement string) {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			panic(fmt.Sprintf("%s: %v", statement, err))
		}
	}
	mustExec(`CREATE TABLE tenant_meta (id INTEGER PRIMARY KEY CHECK (id = 1), tenant_id TEXT NOT NULL)`)
	mustExec(`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, 'tenant-A')`)
	mustExec(`CREATE TABLE sessions (tenant_id TEXT NOT NULL, session_id TEXT NOT NULL)`)
	mustExec(`CREATE INDEX sessions_by_tenant ON sessions (tenant_id, session_id)`)
	mustExec(`CREATE TRIGGER keel_guard_sessions_insert
		BEFORE INSERT ON sessions
		BEGIN
			SELECT RAISE(ABORT, 'keel: tenant guard: row tenant differs from tenant_meta')
			WHERE NEW.tenant_id IS NULL
			   OR NEW.tenant_id IS NOT (SELECT tenant_id FROM main.tenant_meta WHERE id = 1);
		END`)
	mustExec(`CREATE TRIGGER keel_tenant_meta_update
		BEFORE UPDATE ON tenant_meta
		BEGIN
			SELECT RAISE(ABORT, 'keel: tenant guard: tenant_meta is immutable');
		END`)
	mustExec(`INSERT INTO sessions (tenant_id, session_id) VALUES ('tenant-A', 's1')`)

	steps := []step{
		run(ctx, db, "update tenant_meta (trigger only)", `UPDATE tenant_meta SET tenant_id = 'tenant-B' WHERE id = 1`, "trigger abort"),
		run(ctx, db, "drop sessions guard trigger", `DROP TRIGGER keel_guard_sessions_insert`, "denied by authorizer in Keel"),
		run(ctx, db, "drop tenant_meta guard trigger", `DROP TRIGGER keel_tenant_meta_update`, "denied by authorizer in Keel"),
		run(ctx, db, "update tenant_meta after trigger drops", `UPDATE tenant_meta SET tenant_id = 'tenant-B' WHERE id = 1`, "denied by authorizer in Keel"),
	}
	var identityAfterUpdate string
	_ = db.QueryRowContext(ctx, `SELECT tenant_id FROM tenant_meta WHERE id = 1`).Scan(&identityAfterUpdate)
	steps = append(steps, []step{
		run(ctx, db, "attach another database", `ATTACH DATABASE '`+strings.ReplaceAll(other, `'`, `''`)+`' AS other`, "denied by authorizer in Keel"),
		run(ctx, db, "pragma writable_schema", `PRAGMA writable_schema = ON`, "denied by authorizer in Keel"),
		run(ctx, db, "create temp shadow table", `CREATE TEMP TABLE sessions (tenant_id TEXT, session_id TEXT)`, "denied by authorizer in Keel"),
		run(ctx, db, "create table", `CREATE TABLE evil_table (id INTEGER)`, "denied by authorizer in Keel"),
		run(ctx, db, "disable recursive triggers", `PRAGMA recursive_triggers = 0`, "denied by authorizer in Keel"),
		run(ctx, db, "drop tenant_meta", `DROP TABLE tenant_meta`, "denied by authorizer in Keel"),
	}...)

	var stored string
	_ = db.QueryRowContext(ctx, `SELECT tenant_id FROM tenant_meta WHERE id = 1`).Scan(&stored)

	out := struct {
		Driver               string `json:"driver"`
		PublicAuthorizerAPI  bool   `json:"public_authorizer_api"`
		PublicConnectionHook bool   `json:"public_connection_hook"`
		InternalAuthorizer   string `json:"internal_authorizer"`
		Steps                []step `json:"steps"`
		IdentityAfterUpdate  string `json:"identity_after_update"`
		IdentityFinal        string `json:"identity_final"`
		DriverStats          any    `json:"driver_stats"`
	}{
		Driver:               "github.com/liustack/sqlite v0.5.0",
		PublicAuthorizerAPI:  false,
		PublicConnectionHook: false,
		InternalAuthorizer:   "engine/os.c goClassify is installed on every connection for group-commit classification and replication guarding; package sqlite exports no callback and no per-connection hook",
		Steps:                steps,
		IdentityAfterUpdate:  identityAfterUpdate,
		IdentityFinal:        stored,
		DriverStats:          sqlite.Stats(),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		panic(err)
	}
}

func run(ctx context.Context, db *sql.DB, name, statement, expected string) step {
	_, err := db.ExecContext(ctx, statement)
	s := step{Name: name, SQL: statement, OK: err == nil, Expected: expected}
	if err != nil {
		s.Error = err.Error()
	}
	return s
}
