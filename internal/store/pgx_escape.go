package store

// PostgreSQL-only escape hatches.
//
// Phase 0 keeps the PostgreSQL implementation working unchanged while the
// Store's steady-state surface moves to the storage contract. The helpers here
// are the complete list of places where store code reaches a pgx-specific
// object; each one is narrow and is removed with its caller in Phase 2 (or in
// the case of the batch/advisory-lock paths, replaced by a contract operation
// once an adapter can express it).

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/store/pgadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

// pgxPool unwraps the pgx pool behind a contract DB, or nil when the store was
// opened on another adapter (or is a zero-value Store in a wiring test).
//
// These hatches are PostgreSQL-only code paths. Phase 2 must gate or replace
// every one of them before a SQLite backend can be selected; returning nil
// keeps construction paths (which only pass the pool along) working while a
// real operation fails closed through its typed error.
func pgxPool(db storage.DB) *pgxpool.Pool {
	if db == nil {
		return nil
	}
	pool, _ := pgadapter.UnwrapPool(db)
	return pool
}

// lockPoolPG exposes the MCP OAuth advisory-lock pool (and its statistics) to
// the PostgreSQL lock manager and its tests.
func (s *Store) lockPoolPG() *pgxpool.Pool { return pgxPool(s.lockPool) }

// pgxTx unwraps a contract transaction for SendBatch, which the contract does
// not carry yet.
func pgxTx(tx storage.Tx) (pgx.Tx, bool) { return pgadapter.UnwrapTx(tx) }

// pgxConn unwraps a contract connection for Hijack, which the contract does
// not carry: a lock connection whose unlock failed is destroyed rather than
// returned to the pool with an unknown session state.
func pgxConn(conn storage.Conn) (*pgxpool.Conn, bool) { return pgadapter.UnwrapConn(conn) }
