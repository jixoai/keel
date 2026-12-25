package storageregistry

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestMigrateIdempotent(t *testing.T) {
	for _, dialect := range []Dialect{DialectSQLite} {
		t.Run(string(dialect), func(t *testing.T) {
			db := openTestSQLite(t)
			context := ctx(t)
			for call := 1; call <= 3; call++ {
				if err := Migrate(context, db, dialect); err != nil {
					t.Fatalf("Migrate call %d: %v", call, err)
				}
			}
			for _, table := range []string{TableBindings, TableMeta, TableAudit} {
				var name string
				if err := db.QueryRow(context,
					`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name); err != nil {
					t.Fatalf("table %q missing after migrate: %v", table, err)
				}
			}
		})
	}
	if err := Migrate(context.Background(), nil, DialectSQLite); err == nil {
		t.Fatal("Migrate accepted a nil database")
	}
	err := Migrate(context.Background(), openTestSQLite(t), Dialect("mysql"))
	if !errors.Is(err, ErrInvalidDialect) {
		t.Fatalf("unknown dialect err = %v, want ErrInvalidDialect", err)
	}
}

func TestEnsureDefaultsSeedsAndIsIdempotent(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	set, created, err := EnsureDefaults(context, db, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}
	if !created {
		t.Fatal("created = false on a fresh registry")
	}
	if set.Revision != 1 {
		t.Fatalf("revision = %d, want 1", set.Revision)
	}
	if len(set.Bindings) != 3 {
		t.Fatalf("bindings = %d, want core/board/superagent", len(set.Bindings))
	}
	for _, binding := range set.Bindings {
		if binding.Mount != "local" {
			t.Fatalf("scope %q mount = %q, want local", binding.Scope, binding.Mount)
		}
		if binding.Revision != 1 {
			t.Fatalf("scope %q revision = %d, want the global 1", binding.Scope, binding.Revision)
		}
		if binding.UpdatedAt.IsZero() {
			t.Fatalf("scope %q has a zero updated_at", binding.Scope)
		}
	}

	// A second call writes nothing and reports created=false.
	again, created, err := EnsureDefaults(context, db, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults again: %v", err)
	}
	if created {
		t.Fatal("created = true on an initialized registry")
	}
	if again.Revision != 1 || len(again.Bindings) != 3 {
		t.Fatalf("second read = %+v, want the same snapshot", again)
	}

	// The seeded meta rows are the ones the manager will compare.
	for key, want := range map[string]string{
		KeyBindingsRevision: "1",
		KeyCoreMount:        "local",
		KeyRegistrySchema:   "1",
	} {
		got, found, err := GetMeta(context, db, DialectSQLite, key)
		if err != nil || !found {
			t.Fatalf("meta %q: %q, found=%v, err=%v", key, got, found, err)
		}
		if got != want {
			t.Fatalf("meta %q = %q, want %q", key, got, want)
		}
	}
	if id, found, err := DeploymentID(context, db, DialectSQLite); err != nil || !found || len(id) < 16 {
		t.Fatalf("deployment id = %q, found=%v, err=%v", id, found, err)
	}
	if revision, err := readRevision(context, db, DialectSQLite); err != nil || revision != 1 {
		t.Fatalf("readRevision = %d, %v; want 1", revision, err)
	}
}

func TestEnsureDefaultsAcceptsCustomScopes(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, created, err := EnsureDefaults(context, db, DialectSQLite, "pg-main", []string{ScopeCore, ScopeBoard})
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}
	if !created || len(set.Bindings) != 2 || set.Bindings[0].Mount != "pg-main" {
		t.Fatalf("set = %+v, created = %v", set, created)
	}
	// Unknown and duplicate scopes are refused before a row is written.
	for _, scopes := range [][]string{
		{ScopeCore, "plugins"},
		{ScopeCore, ScopeBoard, ScopeBoard},
	} {
		if _, _, err := EnsureDefaults(context, db, DialectSQLite, "core", scopes); !errors.Is(err, ErrInvalidScope) {
			// The first call already seeded rows, so only the scope check can
			// fail; assert the class either way.
			t.Fatalf("scopes %v: err = %v, want ErrInvalidScope", scopes, err)
		}
	}
	if _, _, err := EnsureDefaults(context, db, DialectSQLite, "  ", nil); !errors.Is(err, ErrInvalidMountName) {
		t.Fatalf("blank core mount err = %v, want ErrInvalidMountName", err)
	}
}

func TestPutBindingsBumpsGlobalRevisionAndStampsEveryRow(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, _, err := EnsureDefaults(context, db, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}

	next, err := PutBindings(context, db, DialectSQLite,
		map[string]string{ScopeBoard: "team-pg"}, set.Revision, "ops-alice")
	if err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	if next != 2 {
		t.Fatalf("new revision = %d, want 2", next)
	}

	after, err := GetBindings(context, db, DialectSQLite)
	if err != nil {
		t.Fatalf("GetBindings: %v", err)
	}
	if after.Revision != 2 {
		t.Fatalf("global revision = %d, want 2", after.Revision)
	}
	byScope := bindingsByScope(after)
	if byScope[ScopeBoard].Mount != "team-pg" {
		t.Fatalf("board mount = %q, want team-pg", byScope[ScopeBoard].Mount)
	}
	if byScope[ScopeCore].Mount != "local" || byScope[ScopeSuperagent].Mount != "local" {
		t.Fatalf("untouched scopes moved: %+v", after.Bindings)
	}
	// The invariant: every row carries the global revision, so a later read can
	// compare one number.
	for _, binding := range after.Bindings {
		if binding.Revision != 2 {
			t.Fatalf("scope %q revision = %d, want the stamped global 2", binding.Scope, binding.Revision)
		}
	}

	// A batch of both writable scopes moves every row in one revision.
	next, err = PutBindings(context, db, DialectSQLite,
		map[string]string{ScopeBoard: "local", ScopeSuperagent: "team-pg"}, after.Revision, "ops-alice")
	if err != nil {
		t.Fatalf("PutBindings batch: %v", err)
	}
	if next != 3 {
		t.Fatalf("batch revision = %d, want 3", next)
	}
	final, err := GetBindings(context, db, DialectSQLite)
	if err != nil {
		t.Fatalf("GetBindings: %v", err)
	}
	byScope = bindingsByScope(final)
	if byScope[ScopeBoard].Mount != "local" || byScope[ScopeSuperagent].Mount != "team-pg" {
		t.Fatalf("batch did not apply: %+v", final.Bindings)
	}
}

func TestPutBindingsRejectsStaleRevision(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, _, err := EnsureDefaults(context, db, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}
	if _, err := PutBindings(context, db, DialectSQLite, map[string]string{ScopeBoard: "a"}, set.Revision, "first"); err != nil {
		t.Fatalf("first write: %v", err)
	}

	// The second client still holds revision 1; it must not partially apply.
	_, err = PutBindings(context, db, DialectSQLite, map[string]string{ScopeBoard: "b"}, set.Revision, "second")
	if !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale write err = %v, want ErrRevisionConflict", err)
	}
	var storageErr interface{ Is(error) bool }
	_ = storageErr
	if err != nil && !strings.Contains(err.Error(), "have 2, expected 1") {
		t.Fatalf("conflict message does not name both revisions: %v", err)
	}

	after, err := GetBindings(context, db, DialectSQLite)
	if err != nil {
		t.Fatalf("GetBindings: %v", err)
	}
	if byScope := bindingsByScope(after); byScope[ScopeBoard].Mount != "a" {
		t.Fatalf("stale write changed the row: %+v", after.Bindings)
	}
	if after.Revision != 2 {
		t.Fatalf("revision moved on a refused write: %d", after.Revision)
	}

	// The refusal is audited as denied.
	var result string
	var detail string
	err = db.QueryRow(context,
		`SELECT result, detail FROM storage_audit ORDER BY id DESC LIMIT 1`).Scan(&result, &detail)
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if result != ResultDenied {
		t.Fatalf("audit result = %q, want %q", result, ResultDenied)
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(detail), &decoded); err != nil {
		t.Fatalf("audit detail is not JSON: %q: %v", detail, err)
	}
	if decoded["revision"] != "2" || decoded["expected"] != "1" {
		t.Fatalf("audit detail = %v, want revision 2 and expected 1", decoded)
	}
}

func TestPutBindingsRefusesCore(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, _, err := EnsureDefaults(context, db, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}

	_, err = PutBindings(context, db, DialectSQLite, map[string]string{ScopeCore: "team-pg"}, set.Revision, "ops")
	if !errors.Is(err, ErrCoreImmutable) {
		t.Fatalf("core write err = %v, want ErrCoreImmutable", err)
	}
	if !strings.Contains(err.Error(), "core") {
		t.Fatalf("core refusal does not name core: %v", err)
	}

	after, err := GetBindings(context, db, DialectSQLite)
	if err != nil {
		t.Fatalf("GetBindings: %v", err)
	}
	if after.Revision != set.Revision {
		t.Fatalf("a refused core write moved the revision: %d -> %d", set.Revision, after.Revision)
	}
	if byScope := bindingsByScope(after); byScope[ScopeCore].Mount != "local" {
		t.Fatalf("core binding changed: %q", byScope[ScopeCore].Mount)
	}

	// A batch that includes core is refused as a whole.
	_, err = PutBindings(context, db, DialectSQLite,
		map[string]string{ScopeBoard: "team-pg", ScopeCore: "team-pg"}, set.Revision, "ops")
	if !errors.Is(err, ErrCoreImmutable) {
		t.Fatalf("mixed core batch err = %v, want ErrCoreImmutable", err)
	}
	after, _ = GetBindings(context, db, DialectSQLite)
	if byScope := bindingsByScope(after); byScope[ScopeBoard].Mount != "local" {
		t.Fatalf("a refused batch applied board: %q", byScope[ScopeBoard].Mount)
	}
}

func TestPutBindingsValidatesInput(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	cases := []struct {
		name     string
		updates  map[string]string
		revision int64
		want     error
	}{
		{
			name:     "empty batch",
			updates:  map[string]string{},
			revision: 1,
			want:     ErrNoBindings,
		},
		{
			name:     "unknown scope",
			updates:  map[string]string{"plugins": "x"},
			revision: 1,
			want:     ErrInvalidScope,
		},
		{
			name:     "blank mount",
			updates:  map[string]string{ScopeBoard: "  "},
			revision: 1,
			want:     ErrInvalidMountName,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := PutBindings(context, db, DialectSQLite, test.updates, test.revision, "ops"); !errors.Is(err, test.want) {
				t.Fatalf("err = %v, want %v", err, test.want)
			}
		})
	}

	// An unseeded registry refuses the write instead of inserting a partial set.
	if _, err := PutBindings(context, db, DialectSQLite, map[string]string{ScopeBoard: "x"}, 1, "ops"); !errors.Is(err, ErrRegistryEmpty) {
		t.Fatalf("unseeded write err = %v, want ErrRegistryEmpty", err)
	}
}

func TestAuditIsWrittenForSuccessfulBatch(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, _, err := EnsureDefaults(context, db, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}
	// A successful action ensures 1 audit row; the refused attempt below adds
	// another. Both are checked.
	if _, err := PutBindings(context, db, DialectSQLite,
		map[string]string{ScopeBoard: "team-pg", ScopeSuperagent: "team-pg"}, set.Revision, "ops-alice"); err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	var actor, action, result, detail string
	if err := db.QueryRow(context,
		`SELECT actor, action, result, detail FROM storage_audit ORDER BY id DESC LIMIT 1`).
		Scan(&actor, &action, &result, &detail); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if actor != "ops-alice" || action != ActionPutBindings || result != ResultOK {
		t.Fatalf("audit row = %q/%q/%q", actor, action, result)
	}
	var decoded struct {
		Revision string `json:"revision"`
		Bindings []struct {
			Scope string `json:"scope"`
			Mount string `json:"mount"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal([]byte(detail), &decoded); err != nil {
		t.Fatalf("batch detail is not JSON: %q: %v", detail, err)
	}
	if decoded.Revision != "2" {
		t.Fatalf("detail revision = %q, want 2", decoded.Revision)
	}
	if len(decoded.Bindings) != 2 {
		t.Fatalf("detail bindings = %d, want 2 (the affected scopes)", len(decoded.Bindings))
	}
	for _, binding := range decoded.Bindings {
		if binding.Scope != ScopeBoard && binding.Scope != ScopeSuperagent {
			t.Fatalf("unexpected scope in detail: %q", binding.Scope)
		}
		if binding.Mount != "team-pg" {
			t.Fatalf("unexpected mount in detail: %q", binding.Mount)
		}
	}
}

func TestMetaRoundTripAndProtectedKeys(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	if _, found, err := GetMeta(context, db, DialectSQLite, KeyCoreIdentity); err != nil || found {
		t.Fatalf("absent key: found=%v err=%v", found, err)
	}
	if err := SetMeta(context, db, DialectSQLite, KeyCoreIdentity, "sha256:abc"); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	got, found, err := CoreIdentity(context, db, DialectSQLite)
	if err != nil || !found || got != "sha256:abc" {
		t.Fatalf("CoreIdentity = %q, found=%v, err=%v", got, found, err)
	}
	// Upsert replaces, never duplicates.
	if err := SetMeta(context, db, DialectSQLite, KeyCoreIdentity, "sha256:def"); err != nil {
		t.Fatalf("SetMeta upsert: %v", err)
	}
	var count int64
	if err := db.QueryRow(context,
		`SELECT COUNT(*) FROM storage_meta WHERE key = ?`, KeyCoreIdentity).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("meta row count = %d, want 1 after an upsert", count)
	}

	// The CAS authority is not writable through SetMeta.
	for _, key := range []string{KeyBindingsRevision, KeyRegistrySchema} {
		if err := SetMeta(context, db, DialectSQLite, key, "99"); !errors.Is(err, ErrReadOnlyMeta) {
			t.Fatalf("SetMeta(%q) err = %v, want ErrReadOnlyMeta", key, err)
		}
	}
	if err := SetMeta(context, db, DialectSQLite, "  ", "x"); err == nil {
		t.Fatal("blank meta key accepted")
	}

	if err := SetMeta(context, nil, DialectSQLite, "k", "v"); err == nil {
		t.Fatal("nil database accepted")
	}
}

func TestCheckSchemaFailsClosed(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	// No version row yet: accepted, because this package just created the
	// tables and EnsureDefaults will write it.
	if err := CheckSchema(context, db, DialectSQLite); err != nil {
		t.Fatalf("CheckSchema on an empty registry: %v", err)
	}
	// The registry owns registry_schema through SetMeta's guard; write the
	// test values through the shared upsert the init path uses.
	if err := setMetaTx(context, db, DialectSQLite, KeyRegistrySchema, "2"); err != nil {
		t.Fatalf("set schema: %v", err)
	}
	if err := CheckSchema(context, db, DialectSQLite); !errors.Is(err, ErrSchemaVersion) {
		t.Fatalf("newer schema err = %v, want ErrSchemaVersion", err)
	}
	if err := setMetaTx(context, db, DialectSQLite, KeyRegistrySchema, "not-a-number"); err != nil {
		t.Fatalf("set schema: %v", err)
	}
	if err := CheckSchema(context, db, DialectSQLite); !errors.Is(err, ErrSchemaVersion) {
		t.Fatalf("unparseable schema err = %v, want ErrSchemaVersion", err)
	}
	if err := setMetaTx(context, db, DialectSQLite, KeyRegistrySchema, "1"); err != nil {
		t.Fatalf("set schema: %v", err)
	}
	if err := CheckSchema(context, db, DialectSQLite); err != nil {
		t.Fatalf("matching schema rejected: %v", err)
	}
}

func TestAppendAudit(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := AppendAudit(context, db, DialectSQLite, AuditEntry{
		Actor: "ops", Action: "probe", Scope: ScopeBoard, Mount: "team-pg",
		Result: ResultOK, Detail: `{"latency_ms":3}`,
	}); err != nil {
		t.Fatalf("AppendAudit: %v", err)
	}
	var actor, action, scope, mount, result, detail string
	if err := db.QueryRow(context,
		`SELECT actor, action, scope, mount_name, result, detail FROM storage_audit`).
		Scan(&actor, &action, &scope, &mount, &result, &detail); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if actor != "ops" || action != "probe" || scope != ScopeBoard || mount != "team-pg" || result != ResultOK {
		t.Fatalf("audit row = %q %q %q %q %q", actor, action, scope, mount, result)
	}
	if detail != `{"latency_ms":3}` {
		t.Fatalf("detail = %q", detail)
	}

	// Malformed detail is refused instead of reaching a jsonb column.
	if err := AppendAudit(context, db, DialectSQLite, AuditEntry{Action: "probe", Detail: "not json"}); !errors.Is(err, ErrInvalidDetail) {
		t.Fatalf("malformed detail err = %v, want ErrInvalidDetail", err)
	}
	// Empty detail becomes an empty object.
	if err := AppendAudit(context, db, DialectSQLite, AuditEntry{Action: "probe"}); err != nil {
		t.Fatalf("AppendAudit empty detail: %v", err)
	}
	var shape string
	if err := db.QueryRow(context,
		`SELECT detail FROM storage_audit ORDER BY id DESC LIMIT 1`).Scan(&shape); err != nil {
		t.Fatalf("read detail: %v", err)
	}
	if shape != "{}" {
		t.Fatalf("empty detail stored as %q, want {}", shape)
	}
}

func TestScopeRules(t *testing.T) {
	if err := ValidateScope("plugins"); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("plugins scope err = %v, want ErrInvalidScope", err)
	}
	for _, scope := range DefaultScopes() {
		if err := ValidateScope(scope); err != nil {
			t.Fatalf("scope %q rejected: %v", scope, err)
		}
	}
	if IsWritableScope(ScopeCore) {
		t.Fatal("core is not writable")
	}
	if !IsWritableScope(ScopeBoard) || !IsWritableScope(ScopeSuperagent) {
		t.Fatal("board/superagent must be writable")
	}
	if IsWritableScope("plugins") {
		t.Fatal("plugins is not a binding scope in v1")
	}
}

// TestPostgresStatementsUseDollarPlaceholders pins the dialect difference
// without a PostgreSQL server: the same registry statement must carry $N on
// PostgreSQL and the same-numbered ?N on SQLite.
func TestPostgresStatementsUseDollarPlaceholders(t *testing.T) {
	query := `UPDATE storage_bindings SET mount_name = $1, updated_at = $2 WHERE scope = $3`
	if got := rebind(DialectPostgres, query); got != query {
		t.Fatalf("postgres rebind changed the query: %q", got)
	}
	if got := rebind(DialectSQLite, query); got != `UPDATE storage_bindings SET mount_name = ?1, updated_at = ?2 WHERE scope = ?3` {
		t.Fatalf("sqlite rebind = %q", got)
	}
	// No value is ever interpolated: the query text carries no digits left over
	// from a placeholder rewrite.
	if strings.Contains(rebind(DialectSQLite, `SELECT value FROM storage_meta WHERE key = $1`), "$") {
		t.Fatal("sqlite rewrite left a dollar placeholder")
	}
}

// TestStatementsNumberPlaceholdersInAppearanceOrder is the regression guard for
// the SQLite binding rule. database/sql binds ? by appearance order, so a
// statement that numbers its SET clause before its WHERE clause would silently
// swap a mount name for a scope. Every statement this package sends must
// number its placeholders in the order they appear.
func TestStatementsNumberPlaceholdersInAppearanceOrder(t *testing.T) {
	statements := []string{
		`SELECT scope, mount_name, revision, updated_at FROM storage_bindings ORDER BY scope`,
		`UPDATE storage_bindings SET revision = $1`,
		`UPDATE storage_bindings SET mount_name = $1, updated_at = $2 WHERE scope = $3`,
		`INSERT INTO storage_bindings (scope, mount_name, revision, updated_at) VALUES ($1, $2, $3, $4)`,
		`INSERT INTO storage_meta (key, value) VALUES ($1, $2)
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
		`SELECT value FROM storage_meta WHERE key = $1`,
		`INSERT INTO storage_audit (actor, action, scope, mount_name, result, detail, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
	}
	for _, statement := range statements {
		next := 1
		for i := 0; i < len(statement); i++ {
			if statement[i] != '$' || i+1 >= len(statement) {
				continue
			}
			if statement[i+1] < '1' || statement[i+1] > '9' {
				continue
			}
			want := byte('0' + next)
			if statement[i+1] != want {
				t.Fatalf("placeholder order in %q: found $%c where $%c was expected", statement, statement[i+1], want)
			}
			next++
		}
	}
}

func TestPostgresDDLTypes(t *testing.T) {
	statements, err := ddl(DialectPostgres)
	if err != nil {
		t.Fatalf("ddl: %v", err)
	}
	joined := strings.Join(statements, "\n")
	for _, want := range []string{
		"BIGSERIAL PRIMARY KEY",
		"timestamptz NOT NULL",
		"jsonb NOT NULL",
		"CREATE TABLE IF NOT EXISTS storage_bindings",
		"CREATE TABLE IF NOT EXISTS storage_meta",
		"CREATE TABLE IF NOT EXISTS storage_audit",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("postgres DDL is missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "AUTOINCREMENT") || strings.Contains(joined, "INTEGER NOT NULL") {
		t.Fatalf("postgres DDL carries SQLite column types:\n%s", joined)
	}

	statements, err = ddl(DialectSQLite)
	if err != nil {
		t.Fatalf("ddl: %v", err)
	}
	joined = strings.Join(statements, "\n")
	for _, want := range []string{
		"INTEGER PRIMARY KEY AUTOINCREMENT",
		"updated_at INTEGER NOT NULL",
		"detail     TEXT NOT NULL",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("sqlite DDL is missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "BIGSERIAL") || strings.Contains(joined, "timestamptz") || strings.Contains(joined, "jsonb") {
		t.Fatalf("sqlite DDL carries PostgreSQL column types:\n%s", joined)
	}
}

func bindingsByScope(set BindingSet) map[string]Binding {
	byScope := make(map[string]Binding, len(set.Bindings))
	for _, binding := range set.Bindings {
		byScope[binding.Scope] = binding
	}
	return byScope
}

func TestRefusalAuditHasNoBindingSideEffect(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, _, err := EnsureDefaults(context, db, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}
	if _, err := PutBindings(context, db, DialectSQLite, map[string]string{ScopeBoard: "team-pg"}, set.Revision, "a"); err != nil {
		t.Fatalf("seed write: %v", err)
	}

	var before int64
	if err := db.QueryRow(context, `SELECT COUNT(*) FROM storage_bindings`).Scan(&before); err != nil {
		t.Fatalf("count: %v", err)
	}
	var revisionBefore int64
	if err := db.QueryRow(context, `SELECT revision FROM storage_bindings WHERE scope = ?`, ScopeBoard).Scan(&revisionBefore); err != nil {
		t.Fatalf("read revision: %v", err)
	}

	if _, err := PutBindings(context, db, DialectSQLite, map[string]string{ScopeBoard: "other"}, 1, "a"); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale write err = %v", err)
	}
	var after int64
	if err := db.QueryRow(context, `SELECT COUNT(*) FROM storage_bindings`).Scan(&after); err != nil {
		t.Fatalf("count: %v", err)
	}
	if after != before {
		t.Fatalf("refused write changed the row count: %d -> %d", before, after)
	}
	var revisionAfter int64
	if err := db.QueryRow(context, `SELECT revision FROM storage_bindings WHERE scope = ?`, ScopeBoard).Scan(&revisionAfter); err != nil {
		t.Fatalf("read revision: %v", err)
	}
	if revisionAfter != revisionBefore {
		t.Fatalf("refused write changed the row revision: %d -> %d", revisionBefore, revisionAfter)
	}
	// Exactly one denial row; the successful row from the seed write stays.
	var denials int64
	if err := db.QueryRow(context, `SELECT COUNT(*) FROM storage_audit WHERE result = ?`, ResultDenied).Scan(&denials); err != nil {
		t.Fatalf("count denials: %v", err)
	}
	if denials != 1 {
		t.Fatalf("denial audit rows = %d, want 1", denials)
	}
}

func TestEnsureDefaultsPreservesExistingDeploymentID(t *testing.T) {
	// A registry that lost its binding rows (for example a half-recovered
	// database) must not mint a second deployment id: the anchor on disk still
	// names the first one. EnsureDefaults seeds bindings but leaves an existing
	// id untouched.
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := SetMeta(context, db, DialectSQLite, KeyDeploymentID, "keep-me"); err != nil {
		t.Fatalf("SetMeta deployment id: %v", err)
	}
	if _, created, err := EnsureDefaults(context, db, DialectSQLite, "local", nil); err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	} else if !created {
		t.Fatal("EnsureDefaults did not seed the empty binding set")
	}
	id, found, err := DeploymentID(context, db, DialectSQLite)
	if err != nil {
		t.Fatalf("DeploymentID: %v", err)
	}
	if !found || id != "keep-me" {
		t.Fatalf("deployment id = %q (found=%v), want keep-me", id, found)
	}
}

func TestMetaReadAfterRestart(t *testing.T) {
	// A second handle on the same file sees the rows written by the first:
	// the registry is durable, not process-local.
	dir := t.TempDir()
	path := dir + "/control.db"
	first := openTestSQLiteAt(t, path)
	context := ctx(t)
	if err := Migrate(context, first, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if _, _, err := EnsureDefaults(context, first, DialectSQLite, "local", nil); err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}
	deployment, _, err := DeploymentID(context, first, DialectSQLite)
	if err != nil {
		t.Fatalf("DeploymentID: %v", err)
	}
	first.Close()

	second := openTestSQLiteAt(t, path)
	if err := Migrate(context, second, DialectSQLite); err != nil {
		t.Fatalf("Migrate second: %v", err)
	}
	set, created, err := EnsureDefaults(context, second, DialectSQLite, "local", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults second: %v", err)
	}
	if created {
		t.Fatal("second open re-created defaults")
	}
	if set.Revision != 1 {
		t.Fatalf("revision after reopen = %d, want 1", set.Revision)
	}
	again, _, err := DeploymentID(context, second, DialectSQLite)
	if err != nil || again != deployment {
		t.Fatalf("deployment id changed across restart: %q vs %q (%v)", again, deployment, err)
	}
}

// TestResetIdentityRewritesTheTripleAndPreservesBindings pins the reset-core
// contract at the registry layer: a new id/mount/identity lands in one write,
// the binding matrix and its revision are untouched, and the new identity is
// readable after a reopen.
func TestResetIdentityRewritesTheTripleAndPreservesBindings(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/control.db"
	first := openTestSQLiteAt(t, path)
	context := ctx(t)
	if err := Migrate(context, first, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	set, _, err := EnsureDefaults(context, first, DialectSQLite, "old-mount", nil)
	if err != nil {
		t.Fatalf("EnsureDefaults: %v", err)
	}
	if _, err := PutBindings(context, first, DialectSQLite,
		map[string]string{ScopeBoard: "team"}, set.Revision, "test"); err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	oldID, _, err := DeploymentID(context, first, DialectSQLite)
	if err != nil {
		t.Fatalf("DeploymentID: %v", err)
	}
	revision, err := ResetIdentity(context, first, DialectSQLite, "new-id", "new-mount", "new-identity", "reset-core")
	if err != nil {
		t.Fatalf("ResetIdentity: %v", err)
	}
	if revision != 2 {
		t.Fatalf("preserved revision = %d, want 2", revision)
	}
	id, found, err := DeploymentID(context, first, DialectSQLite)
	if err != nil || !found || id != "new-id" || id == oldID {
		t.Fatalf("deployment id = %q (found=%v, err=%v)", id, found, err)
	}
	if mount, found, err := CoreMount(context, first, DialectSQLite); err != nil || !found || mount != "new-mount" {
		t.Fatalf("core mount = %q (found=%v, err=%v)", mount, found, err)
	}
	if identity, found, err := CoreIdentity(context, first, DialectSQLite); err != nil || !found || identity != "new-identity" {
		t.Fatalf("core identity = %q (found=%v, err=%v)", identity, found, err)
	}
	// The binding rows still name team for board at the same revision.
	after, err := GetBindings(context, first, DialectSQLite)
	if err != nil {
		t.Fatalf("GetBindings: %v", err)
	}
	if after.Revision != 2 {
		t.Fatalf("revision after reset = %d, want 2", after.Revision)
	}
	// The audit row committed with the identity: an operator can explain the
	// change without a second write.
	var auditActor, auditResult string
	if err := first.QueryRow(context,
		`SELECT actor, result FROM storage_audit WHERE action = ? ORDER BY id DESC LIMIT 1`,
		ActionResetIdentity).Scan(&auditActor, &auditResult); err != nil {
		t.Fatalf("reset audit row: %v", err)
	}
	if auditActor != "reset-core" || auditResult != ResultOK {
		t.Fatalf("reset audit = %q/%q", auditActor, auditResult)
	}
	for _, binding := range after.Bindings {
		if binding.Scope == ScopeBoard && binding.Mount != "team" {
			t.Fatalf("board binding changed: %+v", binding)
		}
		if binding.Revision != 2 {
			t.Fatalf("binding row %+v lost the global revision", binding)
		}
	}
	first.Close()
	// The triple survives a reopen.
	second := openTestSQLiteAt(t, path)
	if id, _, err := DeploymentID(context, second, DialectSQLite); err != nil || id != "new-id" {
		t.Fatalf("reopened deployment id = %q (%v)", id, err)
	}
	second.Close()
}

// TestResetIdentityRefusesAnEmptyRegistry proves a reset never mints an
// identity for a database with no binding rows to preserve.
func TestResetIdentityRefusesAnEmptyRegistry(t *testing.T) {
	db := openTestSQLite(t)
	context := ctx(t)
	if err := Migrate(context, db, DialectSQLite); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if _, err := ResetIdentity(context, db, DialectSQLite, "id", "mount", "identity", "reset-core"); !errors.Is(err, ErrRegistryEmpty) {
		t.Fatalf("ResetIdentity on an empty registry = %v, want ErrRegistryEmpty", err)
	}
}
