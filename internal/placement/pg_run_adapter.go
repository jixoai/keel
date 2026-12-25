package placement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	keelstore "github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// pgAdmitRunRowTx stamps placement fields onto the session's head Run. The
// head Run is resolved/created through the durable lifecycle engine (which
// validates an open Task card, writes task.created and applies head rules);
// placement never inserts a raw run or task card, and never revives a terminal
// Run in place. Production input paths reserve slots at claim time instead of
// calling this per-session admission helper.
func pgAdmitRunRowTx(ctx context.Context, tx storage.Tx, tenantID, sessionID, groupID uuid.UUID,
	queued bool, memoryBytes int64) error {
	run, err := keelstore.EnsurePlacementHeadRunTx(ctx, tx, false, tenantID, sessionID, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("placement: ensure head run: %w", err)
	}
	if queued {
		var seq int64
		if run.QueueSeq != nil {
			seq = *run.QueueSeq
		} else if err := tx.QueryRow(ctx, `SELECT nextval('runs_queue_seq')`).Scan(&seq); err != nil {
			return fmt.Errorf("placement: allocate queue sequence: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE runs SET status = 'queued', queue_reason = 'placement',
			        queue_block_reason = NULL, group_id = $3, queue_seq = $4,
			        memory_bytes = $5, updated_at = now()
			  WHERE tenant_id = $1 AND run_id = $2`,
			tenantID, run.RunID, groupID, seq, memoryBytes); err != nil {
			return fmt.Errorf("placement: enqueue run: %w", err)
		}
		return nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE runs SET
		        group_id = CASE WHEN status = 'running' THEN group_id ELSE $3 END,
		        status = CASE WHEN status = 'running' THEN 'running' ELSE 'pending' END,
		        queue_reason = NULL, queue_block_reason = NULL, queue_seq = NULL,
		        memory_bytes = CASE WHEN status = 'running' THEN memory_bytes ELSE $4 END,
		        updated_at = now()
		  WHERE tenant_id = $1 AND run_id = $2`,
		tenantID, run.RunID, groupID, memoryBytes); err != nil {
		return fmt.Errorf("placement: reserve run slot: %w", err)
	}
	return nil
}
