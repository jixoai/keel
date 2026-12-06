package store

// Blob reference projection (change keel-ga §5 blob-lifecycle).
//
// ref_count is derived from the event log: one row in blob_refs per
// (blob, session, event_seq) plus a counter on blobs. The insert selects from
// blobs, so the same statement enforces the three admission rules the spec
// names in one place:
//
//   - the blob must exist in the *same tenant* as the event (the predicate is
//     on the composite key; a foreign blob id inserts nothing);
//   - the upload must be complete (an in-flight object is not a reference);
//   - the (blob, session, event_seq) conflict is a no-op, so a replayed event
//     cannot increment twice.
//
// The UPDATE only touches rows the INSERT actually created, which makes the
// pair atomic without a second round trip and without a read-then-write race.
//
// Concurrent sweep direction: the FK makes "reference first, then sweep"
// safe (the sweeper's FOR UPDATE cannot overtake a reference that already
// inserted). The opposite interleaving is a real race: the sweeper may hold the
// row lock and commit a delete while this INSERT is waiting on the FK's
// KEY SHARE check, which then fails with SQLSTATE 23503. That outcome is not a
// commit failure — the blob was already expired and unreferenced when the event
// chose it — so it is treated as "no reference recorded" (the event still
// commits, ref_count stays unchanged). The sweeper is the winner of the race;
// the event keeps its payload verbatim and remains a valid "unknown blob id"
// for every later reader.

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/pgadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

const addRefSQL = `
WITH ins AS (
    INSERT INTO blob_refs (tenant_id, blob_id, session_id, event_seq)
    SELECT $1, $2, $3, $4
    FROM blobs b
    WHERE b.tenant_id = $1 AND b.blob_id = $2 AND b.complete
    ON CONFLICT DO NOTHING
    RETURNING blob_id
)
UPDATE blobs
SET ref_count = ref_count + 1
WHERE tenant_id = $1 AND blob_id IN (SELECT blob_id FROM ins)`

// errBlobRefGone means the referenced blob row was deleted after the INSERT
// selected it (the FK's KEY SHARE check lost the race to a TTL sweep). It is a
// control-flow sentinel, never surfaced to callers.
var errBlobRefGone = errors.New("store: referenced blob disappeared")

// addRefSQLite is addRefSQL in two statements. SQLite has no data-modifying
// CTE, so "insert only complete same-tenant blobs, count only inserted rows"
// becomes an INSERT ... SELECT followed by a counter UPDATE gated on the
// insertion. The pair runs inside one savepoint, so a rejected admission
// records nothing and leaves the caller's transaction healthy.
func addRefSQLite(ctx context.Context, q execer, tenantID, blobID, sessionID uuid.UUID, eventSeq int64) error {
	tag, err := q.Exec(ctx,
		`INSERT INTO blob_refs (tenant_id, blob_id, session_id, event_seq)
		 SELECT $1, $2, $3, $4
		 FROM blobs b
		 WHERE b.tenant_id = $1 AND b.blob_id = $2 AND b.complete = 1
		 ON CONFLICT DO NOTHING`,
		tenantID, blobID, sessionID, eventSeq)
	if err != nil {
		return fmt.Errorf("store: add blob ref: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return nil
	}
	if _, err := q.Exec(ctx,
		`UPDATE blobs SET ref_count = ref_count + 1
		 WHERE tenant_id = $1 AND blob_id = $2`,
		tenantID, blobID); err != nil {
		return fmt.Errorf("store: add blob ref: %w", err)
	}
	return nil
}

func addRef(ctx context.Context, q execer, tenantID, blobID, sessionID uuid.UUID, eventSeq int64) error {
	if _, err := q.Exec(ctx, addRefSQL, tenantID, blobID, sessionID, eventSeq); err != nil {
		if pgadapter.IsForeignKeyViolation(err) {
			// The FK check lost to a concurrent TTL sweep. The blob is already
			// gone, so there is nothing to reference; the event must not be
			// rejected for choosing an expired id. Same semantics as any other
			// unknown blob id: tolerate it and record zero refs.
			return errBlobRefGone
		}
		return fmt.Errorf("store: add blob ref: %w", err)
	}
	return nil
}

// AddRefTx records one event's reference to a blob inside the caller's
// transaction. It is the production path: the kernel calls it between the event
// INSERT and COMMIT, so the reference and the event are one fact. Existing,
// complete, same-tenant blobs are counted; anything else is ignored.
//
// The work runs inside a savepoint on both dialects. In PostgreSQL a 23503 would
// abort the whole transaction, so a lost KEY SHARE race must roll back to the
// savepoint (leaving the event transaction healthy) and report success with
// zero refs. In SQLite the savepoint provides the same containment: an admission
// miss (the blob is incomplete, foreign or already swept) selects nothing, and a
// real error leaves the outer transaction usable until the caller decides.
// tx is the caller's transaction on both dialects; a nil handle is a typed
// refusal because an implicit transaction would not be atomic with the event.
func (s *Store) AddRefTx(ctx context.Context, tx storage.Tx, tenantID, blobID, sessionID uuid.UUID, eventSeq int64) error {
	// SQLite's adapter implements Begin as a SAVEPOINT, so the same
	// savepoint/rollback dance applies: an admission miss (the blob vanished or
	// is incomplete) rolls back to the savepoint and reports success with zero
	// refs, leaving the caller's tenant transaction usable. SQLite has no FK
	// KEY SHARE race to classify; the INSERT ... SELECT simply admits nothing.
	if tx == nil {
		return fmt.Errorf("%w: in-transaction blob references need the caller's transaction", ErrUnsupported)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: add blob ref savepoint: %w", err)
	}
	addOne := addRef
	if s.sqlite != nil {
		addOne = addRefSQLite
	}
	if err := addOne(ctx, sp, tenantID, blobID, sessionID, eventSeq); err != nil {
		// Roll back to the savepoint in both cases: on a sentinel this clears the
		// aborted subtransaction, on a real error it keeps the outer transaction
		// usable until the caller decides to fail it.
		if rbErr := sp.Rollback(ctx); rbErr != nil {
			return fmt.Errorf("%v (rollback savepoint: %w)", err, rbErr)
		}
		if errors.Is(err, errBlobRefGone) {
			return nil
		}
		return err
	}
	if err := sp.Commit(ctx); err != nil {
		return fmt.Errorf("store: release blob ref savepoint: %w", err)
	}
	return nil
}

// AddRef records a reference outside a surrounding transaction. It shares the
// admission SQL with AddRefTx; production uses AddRefTx (same-transaction) so a
// crash cannot commit an event without its refs. A lost FK race is a nil no-op:
// the implicit statement transaction is discarded, nothing to clean up.
func (s *Store) AddRef(ctx context.Context, tenantID, blobID, sessionID uuid.UUID, eventSeq int64) error {
	if s.sqlite != nil {
		return s.sqlite.addRef(ctx, tenantID, blobID, sessionID, eventSeq)
	}
	err := addRef(ctx, s.pool, tenantID, blobID, sessionID, eventSeq)
	if errors.Is(err, errBlobRefGone) {
		return nil
	}
	return err
}
