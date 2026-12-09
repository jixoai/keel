package storage

import (
	"context"
	"strings"
)

// SQLite numbered placeholders.
//
// SQLite's own grammar binds both `?N` and `$N` to parameter index N, so
// `SELECT $2, $1` and `SELECT ?2, ?1` return the same pair in the same order.
// modernc.org/sqlite also binds `$N` by index, but that is a private extension:
// a driver that follows the core tokenizer's *named*-parameter rule assigns
// indices by first appearance, which silently reorders arguments for the
// out-of-order statements Keel uses. `?N` is the portable spelling of the same
// number, so SQLite-executed SQL writes `?N` and never `$N`.
//
// SQLitePlaceholders rewrites a PostgreSQL-shaped statement (`$1`, `$2`, ...)
// into that portable form without touching the index or the argument order. It
// is a text rewrite for bind-marker spelling only: every value still travels as
// a bind parameter, and no value is ever interpolated into SQL. It accepts
// multi-digit indices and leaves `$0`, `$name` and an existing `?N` untouched.
// A quoted JSON path (`'$.text'`) has no digit after the `$`, so it is not a
// marker and is left alone; a value containing `$1` must travel as a bind
// parameter, never inside the statement text.
func SQLitePlaceholders(query string) string {
	var b strings.Builder
	b.Grow(len(query))
	for i := 0; i < len(query); i++ {
		if query[i] == '$' && i+1 < len(query) && query[i+1] >= '1' && query[i+1] <= '9' {
			b.WriteByte('?')
			continue
		}
		b.WriteByte(query[i])
	}
	return b.String()
}

// RebindSQLite wraps db so every statement and transaction it hands out runs
// the SQLite placeholder rewrite first. Dual-dialect code (one SQL text for
// PostgreSQL and SQLite) keeps writing `$N` and is portable because the SQLite
// handle normalizes at the boundary; SQLite-only code writes `?N` directly.
func RebindSQLite(db DB) DB {
	if db == nil {
		return nil
	}
	return rebindDB{DB: db}
}

type rebindDB struct{ DB }

func (d rebindDB) Query(ctx context.Context, query string, args ...any) (Rows, error) {
	return d.DB.Query(ctx, SQLitePlaceholders(query), args...)
}

func (d rebindDB) QueryRow(ctx context.Context, query string, args ...any) Row {
	return d.DB.QueryRow(ctx, SQLitePlaceholders(query), args...)
}

func (d rebindDB) Exec(ctx context.Context, query string, args ...any) (Result, error) {
	return d.DB.Exec(ctx, SQLitePlaceholders(query), args...)
}

func (d rebindDB) Begin(ctx context.Context) (Tx, error) {
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rebindTx{Tx: tx}, nil
}

func (d rebindDB) Acquire(ctx context.Context) (Conn, error) {
	conn, err := d.DB.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	return rebindConn{Conn: conn}, nil
}

type rebindTx struct{ Tx }

func (t rebindTx) Query(ctx context.Context, query string, args ...any) (Rows, error) {
	return t.Tx.Query(ctx, SQLitePlaceholders(query), args...)
}

func (t rebindTx) QueryRow(ctx context.Context, query string, args ...any) Row {
	return t.Tx.QueryRow(ctx, SQLitePlaceholders(query), args...)
}

func (t rebindTx) Exec(ctx context.Context, query string, args ...any) (Result, error) {
	return t.Tx.Exec(ctx, SQLitePlaceholders(query), args...)
}

func (t rebindTx) Begin(ctx context.Context) (Tx, error) {
	nested, err := t.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rebindTx{Tx: nested}, nil
}

type rebindConn struct{ Conn }

func (c rebindConn) Query(ctx context.Context, query string, args ...any) (Rows, error) {
	return c.Conn.Query(ctx, SQLitePlaceholders(query), args...)
}

func (c rebindConn) QueryRow(ctx context.Context, query string, args ...any) Row {
	return c.Conn.QueryRow(ctx, SQLitePlaceholders(query), args...)
}

func (c rebindConn) Exec(ctx context.Context, query string, args ...any) (Result, error) {
	return c.Conn.Exec(ctx, SQLitePlaceholders(query), args...)
}

func (c rebindConn) Begin(ctx context.Context) (Tx, error) {
	tx, err := c.Conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rebindTx{Tx: tx}, nil
}
