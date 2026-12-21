// Durable task rows and the task-event projection on SQLite.
//
// The `tasks` table is the PostgreSQL projection of internal/durable's state
// machine; `task_events` is the task.* ledger projection owned by
// internal/tasklog. Both live in the owning tenant's file, so a projection
// rebuild (delete events, delete cards, insert both) is one BEGIN IMMEDIATE
// transaction. Status is plain TEXT like PostgreSQL, and the live-task filter is
// the same five-status set; no extra CHECK turns an unexpected status into a
// constraint error.
//
// ListChildTaskCardRows is a tenant-local join (parent and child cards share the
// tenant file) with PostgreSQL's keyset order on (updated_at, task_id). The
// caller's own rebuilt projection rows are guarded against a tenant/session
// mismatch so one file can never absorb another tenant's rows.

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

const sqliteTaskColumns = `tenant_id, session_id, task_id, kind, version,
	COALESCE(input, '{}'), checkpoint, outcome, status, owner, restarts,
	started_at, ended_at, abort_requested, background, abandon_on_restart,
	created_at, updated_at`

func nullableMicros(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMicro()
}

func nullableTaskUUID(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

func sqliteTaskJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

func sqliteBool(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func scanSQLiteTask(row storage.Row) (TaskRow, error) {
	var (
		out                            TaskRow
		rawTenant, rawSession, rawTask string
		version, restarts              int64
		input, checkpoint, outcome     []byte
		owner                          sql.NullString
		startedAt, endedAt             sql.NullInt64
		abortRequested, background     int64
		abandonOnRestart               int64
		createdAt, updatedAt           int64
	)
	if err := row.Scan(&rawTenant, &rawSession, &rawTask, &out.Kind, &version,
		&input, &checkpoint, &outcome, &out.Status, &owner, &restarts,
		&startedAt, &endedAt, &abortRequested, &background, &abandonOnRestart,
		&createdAt, &updatedAt); err != nil {
		return TaskRow{}, err
	}
	var err error
	if out.TenantID, err = uuid.Parse(rawTenant); err != nil {
		return TaskRow{}, err
	}
	if out.SessionID, err = uuid.Parse(rawSession); err != nil {
		return TaskRow{}, err
	}
	if out.TaskID, err = uuid.Parse(rawTask); err != nil {
		return TaskRow{}, err
	}
	out.Version = int(version)
	out.Input = input
	out.Checkpoint = checkpoint
	out.Outcome = outcome
	if owner.Valid && owner.String != "" {
		parsed, err := uuid.Parse(owner.String)
		if err != nil {
			return TaskRow{}, err
		}
		out.Owner = &parsed
	}
	out.Restarts = int(restarts)
	if startedAt.Valid {
		started := microTime(startedAt.Int64)
		out.StartedAt = &started
	}
	if endedAt.Valid {
		ended := microTime(endedAt.Int64)
		out.EndedAt = &ended
	}
	out.AbortRequested = abortRequested != 0
	out.Background = background != 0
	out.AbandonOnRestart = abandonOnRestart != 0
	out.CreatedAt = microTime(createdAt)
	out.UpdatedAt = microTime(updatedAt)
	return out, nil
}

func (b *sqliteBackend) createTask(ctx context.Context, row TaskRow) (TaskRow, error) {
	if row.Version == 0 {
		row.Version = 1
	}
	if row.Status == "" {
		row.Status = "pending"
	}
	if len(row.Input) == 0 {
		row.Input = []byte(`{}`)
	}
	now := microsNow()
	err := b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		_, err := db.Exec(ctx,
			`INSERT INTO tasks (tenant_id, session_id, task_id, kind, version, input, checkpoint,
			                    outcome, status, owner, restarts, started_at, ended_at,
			                    abort_requested, background, abandon_on_restart, state,
			                    created_at, updated_at)
			 VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14,?15,?16,'{}',?17,?17)
			 ON CONFLICT (tenant_id, session_id, task_id) DO NOTHING`,
			row.TenantID.String(), row.SessionID.String(), row.TaskID.String(), row.Kind,
			row.Version, string(row.Input), sqliteTaskJSON(row.Checkpoint), sqliteTaskJSON(row.Outcome),
			row.Status, nullableTaskUUID(row.Owner), row.Restarts,
			nullableMicros(row.StartedAt), nullableMicros(row.EndedAt),
			sqliteBool(row.AbortRequested), sqliteBool(row.Background), sqliteBool(row.AbandonOnRestart),
			now)
		if err != nil {
			return fmt.Errorf("store: create task: %w", err)
		}
		return nil
	})
	if err != nil {
		return TaskRow{}, err
	}
	return b.getTask(ctx, row.TenantID, row.SessionID, row.TaskID)
}

func (b *sqliteBackend) getTask(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) (TaskRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return TaskRow{}, fmt.Errorf("store: get task: %w", err)
	}
	defer release()
	row, err := scanSQLiteTask(db.QueryRow(ctx,
		`SELECT `+sqliteTaskColumns+` FROM tasks
		 WHERE tenant_id=?1 AND session_id=?2 AND task_id=?3`,
		tenantID.String(), sessionID.String(), taskID.String()))
	if errors.Is(err, ErrNotFound) {
		return TaskRow{}, ErrTaskNotFound
	}
	if err != nil {
		return TaskRow{}, fmt.Errorf("store: get task: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) saveTask(ctx context.Context, row TaskRow) error {
	if len(row.Input) == 0 {
		row.Input = []byte(`{}`)
	}
	return b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE tasks SET kind=?4, version=?5, input=?6, checkpoint=?7, outcome=?8,
			                 status=?9, owner=?10, restarts=?11, started_at=?12, ended_at=?13,
			                 abort_requested=?14, background=?15, abandon_on_restart=?16, updated_at=?17
			 WHERE tenant_id=?1 AND session_id=?2 AND task_id=?3`,
			row.TenantID.String(), row.SessionID.String(), row.TaskID.String(), row.Kind,
			row.Version, string(row.Input), sqliteTaskJSON(row.Checkpoint), sqliteTaskJSON(row.Outcome),
			row.Status, nullableTaskUUID(row.Owner), row.Restarts,
			nullableMicros(row.StartedAt), nullableMicros(row.EndedAt),
			sqliteBool(row.AbortRequested), sqliteBool(row.Background), sqliteBool(row.AbandonOnRestart),
			microsNow())
		if err != nil {
			return fmt.Errorf("store: save task: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrTaskNotFound
		}
		return nil
	})
}

func (b *sqliteBackend) listTasks(ctx context.Context, tenantID, sessionID uuid.UUID, liveOnly bool) ([]TaskRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list tasks: %w", err)
	}
	defer release()
	q := `SELECT ` + sqliteTaskColumns + `
	      FROM tasks WHERE tenant_id=?1 AND session_id=?2`
	if liveOnly {
		q += ` AND status IN ('pending','running','waiting','sleeping','completing')`
	}
	q += ` ORDER BY created_at, task_id`
	rows, err := db.Query(ctx, q, tenantID.String(), sessionID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list tasks: %w", err)
	}
	defer rows.Close()
	var out []TaskRow
	for rows.Next() {
		row, err := scanSQLiteTask(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan task: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) listTasksByKindStatusAfter(ctx context.Context, tenantID uuid.UUID, kind, status string, afterCreated time.Time, afterID uuid.UUID, limit int) ([]TaskRow, error) {
	if limit <= 0 {
		return nil, nil
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list tasks by kind: %w", err)
	}
	defer release()
	q := `SELECT ` + sqliteTaskColumns + `
	     FROM tasks WHERE tenant_id=?1 AND kind=?2 AND status=?3`
	args := []any{tenantID.String(), kind, status}
	if !afterCreated.IsZero() || afterID != uuid.Nil {
		q += ` AND (created_at > ?4 OR (created_at = ?4 AND task_id > ?5))`
		args = append(args, afterCreated.UnixMicro(), afterID.String())
	}
	q += fmt.Sprintf(` ORDER BY created_at, task_id LIMIT ?%d`, len(args)+1)
	args = append(args, limit)
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list tasks by kind: %w", err)
	}
	defer rows.Close()
	var out []TaskRow
	for rows.Next() {
		row, err := scanSQLiteTask(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan task: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) insertTaskEventRow(ctx context.Context, row TaskEventRow) error {
	return b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		if _, err := db.Exec(ctx, sqliteInsertTaskEventSQL,
			row.TenantID.String(), row.SessionID.String(), row.Seq, row.TaskID.String(),
			row.Kind, sqliteTaskJSON(row.Payload)); err != nil {
			return fmt.Errorf("store: insert task event: %w", err)
		}
		return nil
	})
}

// sqliteInsertTaskEventSQL and sqliteUpsertTaskCardSQL mirror the PostgreSQL
// statements in tasks.go (the placeholder syntax differs, the semantics must
// not). Both are executed in one tenant write transaction by
// applyTaskProjection.
const sqliteInsertTaskEventSQL = `INSERT INTO task_events (tenant_id, session_id, seq, task_id, kind, payload)
	 VALUES (?1,?2,?3,?4,?5,?6)
	 ON CONFLICT (tenant_id, session_id, seq) DO NOTHING`

const sqliteUpsertTaskCardSQL = `INSERT INTO task_cards (tenant_id, session_id, task_id, parent_task_id, title, status,
	                         origin, origin_seq, created_seq, updated_seq, closed_seq, created_at, updated_at, idempotency_key)
	 VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?12,?13)
	 ON CONFLICT (tenant_id, session_id, task_id) DO UPDATE SET
	   parent_task_id = CASE WHEN excluded.updated_seq >= task_cards.updated_seq
	                         THEN COALESCE(excluded.parent_task_id, task_cards.parent_task_id)
	                         ELSE task_cards.parent_task_id END,
	   title          = CASE WHEN excluded.updated_seq >= task_cards.updated_seq THEN excluded.title ELSE task_cards.title END,
	   status         = CASE WHEN excluded.updated_seq >= task_cards.updated_seq THEN excluded.status ELSE task_cards.status END,
	   origin_seq     = CASE WHEN excluded.updated_seq >= task_cards.updated_seq THEN excluded.origin_seq ELSE task_cards.origin_seq END,
	   created_seq    = CASE WHEN excluded.created_seq > 0 AND task_cards.created_seq = 0 THEN excluded.created_seq ELSE task_cards.created_seq END,
	   updated_seq    = MAX(task_cards.updated_seq, excluded.updated_seq),
	   closed_seq     = MAX(task_cards.closed_seq, excluded.closed_seq),
	   idempotency_key = CASE WHEN excluded.idempotency_key <> '' THEN excluded.idempotency_key ELSE task_cards.idempotency_key END,
	   updated_at     = CASE WHEN excluded.updated_seq >= task_cards.updated_seq THEN ?12 ELSE task_cards.updated_at END`

// applyTaskProjection is the SQLite form of Store.ApplyTaskProjection: the
// event row and its card row land in one tenant write transaction, so a crash
// leaves either both or neither (never a card row behind its event).
func (b *sqliteBackend) applyTaskProjection(ctx context.Context, tenantID, sessionID uuid.UUID, event TaskEventRow, card *TaskCardRow) error {
	now := microsNow()
	var parent any
	cardID := uuid.Nil
	var title, status, origin, idempotencyKey string
	var originSeq, createdSeq, updatedSeq, closedSeq int64
	if card != nil {
		if card.ParentTaskID != nil {
			parent = card.ParentTaskID.String()
		}
		cardID, title, status, origin = card.TaskID, card.Title, card.Status, card.Origin
		originSeq, createdSeq, updatedSeq, closedSeq = card.OriginSeq, card.CreatedSeq, card.UpdatedSeq, card.ClosedSeq
		idempotencyKey = card.IdempotencyKey
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		if _, err := db.Exec(ctx, sqliteInsertTaskEventSQL,
			event.TenantID.String(), event.SessionID.String(), event.Seq, event.TaskID.String(),
			event.Kind, sqliteTaskJSON(event.Payload)); err != nil {
			return fmt.Errorf("store: insert task event: %w", err)
		}
		if card == nil {
			return nil
		}
		if _, err := db.Exec(ctx, sqliteUpsertTaskCardSQL,
			tenantID.String(), sessionID.String(), cardID.String(), parent, title, status,
			origin, originSeq, createdSeq, updatedSeq, closedSeq, now, idempotencyKey); err != nil {
			return fmt.Errorf("store: upsert task card: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) listSessionTaskEventRows(ctx context.Context, tenantID, sessionID uuid.UUID, kindFilter string, limit int) ([]TaskEventRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list session task events: %w", err)
	}
	defer release()
	columns := `tenant_id, session_id, seq, task_id, kind, payload, created_at`
	q := `SELECT ` + columns + ` FROM task_events
	       WHERE tenant_id=?1 AND session_id=?2` + kindFilter + ` ORDER BY seq`
	args := []any{tenantID.String(), sessionID.String()}
	if limit > 0 {
		args = append(args, limit)
		// The inner order picks the newest rows; the outer one restores ledger
		// order so a caller can fold them chronologically.
		q = `SELECT ` + columns + ` FROM (
		          SELECT ` + columns + ` FROM task_events
		           WHERE tenant_id=?1 AND session_id=?2` + kindFilter + `
		           ORDER BY seq DESC LIMIT ?3
		     ) newest ORDER BY seq`
	}
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list session task events: %w", err)
	}
	defer rows.Close()
	var out []TaskEventRow
	for rows.Next() {
		row, err := scanSQLiteTaskEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan session task event: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) listTaskEventRows(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) ([]TaskEventRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list task events: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT tenant_id, session_id, seq, task_id, kind, payload, created_at
		   FROM task_events WHERE tenant_id=?1 AND session_id=?2 AND task_id=?3
		  ORDER BY seq`, tenantID.String(), sessionID.String(), taskID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list task events: %w", err)
	}
	defer rows.Close()
	var out []TaskEventRow
	for rows.Next() {
		row, err := scanSQLiteTaskEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan task event: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func scanSQLiteTaskEvent(row storage.Row) (TaskEventRow, error) {
	var (
		event                 TaskEventRow
		rawTenant, rawSession string
		rawTask               string
		payload               []byte
		createdAt             int64
	)
	if err := row.Scan(&rawTenant, &rawSession, &event.Seq, &rawTask, &event.Kind, &payload, &createdAt); err != nil {
		return TaskEventRow{}, err
	}
	var err error
	if event.TenantID, err = uuid.Parse(rawTenant); err != nil {
		return TaskEventRow{}, err
	}
	if event.SessionID, err = uuid.Parse(rawSession); err != nil {
		return TaskEventRow{}, err
	}
	if event.TaskID, err = uuid.Parse(rawTask); err != nil {
		return TaskEventRow{}, err
	}
	event.Payload = payload
	event.CreatedAt = microTime(createdAt)
	return event, nil
}

func (b *sqliteBackend) countTaskEvents(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("store: count task events: %w", err)
	}
	defer release()
	var count int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM task_events WHERE tenant_id=?1 AND session_id=?2`,
		tenantID.String(), sessionID.String()).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count task events: %w", err)
	}
	return int(count), nil
}

// taskLedgerSeq is the SQLite form of Store.TaskLedgerSeq: the newest task.*
// sequence in the session's ledger. The partial index events_task_seq (tenant
// schema v29) keeps this probe on the task rows.
func (b *sqliteBackend) taskLedgerSeq(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int64, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("store: task ledger seq: %w", err)
	}
	defer release()
	var seq int64
	if err := db.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM events
		  WHERE tenant_id=?1 AND session_id=?2
		    AND (?3 <= 0 OR seq < ?3)
		    AND kind IN ('task.created','task.updated','task.attached',
		                 'task.detached','task.closed','task.note')`,
		tenantID.String(), sessionID.String(), beforeSeq).Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: task ledger seq: %w", err)
	}
	return seq, nil
}

// taskProjectionSeq is the SQLite form of Store.TaskProjectionSeq: the newest
// sequence the projection holds.
func (b *sqliteBackend) taskProjectionSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("store: task projection seq: %w", err)
	}
	defer release()
	var seq int64
	if err := db.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM task_events WHERE tenant_id=?1 AND session_id=?2`,
		tenantID.String(), sessionID.String()).Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: task projection seq: %w", err)
	}
	return seq, nil
}

// replaceTaskSessionProjection swaps one session's projection for a fresh one
// in a single tenant-file transaction: delete, then insert the rebuilt rows.
// A caller row tagged with another tenant/session is refused before any write:
// the file holds one tenant's ledger, so accepting it would mix files.
func (b *sqliteBackend) replaceTaskSessionProjection(ctx context.Context, tenantID, sessionID uuid.UUID, cards []TaskCardRow, events []TaskEventRow) error {
	for _, card := range cards {
		if card.TenantID != tenantID || card.SessionID != sessionID {
			return fmt.Errorf("store: task projection card %s/%s does not match tenant/session %s/%s",
				card.TenantID, card.SessionID, tenantID, sessionID)
		}
	}
	for _, event := range events {
		if event.TenantID != tenantID || event.SessionID != sessionID {
			return fmt.Errorf("store: task projection event %s/%s does not match tenant/session %s/%s",
				event.TenantID, event.SessionID, tenantID, sessionID)
		}
	}
	return b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx,
			`DELETE FROM task_events WHERE tenant_id=?1 AND session_id=?2`,
			tenantID.String(), sessionID.String()); err != nil {
			return fmt.Errorf("store: clear task events: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM task_cards WHERE tenant_id=?1 AND session_id=?2`,
			tenantID.String(), sessionID.String()); err != nil {
			return fmt.Errorf("store: clear task cards: %w", err)
		}
		for _, card := range cards {
			if _, err := tx.Exec(ctx,
				`INSERT INTO task_cards (tenant_id, session_id, task_id, parent_task_id, title, status,
				                         origin, origin_seq, created_seq, updated_seq, closed_seq, idempotency_key)
				 VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12)`,
				card.TenantID.String(), card.SessionID.String(), card.TaskID.String(),
				nullableTaskUUID(card.ParentTaskID), card.Title, card.Status,
				card.Origin, card.OriginSeq, card.CreatedSeq, card.UpdatedSeq, card.ClosedSeq, card.IdempotencyKey); err != nil {
				return fmt.Errorf("store: rewrite task projection: %w", err)
			}
		}
		for _, event := range events {
			if _, err := tx.Exec(ctx,
				`INSERT INTO task_events (tenant_id, session_id, seq, task_id, kind, payload)
				 VALUES (?1,?2,?3,?4,?5,?6)`,
				event.TenantID.String(), event.SessionID.String(), event.Seq, event.TaskID.String(),
				event.Kind, sqliteTaskJSON(event.Payload)); err != nil {
				return fmt.Errorf("store: rewrite task projection: %w", err)
			}
		}
		return nil
	})
}

func (b *sqliteBackend) listChildTaskCardRows(ctx context.Context, tenantID, parentSessionID uuid.UUID, limit int, afterUpdatedAt *time.Time, afterTaskID *uuid.UUID) ([]TaskCardRow, error) {
	if limit <= 0 {
		limit = 1
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list child task cards: %w", err)
	}
	defer release()
	q := `SELECT ` + childTaskCardColumns + `
	      FROM task_cards c
	      JOIN task_cards p ON p.tenant_id = c.tenant_id AND p.task_id = c.parent_task_id
	     WHERE c.tenant_id = ?1 AND p.session_id = ?2`
	args := []any{tenantID.String(), parentSessionID.String()}
	if afterUpdatedAt != nil && afterTaskID != nil {
		args = append(args, afterUpdatedAt.UnixMicro(), afterTaskID.String())
		q += fmt.Sprintf(" AND (c.updated_at < ?%d OR (c.updated_at = ?%d AND c.task_id < ?%d))",
			len(args)-1, len(args)-1, len(args))
	}
	args = append(args, limit)
	q += fmt.Sprintf(" ORDER BY c.updated_at DESC, c.task_id DESC LIMIT ?%d", len(args))
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list child task cards: %w", err)
	}
	defer rows.Close()
	var out []TaskCardRow
	for rows.Next() {
		row, err := scanTaskCardRowSQLite(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list child task cards: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list child task cards: %w", err)
	}
	return out, nil
}
