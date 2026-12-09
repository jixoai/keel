package store

// $N → ?N parity (issues #119, #88).
//
// Shipped SQLite SQL spells numbered placeholders `?N`. This test keeps the old
// `$N` form as the control and runs both through database/sql with
// github.com/liustack/sqlite v0.6.1, the driver every build now links.
//
// The two spellings are not the same parameter under core SQLite, and that is
// the property this test pins:
//
//   - `$N` is a *named* parameter. SQLite assigns parameter indices by first
//     appearance, so `SELECT $2, $1` binds the first argument to `$2` and the
//     second to `$1`; the result is ("one", "two"), not ("two", "one").
//   - `?N` is the *positional* parameter with index N, so `SELECT ?2, ?1`
//     returns ("two", "one").
//
// The shipped form is `?N`, and its expected rows (want) are exactly the rows
// the pre-cutover modernc.org/sqlite driver produced for these statements:
// modernc bound `$N` by index, which is what `?N` spells portably. Rewriting
// `$N` to `?N` therefore keeps every shipped statement's result identical.
//
// One driver property is not a result-parity property: liustack requires the
// argument count to equal the statement's parameter count, while modernc
// ignored surplus arguments. TestSQLitePlaceholderArityIsExact pins that.
//
// The control strings are intentionally still `$N`; each one carries the
// sqlplaceholder:allow marker the static gate honours.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	_ "github.com/liustack/sqlite"

	"github.com/jixoai/keel/internal/store/storage"
)

// paritySchema is the subset of the tenant schema these statements touch. It
// keeps the real column names so the statements are the shipped shapes, not
// reduced stand-ins.
var paritySchema = []string{
	`CREATE TABLE runs (
	    tenant_id TEXT NOT NULL,
	    session_id TEXT NOT NULL,
	    status TEXT NOT NULL DEFAULT 'pending',
	    group_id TEXT,
	    memory_bytes INTEGER NOT NULL DEFAULT 0,
	    queue_seq INTEGER,
	    PRIMARY KEY (tenant_id, session_id))`,
	`CREATE TABLE events (
	    tenant_id TEXT NOT NULL,
	    session_id TEXT NOT NULL,
	    seq INTEGER NOT NULL,
	    kind TEXT NOT NULL,
	    payload BLOB,
	    dedupe_key TEXT,
	    created_at INTEGER NOT NULL,
	    PRIMARY KEY (tenant_id, session_id, seq))`,
	`CREATE TABLE bots (
	    tenant_id TEXT NOT NULL,
	    bot_id TEXT NOT NULL,
	    default_model BLOB,
	    PRIMARY KEY (tenant_id, bot_id))`,
	`CREATE TABLE task_cards (
	    tenant_id TEXT NOT NULL,
	    session_id TEXT NOT NULL,
	    task_id TEXT NOT NULL,
	    title TEXT NOT NULL,
	    status TEXT NOT NULL,
	    PRIMARY KEY (tenant_id, task_id))`,
	`CREATE TABLE parity_notes (
	    id INTEGER PRIMARY KEY AUTOINCREMENT,
	    tenant TEXT NOT NULL,
	    body TEXT NOT NULL,
	    seq INTEGER NOT NULL DEFAULT 0)`,
}

// parityCase is one statement in both placeholder spellings. oldSQL is the
// `$N` control (named parameters, indices by first appearance); newSQL is what
// ships (`?N`, explicit positional indices). verify reads the state an exec
// statement left behind (empty for a query statement, whose own rows are
// compared).
//
// want is the shipped `?N` result, which is also the pre-cutover modernc `$N`
// result. oldWant is the `$N` control's result under liustack; nil means it is
// the same as want (statements whose parameters appear in index order).
//
// oldArgs overrides the control's argument list. A `$N` statement has one
// parameter per distinct name, so its arity can be smaller than the `?N`
// statement's highest index (and is smaller when a name repeats).
type parityCase struct {
	name    string
	seed    []string
	oldSQL  string
	newSQL  string
	args    []any
	oldArgs []any
	query   bool
	verify  string
	want    [][]string
	oldWant [][]string
}

// oldExpectation is the `$N` control's expected rows.
func (tc parityCase) oldExpectation() [][]string {
	if tc.oldWant != nil {
		return tc.oldWant
	}
	return tc.want
}

// oldArguments is the `$N` control's argument list.
func (tc parityCase) oldArguments() []any {
	if tc.oldArgs != nil {
		return tc.oldArgs
	}
	return tc.args
}

func parityCases() []parityCase {
	return []parityCase{
		{
			// The headline rule: $2/$1 are named parameters, so the first
			// argument goes to $2; ?2/?1 are indices, so index 2 is first.
			name:    "select reverse order",
			oldSQL:  `SELECT $2, $1`, //sqlplaceholder:allow parity control: old form under test
			newSQL:  `SELECT ?2, ?1`,
			args:    []any{"one", "two"},
			query:   true,
			want:    [][]string{{"two", "one"}},
			oldWant: [][]string{{"one", "two"}},
		},
		{
			name:    "select non-contiguous indices",
			oldSQL:  `SELECT $1, $3`, //sqlplaceholder:allow parity control: old form under test
			newSQL:  `SELECT ?1, ?3`,
			args:    []any{"a", "b", "c"},
			oldArgs: []any{"a", "b"},
			query:   true,
			want:    [][]string{{"a", "c"}},
			oldWant: [][]string{{"a", "b"}},
		},
		{
			name:    "select repeated index",
			oldSQL:  `SELECT $2, $2`, //sqlplaceholder:allow parity control: old form under test
			newSQL:  `SELECT ?2, ?2`,
			args:    []any{"one", "two"},
			oldArgs: []any{"one"},
			query:   true,
			want:    [][]string{{"two", "two"}},
			oldWant: [][]string{{"one", "one"}},
		},
		{
			name:    "select multi-digit index",
			oldSQL:  `SELECT $10, $1`, //sqlplaceholder:allow parity control: old form under test
			newSQL:  `SELECT ?10, ?1`,
			args:    []any{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"},
			oldArgs: []any{"a", "b"},
			query:   true,
			want:    [][]string{{"j", "a"}},
			oldWant: [][]string{{"a", "b"}},
		},
		{
			name:   "select single marker",
			oldSQL: `SELECT $1`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `SELECT ?1`,
			args:   []any{"kept"},
			query:  true,
			want:   [][]string{{"kept"}},
		},
		{
			name:   "insert out of order",
			oldSQL: `INSERT INTO parity_notes (tenant, body, seq) VALUES ($2, $1, $3)`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `INSERT INTO parity_notes (tenant, body, seq) VALUES (?2, ?1, ?3)`,
			args:   []any{"body-1", "tenant-A", 7},
			verify: `SELECT tenant, body, seq FROM parity_notes ORDER BY id`,
			want:   [][]string{{"tenant-A", "body-1", "7"}},
			// $2 is the first name: body-1 lands in the tenant column.
			oldWant: [][]string{{"body-1", "tenant-A", "7"}},
		},
		{
			name: "update out of order",
			seed: []string{`INSERT INTO runs (tenant_id, session_id) VALUES ('tenant-A', 'session-1')`},
			// The exact shape internal/kernel and internal/store use.
			oldSQL: `UPDATE runs SET group_id = $3, memory_bytes = 4096, queue_seq = $4 WHERE tenant_id = $1 AND session_id = $2`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `UPDATE runs SET group_id = ?3, memory_bytes = 4096, queue_seq = ?4 WHERE tenant_id = ?1 AND session_id = ?2`,
			args:   []any{"tenant-A", "session-1", "group-A", 7},
			verify: `SELECT group_id, memory_bytes, queue_seq FROM runs`,
			want:   [][]string{{"group-A", "4096", "7"}},
			// The first-appearing name is $3: the predicate compares
			// tenant_id with the third argument, matches nothing, and the
			// seeded row stays untouched.
			oldWant: [][]string{{"NULL", "0", "NULL"}},
		},
		{
			name: "select limit",
			seed: []string{
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('t1', 's1', 1, 'x', 1)`,
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('t1', 's1', 2, 'x', 2)`,
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('t1', 's1', 3, 'x', 3)`,
			},
			oldSQL: `SELECT seq FROM events WHERE tenant_id = $1 ORDER BY seq DESC LIMIT $2`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `SELECT seq FROM events WHERE tenant_id = ?1 ORDER BY seq DESC LIMIT ?2`,
			args:   []any{"t1", 2},
			query:  true,
			want:   [][]string{{"3"}, {"2"}},
		},
		{
			name: "select limit offset out of order",
			seed: []string{
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('t1', 's1', 1, 'x', 1)`,
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('t1', 's1', 2, 'x', 2)`,
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('t1', 's1', 3, 'x', 3)`,
			},
			oldSQL: `SELECT seq FROM events WHERE tenant_id = $1 ORDER BY seq LIMIT $3 OFFSET $2`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `SELECT seq FROM events WHERE tenant_id = ?1 ORDER BY seq LIMIT ?3 OFFSET ?2`,
			args:   []any{"t1", 1, 2},
			query:  true,
			want:   [][]string{{"2"}, {"3"}},
			// $3 appears second, so it receives 1 and OFFSET receives 2.
			oldWant: [][]string{{"3"}},
		},
		{
			name:   "insert reuses one argument",
			oldSQL: `INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at) VALUES ($1, $2, $3, 'user.message', '{}', $3)`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at) VALUES (?1, ?2, ?3, 'user.message', '{}', ?3)`,
			args:   []any{"tenant-A", "session-1", 42},
			verify: `SELECT seq, created_at FROM events`,
			want:   [][]string{{"42", "42"}},
		},
		{
			name: "json extract with out-of-order predicate",
			seed: []string{
				`INSERT INTO bots (tenant_id, bot_id, default_model) VALUES ('tenant-A', 'bot-1', '{"providerId":"p1","model":"m"}')`,
			},
			// The JSON path keeps its `$`; only the bind marker moves.
			oldSQL: `SELECT json_extract(default_model, '$.providerId'), bot_id FROM bots WHERE bot_id = $2 AND tenant_id = $1`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `SELECT json_extract(default_model, '$.providerId'), bot_id FROM bots WHERE bot_id = ?2 AND tenant_id = ?1`,
			args:   []any{"tenant-A", "bot-1"},
			query:  true,
			want:   [][]string{{"p1", "bot-1"}},
			// $2 first: the predicate reads (bot_id = tenant-A AND
			// tenant_id = bot-1) and matches nothing.
			oldWant: [][]string{},
		},
		{
			name:   "json insert out of order",
			oldSQL: `INSERT INTO bots (tenant_id, bot_id, default_model) VALUES ($2, $1, json($3))`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `INSERT INTO bots (tenant_id, bot_id, default_model) VALUES (?2, ?1, json(?3))`,
			args:   []any{"bot-1", "tenant-A", `{"providerId":"p2"}`},
			verify: `SELECT bot_id, json_extract(default_model, '$.providerId') FROM bots`,
			want:   [][]string{{"bot-1", "p2"}},
			oldWant: [][]string{
				{"tenant-A", "p2"},
			},
		},
		{
			name: "upsert reuses one argument",
			seed: []string{
				`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status) VALUES ('tenant-A', 'session-1', 'task-1', 'old', 'open')`,
			},
			oldSQL: `INSERT INTO task_cards (tenant_id, session_id, task_id, title, status) VALUES ($1, $2, $3, $4, 'open') ON CONFLICT (tenant_id, task_id) DO UPDATE SET title = $4`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `INSERT INTO task_cards (tenant_id, session_id, task_id, title, status) VALUES (?1, ?2, ?3, ?4, 'open') ON CONFLICT (tenant_id, task_id) DO UPDATE SET title = ?4`,
			args:   []any{"tenant-A", "session-1", "task-1", "new"},
			verify: `SELECT title, status FROM task_cards`,
			want:   [][]string{{"new", "open"}},
		},
		{
			name:   "recursive cte",
			oldSQL: `WITH RECURSIVE n(x) AS (SELECT $1 UNION ALL SELECT x + 1 FROM n WHERE x < $2) SELECT x FROM n`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `WITH RECURSIVE n(x) AS (SELECT ?1 UNION ALL SELECT x + 1 FROM n WHERE x < ?2) SELECT x FROM n`,
			args:   []any{3, 5},
			query:  true,
			want:   [][]string{{"3"}, {"4"}, {"5"}},
		},
		{
			name: "delete out of order",
			seed: []string{
				`INSERT INTO parity_notes (tenant, body, seq) VALUES ('tenant-A', 'keep', 1)`,
				`INSERT INTO parity_notes (tenant, body, seq) VALUES ('tenant-B', 'drop', 2)`,
			},
			oldSQL: `DELETE FROM parity_notes WHERE tenant = $2 AND seq = $1`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `DELETE FROM parity_notes WHERE tenant = ?2 AND seq = ?1`,
			args:   []any{2, "tenant-B"},
			verify: `SELECT tenant, body FROM parity_notes ORDER BY id`,
			want:   [][]string{{"tenant-A", "keep"}},
			// $2 first: tenant compares with 2 and seq with tenant-B; no row
			// matches and both seeded rows survive.
			oldWant: [][]string{{"tenant-A", "keep"}, {"tenant-B", "drop"}},
		},
		{
			name:    "nullif and coalesce",
			oldSQL:  `SELECT COALESCE(NULLIF($2, ''), '-'), $1`, //sqlplaceholder:allow parity control: old form under test
			newSQL:  `SELECT COALESCE(NULLIF(?2, ''), '-'), ?1`,
			args:    []any{"kept", ""},
			query:   true,
			want:    [][]string{{"-", "kept"}},
			oldWant: [][]string{{"kept", ""}},
		},
		{
			name: "join out of order",
			seed: []string{
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('tenant-A', 'session-1', 1, 'x', 1)`,
				`INSERT INTO events (tenant_id, session_id, seq, kind, created_at) VALUES ('tenant-A', 'session-1', 2, 'x', 2)`,
				`INSERT INTO bots (tenant_id, bot_id, default_model) VALUES ('tenant-A', 'bot-1', '{}')`,
			},
			oldSQL: `SELECT e.seq, b.bot_id FROM events e JOIN bots b ON b.tenant_id = e.tenant_id WHERE e.tenant_id = $2 AND b.bot_id = $1 ORDER BY e.seq`, //sqlplaceholder:allow parity control: old form under test
			newSQL: `SELECT e.seq, b.bot_id FROM events e JOIN bots b ON b.tenant_id = e.tenant_id WHERE e.tenant_id = ?2 AND b.bot_id = ?1 ORDER BY e.seq`,
			args:   []any{"bot-1", "tenant-A"},
			query:  true,
			want:   [][]string{{"1", "bot-1"}, {"2", "bot-1"}},
			// $2 first: e.tenant_id compares with bot-1; no row matches.
			oldWant: [][]string{},
		},
	}
}

// TestSQLitePlaceholderParity proves the shipped `?N` spelling produces the
// rows the pre-cutover modernc `$N` spelling produced, while the `$N` control
// under liustack binds by name (first appearance).
func TestSQLitePlaceholderParity(t *testing.T) {
	for _, tc := range parityCases() {
		t.Run(tc.name, func(t *testing.T) {
			if got := storage.SQLitePlaceholders(tc.oldSQL); got != tc.newSQL {
				t.Fatalf("rewrite of the control differs from the shipped form:\n control: %s\n rewrite: %s\n shipped: %s",
					tc.oldSQL, got, tc.newSQL)
			}
			newRows := runParityStatement(t, tc, tc.newSQL, tc.args)
			if !reflect.DeepEqual(newRows, tc.want) {
				t.Fatalf("shipped ?N result %v, want the pre-cutover modernc result %v", newRows, tc.want)
			}
			oldRows := runParityStatement(t, tc, tc.oldSQL, tc.oldArguments())
			if !reflect.DeepEqual(oldRows, tc.oldExpectation()) {
				t.Fatalf("$N control result %v, want the named-parameter result %v", oldRows, tc.oldExpectation())
			}
		})
	}
}

// TestSQLitePlaceholderBindingRule pins the two binding rules directly, so a
// future driver change cannot quietly make `$N` positional again: `$2,$1` binds
// the first argument to `$2` (named, first appearance), and `?2,?1` binds the
// first argument to index 2 (positional).
func TestSQLitePlaceholderBindingRule(t *testing.T) {
	ctx := context.Background()
	db := openParityDB(t)
	var first, second string
	if err := db.QueryRowContext(ctx, `SELECT $2, $1`, "one", "two").Scan(&first, &second); err != nil { //sqlplaceholder:allow binding-rule control: old form under test
		t.Fatalf("query $N control: %v", err)
	}
	if first != "one" || second != "two" {
		t.Fatalf("the $N control bound (%q, %q), want (one, two): $N is a named parameter bound by first appearance", first, second)
	}
	if err := db.QueryRowContext(ctx, `SELECT ?2, ?1`, "one", "two").Scan(&first, &second); err != nil {
		t.Fatalf("query ?N form: %v", err)
	}
	if first != "two" || second != "one" {
		t.Fatalf("?2,?1 = (%q, %q), want (two, one): ?N is the positional index N", first, second)
	}
}

// TestSQLitePlaceholderErrorParity proves a bind the statement cannot satisfy
// fails instead of silently binding the wrong argument. The shipped `?N` form
// fails whenever an index exceeds the argument count; the `$N` control fails
// only when there are fewer arguments than distinct names, because its indices
// come from appearance, not from the number written after `$`.
func TestSQLitePlaceholderErrorParity(t *testing.T) {
	cases := []struct {
		name      string
		oldSQL    string
		newSQL    string
		args      []any
		oldWant   [][]string
		oldErrors bool
	}{
		{
			name:      "missing high index",
			oldSQL:    `SELECT $2, $1`, //sqlplaceholder:allow parity control: old form under test
			newSQL:    `SELECT ?2, ?1`,
			args:      []any{"one"},
			oldErrors: true,
		},
		{
			// ?3 has no argument: the shipped form must error. The $N control
			// has two names and two arguments, so it binds them by appearance.
			name:    "missing middle index",
			oldSQL:  `SELECT $1, $3`, //sqlplaceholder:allow parity control: old form under test
			newSQL:  `SELECT ?1, ?3`,
			args:    []any{"a", "b"},
			oldWant: [][]string{{"a", "b"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := runParityErr(t, tc.newSQL, tc.args); err == nil {
				t.Fatalf("shipped form %q with %d arguments must fail: an unbound ?N index cannot be skipped", tc.newSQL, len(tc.args))
			}
			oldRows, oldErr := runParityErr(t, tc.oldSQL, tc.args)
			if tc.oldErrors {
				if oldErr == nil {
					t.Fatalf("$N control %q with %d argument(s) must fail", tc.oldSQL, len(tc.args))
				}
				return
			}
			if oldErr != nil {
				t.Fatalf("$N control %q: %v", tc.oldSQL, oldErr)
			}
			if !reflect.DeepEqual(oldRows, tc.oldWant) {
				t.Fatalf("$N control result %v, want %v", oldRows, tc.oldWant)
			}
		})
	}
}

// TestSQLitePlaceholderArityIsExact pins the driver's exact-arity rule. The
// pre-cutover driver ignored surplus arguments; liustack rejects them, in both
// spellings. Keel always binds exactly the declared parameters, so this is a
// guard against a future call site that appends an unused argument.
func TestSQLitePlaceholderArityIsExact(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
	}{
		{"positional", `SELECT ?1`},
		{"named", `SELECT $1`}, //sqlplaceholder:allow arity control: old form under test
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := runParityErr(t, tc.sql, []any{"kept", "surplus"}); err == nil {
				t.Fatalf("%q accepted 2 arguments for 1 parameter", tc.sql)
			}
			rows, err := runParityErr(t, tc.sql, []any{"kept"})
			if err != nil {
				t.Fatalf("%q with 1 argument: %v", tc.sql, err)
			}
			if len(rows) != 1 || len(rows[0]) != 1 || rows[0][0] != "kept" {
				t.Fatalf("%q result %v, want [[kept]]", tc.sql, rows)
			}
		})
	}
}

func runParityStatement(t *testing.T, tc parityCase, statement string, args []any) [][]string {
	t.Helper()
	ctx := context.Background()
	db := openParityDB(t)
	for _, ddl := range paritySchema {
		if _, err := db.ExecContext(ctx, ddl); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	for _, seed := range tc.seed {
		if _, err := db.ExecContext(ctx, seed); err != nil {
			t.Fatalf("seed %q: %v", seed, err)
		}
	}
	if tc.query {
		rows, err := db.QueryContext(ctx, statement, args...)
		if err != nil {
			t.Fatalf("query %q: %v", statement, err)
		}
		return collectParityRows(t, rows)
	}
	if _, err := db.ExecContext(ctx, statement, args...); err != nil {
		t.Fatalf("exec %q: %v", statement, err)
	}
	if tc.verify == "" {
		return nil
	}
	rows, err := db.QueryContext(ctx, tc.verify)
	if err != nil {
		t.Fatalf("verify %q: %v", tc.verify, err)
	}
	return collectParityRows(t, rows)
}

func runParityErr(t *testing.T, statement string, args []any) ([][]string, error) {
	t.Helper()
	ctx := context.Background()
	db := openParityDB(t)
	if _, err := db.ExecContext(ctx, paritySchema[0]); err != nil {
		t.Fatalf("schema: %v", err)
	}
	rows, err := db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	return collectParityRows(t, rows), nil
}

func openParityDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "parity.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func collectParityRows(t *testing.T, rows *sql.Rows) [][]string {
	t.Helper()
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	out := make([][]string, 0, len(columns))
	for rows.Next() {
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			t.Fatalf("scan: %v", err)
		}
		line := make([]string, len(columns))
		for i, value := range values {
			line[i] = parityText(value)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

func parityText(value any) string {
	switch v := value.(type) {
	case nil:
		return "NULL"
	case []byte:
		return string(v)
	case string:
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// TestSQLitePlaceholdersRewrite pins the rewrite's edge cases: only numbered
// bind markers move; literals, identifiers, comments, named parameters and
// already-portable markers are untouched.
func TestSQLitePlaceholdersRewrite(t *testing.T) {
	cases := []struct{ in, want string }{
		{"SELECT $1", "SELECT ?1"},             //sqlplaceholder:allow rewrite input: old form under test
		{"SELECT $2, $1", "SELECT ?2, ?1"},     //sqlplaceholder:allow rewrite input: old form under test
		{"SELECT $10, $1", "SELECT ?10, ?1"},   //sqlplaceholder:allow rewrite input: old form under test
		{"SELECT $1::uuid", "SELECT ?1::uuid"}, //sqlplaceholder:allow rewrite input: old form under test
		{"SELECT json_extract(payload, '$.text') WHERE tenant_id = $1", "SELECT json_extract(payload, '$.text') WHERE tenant_id = ?1"}, //sqlplaceholder:allow rewrite input: old form under test
		{"SELECT $0", "SELECT $0"},       //sqlplaceholder:allow rewrite input: $0 is a named parameter, never converted
		{"SELECT $name", "SELECT $name"}, //sqlplaceholder:allow rewrite input: $name is a named parameter, never converted
		{"SELECT ?1", "SELECT ?1"},
		{"SELECT 1", "SELECT 1"},

		// Quoted strings and identifiers: the `$N` inside is data, not a marker.
		{"SELECT '$1' AS literal", "SELECT '$1' AS literal"},                         //sqlplaceholder:allow rewrite input: quoted $N must survive
		{"SELECT '$1' AS literal, $1", "SELECT '$1' AS literal, ?1"},                 //sqlplaceholder:allow rewrite input: quoted $N survives, real marker moves
		{"SELECT 'it''s $2' WHERE id = $2", "SELECT 'it''s $2' WHERE id = ?2"},       //sqlplaceholder:allow rewrite input: doubled quote escape
		{"SELECT \"$1\" FROM t WHERE id = $1", "SELECT \"$1\" FROM t WHERE id = ?1"}, //sqlplaceholder:allow rewrite input: quoted identifier
		{"SELECT \"a\"\"$1\"\"b\"", "SELECT \"a\"\"$1\"\"b\""},                       //sqlplaceholder:allow rewrite input: escaped quote in identifier
		{"SELECT `$1`", "SELECT `$1`"},                                               //sqlplaceholder:allow rewrite input: backtick identifier
		{"SELECT [$1]", "SELECT [$1]"},                                               //sqlplaceholder:allow rewrite input: bracket identifier

		// Comments are text, not SQL tokens.
		{"SELECT 1 -- $1\n", "SELECT 1 -- $1\n"},                               //sqlplaceholder:allow rewrite input: line comment keeps $N
		{"SELECT /* $1 */ 1", "SELECT /* $1 */ 1"},                             //sqlplaceholder:allow rewrite input: block comment keeps $N
		{"SELECT 1 /* $1 */ WHERE id = $1", "SELECT 1 /* $1 */ WHERE id = ?1"}, //sqlplaceholder:allow rewrite input: block comment keeps $N, marker moves

		// Token boundaries: a `$` glued to an identifier character is a name.
		{"SELECT foo$1 FROM t", "SELECT foo$1 FROM t"}, //sqlplaceholder:allow rewrite input: identifier suffix
		{"SELECT $1bar FROM t", "SELECT $1bar FROM t"}, //sqlplaceholder:allow rewrite input: identifier prefix
		{"SELECT a$1", "SELECT a$1"},                   //sqlplaceholder:allow rewrite input: identifier suffix, single char

		// Unterminated constructs keep every byte.
		{"SELECT 'unterminated $1", "SELECT 'unterminated $1"},     //sqlplaceholder:allow rewrite input: unterminated literal
		{"SELECT /* unterminated $1", "SELECT /* unterminated $1"}, //sqlplaceholder:allow rewrite input: unterminated comment
	}
	for _, tc := range cases {
		if got := storage.SQLitePlaceholders(tc.in); got != tc.want {
			t.Errorf("SQLitePlaceholders(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := strings.Count(storage.SQLitePlaceholders("SELECT $2, $1"), "?"); got != 2 { //sqlplaceholder:allow rewrite input: old form under test
		t.Errorf("rewrite produced %d markers, want 2", got)
	}
}

// TestSQLitePlaceholdersPreservesQuotedValues runs the rewrite end-to-end: a
// statement whose argument order matters must still bind correctly when a
// quoted literal and a comment both contain a `$N`-shaped string.
func TestSQLitePlaceholdersPreservesQuotedValues(t *testing.T) {
	ctx := context.Background()
	db := openParityDB(t)
	if _, err := db.ExecContext(ctx,
		`CREATE TABLE notes (id INTEGER PRIMARY KEY AUTOINCREMENT, tenant TEXT NOT NULL, body TEXT NOT NULL)`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	// Out-of-order markers plus a literal and a comment that each spell '$1'.
	statement := "INSERT INTO notes (tenant, body) VALUES ($2, '$1') /* $2 */ -- $1" //sqlplaceholder:allow end-to-end rewrite input
	rewritten := storage.SQLitePlaceholders(statement)
	want := "INSERT INTO notes (tenant, body) VALUES (?2, '$1') /* $2 */ -- $1" //sqlplaceholder:allow expected rewrite output
	if rewritten != want {
		t.Fatalf("rewrite = %q, want %q", rewritten, want)
	}
	if _, err := db.ExecContext(ctx, rewritten, "literal-not-a-marker", "tenant-A"); err != nil {
		t.Fatalf("exec rewritten: %v", err)
	}
	var tenant, body string
	if err := db.QueryRowContext(ctx, `SELECT tenant, body FROM notes`).Scan(&tenant, &body); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if tenant != "tenant-A" || body != "$1" { //sqlplaceholder:allow expected literal value
		t.Fatalf("row = (%q, %q), want (tenant-A, $1)", tenant, body) //sqlplaceholder:allow expected literal value
	}
}
