package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// Durable task and submission rows.
//
// This file is the PostgreSQL projection of the task/submission state machine
// implemented in internal/durable. The durable core itself is storage-agnostic
// (it runs on an in-memory store in tests); these rows are what a Keel worker
// persists between processes. Event semantics are untouched: tasks and
// submissions are ordinary bookkeeping rows, never new event kinds.

// TaskRow is one durable task record. Input, Checkpoint and Outcome are JSON
// documents; nil means "absent" (jsonb NULL).
type TaskRow struct {
	TenantID         uuid.UUID
	SessionID        uuid.UUID
	TaskID           uuid.UUID
	Kind             string
	Version          int
	Input            json.RawMessage
	Checkpoint       json.RawMessage
	Outcome          json.RawMessage
	Status           string
	Owner            *uuid.UUID
	Restarts         int
	StartedAt        *time.Time
	EndedAt          *time.Time
	AbortRequested   bool
	Background       bool
	AbandonOnRestart bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// CreateTask inserts a task. It is idempotent by (tenant, session, task): a
// replay of the same creation returns the stored row.
func (s *Store) CreateTask(ctx context.Context, row TaskRow) (TaskRow, error) {
	if row.Version == 0 {
		row.Version = 1
	}
	if row.Status == "" {
		row.Status = "pending"
	}
	if len(row.Input) == 0 {
		row.Input = json.RawMessage(`{}`)
	}

	return s.sqlite.createTask(ctx, row)

}

// GetTask reads one task row.
func (s *Store) GetTask(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) (TaskRow, error) {

	return s.sqlite.getTask(ctx, tenantID, sessionID, taskID)

}

// ErrTaskNotFound means the task row does not exist for the tenant/session.
var ErrTaskNotFound = errors.New("store: task not found")

// SaveTask replaces every mutable field of an existing task row.
func (s *Store) SaveTask(ctx context.Context, row TaskRow) error {

	return s.sqlite.saveTask(ctx, row)

}

// ListTasks returns a session's tasks in creation order. liveOnly restricts the
// result to schedulable states.
func (s *Store) ListTasks(ctx context.Context, tenantID, sessionID uuid.UUID, liveOnly bool) ([]TaskRow, error) {

	return s.sqlite.listTasks(ctx, tenantID, sessionID, liveOnly)

}

// ListTasksByKindStatusAfter returns one tenant's tasks of a single kind and
// status in (created_at, task_id) order after a keyset cursor. It exists for
// bounded tenant-wide recovery scans (for example open decisions whose Run is
// already canceled); the ordinary task surface stays session-scoped. A zero
// cursor starts at the beginning.
func (s *Store) ListTasksByKindStatusAfter(ctx context.Context, tenantID uuid.UUID, kind, status string, afterCreated time.Time, afterID uuid.UUID, limit int) ([]TaskRow, error) {
	if limit <= 0 {
		return nil, nil
	}

	return s.sqlite.listTasksByKindStatusAfter(ctx, tenantID, kind, status, afterCreated, afterID, limit)

}

// SubmissionRow is one durable submission. EntryID/AnswerID are transcript
// entry sequences supplied by the durable core.
type SubmissionRow struct {
	TenantID     uuid.UUID
	SessionID    uuid.UUID
	SubmissionID uuid.UUID
	RequestID    string
	Type         string
	Status       string
	EntryID      *int64
	AnswerID     *int64
	Reason       string
	Detail       json.RawMessage
	Seq          *int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// CreateSubmission inserts a submission. A non-empty RequestID deduplicates per
// session; an empty RequestID gets a synthetic key so rows never collide. The
// returned row is the stored one (an existing row on a replay).
func (s *Store) CreateSubmission(ctx context.Context, row SubmissionRow) (SubmissionRow, bool, error) {

	return s.sqlite.createSubmission(ctx, row)

}

const submissionColumns = `tenant_id, session_id, submission_id, request_id, COALESCE(type,'input'),
	status, entry_id, answer_id, COALESCE(reason,''), detail, seq, created_at, updated_at`

func scanSubmission(row storage.Row) (SubmissionRow, error) {
	var out SubmissionRow
	var detail []byte
	err := row.Scan(&out.TenantID, &out.SessionID, &out.SubmissionID, &out.RequestID, &out.Type,
		&out.Status, &out.EntryID, &out.AnswerID, &out.Reason, &detail, &out.Seq,
		&out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return SubmissionRow{}, err
	}
	out.Detail = detail
	return out, nil
}

// GetSubmission reads one submission for a tenant.
func (s *Store) GetSubmission(ctx context.Context, tenantID, submissionID uuid.UUID) (SubmissionRow, error) {

	return s.sqlite.getSubmission(ctx, tenantID, submissionID)

}

// GetSubmissionByRequest reads a submission by its per-session request key.
func (s *Store) GetSubmissionByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (SubmissionRow, error) {

	return s.sqlite.getSubmissionByRequest(ctx, tenantID, sessionID, requestID)

}

// ErrSubmissionNotFound means the submission does not exist for the tenant.
var ErrSubmissionNotFound = errors.New("store: submission not found")

// SaveSubmission replaces every mutable field of an existing submission.
func (s *Store) SaveSubmission(ctx context.Context, row SubmissionRow) error {

	return s.sqlite.saveSubmission(ctx, row)

}

// ListSubmissions returns a session's submissions in creation order.
func (s *Store) ListSubmissions(ctx context.Context, tenantID, sessionID uuid.UUID) ([]SubmissionRow, error) {

	return s.sqlite.listSubmissions(ctx, tenantID, sessionID)

}

// --- task-log read models (change keel-harness-v2, spec task-log) -----------
//
// task_cards and task_events are projections of the session ledger, owned by
// internal/tasklog. The store deliberately exposes no "update the card title"
// operation: a projection row is replaced from the log (Rebuild) or advanced by
// the one event that just committed (Upsert/Insert). Nothing here is a second
// source of truth, and a stray row written around the ledger is removed by the
// next rebuild (the consistency test pins that).

// TaskCardRow is one current-state task card.
type TaskCardRow struct {
	TenantID       uuid.UUID
	SessionID      uuid.UUID
	TaskID         uuid.UUID
	ParentTaskID   *uuid.UUID
	Title          string
	Status         string
	Origin         string
	OriginSeq      int64
	CreatedSeq     int64
	UpdatedSeq     int64
	ClosedSeq      int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
	IdempotencyKey string
}

// TaskEventRow is one materialized task.* event. Seq is the ledger sequence.
type TaskEventRow struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	Seq       int64
	TaskID    uuid.UUID
	Kind      string
	Payload   json.RawMessage
	CreatedAt time.Time
}

// ErrTaskCardNotFound means the card does not exist for the tenant scope.
var ErrTaskCardNotFound = errors.New("store: task card not found")

const taskCardColumns = `tenant_id, session_id, task_id, parent_task_id, title, status,
	origin, origin_seq, created_seq, updated_seq, closed_seq, created_at, updated_at, idempotency_key`

func scanTaskCardRow(row storage.Row) (TaskCardRow, error) {
	var out TaskCardRow
	err := row.Scan(&out.TenantID, &out.SessionID, &out.TaskID, &out.ParentTaskID, &out.Title,
		&out.Status, &out.Origin, &out.OriginSeq, &out.CreatedSeq, &out.UpdatedSeq,
		&out.ClosedSeq, &out.CreatedAt, &out.UpdatedAt, &out.IdempotencyKey)
	if err != nil {
		return TaskCardRow{}, err
	}
	return out, nil
}

// GetTaskCardRow reads one card inside a session.
func (s *Store) GetTaskCardRow(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) (TaskCardRow, error) {

	return s.sqlite.getTaskCardRow(ctx, tenantID, sessionID, taskID)

}

// GetTaskCardRowByID reads one card by its tenant-wide task id (a parent may
// live in another session, so the parent lookup cannot assume the session).
func (s *Store) GetTaskCardRowByID(ctx context.Context, tenantID, taskID uuid.UUID) (TaskCardRow, error) {

	return s.sqlite.getTaskCardRowByID(ctx, tenantID, taskID)

}

// ListTaskCardRows lists cards of one tenant. sessionID/parentTaskID nil mean
// "any"; status "" means "any". The order is stable (updated_at, task_id).
func (s *Store) ListTaskCardRows(ctx context.Context, tenantID uuid.UUID, sessionID, parentTaskID *uuid.UUID, status string) ([]TaskCardRow, error) {

	return s.sqlite.listTaskCardRows(ctx, tenantID, sessionID, parentTaskID, status)

}

// ListTaskCardRowsInCreationOrder lists at most limit cards of one session in
// ledger creation order (the tree's top-down order). A limit <= 0 reads every
// card. The panel's own-card read is a page: the bound is applied in SQL so a
// session with a pathological card count never materializes all of them.
func (s *Store) ListTaskCardRowsInCreationOrder(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]TaskCardRow, error) {

	return s.sqlite.listTaskCardRowsInCreationOrder(ctx, tenantID, sessionID, limit)

}

const childTaskCardColumns = `c.tenant_id, c.session_id, c.task_id, c.parent_task_id, c.title, c.status,
	c.origin, c.origin_seq, c.created_seq, c.updated_seq, c.closed_seq, c.created_at, c.updated_at, c.idempotency_key`

// taskCardQuerier is the query seam both the operator pool and a tenant
// transaction satisfy.
type taskCardQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (storage.Rows, error)
}

// ListChildTaskCardRows lists the cards whose parentTaskId points at a card of
// parentSessionID. The child row keeps living in the child session; the join is
// the projection relation, not a copy. Ordering is newest activity first, with
// a keyset cursor on (updated_at, task_id).
//
// When the deployment carries the RLS tenant pool the read runs inside a
// tenant-scoped transaction: the tenant predicate and the policy both apply.
func (s *Store) ListChildTaskCardRows(ctx context.Context, tenantID, parentSessionID uuid.UUID, limit int, afterUpdatedAt *time.Time, afterTaskID *uuid.UUID) ([]TaskCardRow, error) {

	return s.sqlite.listChildTaskCardRows(ctx, tenantID, parentSessionID, limit, afterUpdatedAt, afterTaskID)

}

// ListSessionTaskEventRows returns the newest limit projected task.* events of
// one session, in ledger order (limit <= 0 reads every event). It is the
// panel's stream read: one session's task memory, nothing copied from another
// session's ledger. The newest page is selected in SQL, so an older row the
// panel never renders is not even loaded — and a corrupt old payload outside
// that page cannot fail the read.
func (s *Store) ListSessionTaskEventRows(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]TaskEventRow, error) {
	return s.listSessionTaskEventRows(ctx, tenantID, sessionID, "", limit)
}

// ListSessionTaskAttachmentEventRows returns the newest limit attach/detach
// events of one session in ledger order (limit <= 0 reads every one). The
// panel folds its live resource set from this page, so the fold is bounded
// independently of the displayed event stream.
func (s *Store) ListSessionTaskAttachmentEventRows(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]TaskEventRow, error) {
	return s.listSessionTaskEventRows(ctx, tenantID, sessionID,
		` AND kind IN ('task.attached', 'task.detached')`, limit)
}

func (s *Store) listSessionTaskEventRows(ctx context.Context, tenantID, sessionID uuid.UUID, kindFilter string, limit int) ([]TaskEventRow, error) {

	return s.sqlite.listSessionTaskEventRows(ctx, tenantID, sessionID, kindFilter, limit)

	// The inner order picks the newest rows; the outer one restores ledger
	// order so a caller can fold them chronologically.

}

// ListTaskEventRows returns the events of one card in ledger order.
func (s *Store) ListTaskEventRows(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) ([]TaskEventRow, error) {

	return s.sqlite.listTaskEventRows(ctx, tenantID, sessionID, taskID)

}

// insertTaskEventSQL is the projection half of one task event: the ledger
// sequence is the primary key, so a repeated insert is a no-op.
const insertTaskEventSQL = `INSERT INTO task_events (tenant_id, session_id, seq, task_id, kind, payload)
	 VALUES ($1,$2,$3,$4,$5,$6)
	 ON CONFLICT (tenant_id, session_id, seq) DO NOTHING`

// upsertTaskCardSQL advances one card. An event out of order (an older seq than
// the row already carries) never rewrites newer state: the row is the
// projection of the highest sequence applied so far.
const upsertTaskCardSQL = `INSERT INTO task_cards (tenant_id, session_id, task_id, parent_task_id, title, status,
	                         origin, origin_seq, created_seq, updated_seq, closed_seq, idempotency_key)
	 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
	 ON CONFLICT (tenant_id, session_id, task_id) DO UPDATE SET
	   parent_task_id = CASE WHEN EXCLUDED.updated_seq >= task_cards.updated_seq
	                         THEN COALESCE(EXCLUDED.parent_task_id, task_cards.parent_task_id)
	                         ELSE task_cards.parent_task_id END,
	   title          = CASE WHEN EXCLUDED.updated_seq >= task_cards.updated_seq THEN EXCLUDED.title ELSE task_cards.title END,
	   status         = CASE WHEN EXCLUDED.updated_seq >= task_cards.updated_seq THEN EXCLUDED.status ELSE task_cards.status END,
	   origin_seq     = CASE WHEN EXCLUDED.updated_seq >= task_cards.updated_seq THEN EXCLUDED.origin_seq ELSE task_cards.origin_seq END,
	   created_seq    = CASE WHEN EXCLUDED.created_seq > 0 AND task_cards.created_seq = 0 THEN EXCLUDED.created_seq ELSE task_cards.created_seq END,
	   updated_seq    = GREATEST(task_cards.updated_seq, EXCLUDED.updated_seq),
	   closed_seq     = GREATEST(task_cards.closed_seq, EXCLUDED.closed_seq),
	   idempotency_key = CASE WHEN EXCLUDED.idempotency_key <> '' THEN EXCLUDED.idempotency_key ELSE task_cards.idempotency_key END,
	   updated_at     = CASE WHEN EXCLUDED.updated_seq >= task_cards.updated_seq THEN now() ELSE task_cards.updated_at END`

// ApplyTaskProjection materializes one committed task event together with the
// card row it produced, in a single transaction.
//
// It exists because the two rows are one fact (jixoai/keel#137): a crash between
// the event insert and the card upsert used to leave a projection whose event
// stream is current while a card row still carries the previous title/status,
// a state a head comparison cannot see and a reader could answer from. With the
// pair atomic, the only crash state is "neither row", which is exactly what the
// projection head probe detects and repairs from the ledger.
//
// card is nil for the event kinds that do not change a card (attach/detach/
// note); the event row is still materialized. Rows tagged with another tenant
// or session are refused before any write.
func (s *Store) ApplyTaskProjection(ctx context.Context, tenantID, sessionID uuid.UUID, event TaskEventRow, card *TaskCardRow) error {
	if event.TenantID != tenantID || event.SessionID != sessionID {
		return fmt.Errorf("store: task projection event %s/%s does not match tenant/session %s/%s",
			event.TenantID, event.SessionID, tenantID, sessionID)
	}
	if card != nil && (card.TenantID != tenantID || card.SessionID != sessionID) {
		return fmt.Errorf("store: task projection card %s/%s does not match tenant/session %s/%s",
			card.TenantID, card.SessionID, tenantID, sessionID)
	}

	return s.sqlite.applyTaskProjection(ctx, tenantID, sessionID, event, card)

}

// UpsertTaskCardRow advances one card. An event out of order (an older seq than
// the row already carries) never rewrites newer state: the row is the
// projection of the highest sequence applied so far.
func (s *Store) UpsertTaskCardRow(ctx context.Context, row TaskCardRow) error {

	return s.sqlite.upsertTaskCardRow(ctx, row)

}

// InsertTaskEventRow records the projection row of one already-committed
// ledger event. Repeats are no-ops (the primary key is the ledger sequence).
// Write paths use ApplyTaskProjection instead so the event and its card row
// land together; this method stays for fixtures and for event kinds that carry
// no card change.
func (s *Store) InsertTaskEventRow(ctx context.Context, row TaskEventRow) error {

	return s.sqlite.insertTaskEventRow(ctx, row)

}

// ReplaceTaskSessionProjection swaps one session's projection for a fresh one in
// a single transaction: delete, then insert the rebuilt rows. Rebuilds are
// therefore idempotent (running twice yields the same rows), and a crash can
// leave either the old or the new projection, never a mixture.
func (s *Store) ReplaceTaskSessionProjection(ctx context.Context, tenantID, sessionID uuid.UUID, cards []TaskCardRow, events []TaskEventRow) error {

	return s.sqlite.replaceTaskSessionProjection(ctx, tenantID, sessionID, cards, events)

	// PostgreSQL-only escape hatch: SendBatch has no contract operation in
	// Phase 0. A non-PostgreSQL adapter fails closed instead of silently
	// falling back to per-row Exec (which would change the transaction's
	// round-trip and failure semantics).

}

// CountTaskEvents returns how many task events the projection holds for a
// session (the consistency test compares it with the ledger count).
func (s *Store) CountTaskEvents(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {

	return s.sqlite.countTaskEvents(ctx, tenantID, sessionID)

}

// TaskLedgerSeq returns the newest ledger sequence of a task.* event in a
// session, or 0 when the session has none.
//
// It is the staleness probe of the task projection (jixoai/keel#137): the
// projection is stale when TaskProjectionSeq is behind this number, which is
// exactly the window a crash between the ledger commit and the projection
// upsert leaves open. The read is an indexed MAX over the session's ledger
// (the `events` primary key is (tenant, session, seq)), so it costs one bounded
// lookup. A maintained "projected head" column would be cheaper to read but
// would be a second source of truth next to the ledger; the ledger is already
// the only truth, and its MAX is derivable.
func (s *Store) TaskLedgerSeq(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int64, error) {

	return s.sqlite.taskLedgerSeq(ctx, tenantID, sessionID, beforeSeq)

}

// TaskProjectionSeq returns the newest sequence the task projection holds for a
// session, or 0 when the projection has no row.
//
// Every task_events row carries the ledger sequence it materializes, so the
// projection's own MAX is its head. Comparing it with TaskLedgerSeq answers
// "is the projection behind the ledger" without a second ledger, a change
// counter or a full-table scan.
func (s *Store) TaskProjectionSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {

	return s.sqlite.taskProjectionSeq(ctx, tenantID, sessionID)

}

func jsonOrNil(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return []byte(raw)
}
