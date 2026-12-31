package superagentstore

// SQL dialect handling. The store's statements are written in the shared shape
// (explicit ::jsonb casts, now(), a zero-uuid literal cast) and run on SQLite
// after a small, deterministic rewrite:
//
//   - "::jsonb" is removed (SQLite stores JSON as TEXT);
//   - the zero-uuid literal cast is removed (TEXT comparison);
//   - now() becomes a UTC strftime expression in SQLite's parseable form.
//
// The two array-parameter queries are handled at their call sites because a Go
// slice cannot be bound by the SQLite driver.

import (
	"context"
	"strings"

	"github.com/jixoai/keel/internal/store/storage"
)

func newDialectDB(db storage.DB) storage.DB {
	return &dialectDB{DB: db}
}

// sqliteRewrite maps PostgreSQL-shaped SQL onto the SQLite schema.
func sqliteRewrite(sqlText string) string {
	sqlText = storage.SQLitePlaceholders(sqlText)
	sqlText = strings.ReplaceAll(sqlText,
		"'00000000-0000-0000-0000-000000000000'::uuid",
		"'00000000-0000-0000-0000-000000000000'")
	sqlText = strings.ReplaceAll(sqlText, "::jsonb", "")
	sqlText = strings.ReplaceAll(sqlText, "::uuid", "")
	sqlText = strings.ReplaceAll(sqlText, "now()", "strftime('%Y-%m-%d %H:%M:%f+00:00','now')")
	return sqlText
}

type dialectDB struct {
	storage.DB
}

func (d *dialectDB) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	return d.DB.Query(ctx, sqliteRewrite(sqlText), args...)
}

func (d *dialectDB) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return d.DB.QueryRow(ctx, sqliteRewrite(sqlText), args...)
}

func (d *dialectDB) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	return d.DB.Exec(ctx, sqliteRewrite(sqlText), args...)
}

func (d *dialectDB) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &dialectTx{Tx: tx}, nil
}

type dialectTx struct {
	storage.Tx
}

func (t *dialectTx) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	return t.Tx.Query(ctx, sqliteRewrite(sqlText), args...)
}

func (t *dialectTx) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return t.Tx.QueryRow(ctx, sqliteRewrite(sqlText), args...)
}

func (t *dialectTx) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	return t.Tx.Exec(ctx, sqliteRewrite(sqlText), args...)
}

func (t *dialectTx) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := t.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &dialectTx{Tx: tx}, nil
}
