package store

// Input-path lifecycle primitives callable inside a caller-owned transaction.
//
// The contract kernel commits a native user.message through its own session
// transaction (sequence allocation + event insert). The durable run identity,
// task card and queue successor MUST land in that same transaction, with the
// epoch shared lock acquired BEFORE the session lock (the BeginStop lock
// order). These helpers let the kernel reuse the store's lifecycle engine
// without opening a second transaction or duplicating queue/lineage SQL.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// LifecycleTx is the transaction surface accepted by the input-path helpers.
// Both PostgreSQL storage.Tx and SQLite *TenantTransaction satisfy it.
type LifecycleTx interface {
	Query(ctx context.Context, sql string, args ...any) (storage.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) storage.Row
	Exec(ctx context.Context, sql string, args ...any) (storage.Result, error)
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// LockStopEpochSharedTx ensures the tenant stop-epoch row exists and takes the
// shared epoch lock (PostgreSQL FOR SHARE; SQLite's BEGIN IMMEDIATE already
// owns the writer lock). Callers must invoke it before locking the session row.
func LockStopEpochSharedTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID uuid.UUID, now time.Time) (int64, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return 0, err
	}
	return e.lockEpochShared(ctx)
}

// CreateRunForInputTx creates one Run inside the caller's already-locked
// session transaction using the store lifecycle state machine: open-card
// validation, immutable lineage, head normalization, and queued successor
// creation. epoch is the value returned by LockStopEpochSharedTx.
func CreateRunForInputTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, epoch int64, req CreateRunRequest, now time.Time) (CreatedRun, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return CreatedRun{}, err
	}
	state, err := e.readSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return CreatedRun{}, ErrNoSession
		}
		return CreatedRun{}, err
	}
	req.TenantID, req.SessionID = tenantID, sessionID
	return e.createRunLocked(ctx, req, epoch, &state)
}

// EnsureInputTaskCardTx resolves the session's active Task card for a new
// input inside the caller's session transaction. An open active card is reused;
// a closed active card gets one successor card (parent_task_id=closed,
// idempotency_key=successor:<closed>); a session with no card gets one minted
// initial card. Every newly created card emits a task.created ledger event in
// the same transaction (tasklog-compatible payload) and materializes both the
// task_events projection row and the task_cards row, so a projection rebuild
// reproduces the same card.
func EnsureInputTaskCardTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, inputTitle string, now time.Time) (TaskCardRow, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return TaskCardRow{}, err
	}
	state, err := e.readSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return TaskCardRow{}, ErrNoSession
		}
		return TaskCardRow{}, err
	}
	if state.ActiveTaskID != nil {
		card, ok, err := e.findTaskCardByID(ctx, *state.ActiveTaskID)
		if err != nil {
			return TaskCardRow{}, err
		}
		if ok && card.SessionID == sessionID && card.Status != "closed" {
			return card, nil
		}
		if ok && card.SessionID == sessionID && card.Status == "closed" {
			return e.createSuccessorCardTx(ctx, sessionID, card, inputTitle, now)
		}
	}
	cards, err := e.listSessionCards(ctx, sessionID)
	if err != nil {
		return TaskCardRow{}, err
	}
	var chosen *TaskCardRow
	for i := range cards {
		if cards[i].Origin == "session" && cards[i].ParentTaskID == nil {
			chosen = &cards[i]
			break
		}
	}
	if chosen == nil && len(cards) > 0 {
		chosen = &cards[0]
	}
	if chosen != nil {
		if chosen.Status == "closed" {
			return e.createSuccessorCardTx(ctx, sessionID, *chosen, inputTitle, now)
		}
		if err := e.setActiveTaskPointer(ctx, sessionID, chosen.TaskID); err != nil {
			return TaskCardRow{}, err
		}
		return *chosen, nil
	}
	return e.createInitialCardTx(ctx, sessionID, inputTitle, now)
}

func (e *lcEngine) createInitialCardTx(ctx context.Context, sessionID uuid.UUID, inputTitle string, now time.Time) (TaskCardRow, error) {
	title := inputTitle
	if title == "" {
		title = "Session"
	}
	return e.materializeInputCard(ctx, sessionID, uuid.New(), title, "", nil, sessionID.String()+":init", now)
}

func (e *lcEngine) createSuccessorCardTx(ctx context.Context, sessionID uuid.UUID, closed TaskCardRow, inputTitle string, now time.Time) (TaskCardRow, error) {
	// A closed active card may already have a closed successor chain (a task
	// closed more than once before the next input). Walk that chain until an
	// open successor is found or none exists, bounded so a corrupt cycle fails
	// closed instead of looping.
	for depth := 0; depth < 128; depth++ {
		key := "successor:" + closed.TaskID.String()
		if existing, ok, err := e.findTaskCardByKey(ctx, sessionID, key); err != nil {
			return TaskCardRow{}, err
		} else if ok {
			if existing.Status != "closed" {
				if err := e.setActiveTaskPointer(ctx, sessionID, existing.TaskID); err != nil {
					return TaskCardRow{}, err
				}
				return existing, nil
			}
			closed = existing
			continue
		}
		title := closed.Title
		if title == "" {
			title = inputTitle
		}
		if title == "" {
			title = "Session"
		}
		parent := closed.TaskID
		card, err := e.materializeInputCard(ctx, sessionID, uuid.New(), title, key, &parent,
			sessionID.String()+":successor:"+closed.TaskID.String(), now)
		if err != nil {
			return TaskCardRow{}, err
		}
		if card.Status == "closed" {
			closed = card
			continue
		}
		return card, nil
	}
	return TaskCardRow{}, errors.New("store: task successor chain exceeds the bounded depth")
}

// inputCardCreatedPayload is the task.created document shape the input path
// materializes. It is parsed back from the authoritative ledger event when a
// dedupe key already exists, so recovery can never mint a second card id.
type inputCardCreatedPayload struct {
	TaskID         string `json:"taskId"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	Origin         string `json:"origin"`
	OriginSeq      int64  `json:"originSeq"`
	ParentTaskID   string `json:"parentTaskId"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func (e *lcEngine) findCardCreatedEvent(ctx context.Context, sessionID uuid.UUID, dedupeKey string) (int64, string, []byte, bool, error) {
	if dedupeKey == "" {
		return 0, "", nil, false, nil
	}
	q := fmt.Sprintf(`SELECT seq, kind, payload FROM events
		WHERE tenant_id = %s AND session_id = %s AND dedupe_key = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	var (
		seq     int64
		kind    string
		payload []byte
	)
	err := e.tx.QueryRow(ctx, q, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), dedupeKey).
		Scan(&seq, &kind, &payload)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return 0, "", nil, false, nil
	}
	if err != nil {
		return 0, "", nil, false, fmt.Errorf("store: lookup input card event: %w", err)
	}
	return seq, kind, payload, true, nil
}

func (e *lcEngine) materializeInputCard(ctx context.Context, sessionID, taskID uuid.UUID, title, key string, parent *uuid.UUID, dedupeKey string, now time.Time) (TaskCardRow, error) {
	var seq int64
	if existingSeq, existingKind, existingPayload, found, err := e.findCardCreatedEvent(ctx, sessionID, dedupeKey); err != nil {
		return TaskCardRow{}, err
	} else if found {
		// The ledger event already exists (a prior crash after the append but
		// before the projection, or a concurrent writer). Its payload is the
		// authoritative card identity; materialize exactly that card instead of
		// minting a second task id under the ignored input arguments.
		if existingKind != EventTaskCreated {
			return TaskCardRow{}, fmt.Errorf("store: dedupe key %q names %s, not task.created", dedupeKey, existingKind)
		}
		var doc inputCardCreatedPayload
		if err := json.Unmarshal(existingPayload, &doc); err != nil {
			return TaskCardRow{}, fmt.Errorf("store: decode existing task.created payload: %w", err)
		}
		parsedID, err := uuid.Parse(doc.TaskID)
		if err != nil || parsedID == uuid.Nil {
			return TaskCardRow{}, fmt.Errorf("store: existing task.created payload has invalid taskId %q", doc.TaskID)
		}
		var parsedParent *uuid.UUID
		if doc.ParentTaskID != "" {
			pid, err := uuid.Parse(doc.ParentTaskID)
			if err != nil || pid == uuid.Nil {
				return TaskCardRow{}, fmt.Errorf("store: existing task.created payload has invalid parentTaskId %q", doc.ParentTaskID)
			}
			parsedParent = &pid
		}
		if doc.Title == "" {
			doc.Title = "Session"
		}
		if doc.Status == "" {
			doc.Status = "open"
		}
		if doc.Origin == "" {
			doc.Origin = "session"
		}
		return e.projectInputCard(ctx, sessionID, parsedID, doc.Title, doc.Status, doc.Origin,
			doc.OriginSeq, doc.IdempotencyKey, parsedParent, existingSeq, existingPayload, now)
	}
	doc := inputCardCreatedPayload{
		TaskID: taskID.String(), Title: title, Status: "open", Origin: "session", OriginSeq: 0,
		IdempotencyKey: key,
	}
	if parent != nil {
		doc.ParentTaskID = parent.String()
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return TaskCardRow{}, fmt.Errorf("store: encode task.created payload: %w", err)
	}
	seq, err = e.insertEventLocked(ctx, sessionID, EventTaskCreated, raw, dedupeKey, now)
	if err != nil {
		return TaskCardRow{}, fmt.Errorf("store: append task.created for input card: %w", err)
	}
	return e.projectInputCard(ctx, sessionID, taskID, title, "open", "session", 0, key, parent, seq, raw, now)
}

func (e *lcEngine) projectInputCard(ctx context.Context, sessionID, taskID uuid.UUID, title, status, origin string, originSeq int64, key string, parent *uuid.UUID, seq int64, raw []byte, now time.Time) (TaskCardRow, error) {
	now = e.now()
	// Projection rows: the ledger event is authoritative, and its tasklog
	// projection is the same row shape a rebuild would produce. ON CONFLICT
	// makes a replay harmless.
	te := fmt.Sprintf(`INSERT INTO task_events (tenant_id, session_id, seq, task_id, kind, payload)
		VALUES (%s,%s,%s,%s,'task.created',%s)
		ON CONFLICT (tenant_id, session_id, seq) DO NOTHING`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5))
	if _, err := e.tx.Exec(ctx, te, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID), seq,
		e.d.uuidArg(taskID), e.d.payloadArg(raw)); err != nil {
		return TaskCardRow{}, fmt.Errorf("store: project task.created event: %w", err)
	}
	cq := fmt.Sprintf(`INSERT INTO task_cards (tenant_id, session_id, task_id, parent_task_id,
		title, status, origin, origin_seq, created_seq, updated_seq, closed_seq,
		idempotency_key, created_at, updated_at)
		VALUES (%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,0,%s,%s,%s)
		ON CONFLICT DO NOTHING`,
		e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5), e.d.p(6), e.d.p(7), e.d.p(8),
		e.d.p(9), e.d.p(10), e.d.p(11), e.d.p(12), e.d.p(13))
	if _, err := e.tx.Exec(ctx, cq, e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID),
		e.d.uuidArg(taskID), e.d.uuidPtrArg(parent), title, status, origin, originSeq,
		seq, seq, key, e.d.timeArg(now), e.d.timeArg(now)); err != nil {
		return TaskCardRow{}, fmt.Errorf("store: materialize input task card: %w", err)
	}
	ug := fmt.Sprintf(`UPDATE sessions SET active_task_id = %s, updated_at = %s
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
	if _, err := e.tx.Exec(ctx, ug, e.d.uuidArg(taskID), e.d.timeArg(now),
		e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)); err != nil {
		return TaskCardRow{}, fmt.Errorf("store: set input active task pointer: %w", err)
	}
	if card, ok, err := e.findTaskCardByID(ctx, taskID); err != nil {
		return TaskCardRow{}, err
	} else if ok {
		return card, nil
	}
	card := TaskCardRow{
		TenantID: e.tenantID, SessionID: sessionID, TaskID: taskID,
		Title: title, Status: status, Origin: origin,
		OriginSeq: originSeq, CreatedSeq: seq, UpdatedSeq: seq,
		IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
	}
	if parent != nil {
		p := *parent
		card.ParentTaskID = &p
	}
	return card, nil
}

// JoinGuideInputTx attaches a guide user.message to the session's existing
// pending/running head Run instead of creating a new Run (design 2.2/1.4). It
// only updates the head's pending_input fact when the guide seq is beyond its
// read watermark; the Task binding and immutable Run identity stay unchanged.
// A queued/canceling/terminal head (or a pending spawn placeholder) returns
// joined=false, so the caller takes the normal queue/attach path.
func JoinGuideInputTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, guideSeq int64, now time.Time) (bool, error) {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return false, err
	}
	state, err := e.readSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return false, ErrNoSession
		}
		return false, err
	}
	if state.SpawnState == SpawnStatePending || state.HeadRunID == nil {
		return false, nil
	}
	head, err := e.getRun(ctx, *state.HeadRunID, false)
	if err != nil {
		if errors.Is(err, ErrRunNotFound) {
			return false, nil
		}
		return false, err
	}
	if head.Status != RunStatusPending && head.Status != RunStatusRunning {
		return false, nil
	}
	q := fmt.Sprintf(`UPDATE runs SET pending_input = true, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s
		  AND (%s = 0 OR read_watermark < %s)`, e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5))
	tag, err := e.tx.Exec(ctx, q, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(head.RunID),
		guideSeq, guideSeq)
	if err != nil {
		return false, fmt.Errorf("store: join guide input: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// The head moved out of the joinable state or its watermark already
		// covers this input: the caller must not treat it as joined (it would
		// append the guide without any Run owning it); fall back to the normal
		// append/queue Run creation path.
		return false, nil
	}
	return true, nil
}

func storeNotFound(err error) bool {
	return errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound)
}

// CanceledRunFinalizeRequest describes how a kernel finish/release converges a
// Run that has a durable stop tombstone or is already canceling/canceled.
type CanceledRunFinalizeRequest struct {
	RunID          uuid.UUID
	AttemptStatus  string // active attempt terminal status (e.g. canceled/abandoned)
	AttemptOutcome string // active attempt outcome (attempt_canceled/attempt_abandoned/...)
	Reason         string
}

// FinalizeCanceledRunTx terminalizes a fenced Run inside a session transaction
// the caller already holds: it sets Run canceled, clears queue fields, applies
// the active-attempt branch without rewriting historical attempts, writes the
// single run.canceled event, clears the session lease, and promotes or clears
// the head pointer using the lifecycle queue rules.
func FinalizeCanceledRunTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, req CanceledRunFinalizeRequest, now time.Time) error {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return err
	}
	state, err := e.readSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return ErrNoSession
		}
		return err
	}
	run, err := e.getRun(ctx, req.RunID, false)
	if err != nil {
		return err
	}
	active, hasActive, err := e.latestActiveAttempt(ctx, req.RunID)
	if err != nil {
		return err
	}
	attemptID := (*uuid.UUID)(nil)
	eventOutcome := "attempt_missing"
	if hasActive {
		aid := active.AttemptID
		attemptID = &aid
		attemptStatus := req.AttemptStatus
		if attemptStatus == "" {
			attemptStatus = AttemptStatusCanceled
		}
		attemptOutcome := req.AttemptOutcome
		if attemptOutcome == "" {
			attemptOutcome = CancelOutcomeAttemptCanceled
		}
		ua := fmt.Sprintf(`UPDATE run_attempts SET status = %s, outcome = %s,
			lease_until = NULL, ended_at = %s
			WHERE tenant_id = %s AND attempt_id = %s AND status IN ('running', 'canceling')`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4), e.d.p(5))
		if _, err := e.tx.Exec(ctx, ua, attemptStatus, attemptOutcome, e.d.timeArg(now),
			e.d.uuidArg(e.tenantID), e.d.uuidArg(active.AttemptID)); err != nil {
			return fmt.Errorf("store: finalize canceled attempt: %w", err)
		}
		eventOutcome = attemptOutcome
	} else if hist, ok, err := e.latestHistoricalAttempt(ctx, req.RunID); err != nil {
		return err
	} else if ok {
		aid := hist.AttemptID
		attemptID = &aid
		switch hist.Status {
		case AttemptStatusAbandoned:
			eventOutcome = CancelOutcomeAttemptAbandoned
		case AttemptStatusSettled, AttemptStatusFailed, AttemptStatusCanceled:
			eventOutcome = CancelOutcomeAttemptTerminal
		default:
			eventOutcome = CancelOutcomeAttemptMissing
		}
	}
	// Clear queue fields and terminalize the Run (idempotent when already canceled).
	// A stop reason is not a failure: run.canceled carries it in the event
	// payload, while last_error stays reserved for a typed attempt failure.
	ur := fmt.Sprintf(`UPDATE runs SET status = 'canceled', queue_reason = NULL,
		queue_block_reason = NULL, updated_at = %s
		WHERE tenant_id = %s AND run_id = %s`,
		e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, ur, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(req.RunID)); err != nil {
		return fmt.Errorf("store: finalize canceled run: %w", err)
	}
	qq := fmt.Sprintf(`UPDATE session_run_queue SET status = 'canceled'
		WHERE tenant_id = %s AND run_id = %s AND status <> 'canceled'`, e.d.p(1), e.d.p(2))
	if _, err := e.tx.Exec(ctx, qq, e.d.uuidArg(e.tenantID), e.d.uuidArg(req.RunID)); err != nil {
		return fmt.Errorf("store: cancel queue row after finish/release: %w", err)
	}
	// Clear the lease authority's holder window; the token remains auditable.
	sl := fmt.Sprintf(`UPDATE sessions SET lease_until = NULL, updated_at = %s
		WHERE tenant_id = %s AND session_id = %s`, e.d.p(1), e.d.p(2), e.d.p(3))
	if _, err := e.tx.Exec(ctx, sl, e.d.timeArg(now), e.d.uuidArg(e.tenantID), e.d.uuidArg(sessionID)); err != nil {
		return fmt.Errorf("store: clear lease on canceled run: %w", err)
	}
	payloadMap := map[string]any{
		"runId":        run.RunID.String(),
		"taskId":       run.TaskID.String(),
		"status":       "canceled",
		"statusBefore": run.Status,
		"statusAfter":  "canceled",
		"outcome":      eventOutcome,
	}
	if attemptID != nil {
		payloadMap["attemptId"] = attemptID.String()
	}
	if req.Reason != "" {
		payloadMap["reason"] = req.Reason
	}
	payload, err := jsonPayload(payloadMap)
	if err != nil {
		return err
	}
	if _, err := e.insertEventLocked(ctx, sessionID, "run.canceled", payload,
		"run-canceled:"+run.RunID.String(), now); err != nil {
		return err
	}
	if state.HeadRunID != nil && *state.HeadRunID == req.RunID {
		if err := e.promoteHeadLocked(ctx, &state, "canceled_finish"); err != nil {
			return err
		}
	}
	return nil
}

// PromoteTerminalHeadTx applies the session head rule after a kernel finish
// settled the head Run to a terminal status: promote the lowest non-canceled
// queued Run or clear head_run_id, in the same session transaction.
func PromoteTerminalHeadTx(ctx context.Context, tx LifecycleTx, sqlite bool, tenantID, sessionID uuid.UUID, now time.Time) error {
	e, err := newLCEngine(ctx, tx, sqlite, tenantID, now)
	if err != nil {
		return err
	}
	state, err := e.readSession(ctx, sessionID)
	if err != nil {
		if storeNotFound(err) {
			return ErrNoSession
		}
		return err
	}
	if state.HeadRunID == nil {
		return nil
	}
	run, err := e.getRun(ctx, *state.HeadRunID, false)
	if errors.Is(err, ErrRunNotFound) {
		return e.promoteHeadLocked(ctx, &state, "terminal_missing")
	}
	if err != nil {
		return err
	}
	if !TerminalRunStatus(run.Status) {
		return nil
	}
	return e.promoteHeadLocked(ctx, &state, "terminal")
}
