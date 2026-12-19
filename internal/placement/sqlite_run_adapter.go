package placement

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteAdmitRunRowTx adapts the legacy placement admission slot onto the
// durable runs schema (batch 1 minimal adapter). The durable lifecycle's Run
// creation and placement reconciler replace this path in later batches; until
// then placement reuses the session's head/only Run row and supplies the
// required identity/card/epoch columns on first materialization.
func sqliteAdmitRunRowTx(ctx context.Context, tx storage.Tx, tenantID, sessionID, groupID uuid.UUID,
	queued bool, memoryBytes, nowMicros int64) error {
	var (
		rawRunID string
		status   string
		oldSeq   sql.NullInt64
	)
	err := tx.QueryRow(ctx,
		`SELECT run_id, status, queue_seq FROM runs
		  WHERE tenant_id = ?1 AND session_id = ?2
		  ORDER BY updated_at DESC, run_id DESC LIMIT 1`,
		tenantID.String(), sessionID.String()).Scan(&rawRunID, &status, &oldSeq)
	if errors.Is(err, storage.ErrNotFound) {
		var cardRaw string
		err = tx.QueryRow(ctx,
			`SELECT task_id FROM task_cards
			  WHERE tenant_id = ?1 AND session_id = ?2
			  ORDER BY CASE WHEN origin = 'session' AND parent_task_id IS NULL THEN 0 ELSE 1 END,
			           created_at, task_id LIMIT 1`,
			tenantID.String(), sessionID.String()).Scan(&cardRaw)
		if errors.Is(err, storage.ErrNotFound) {
			cardID := uuid.New()
			cardRaw = cardID.String()
			if _, err := tx.Exec(ctx,
				`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status, origin,
				        origin_seq, created_seq, updated_seq, closed_seq, idempotency_key, created_at, updated_at)
				 VALUES (?1,?2,?3,'Session','open','session',0,0,0,0,'',?4,?4)`,
				tenantID.String(), sessionID.String(), cardRaw, nowMicros); err != nil {
				return fmt.Errorf("placement: create initial task card: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("placement: read task card: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO tenant_stop_epochs (tenant_id, epoch) VALUES (?1, 0)
			 ON CONFLICT (tenant_id) DO NOTHING`, tenantID.String()); err != nil {
			return fmt.Errorf("placement: ensure stop epoch: %w", err)
		}
		var epoch int64
		if err := tx.QueryRow(ctx,
			`SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = ?1`, tenantID.String()).Scan(&epoch); err != nil {
			return fmt.Errorf("placement: read stop epoch: %w", err)
		}
		runID := uuid.New()
		runRaw := runID.String()
		runStatus := RunStatusPending
		var reason any
		var queueSeq any
		if queued {
			runStatus = RunStatusQueued
			reason = "placement"
			seq, err := sqliteNextQueueSeqTx(ctx, tx, tenantID)
			if err != nil {
				return err
			}
			queueSeq = seq
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
			        queue_reason, queue_block_reason, parent_run_id, root_run_id, created_epoch,
			        start_seq, cursor_seq, read_watermark, pending_input, attempt_count, group_id,
			        queue_seq, memory_bytes, last_error, created_at, updated_at)
			 VALUES (?1,?2,?3,?4,'user_turn',?5,?6,NULL,NULL,?2,?7,
			        0,0,0,0,0,?8,?9,?10,NULL,?11,?11)`,
			tenantID.String(), runRaw, sessionID.String(), cardRaw, runStatus, reason, epoch,
			groupID.String(), queueSeq, memoryBytes, nowMicros); err != nil {
			return fmt.Errorf("placement: insert run: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET head_run_id = COALESCE(head_run_id, ?3), last_run_id = ?3,
			        active_task_id = COALESCE(active_task_id, ?4), updated_at = ?5
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), runRaw, cardRaw, nowMicros); err != nil {
			return fmt.Errorf("placement: link session run: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("placement: read self run: %w", err)
	}
	if queued {
		seq := int64(0)
		if oldSeq.Valid {
			seq = oldSeq.Int64
		} else if seq, err = sqliteNextQueueSeqTx(ctx, tx, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE runs SET status = 'queued', queue_reason = 'placement',
			        queue_block_reason = NULL, group_id = ?3, queue_seq = ?4,
			        memory_bytes = ?5, updated_at = ?6
			  WHERE tenant_id = ?1 AND run_id = ?2`,
			tenantID.String(), rawRunID, groupID.String(), seq, memoryBytes, nowMicros); err != nil {
			return fmt.Errorf("placement: enqueue run: %w", err)
		}
	} else {
		if _, err := tx.Exec(ctx,
			`UPDATE runs SET
			        group_id = CASE WHEN status = 'running' THEN group_id ELSE ?3 END,
			        status = CASE WHEN status = 'running' THEN 'running' ELSE 'pending' END,
			        queue_reason = NULL, queue_block_reason = NULL, queue_seq = NULL,
			        memory_bytes = CASE WHEN status = 'running' THEN memory_bytes ELSE ?4 END,
			        updated_at = ?5
			  WHERE tenant_id = ?1 AND run_id = ?2`,
			tenantID.String(), rawRunID, groupID.String(), memoryBytes, nowMicros); err != nil {
			return fmt.Errorf("placement: reserve run slot: %w", err)
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET head_run_id = COALESCE(head_run_id, ?3), last_run_id = ?3, updated_at = ?4
		  WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String(), rawRunID, nowMicros); err != nil {
		return fmt.Errorf("placement: link session run: %w", err)
	}
	return nil
}
