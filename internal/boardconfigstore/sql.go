package boardconfigstore

// The board config store's statements use the PostgreSQL JSONB cast form. A
// SQLite namespace gets the same statements after dropping ::jsonb (JSON is
// TEXT) and mapping now() to a UTC strftime expression.

import (
	"context"
	"strings"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/store/storage"
)

func newDialectDB(db storage.DB, kind pluginstorage.Kind) storage.DB {
	if kind != pluginstorage.KindSQLite {
		return db
	}
	return &dialectDB{DB: db}
}

func sqliteRewrite(sqlText string) string {
	sqlText = storage.SQLitePlaceholders(sqlText)
	sqlText = strings.ReplaceAll(sqlText, "::jsonb", "")
	sqlText = strings.ReplaceAll(sqlText, "now()", "strftime('%Y-%m-%d %H:%M:%f+00:00','now')")
	return sqlText
}

type dialectDB struct{ storage.DB }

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

type dialectTx struct{ storage.Tx }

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
