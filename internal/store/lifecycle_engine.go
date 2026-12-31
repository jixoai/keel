package store

// Dialect-neutral transaction engine for the durable run lifecycle. PostgreSQL
// and SQLite share the exact state machine below; only placeholders, value
// encoding and lock clauses differ (lcDialect). The transaction itself is
// supplied by internal/store/lifecycle_tx.go:
//
//   - PostgreSQL: one READ COMMITTED transaction (shared epoch lock then
//     session/run/attempt row locks in ascending key order);
//   - SQLite: one BEGIN IMMEDIATE transaction on the tenant file, whose writer
//     lock serializes epoch read, Run insert and BeginStop, with bounded retry
//     of transient busy failures.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// lcTx is the narrow transactional surface both backends provide.
type lcTx interface {
	Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error)
	QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row
	Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error)
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

type lcDialect struct {
	sqlite bool
	now    time.Time
}

func newLCDialect(sqlite bool, now time.Time) lcDialect {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return lcDialect{sqlite: sqlite, now: now.UTC()}
}

func (d lcDialect) p(n int) string {
	if d.sqlite {
		return fmt.Sprintf("?%d", n)
	}
	return fmt.Sprintf("$%d", n)
}

func (d lcDialect) uuidArg(id uuid.UUID) any {
	if d.sqlite {
		return id.String()
	}
	return id
}

func (d lcDialect) uuidPtrArg(id *uuid.UUID) any {
	if id == nil || *id == uuid.Nil {
		if d.sqlite {
			return nil
		}
		return (*uuid.UUID)(nil)
	}
	if d.sqlite {
		return id.String()
	}
	return *id
}

func (d lcDialect) textArg(s string) any { return s }

func (d lcDialect) textPtrArg(s *string) any {
	if s == nil {
		if d.sqlite {
			return nil
		}
		return (*string)(nil)
	}
	return *s
}

func (d lcDialect) timeArg(t time.Time) any {
	if d.sqlite {
		return t.UTC().UnixMicro()
	}
	return t.UTC()
}

func (d lcDialect) timePtrArg(t *time.Time) any {
	if t == nil {
		if d.sqlite {
			return nil
		}
		return (*time.Time)(nil)
	}
	return d.timeArg(*t)
}

func (d lcDialect) boolArg(v bool) any {
	if d.sqlite {
		if v {
			return int64(1)
		}
		return int64(0)
	}
	return v
}

func (d lcDialect) int64PtrArg(v *int64) any {
	if v == nil {
		if d.sqlite {
			return nil
		}
		return (*int64)(nil)
	}
	return *v
}

func (d lcDialect) payloadArg(raw []byte) any {
	if d.sqlite {
		return string(raw)
	}
	return raw
}

func (d lcDialect) forUpdate(sqlText string) string {
	if d.sqlite {
		return sqlText
	}
	return sqlText + " FOR UPDATE"
}

func (d lcDialect) forShare(sqlText string) string {
	if d.sqlite {
		return sqlText
	}
	return sqlText + " FOR SHARE"
}

func (d lcDialect) lockUpdate(sqlText string) string { return sqlText }

// lcEngine is one lifecycle transaction bound to a tenant.
type lcEngine struct {
	tx       lcTx
	d        lcDialect
	tenantID uuid.UUID
}

func newLCEngine(ctx context.Context, tx lcTx, sqlite bool, tenantID uuid.UUID, now time.Time) (*lcEngine, error) {
	if tenantID == uuid.Nil {
		return nil, ErrNoTenantScope
	}
	return &lcEngine{tx: tx, d: newLCDialect(sqlite, now), tenantID: tenantID}, nil
}

func (e *lcEngine) q(query string, args ...any) (storage.Rows, error) {
	return e.tx.Query(context.Background(), query, args...)
}

// --- timestamps / nullable scans ------------------------------------------

func (e *lcEngine) now() time.Time { return e.d.now }

func (e *lcEngine) scanTime(v any) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t.UTC()
	case sql.NullTime:
		if t.Valid {
			return t.Time.UTC()
		}
	case int64:
		return time.UnixMicro(t).UTC()
	case sql.NullInt64:
		if t.Valid {
			return time.UnixMicro(t.Int64).UTC()
		}
	}
	return time.Time{}
}

func (e *lcEngine) unixNow() int64 { return e.d.now.UnixMicro() }

// --- tenant stop epoch -----------------------------------------------------

func (e *lcEngine) ensureEpoch(ctx context.Context) error {
	q := fmt.Sprintf(`INSERT INTO tenant_stop_epochs (tenant_id, epoch) VALUES (%s, 0)
		ON CONFLICT (tenant_id) DO NOTHING`, e.d.p(1))
	if _, err := e.tx.Exec(ctx, q, e.d.uuidArg(e.tenantID)); err != nil {
		return fmt.Errorf("store: ensure tenant stop epoch: %w", err)
	}
	return nil
}

// lockEpochShared takes the shared epoch lock held to commit of the wrapping
// transaction (PostgreSQL FOR SHARE; SQLite's BEGIN IMMEDIATE already holds
// the single writer lock).
func (e *lcEngine) lockEpochShared(ctx context.Context) (int64, error) {
	if err := e.ensureEpoch(ctx); err != nil {
		return 0, err
	}
	q := e.d.forShare(fmt.Sprintf(
		`SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = %s`, e.d.p(1)))
	var epoch int64
	if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID)).Scan(&epoch); err != nil {
		return 0, fmt.Errorf("store: lock tenant stop epoch: %w", err)
	}
	return epoch, nil
}

// lockEpochExclusive takes the exclusive epoch row lock without advancing it.
// BeginStop acquires this before inserting the stop batch (whose scope columns
// take FK KEY SHARE locks), so every stop's first row lock is always the epoch.
func (e *lcEngine) lockEpochExclusive(ctx context.Context) (int64, error) {
	if err := e.ensureEpoch(ctx); err != nil {
		return 0, err
	}
	q := e.d.forUpdate(fmt.Sprintf(
		`SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = %s`, e.d.p(1)))
	var epoch int64
	if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID)).Scan(&epoch); err != nil {
		return 0, fmt.Errorf("store: lock tenant stop epoch exclusively: %w", err)
	}
	return epoch, nil
}

// incrementEpochExclusive allocates the next stop epoch with one atomic
// INSERT ... ON CONFLICT DO UPDATE ... RETURNING statement. The exclusive row
// lock is held until the transaction ends.
func (e *lcEngine) incrementEpochExclusive(ctx context.Context) (int64, error) {
	q := fmt.Sprintf(`INSERT INTO tenant_stop_epochs (tenant_id, epoch) VALUES (%s, 1)
		ON CONFLICT (tenant_id) DO UPDATE SET epoch = tenant_stop_epochs.epoch + 1
		RETURNING epoch`, e.d.p(1))
	var epoch int64
	if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID)).Scan(&epoch); err != nil {
		return 0, fmt.Errorf("store: increment tenant stop epoch: %w", err)
	}
	return epoch, nil
}

// --- sessions --------------------------------------------------------------

const lcSessionColumns = `state_owner, head_run_id, last_run_id, active_task_id,
	next_run_queue_seq, lineage_root_run_id, spawn_parent_session_id,
	spawn_parent_run_id, spawn_root_run_id, spawn_state`

func (e *lcEngine) lockSession(ctx context.Context, sessionID uuid.UUID) (SessionRunState, error) {
	q := e.d.forUpdate(fmt.Sprintf(`SELECT `+lcSessionColumns+` FROM sessions
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2)))
	state, err := e.scanSessionRow(e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)))
	if err != nil {
		return SessionRunState{}, err
	}
	state.TenantID, state.SessionID = e.tenantID, sessionID
	return state, nil
}

func (e *lcEngine) readSession(ctx context.Context, sessionID uuid.UUID) (SessionRunState, error) {
	q := fmt.Sprintf(`SELECT `+lcSessionColumns+` FROM sessions
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2))
	state, err := e.scanSessionRow(e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)))
	if err != nil {
		return SessionRunState{}, err
	}
	state.TenantID, state.SessionID = e.tenantID, sessionID
	return state, nil
}

func (e *lcEngine) scanSessionRow(row storage.Row) (SessionRunState, error) {
	var (
		state                                      SessionRunState
		head, last, active, lineage, sps, spr, srr sql.NullString
		spawnState                                 sql.NullString
		stateOwner                                 sql.NullString
		nextSeq                                    int64
	)
	if err := row.Scan(&stateOwner, &head, &last, &active, &nextSeq, &lineage,
		&sps, &spr, &srr, &spawnState); err != nil {
		return SessionRunState{}, err
	}
	state.StateOwner = "keel"
	if stateOwner.Valid && stateOwner.String != "" {
		state.StateOwner = stateOwner.String
	}
	state.HeadRunID = parseNullUUID(head)
	state.LastRunID = parseNullUUID(last)
	state.ActiveTaskID = parseNullUUID(active)
	state.NextRunQueueSeq = nextSeq
	state.LineageRootRunID = parseNullUUID(lineage)
	state.SpawnParentSessionID = parseNullUUID(sps)
	state.SpawnParentRunID = parseNullUUID(spr)
	state.SpawnRootRunID = parseNullUUID(srr)
	state.SpawnState = SpawnStateNone
	if spawnState.Valid && spawnState.String != "" {
		state.SpawnState = spawnState.String
	}
	return state, nil
}

func parseNullUUID(v sql.NullString) *uuid.UUID {
	if !v.Valid || strings.TrimSpace(v.String) == "" {
		return nil
	}
	id, err := uuid.Parse(v.String)
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}

func (e *lcEngine) setSessionHead(ctx context.Context, sessionID uuid.UUID, head *uuid.UUID) error {
	q := fmt.Sprintf(`UPDATE sessions SET head_run_id = %s, updated_at = %s
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	_, err := e.tx.Exec(ctx, q, e.d.uuidPtrArg(head), e.d.timeArg(e.now()), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))
	if err != nil {
		return fmt.Errorf("store: update session head: %w", err)
	}
	return nil
}

// --- runs ------------------------------------------------------------------

const lcRunColumns = `tenant_id, run_id, session_id, task_id, kind, status,
	COALESCE(queue_reason, ''), COALESCE(queue_block_reason, ''),
	parent_run_id, root_run_id, created_epoch, start_seq, cursor_seq,
	read_watermark, pending_input, attempt_count, group_id, queue_seq,
	memory_bytes, COALESCE(last_error, ''), created_at, updated_at`

func (e *lcEngine) scanRun(row storage.Row) (RunRecord, error) {
	var (
		r                                      RunRecord
		rawTenant, rawRun, rawSession, rawTask string
		rawParent, rawRoot, rawGroup           sql.NullString
		parent, root, group                    sql.NullString
		queueSeq                               sql.NullInt64
		pending                                int64
		readWatermark, attemptCount, memBytes  int64
		createdRaw, updatedRaw                 any
	)
	// SQLite scans TEXT ids into strings; the former PG driver also scanned uuid into
	// *string? It does not: scan into a dialect-aware raw value instead.
	if e.d.sqlite {
		if err := row.Scan(&rawTenant, &rawRun, &rawSession, &rawTask, &r.Kind, &r.Status,
			&r.QueueReason, &r.QueueBlockReason, &parent, &root, &r.CreatedEpoch,
			&r.StartSeq, &r.CursorSeq, &readWatermark, &pending, &attemptCount,
			&group, &queueSeq, &memBytes, &r.LastError, &createdRaw, &updatedRaw); err != nil {
			return RunRecord{}, err
		}
		_ = rawParent
		var err error
		if r.TenantID, err = uuid.Parse(rawTenant); err != nil {
			return RunRecord{}, err
		}
		if r.RunID, err = uuid.Parse(rawRun); err != nil {
			return RunRecord{}, err
		}
		if r.SessionID, err = uuid.Parse(rawSession); err != nil {
			return RunRecord{}, err
		}
		if r.TaskID, err = uuid.Parse(rawTask); err != nil {
			return RunRecord{}, err
		}
		if pid := parseNullUUID(parent); pid != nil {
			r.ParentRunID = pid
		}
		if rid := parseNullUUID(root); rid != nil {
			r.RootRunID = *rid
		}
		if gid := parseNullUUID(group); gid != nil {
			r.GroupID = gid
		}
		if queueSeq.Valid {
			v := queueSeq.Int64
			r.QueueSeq = &v
		}
		r.ReadWatermark = readWatermark
		r.PendingInput = pending != 0
		r.AttemptCount = int(attemptCount)
		r.MemoryBytes = memBytes
		r.CreatedAt = e.scanTime(createdRaw)
		r.UpdatedAt = e.scanTime(updatedRaw)
		return r, nil
	}
	// PostgreSQL: scan into uuid/pointers/nullable scalars.
	var (
		tenantID, runID, sessionID, taskID uuid.UUID
		rootID                             uuid.UUID
		parentID, groupID                  *uuid.UUID
		queueSeqPtr                        *int64
		pendingBool                        bool
		createdAt, updatedAt               time.Time
	)
	if err := row.Scan(&tenantID, &runID, &sessionID, &taskID, &r.Kind, &r.Status,
		&r.QueueReason, &r.QueueBlockReason, &parentID, &rootID, &r.CreatedEpoch,
		&r.StartSeq, &r.CursorSeq, &r.ReadWatermark, &pendingBool, &r.AttemptCount,
		&groupID, &queueSeqPtr, &r.MemoryBytes, &r.LastError, &createdAt, &updatedAt); err != nil {
		return RunRecord{}, err
	}
	_ = rawTenant
	_ = rawRun
	_ = rawSession
	_ = rawTask
	_ = rawParent
	_ = rawRoot
	_ = rawGroup
	_ = parent
	_ = root
	_ = group
	_ = queueSeq
	_ = pending
	_ = readWatermark
	_ = attemptCount
	_ = memBytes
	r.TenantID, r.RunID, r.SessionID, r.TaskID = tenantID, runID, sessionID, taskID
	r.ParentRunID, r.RootRunID, r.GroupID, r.QueueSeq = parentID, rootID, groupID, queueSeqPtr
	r.PendingInput = pendingBool
	r.CreatedAt, r.UpdatedAt = createdAt, updatedAt
	return r, nil
}

type activeAttemptInfo struct {
	AttemptID  uuid.UUID
	Status     string
	LeaseUntil *time.Time
	LeaseEpoch int64
}

// latestActiveAttempt returns the active (running/canceling) attempt with the
// highest lease_epoch, breaking ties by attempt_id descending (the 5.2 snapshot
// rule). Historical terminal attempts are never returned.
func (e *lcEngine) latestActiveAttempt(ctx context.Context, runID uuid.UUID) (activeAttemptInfo, bool, error) {
	q := fmt.Sprintf(`SELECT attempt_id, status, lease_until, lease_epoch FROM run_attempts
		WHERE tenant_id = %s AND run_id = %s AND status IN ('running', 'canceling')
		ORDER BY lease_epoch DESC, attempt_id DESC LIMIT 1`, e.d.p(1), e.d.p(2))
	var (
		attemptRaw any
		status     string
		leaseRaw   any
		epoch      int64
	)
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)).Scan(&attemptRaw, &status, &leaseRaw, &epoch)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return activeAttemptInfo{}, false, nil
	}
	if err != nil {
		return activeAttemptInfo{}, false, fmt.Errorf("store: read active attempt: %w", err)
	}
	aid, err := uuidFromAny(attemptRaw)
	if err != nil {
		return activeAttemptInfo{}, false, err
	}
	return activeAttemptInfo{AttemptID: aid, Status: status,
		LeaseUntil: e.scanNullTime(leaseRaw), LeaseEpoch: epoch}, true, nil
}

func (e *lcEngine) getRun(ctx context.Context, runID uuid.UUID, lock bool) (RunRecord, error) {
	q := fmt.Sprintf(`SELECT `+lcRunColumns+` FROM runs WHERE tenant_id = %s AND run_id = %s`,
		e.d.p(1), e.d.p(2))
	if lock {
		q = e.d.forUpdate(q)
	}
	r, err := e.scanRun(e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)))
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return RunRecord{}, ErrRunNotFound
	}
	if err != nil {
		return RunRecord{}, fmt.Errorf("store: get run: %w", err)
	}
	return r, nil
}

// GetRunRecord reads one Run by id.
func (s *Store) GetRunRecord(ctx context.Context, tenantID, runID uuid.UUID) (RunRecord, error) {
	var out RunRecord
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		r, err := e.getRun(ctx, runID, false)
		if err != nil {
			return err
		}
		out = r
		return nil
	})
	return out, err
}

// GetSessionRunState reads the session's durable run/task/lineage pointers.
func (s *Store) GetSessionRunState(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionRunState, error) {
	var out SessionRunState
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.readSession(ctx, sessionID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			return err
		}
		out = state
		return nil
	})
	return out, err
}

// GetHeadRunRecord returns the session's current head Run (ErrNoRun when the
// session has no head).
func (s *Store) GetHeadRunRecord(ctx context.Context, tenantID, sessionID uuid.UUID) (RunRecord, error) {
	var out RunRecord
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.readSession(ctx, sessionID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			return err
		}
		if state.HeadRunID == nil {
			return ErrNoRun
		}
		r, err := e.getRun(ctx, *state.HeadRunID, false)
		if err != nil {
			return err
		}
		out = r
		return nil
	})
	return out, err
}

// GetSessionActiveTaskID returns sessions.active_task_id (found=false when the
// pointer is NULL).
func (s *Store) GetSessionActiveTaskID(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error) {
	var out uuid.UUID
	var found bool
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.readSession(ctx, sessionID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			return err
		}
		if state.ActiveTaskID != nil {
			out, found = *state.ActiveTaskID, true
		}
		return nil
	})
	return out, found, err
}

// SetSessionActiveTask moves the session's active task pointer after verifying
// the card belongs to this session.
func (s *Store) SetSessionActiveTask(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) error {
	return s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		if _, err := e.lockSession(ctx, sessionID); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			return err
		}
		var one int64
		q := fmt.Sprintf(`SELECT 1 FROM task_cards WHERE tenant_id = %s AND session_id = %s AND task_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3))
		if err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), e.d.uuidArg(taskID)).Scan(&one); err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrTaskCardMissing
			}
			return err
		}
		uq := fmt.Sprintf(`UPDATE sessions SET active_task_id = %s, updated_at = %s
			WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		_, err := e.tx.Exec(ctx, uq, e.d.uuidArg(taskID), e.d.timeArg(e.now()), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))
		return err
	})
}

// EnsureInitialTaskCard resolves the session's active task card: an existing
// pointer that still names an open card wins; otherwise the session's initial
// card (origin=session, parent NULL) or earliest existing card is adopted; only
// a session with no card at all gets a minted initial row. This is the storage
// half of Task identity — the tasklog service owns the ledger event and the
// successor rotation, and calls this primitive for the row shape.
func (s *Store) EnsureInitialTaskCard(ctx context.Context, tenantID, sessionID uuid.UUID) (TaskCardRow, error) {
	return s.EnsureTaskCard(ctx, tenantID, sessionID, "")
}

// EnsureTaskCard is EnsureInitialTaskCard with an optional idempotency key used
// by a caller that mints a card for a specific logical creation. It is a
// low-level row helper; tasklog commits the task.created ledger fact.
func (s *Store) EnsureTaskCard(ctx context.Context, tenantID, sessionID uuid.UUID, idempotencyKey string) (TaskCardRow, error) {
	if err := ValidateTaskIdempotencyKey(idempotencyKey); err != nil {
		return TaskCardRow{}, err
	}
	var out TaskCardRow
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.lockSession(ctx, sessionID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
				return ErrNoSession
			}
			return err
		}
		card, err := e.findOrCreateSessionCardLocked(ctx, state, idempotencyKey)
		if err != nil {
			return err
		}
		out = card
		return nil
	})
	return out, err
}

func (e *lcEngine) findTaskCardByID(ctx context.Context, taskID uuid.UUID) (TaskCardRow, bool, error) {
	q := fmt.Sprintf(`SELECT `+taskCardColumns+` FROM task_cards
		WHERE tenant_id = %s AND task_id = %s`, e.d.p(1), e.d.p(2))
	row, err := scanTaskCardRowSQLiteOrPG(e, e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(taskID)))
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return TaskCardRow{}, false, nil
	}
	if err != nil {
		return TaskCardRow{}, false, err
	}
	return row, true, nil
}

func (e *lcEngine) findTaskCardByKey(ctx context.Context, sessionID uuid.UUID, key string) (TaskCardRow, bool, error) {
	q := fmt.Sprintf(`SELECT `+taskCardColumns+` FROM task_cards
		WHERE tenant_id = %s AND session_id = %s AND idempotency_key = %s AND idempotency_key <> ''`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	row, err := scanTaskCardRowSQLiteOrPG(e, e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), key))
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return TaskCardRow{}, false, nil
	}
	if err != nil {
		return TaskCardRow{}, false, err
	}
	return row, true, nil
}

func (e *lcEngine) listSessionCards(ctx context.Context, sessionID uuid.UUID) ([]TaskCardRow, error) {
	q := fmt.Sprintf(`SELECT `+taskCardColumns+` FROM task_cards
		WHERE tenant_id = %s AND session_id = %s
		ORDER BY created_at, task_id`, e.d.p(1), e.d.p(2))
	rows, err := e.tx.Query(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskCardRow
	for rows.Next() {
		card, err := scanTaskCardRowSQLiteOrPG(e, rows)
		if err != nil {
			return nil, err
		}
		out = append(out, card)
	}
	return out, rows.Err()
}

// scanTaskCardRowSQLiteOrPG avoids duplicating the task card scanner for the
// two id encodings by scanning into strings and parsing (the former PG driver scanned uuid into
// *string? it does not; so scan into `any` and normalize). The shared taskcard
// scanner in tasks.go is dialect-specific; this helper scans columns one by one
// using dialect-aware raw values.
func scanTaskCardRowSQLiteOrPG(e *lcEngine, row storage.Row) (TaskCardRow, error) {
	var out TaskCardRow
	var rawTenant, rawSession, rawTask, parent any
	var originSeq, createdSeq, updatedSeq, closedSeq int64
	var createdRaw, updatedRaw any
	if err := row.Scan(&rawTenant, &rawSession, &rawTask, &parent, &out.Title, &out.Status,
		&out.Origin, &originSeq, &createdSeq, &updatedSeq, &closedSeq, &createdRaw, &updatedRaw,
		&out.IdempotencyKey); err != nil {
		return TaskCardRow{}, err
	}
	var err error
	if out.TenantID, err = uuidFromAny(rawTenant); err != nil {
		return TaskCardRow{}, err
	}
	if out.SessionID, err = uuidFromAny(rawSession); err != nil {
		return TaskCardRow{}, err
	}
	if out.TaskID, err = uuidFromAny(rawTask); err != nil {
		return TaskCardRow{}, err
	}
	if parent != nil {
		if id, err := uuidFromAny(parent); err == nil && id != uuid.Nil {
			out.ParentTaskID = &id
		}
	}
	out.OriginSeq, out.CreatedSeq, out.UpdatedSeq, out.ClosedSeq = originSeq, createdSeq, updatedSeq, closedSeq
	out.CreatedAt, out.UpdatedAt = e.scanTime(createdRaw), e.scanTime(updatedRaw)
	return out, nil
}

func uuidFromAny(v any) (uuid.UUID, error) {
	switch raw := v.(type) {
	case uuid.UUID:
		return raw, nil
	case string:
		return uuid.Parse(raw)
	case []byte:
		return uuid.Parse(string(raw))
	case [16]byte:
		return uuid.UUID(raw), nil
	case nil:
		return uuid.Nil, nil
	default:
		return uuid.Nil, fmt.Errorf("store: unsupported uuid value %T", v)
	}
}

func (e *lcEngine) findOrCreateSessionCardLocked(ctx context.Context, state SessionRunState, idempotencyKey string) (TaskCardRow, error) {
	if idempotencyKey != "" {
		if card, ok, err := e.findTaskCardByKey(ctx, state.SessionID, idempotencyKey); err != nil {
			return TaskCardRow{}, err
		} else if ok {
			return card, nil
		}
	}
	if state.ActiveTaskID != nil {
		card, ok, err := e.findTaskCardByID(ctx, *state.ActiveTaskID)
		if err != nil {
			return TaskCardRow{}, err
		}
		if ok && card.SessionID == state.SessionID {
			if card.Status == "closed" {
				return TaskCardRow{}, ErrTaskCardClosed
			}
			return card, nil
		}
	}
	cards, err := e.listSessionCards(ctx, state.SessionID)
	if err != nil {
		return TaskCardRow{}, err
	}
	for _, card := range cards {
		if card.Origin == "session" && card.ParentTaskID == nil && card.Status != "closed" {
			if err := e.setActiveTaskPointer(ctx, state.SessionID, card.TaskID); err != nil {
				return TaskCardRow{}, err
			}
			return card, nil
		}
	}
	for _, card := range cards {
		if card.Status != "closed" {
			if err := e.setActiveTaskPointer(ctx, state.SessionID, card.TaskID); err != nil {
				return TaskCardRow{}, err
			}
			return card, nil
		}
	}
	// No card exists at all: mint the bootstrap initial card THROUGH the task
	// ledger (task.created event + projection row + active pointer), so a
	// projection rebuild reproduces the same card and no raw task_cards insert
	// bypasses tasklog.
	if idempotencyKey != "" {
		dedupe := state.SessionID.String() + ":card:" + idempotencyKey
		return e.materializeInputCard(ctx, state.SessionID, uuid.New(), "Session", idempotencyKey, nil, dedupe, e.now())
	}
	return e.createInitialCardTx(ctx, state.SessionID, "Session", e.now())
}

func (e *lcEngine) setActiveTaskPointer(ctx context.Context, sessionID, taskID uuid.UUID) error {
	q := fmt.Sprintf(`UPDATE sessions SET active_task_id = %s, updated_at = %s
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	_, err := e.tx.Exec(ctx, q, e.d.uuidArg(taskID), e.d.timeArg(e.now()), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID))
	return err
}

// validateRunTask enforces the Run→card invariant: the card exists in the same
// session and is not closed.
func (e *lcEngine) validateRunTask(ctx context.Context, sessionID, taskID uuid.UUID) error {
	q := fmt.Sprintf(`SELECT status FROM task_cards
		WHERE tenant_id = %s AND session_id = %s AND task_id = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	var status string
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), e.d.uuidArg(taskID)).Scan(&status)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return ErrTaskCardMissing
	}
	if err != nil {
		return fmt.Errorf("store: validate run task card: %w", err)
	}
	if status == "closed" {
		return ErrTaskCardClosed
	}
	return nil
}

// normalizeTerminalHeadLocked promotes the lowest non-canceled queue row or
// clears head_run_id when the current head is terminal. The session row is
// already locked in this transaction.
func (e *lcEngine) normalizeTerminalHeadLocked(ctx context.Context, state *SessionRunState) error {
	if state.HeadRunID == nil {
		return nil
	}
	head, err := e.getRun(ctx, *state.HeadRunID, false)
	if errors.Is(err, ErrRunNotFound) {
		// A dangling pointer (e.g. retention cleanup); clear it.
		if err := e.setSessionHead(ctx, state.SessionID, nil); err != nil {
			return err
		}
		state.HeadRunID = nil
		return nil
	}
	if err != nil {
		return err
	}
	if !TerminalRunStatus(head.Status) {
		return nil
	}
	return e.promoteHeadLocked(ctx, state, "head_terminal")
}

// promoteHeadLocked runs after the session's head became terminal (or was
// cleared): take the lowest non-canceled queue row, promote it to pending and
// make it head; with no queue row clear head_run_id.
func (e *lcEngine) promoteHeadLocked(ctx context.Context, state *SessionRunState, _ string) error {
	q := fmt.Sprintf(`SELECT q.seq, q.run_id FROM session_run_queue q
		JOIN runs r ON r.tenant_id = q.tenant_id AND r.run_id = q.run_id
		WHERE q.tenant_id = %s AND q.session_id = %s
		  AND q.status = 'queued' AND r.status = 'queued'
		ORDER BY q.seq LIMIT 1`, e.d.p(1), e.d.p(2))
	var (
		seq      int64
		runIDStr any
	)
	rowErr := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(state.SessionID)).Scan(&seq, &runIDStr)
	if errors.Is(rowErr, storage.ErrNotFound) || errors.Is(rowErr, ErrNotFound) {
		if err := e.setSessionHead(ctx, state.SessionID, nil); err != nil {
			return err
		}
		state.HeadRunID = nil
		return nil
	}
	if rowErr != nil {
		return fmt.Errorf("store: select queued head promotion: %w", rowErr)
	}
	runID, err := uuidFromAny(runIDStr)
	if err != nil {
		return err
	}
	now := e.now()
	uq := fmt.Sprintf(`UPDATE runs SET status = 'pending', queue_reason = NULL,
		queue_block_reason = NULL, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s AND status = 'queued'`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, uq, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(runID)); err != nil {
		return fmt.Errorf("store: promote queued run: %w", err)
	}
	qq := fmt.Sprintf(`UPDATE session_run_queue SET status = 'promoted', promoted_at = %s
		WHERE tenant_id = %s AND session_id = %s AND seq = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	if _, err := e.tx.Exec(ctx, qq, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(state.SessionID), seq); err != nil {
		return fmt.Errorf("store: mark queue row promoted: %w", err)
	}
	hq := fmt.Sprintf(`UPDATE sessions SET head_run_id = %s, updated_at = %s
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	if _, err := e.tx.Exec(ctx, hq, e.d.uuidArg(runID), e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(state.SessionID)); err != nil {
		return fmt.Errorf("store: set promoted head: %w", err)
	}
	state.HeadRunID = &runID
	return nil
}

// resolveLineage computes (parent, root) and validates a session lineage
// pointer. Top-level Runs have parent NULL and root=self; spawned child Runs
// carry the frozen root from sessions.lineage_root_run_id; spawn placeholders
// use explicit parent/root.
func (e *lcEngine) resolveLineage(ctx context.Context, state SessionRunState, runID uuid.UUID, reqParent, reqRoot *uuid.UUID) (*uuid.UUID, uuid.UUID, error) {
	if reqRoot != nil && *reqRoot != uuid.Nil {
		return reqParent, *reqRoot, nil
	}
	if reqParent != nil && *reqParent != uuid.Nil {
		parent, err := e.getRun(ctx, *reqParent, false)
		if err != nil {
			return nil, uuid.Nil, err
		}
		return reqParent, parent.RootRunID, nil
	}
	if state.LineageRootRunID != nil {
		var one int64
		q := fmt.Sprintf(`SELECT 1 FROM runs WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
		err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(*state.LineageRootRunID)).Scan(&one)
		if err == nil {
			return nil, *state.LineageRootRunID, nil
		}
		if !errors.Is(err, storage.ErrNotFound) && !errors.Is(err, ErrNotFound) {
			return nil, uuid.Nil, err
		}
		// The pointer's Run was pruned while this session has no surviving
		// descendant: start a fresh tree and repair the pointer after insert.
		if state.SpawnRootRunID != nil && *state.SpawnRootRunID != *state.LineageRootRunID {
			err = e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(*state.SpawnRootRunID)).Scan(&one)
			if err == nil {
				return nil, *state.SpawnRootRunID, nil
			}
		}
		return nil, runID, nil
	}
	if state.SpawnRootRunID != nil {
		var one int64
		q := fmt.Sprintf(`SELECT 1 FROM runs WHERE tenant_id = %s AND run_id = %s`, e.d.p(1), e.d.p(2))
		err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(*state.SpawnRootRunID)).Scan(&one)
		if err == nil {
			return nil, *state.SpawnRootRunID, nil
		}
		if !errors.Is(err, storage.ErrNotFound) && !errors.Is(err, ErrNotFound) {
			return nil, uuid.Nil, err
		}
	}
	return nil, runID, nil
}

// createRunLocked inserts a Run and applies the session head/queue rules. The
// session row is already locked in this transaction and epoch is the shared
// tenant epoch read before the session lock.
func (e *lcEngine) createRunLocked(ctx context.Context, req CreateRunRequest, epoch int64, state *SessionRunState) (CreatedRun, error) {
	if req.SessionID == uuid.Nil {
		return CreatedRun{}, ErrInvalidStopScope
	}
	if state.StateOwner == StateOwnerExternal {
		return CreatedRun{}, ErrExternalSession
	}
	if state.SpawnState == SpawnStatePending {
		return CreatedRun{}, ErrSpawnAttachRequired
	}
	kind := req.Kind
	if kind == "" {
		kind = RunKindUserTurn
	}
	if !ValidRunKind(kind) {
		return CreatedRun{}, fmt.Errorf("store: invalid run kind %q", kind)
	}
	taskID := req.TaskID
	if taskID == uuid.Nil {
		if state.ActiveTaskID == nil {
			return CreatedRun{}, ErrTaskCardMissing
		}
		taskID = *state.ActiveTaskID
	}
	if err := e.validateRunTask(ctx, state.SessionID, taskID); err != nil {
		return CreatedRun{}, err
	}
	// A terminal head must never block the next input: promote/clear it first.
	if err := e.normalizeTerminalHeadLocked(ctx, state); err != nil {
		return CreatedRun{}, err
	}
	runID := req.RunID
	if runID == uuid.Nil {
		runID = uuid.New()
	}
	parent, root, err := e.resolveLineage(ctx, *state, runID, req.ParentRunID, req.RootRunID)
	if err != nil {
		return CreatedRun{}, err
	}
	now := e.now()
	headExists := state.HeadRunID != nil
	status := RunStatusPending
	var queueReason any
	queued := false
	if headExists {
		head, err := e.getRun(ctx, *state.HeadRunID, false)
		if err != nil {
			return CreatedRun{}, err
		}
		if !TerminalRunStatus(head.Status) {
			status = RunStatusQueued
			queueReason = QueueReasonSession
			queued = true
		}
	}
	var queueSeq *int64
	if queued {
		seq := state.NextRunQueueSeq + 1
		queueSeq = &seq
	}
	// Insert the Run.
	q := fmt.Sprintf(`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
		queue_reason, queue_block_reason, parent_run_id, root_run_id, created_epoch,
		start_seq, cursor_seq, read_watermark, pending_input, attempt_count, group_id,
		queue_seq, memory_bytes, last_error, created_at, updated_at)
		VALUES (%s,%s,%s,%s,%s,%s,%s,NULL,%s,%s,%s,%s,%s,%s,%s,0,%s,%s,%s,NULL,%s,%s)`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7),
		e.d.p(8), e.d.p(9), e.d.p(10), e.d.p(11), e.d.p(12), e.d.p(12), e.d.p(13),
		e.d.p(14), e.d.p(15), e.d.p(16), e.d.p(17), e.d.p(18))
	cursor := req.StartSeq - 1
	if cursor < 0 {
		cursor = 0
	}
	if _, err := e.tx.Exec(ctx, q,
		e.d.uuidArg(e.tenantID), e.d.uuidArg(runID), e.d.uuidArg(state.SessionID),
		e.d.uuidArg(taskID), kind, status, queueReason, e.d.uuidPtrArg(parent),
		e.d.uuidArg(root), epoch, req.StartSeq, cursor, e.d.boolArg(req.PendingInput),
		e.d.uuidPtrArg(req.GroupID), e.d.int64PtrArg(queueSeq), req.MemoryBytes,
		e.d.timeArg(now), e.d.timeArg(now),
	); err != nil {
		return CreatedRun{}, fmt.Errorf("store: create run: %w", err)
	}
	if queued {
		// Update sessions.seq + last_run_id and insert the queue row.
		uq := fmt.Sprintf(`UPDATE sessions SET next_run_queue_seq = %s, last_run_id = %s,
			active_task_id = COALESCE(active_task_id, %s), updated_at = %s
			WHERE tenant_id = %s AND session_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6))
		if _, err := e.tx.Exec(ctx, uq, *queueSeq, e.d.uuidArg(runID), e.d.uuidArg(taskID),
			e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(state.SessionID)); err != nil {
			return CreatedRun{}, fmt.Errorf("store: update queued session: %w", err)
		}
		qq := fmt.Sprintf(`INSERT INTO session_run_queue (tenant_id, session_id, seq, run_id,
			status, created_epoch, enqueued_at) VALUES (%s,%s,%s,%s,'queued',%s,%s)`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6))
		if _, err := e.tx.Exec(ctx, qq, e.d.uuidArg(e.tenantID), e.d.uuidArg(state.SessionID),
			*queueSeq, e.d.uuidArg(runID), epoch, e.d.timeArg(now)); err != nil {
			return CreatedRun{}, fmt.Errorf("store: enqueue run: %w", err)
		}
		state.NextRunQueueSeq = *queueSeq
		state.LastRunID = &runID
	} else {
		hq := fmt.Sprintf(`UPDATE sessions SET head_run_id = %s, last_run_id = %s,
			active_task_id = COALESCE(active_task_id, %s), updated_at = %s
			WHERE tenant_id = %s AND session_id = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6))
		if _, err := e.tx.Exec(ctx, hq, e.d.uuidArg(runID), e.d.uuidArg(runID),
			e.d.uuidArg(taskID), e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(state.SessionID)); err != nil {
			return CreatedRun{}, fmt.Errorf("store: set session head: %w", err)
		}
		state.HeadRunID = &runID
		state.LastRunID = &runID
	}
	run := RunRecord{
		TenantID: e.tenantID, RunID: runID, SessionID: state.SessionID, TaskID: taskID,
		Kind: kind, Status: status, ParentRunID: parent, RootRunID: root,
		CreatedEpoch: epoch, StartSeq: req.StartSeq, CursorSeq: cursor, ReadWatermark: cursor,
		PendingInput: req.PendingInput, GroupID: req.GroupID, QueueSeq: queueSeq,
		MemoryBytes: req.MemoryBytes, CreatedAt: now, UpdatedAt: now,
	}
	if queued {
		run.QueueReason = QueueReasonSession
	}
	return CreatedRun{Run: run, Queued: queued, QueueSeq: queueSeq}, nil
}

// ErrSpawnAttachRequired is returned when a generic Run creation attempts to
// bypass a pending spawn placeholder; the first input must Attach.
var ErrSpawnAttachRequired = errors.New("store: pending spawn placeholder requires AttachSpawnInput")

// CreateRun creates one Run atomically with the tenant epoch shared lock and
// the session lock (the store-level equivalent of the kernel's
// BeginSessionCreatingRun seam). It validates the Task card, freezes lineage
// and applies the head/queue rules.
func (s *Store) CreateRun(ctx context.Context, req CreateRunRequest) (CreatedRun, error) {
	var out CreatedRun
	err := s.withRunCreationTx(ctx, req.TenantID, req.SessionID, func(e *lcEngine, epoch int64, state *SessionRunState) error {
		created, err := e.createRunLocked(ctx, req, epoch, state)
		if err != nil {
			return err
		}
		out = created
		return nil
	})
	return out, err
}

// spawn placeholder + attach logic lives in lifecycle_spawn.go.

// insertEventLocked writes one system-lane event into the target session
// ledger with a deterministic dedupe key, allocating seq under the session
// lock the transaction already holds. A duplicate dedupe key returns the
// existing seq without allocating a gap.
func (e *lcEngine) insertEventLocked(ctx context.Context, sessionID uuid.UUID, kind string, payload []byte, dedupeKey string, now time.Time) (int64, error) {
	if dedupeKey != "" {
		q := fmt.Sprintf(`SELECT seq FROM events WHERE tenant_id = %s AND session_id = %s AND dedupe_key = %s`,
			e.d.p(1), e.d.p(2), e.d.p(3))
		var existing int64
		err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), dedupeKey).Scan(&existing)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, storage.ErrNotFound) && !errors.Is(err, ErrNotFound) {
			return 0, fmt.Errorf("store: lookup event dedupe: %w", err)
		}
	}
	uq := fmt.Sprintf(`UPDATE sessions SET next_seq = next_seq + 1, updated_at = %s
		WHERE tenant_id = %s AND session_id = %s RETURNING next_seq - 1`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	var seq int64
	if err := e.tx.QueryRow(ctx, uq, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)).Scan(&seq); err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
			return 0, ErrNoSession
		}
		return 0, fmt.Errorf("store: allocate event seq: %w", err)
	}
	iq := fmt.Sprintf(`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
		VALUES (%s,%s,%s,%s,%s,%s,%s)`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7))
	var dedupe any
	if dedupeKey != "" {
		dedupe = dedupeKey
	}
	if _, err := e.tx.Exec(ctx, iq, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), seq,
		kind, e.d.payloadArg(payload), dedupe, e.d.timeArg(now)); err != nil {
		return 0, fmt.Errorf("store: insert lifecycle event: %w", err)
	}
	return seq, nil
}

// jsonPayload marshals a payload map deterministically (encoding/json sorts map
// keys, so tests can compare bytes).
func jsonPayload(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("store: encode lifecycle event payload: %w", err)
	}
	return raw, nil
}

// sortedUUIDStrings returns the canonical ascending session key order used by
// stop lock acquisition and diagnostics.
func sortedUUIDStrings(ids map[uuid.UUID]struct{}) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}
