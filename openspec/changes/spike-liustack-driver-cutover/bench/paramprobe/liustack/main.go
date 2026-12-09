// Command paramprobe shows how liustack binds $N placeholders that appear out
// of numeric order.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/liustack/sqlite"
)

func main() {
	dir, err := os.MkdirTemp("", "keel-param-liustack-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "t.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate&_wal_limit=0")
	if err != nil {
		panic(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE runs (tenant_id TEXT NOT NULL, session_id TEXT NOT NULL, group_id TEXT, memory_bytes INTEGER NOT NULL DEFAULT 0, queue_seq INTEGER)`); err != nil {
		panic(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO runs (tenant_id, session_id) VALUES ('tenant-A', 'session-1')`); err != nil {
		panic(err)
	}

	var first, second string
	if err := db.QueryRowContext(ctx, `SELECT $2, $1`, "one", "two").Scan(&first, &second); err != nil {
		panic(err)
	}
	var qFirst, qSecond string
	if err := db.QueryRowContext(ctx, `SELECT ?2, ?1`, "one", "two").Scan(&qFirst, &qSecond); err != nil {
		panic(err)
	}
	res, err := db.ExecContext(ctx,
		`UPDATE runs SET group_id = $3, memory_bytes = 4096, queue_seq = $4
		  WHERE tenant_id = $1 AND session_id = $2`,
		"tenant-A", "session-1", "group-A", 7)
	if err != nil {
		panic(err)
	}
	rows, _ := res.RowsAffected()
	var group sql.NullString
	var memory int64
	_ = db.QueryRowContext(ctx, `SELECT group_id, memory_bytes FROM runs`).Scan(&group, &memory)

	out := map[string]any{
		"driver":                   "github.com/liustack/sqlite v0.6.1",
		"select_$2_$1_actual":      []string{first, second},
		"select_$2_$1_core":        []string{"one", "two"},
		"select_?2_?1_actual":      []string{qFirst, qSecond},
		"select_?2_?1_core":        []string{"two", "one"},
		"note":                     "core SQLite binds $N as a named parameter in appearance order; ?N is positional index N",
		"keel_style_update_rows":   rows,
		"keel_style_update_group":  group,
		"keel_style_update_memory": memory,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(out)
	fmt.Fprintln(os.Stderr, "liustack binds $N by argument appearance, not by N")
}
