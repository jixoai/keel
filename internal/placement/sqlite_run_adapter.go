package placement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	keelstore "github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteAdmitRunRowTx stamps placement fields onto the session's head Run.
// The head Run is resolved/created through the durable lifecycle engine (open
// Task card validation + task.created ledger projection + head/queue rules);
// placement never inserts a raw run or task card and never revives a terminal
// Run in place. Production input paths reserve slots at claim time instead of
// calling this per-session admission helper.
func sqliteAdmitRunRowTx(ctx context.Context, tx storage.Tx, tenantID, sessionID, groupID uuid.UUID,
	queued bool, memoryBytes, nowMicros int64) error {
	run, err := keelstore.EnsurePlacementHeadRunTx(ctx, tx, true, tenantID, sessionID,
		time.UnixMicro(nowMicros).UTC())
	if err != nil {
		return fmt.Errorf("placement: ensure head run: %w", err)
	}
	if queued {
		seq := int64(0)
		if run.QueueSeq != nil {
			seq = *run.QueueSeq
		} else if seq, err = sqliteNextQueueSeqTx(ctx, tx, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE runs SET status = 'queued', queue_reason = 'placement',
			        queue_block_reason = NULL, group_id = ?3, queue_seq = ?4,
			        memory_bytes = ?5, updated_at = ?6
			  WHERE tenant_id = ?1 AND run_id = ?2`,
			tenantID.String(), run.RunID.String(), groupID.String(), seq, memoryBytes, nowMicros); err != nil {
			return fmt.Errorf("placement: enqueue run: %w", err)
		}
		return nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE runs SET
		        group_id = CASE WHEN status = 'running' THEN group_id ELSE ?3 END,
		        status = CASE WHEN status = 'running' THEN 'running' ELSE 'pending' END,
		        queue_reason = NULL, queue_block_reason = NULL, queue_seq = NULL,
		        memory_bytes = CASE WHEN status = 'running' THEN memory_bytes ELSE ?4 END,
		        updated_at = ?5
		  WHERE tenant_id = ?1 AND run_id = ?2`,
		tenantID.String(), run.RunID.String(), groupID.String(), memoryBytes, nowMicros); err != nil {
		return fmt.Errorf("placement: reserve run slot: %w", err)
	}
	return nil
}
