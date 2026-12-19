package kernel

// Shared session-run wake projection for the PostgreSQL and SQLite kernel
// stores. It holds the durable runs/task_cards/tenant_stop_epochs minimum the
// store schema requires while the higher layers still consume the legacy
// single-head RunPin projection (batch 1 adapter; tasks 1.4/3.x/5.5 replace
// this path with the store lifecycle creation seam).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

type kernelRunTx interface {
	Query(ctx context.Context, sql string, args ...any) (storage.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) storage.Row
	Exec(ctx context.Context, sql string, args ...any) (storage.Result, error)
}

func kernelRunPlaceholder(sqlite bool, n int) string {
	if sqlite {
		return fmt.Sprintf("?%d", n)
	}
	return fmt.Sprintf("$%d", n)
}

func kernelRunUUIDArg(sqlite bool, id uuid.UUID) any {
	if sqlite {
		return id.String()
	}
	return id
}

func kernelRunTimeArg(sqlite bool, t time.Time) any {
	if sqlite {
		return t.UTC().UnixMicro()
	}
	return t.UTC()
}

func kernelRunBoolArg(sqlite bool, v bool) any {
	if sqlite {
		if v {
			return int64(1)
		}
		return int64(0)
	}
	return v
}

func kernelRunAnyUUID(v any) (uuid.UUID, bool, error) {
	if v == nil {
		return uuid.Nil, false, nil
	}
	switch raw := v.(type) {
	case uuid.UUID:
		return raw, raw != uuid.Nil, nil
	case string:
		if raw == "" {
			return uuid.Nil, false, nil
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			return uuid.Nil, false, err
		}
		return id, id != uuid.Nil, nil
	case []byte:
		if len(raw) == 0 {
			return uuid.Nil, false, nil
		}
		id, err := uuid.Parse(string(raw))
		if err != nil {
			return uuid.Nil, false, err
		}
		return id, id != uuid.Nil, nil
	case [16]byte:
		id := uuid.UUID(raw)
		return id, id != uuid.Nil, nil
	default:
		return uuid.Nil, false, fmt.Errorf("kernel: unsupported uuid value %T", v)
	}
}

// kernelWakeRun applies the edge-wake transition inside an open session
// transaction (the session row is already locked). The transaction's dialect
// only changes placeholders and value encodings.
func kernelWakeRun(ctx context.Context, tx kernelRunTx, sqlite bool, tenantID, sessionID uuid.UUID, stateOwner string, now time.Time, inputTitle string) error {
	if stateOwner == StateOwnerExternal {
		return nil
	}
	p := func(n int) string { return kernelRunPlaceholder(sqlite, n) }
	exec := func(query string, args ...any) (storage.Result, error) {
		return tx.Exec(ctx, query, args...)
	}
	row := func(query string, args ...any) storage.Row {
		return tx.QueryRow(ctx, query, args...)
	}

	var (
		ownerRaw, headRaw, lastRaw, activeRaw any
	)
	err := row(`SELECT COALESCE(state_owner, 'keel'), head_run_id, last_run_id, active_task_id
		FROM sessions WHERE tenant_id = `+p(1)+` AND session_id = `+p(2),
		kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, sessionID)).
		Scan(&ownerRaw, &headRaw, &lastRaw, &activeRaw)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("kernel: wake read session: %w", err)
	}
	owner := "keel"
	if s, ok := ownerRaw.(string); ok && s != "" {
		owner = s
	}
	if owner == StateOwnerExternal {
		return nil
	}
	headID, hasHead, err := kernelRunAnyUUID(headRaw)
	if err != nil {
		return err
	}
	lastID, hasLast, err := kernelRunAnyUUID(lastRaw)
	if err != nil {
		return err
	}
	activeTaskID, hasActiveTask, err := kernelRunAnyUUID(activeRaw)
	if err != nil {
		return err
	}

	var (
		runID    uuid.UUID
		runHas   bool
		status   string
		hasGroup bool
		taskID   uuid.UUID
	)
	loadRun := func(byID uuid.UUID) error {
		var groupRaw any
		err := row(`SELECT run_id, status, group_id, task_id FROM runs
			WHERE tenant_id = `+p(1)+` AND run_id = `+p(2)+` AND session_id = `+p(3),
			kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, byID),
			kernelRunUUIDArg(sqlite, sessionID)).
			Scan(&runID, &status, &groupRaw, &taskID)
		if errors.Is(err, storage.ErrNotFound) {
			runHas = false
			return nil
		}
		if err != nil {
			return err
		}
		runHas = true
		_, hasGroup, err = kernelRunAnyUUID(groupRaw)
		return err
	}
	if hasHead {
		if err := loadRun(headID); err != nil {
			return fmt.Errorf("kernel: wake read head run: %w", err)
		}
	}
	if !runHas && hasLast {
		if err := loadRun(lastID); err != nil {
			return fmt.Errorf("kernel: wake read last run: %w", err)
		}
	}
	if !runHas {
		var rawRun any
		err := row(`SELECT run_id FROM runs WHERE tenant_id = `+p(1)+` AND session_id = `+p(2)+`
			ORDER BY updated_at DESC, run_id DESC LIMIT 1`,
			kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, sessionID)).Scan(&rawRun)
		if err == nil {
			id, _, parseErr := kernelRunAnyUUID(rawRun)
			if parseErr != nil {
				return parseErr
			}
			if err := loadRun(id); err != nil {
				return fmt.Errorf("kernel: wake read existing run: %w", err)
			}
		} else if !errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("kernel: wake locate run: %w", err)
		}
	}

	if !runHas {
		// No Run exists yet: materialize the tenant epoch row, the initial task
		// card, and the pending head Run atomically with the input event.
		if _, err := exec(`INSERT INTO tenant_stop_epochs (tenant_id, epoch) VALUES (`+p(1)+`, 0)
			ON CONFLICT (tenant_id) DO NOTHING`, kernelRunUUIDArg(sqlite, tenantID)); err != nil {
			return fmt.Errorf("kernel: wake ensure epoch: %w", err)
		}
		var epoch int64
		if err := row(`SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = `+p(1),
			kernelRunUUIDArg(sqlite, tenantID)).Scan(&epoch); err != nil {
			return fmt.Errorf("kernel: wake read epoch: %w", err)
		}
		cardID := activeTaskID
		cardFound := false
		if hasActiveTask {
			var raw any
			err := row(`SELECT task_id FROM task_cards WHERE tenant_id = `+p(1)+` AND session_id = `+p(2)+` AND task_id = `+p(3),
				kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, sessionID), kernelRunUUIDArg(sqlite, cardID)).Scan(&raw)
			if err == nil {
				cardFound = true
			} else if !errors.Is(err, storage.ErrNotFound) {
				return fmt.Errorf("kernel: wake active task probe: %w", err)
			}
		}
		if !cardFound {
			var raw any
			err := row(`SELECT task_id FROM task_cards WHERE tenant_id = `+p(1)+` AND session_id = `+p(2)+`
				ORDER BY CASE WHEN origin = 'session' AND parent_task_id IS NULL THEN 0 ELSE 1 END,
				         created_at, task_id LIMIT 1`,
				kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, sessionID)).Scan(&raw)
			if err == nil {
				cardID, _, err = kernelRunAnyUUID(raw)
				if err != nil {
					return err
				}
				cardFound = true
			} else if !errors.Is(err, storage.ErrNotFound) {
				return fmt.Errorf("kernel: wake task probe: %w", err)
			}
		}
		if !cardFound {
			cardID = uuid.New()
			title := strings.TrimSpace(inputTitle)
			if title == "" {
				title = "Session"
			}
			if _, err := exec(`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status,
				origin, origin_seq, created_seq, updated_seq, closed_seq, idempotency_key, created_at, updated_at)
				VALUES (`+p(1)+`,`+p(2)+`,`+p(3)+`,`+p(4)+`,'open','session',0,0,0,0,'',`+p(5)+`,`+p(5)+`)`,
				kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, sessionID),
				kernelRunUUIDArg(sqlite, cardID), title, kernelRunTimeArg(sqlite, now)); err != nil {
				return fmt.Errorf("kernel: wake initial task card: %w", err)
			}
		}
		runID = uuid.New()
		if _, err := exec(`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
			queue_reason, queue_block_reason, parent_run_id, root_run_id, created_epoch,
			start_seq, cursor_seq, read_watermark, pending_input, attempt_count, group_id,
			queue_seq, memory_bytes, last_error, created_at, updated_at)
			VALUES (`+p(1)+`,`+p(2)+`,`+p(3)+`,`+p(4)+`,'user_turn','pending',NULL,NULL,NULL,`+p(5)+`,`+p(6)+`,
			0,0,0,`+p(7)+`,0,NULL,NULL,0,NULL,`+p(8)+`,`+p(8)+`)`,
			kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, runID),
			kernelRunUUIDArg(sqlite, sessionID), kernelRunUUIDArg(sqlite, cardID),
			kernelRunUUIDArg(sqlite, runID), epoch, kernelRunBoolArg(sqlite, true),
			kernelRunTimeArg(sqlite, now)); err != nil {
			return fmt.Errorf("kernel: wake run: %w", err)
		}
		if _, err := exec(`UPDATE sessions SET head_run_id = `+p(1)+`, last_run_id = `+p(1)+`,
			active_task_id = COALESCE(active_task_id, `+p(2)+`), updated_at = `+p(3)+`
			WHERE tenant_id = `+p(4)+` AND session_id = `+p(5),
			kernelRunUUIDArg(sqlite, runID), kernelRunUUIDArg(sqlite, cardID),
			kernelRunTimeArg(sqlite, now), kernelRunUUIDArg(sqlite, tenantID),
			kernelRunUUIDArg(sqlite, sessionID)); err != nil {
			return fmt.Errorf("kernel: wake session pointers: %w", err)
		}
		return nil
	}

	if status == RunStatusRunning || status == RunStatusQueued {
		if _, err := exec(`UPDATE runs SET pending_input = `+p(1)+`, updated_at = `+p(2)+`
			WHERE tenant_id = `+p(3)+` AND run_id = `+p(4),
			kernelRunBoolArg(sqlite, true), kernelRunTimeArg(sqlite, now),
			kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, runID)); err != nil {
			return fmt.Errorf("kernel: wake active run: %w", err)
		}
	} else if (status == RunStatusDone || status == RunStatusFailed) && hasGroup {
		var queueSeq int64
		if sqlite {
			if err := row(`INSERT INTO placement_sequence (tenant_id, next_seq) VALUES (`+p(1)+`, 1)
				ON CONFLICT (tenant_id) DO UPDATE SET next_seq = placement_sequence.next_seq + 1
				RETURNING next_seq`, kernelRunUUIDArg(sqlite, tenantID)).Scan(&queueSeq); err != nil {
				return fmt.Errorf("kernel: wake placement sequence: %w", err)
			}
		} else if err := row(`SELECT nextval('runs_queue_seq')`).Scan(&queueSeq); err != nil {
			return fmt.Errorf("kernel: wake placement sequence: %w", err)
		}
		if _, err := exec(`UPDATE runs SET status = 'queued', queue_reason = 'placement',
			queue_block_reason = NULL, queue_seq = `+p(1)+`, pending_input = `+p(2)+`, updated_at = `+p(3)+`
			WHERE tenant_id = `+p(4)+` AND run_id = `+p(5)+` AND status IN ('done','failed')`,
			queueSeq, kernelRunBoolArg(sqlite, true), kernelRunTimeArg(sqlite, now),
			kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, runID)); err != nil {
			return fmt.Errorf("kernel: wake queued run: %w", err)
		}
	} else {
		if _, err := exec(`UPDATE runs SET status = 'pending', queue_reason = NULL,
			queue_block_reason = NULL, queue_seq = NULL, pending_input = `+p(1)+`, updated_at = `+p(2)+`
			WHERE tenant_id = `+p(3)+` AND run_id = `+p(4),
			kernelRunBoolArg(sqlite, true), kernelRunTimeArg(sqlite, now),
			kernelRunUUIDArg(sqlite, tenantID), kernelRunUUIDArg(sqlite, runID)); err != nil {
			return fmt.Errorf("kernel: wake pending run: %w", err)
		}
	}
	if _, err := exec(`UPDATE sessions SET head_run_id = `+p(1)+`, last_run_id = `+p(1)+`,
		active_task_id = COALESCE(active_task_id, `+p(2)+`), updated_at = `+p(3)+`
		WHERE tenant_id = `+p(4)+` AND session_id = `+p(5),
		kernelRunUUIDArg(sqlite, runID), kernelRunUUIDArg(sqlite, taskID),
		kernelRunTimeArg(sqlite, now), kernelRunUUIDArg(sqlite, tenantID),
		kernelRunUUIDArg(sqlite, sessionID)); err != nil {
		return fmt.Errorf("kernel: wake session head: %w", err)
	}
	return nil
}

// kernelInputTitle derives the initial task card title from a user.message
// payload with the same trimming/shortening rule tasklog uses for its initial
// card. Batch 1 keeps this minimal kernel wake adapter; the input-path
// migration (task 1.4) will create the ledger-backed card before committing.
func kernelInputTitle(payload []byte) string {
	var p struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return ""
	}
	text := strings.Join(strings.Fields(strings.TrimSpace(p.Text)), " ")
	if utf8.RuneCountInString(text) > 80 {
		runes := []rune(text)
		text = string(runes[:80]) + "…"
	}
	return text
}
