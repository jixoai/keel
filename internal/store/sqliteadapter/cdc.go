package sqliteadapter

// Dedicated connection for liustack cdc/queue on a tenant file.
//
// cdc.Watch installs triggers and queue tables, and queue.Follow runs its
// cleanup/trigger checks; both need DDL and a connection without the tenant
// guard authorizer (queue refuses a database with an authorizer). This handle
// is library-internal: it is never handed to a Store callback, never executes
// Store SQL, and only cdc/queue statements run on it. It carries the same DSN
// pragmas as every other pool (WAL, busy timeout, foreign keys, synchronous,
// recursive_triggers) and LimitAttached=0, so it still cannot reach another
// file at the engine level.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/liustack/sqlite"
)

// OpenCDC opens a dedicated no-authorizer *sql.DB over this database file for
// cdc/queue use. The caller closes it independently of the main handle.
func (d *DB) OpenCDC(ctx context.Context) (*sql.DB, error) {
	if d == nil || d.dsn == "" {
		return nil, errors.New("sqliteadapter: CDC requires an open database")
	}
	if err := d.failure(); err != nil {
		return nil, err
	}
	if d.closed.Load() {
		return nil, errors.New("sqliteadapter: CDC requires an open database (handle is closed)")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	connector, err := sqlite.NewConnector(d.dsn, sqlite.WithLimit(sqlite.LimitAttached, 0))
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(0)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqliteadapter: open CDC handle: %w", d.classify(err))
	}
	return db, nil
}
