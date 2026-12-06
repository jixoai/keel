//go:build sqlite

package store

// Checkpoint pruning on the tenant file.
//
// The PostgreSQL statement is a data-modifying CTE (ranked window + newest
// anchor + guarded DELETE). SQLite has no data-modifying CTE, so the same
// retention policy is expressed as one atomic DELETE over the same ranked
// window:
//
//   - an unanchored row (kept_from_seq IS NULL) is always pruned: it cannot
//     stand in for a prefix;
//   - the newest anchored row is always kept (the session's only recovery
//     anchor), even when it is past the TTL;
//   - a count bound keeps at most MaxCheckpoints anchored rows;
//   - a TTL bound deletes anchored rows whose created_at is older than it.
//
// Events are never touched: the event log is the ledger and the checkpoint row
// is only a projection. This mirrors the PostgreSQL store method exactly, which
// answers 0 for a session with no matching rows (the kernel seam layers its
// missing-session refusal on top).

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) pruneCheckpoints(ctx context.Context, tenantID, sessionID uuid.UUID, maxCheckpoints int, ttlSeconds int64) (int64, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return 0, nil
	}
	now := microsNow()
	var pruned int64
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM checkpoints
			  WHERE tenant_id = $1 AND session_id = $2
			    AND (
			        kept_from_seq IS NULL
			        OR (
			            upto_seq <> (
			                SELECT COALESCE(max(upto_seq), -1) FROM checkpoints
			                 WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
			            )
			            AND (
			                ($3 > 0 AND upto_seq IN (
			                    SELECT upto_seq FROM (
			                        SELECT upto_seq, row_number() OVER (ORDER BY upto_seq DESC) AS rn
			                          FROM checkpoints
			                         WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
			                    ) ranked WHERE rn > $3
			                ))
			                OR
			                ($4 > 0 AND created_at < $5)
			            )
			        )
			    )`,
			tenantID.String(), sessionID.String(), maxCheckpoints, ttlSeconds, now-ttlSeconds*1_000_000)
		if err != nil {
			return fmt.Errorf("store: prune checkpoints: %w", err)
		}
		pruned = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return pruned, nil
}
