package harnessapi

// The human-facing task-card writes (jixoai/keel#54): a product caller with
// `task.write` on a session can create, update, close and note cards through
// HTTP instead of only through the run-scoped `tasks` tool.
//
//   POST  /v1/sessions/{id}/tasks                  tasklog.Create
//   PATCH /v1/sessions/{id}/tasks/{taskId}         tasklog.Update
//   POST  /v1/sessions/{id}/tasks/{taskId}/close   tasklog.Close
//   POST  /v1/sessions/{id}/tasks/{taskId}/notes   tasklog.Note
//
// The task log stays the single truth: every route calls the same service the
// tools use, so the event (task.created/updated/closed/note) is appended to the
// session ledger first and the projection follows. These handlers never touch
// task_cards or task_events, and the client event endpoint keeps its ClassEdge
// whitelist: a client cannot forge a task event by dressing it as an edge one.
//
// Ownership comes from the path session plus the authenticated tenant; nothing
// in the body can name a different tenant or session. The permission gate runs
// before the handler (accessgate: task.write on resource session), and this
// package repeats the tenant boundary check so a foreign or missing session is
// a 404 before any card is read.
//
// Idempotency: `Idempotency-Key` (or the equivalent body `requestId`) maps onto
// the task log's call id. A create derives its card id from the key, so a retry
// lands on the same card and the same event key instead of minting a second
// card; update/close/note keys dedupe their event in the kernel. The same key
// with different content is a 409, never a silent overwrite.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/tasklog"
)

// TaskWriter is the task-log write seam behind the session task routes. The
// production implementation is *tasklog.Service; a test substitutes its own.
// Nil answers 501 (not_wired) and reports the task.write capability false.
type TaskWriter interface {
	Create(ctx context.Context, scope kernel.Scope, in tasklog.CreateInput, callID string) (tasklog.Card, error)
	Update(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, in tasklog.UpdateInput, callID string) (tasklog.Card, error)
	Close(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, reason, callID string) (tasklog.Card, error)
	Note(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, text, callID string) (tasklog.Event, error)
}

// MaxTaskIdempotencyKeyLen bounds the client-supplied idempotency key. The key
// is part of the derived card id and the ledger event key, so a pathological
// length is a client error, not an unbounded row.
const MaxTaskIdempotencyKeyLen = 128

// taskCreateRequest is the POST body. parentTaskId is a pointer so an absent
// field and an empty string stay distinguishable (an empty id is a 400, not
// "no parent").
type taskCreateRequest struct {
	Title        string  `json:"title"`
	Status       string  `json:"status"`
	ParentTaskID *string `json:"parentTaskId"`
	RequestID    string  `json:"requestId"`
}

// taskUpdateRequest is the PATCH body. Nil pointers are "unchanged"; a present
// but empty parentTaskId is rejected rather than silently ignored.
type taskUpdateRequest struct {
	Title        *string `json:"title"`
	Status       *string `json:"status"`
	ParentTaskID *string `json:"parentTaskId"`
	RequestID    string  `json:"requestId"`
}

// taskCloseRequest is the close body: reason is optional.
type taskCloseRequest struct {
	Reason    string `json:"reason"`
	RequestID string `json:"requestId"`
}

// taskNoteRequest is the note body: text is required.
type taskNoteRequest struct {
	Text      string `json:"text"`
	RequestID string `json:"requestId"`
}

// TaskNoteView is the note response: the event fact, because a note does not
// change the card row.
type TaskNoteView struct {
	TaskID string    `json:"taskId"`
	Kind   string    `json:"kind"`
	Seq    int64     `json:"seq"`
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
}

func (s *Server) taskWriteRoutes() {
	s.mux.HandleFunc("POST /v1/sessions/{id}/tasks", s.createTask)
	s.mux.HandleFunc("PATCH /v1/sessions/{id}/tasks/{taskId}", s.updateTask)
	s.mux.HandleFunc("POST /v1/sessions/{id}/tasks/{taskId}/close", s.closeTask)
	s.mux.HandleFunc("POST /v1/sessions/{id}/tasks/{taskId}/notes", s.noteTask)
}

// taskWriteTarget applies the shared preamble: tenant, path session, wiring and
// the tenant boundary. A foreign or missing session is a 404, exactly like the
// read routes, before any body or card is examined.
func (s *Server) taskWriteTarget(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	if s.cfg.TaskWrites == nil {
		notWired(w, "the task write surface is not wired in this deployment")
		return uuid.Nil, uuid.Nil, false
	}
	if !s.requireSession(w, r, tenantID, sessionID) {
		return uuid.Nil, uuid.Nil, false
	}
	if !s.requireWritableSession(w, r, tenantID, sessionID) {
		return uuid.Nil, uuid.Nil, false
	}
	return tenantID, sessionID, true
}

// taskFrom parses the taskId path segment.
func taskFrom(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	taskID, err := uuid.Parse(strings.TrimSpace(r.PathValue("taskId")))
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("bad task id: %w", err))
		return uuid.Nil, false
	}
	return taskID, true
}

// optionalTaskID parses a body parentTaskId. nil stays nil (no parent; on an
// update: unchanged); a present empty/foreign value is refused by the task log.
func optionalTaskID(raw *string, field string) (*uuid.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	value := strings.TrimSpace(*raw)
	if value == "" {
		return nil, fmt.Errorf("%s must not be empty", field)
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return nil, fmt.Errorf("bad %s: %w", field, err)
	}
	return &id, nil
}

// taskCallID maps `Idempotency-Key` (or body requestId) onto the task log's
// call id. The `http:` prefix keeps an HTTP key from colliding with a model
// tool-call id or a fork suffix in the same task event key namespace. The
// length bound counts UTF-8 characters (runes), matching the API's "characters"
// wording; the derived event key still stays a bounded size.
func taskCallID(r *http.Request, bodyRequestID string) (string, error) {
	header := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	body := strings.TrimSpace(bodyRequestID)
	if header != "" && body != "" && header != body {
		return "", errors.New("Idempotency-Key and requestId must not disagree")
	}
	key := header
	if key == "" {
		key = body
	}
	if utf8.RuneCountInString(key) > MaxTaskIdempotencyKeyLen {
		return "", fmt.Errorf("idempotency key is longer than %d characters", MaxTaskIdempotencyKeyLen)
	}
	if key == "" {
		return "", nil
	}
	return "http:" + key, nil
}

// rejectClosedStatus refuses the terminal status on a create/update body.
// Closing has its own route so every close writes a task.closed event (with an
// optional reason); a task.updated carrying status=closed would leave
// closedSeq empty and bypass the close semantics.
func rejectClosedStatus(w http.ResponseWriter, status string) bool {
	if strings.TrimSpace(status) != tasklog.StatusClosed {
		return false
	}
	writeErr(w, http.StatusBadRequest, fmt.Errorf(
		`status %q must be set through POST /v1/sessions/{id}/tasks/{taskId}/close`, tasklog.StatusClosed))
	return true
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	tenantID, sessionID, ok := s.taskWriteTarget(w, r)
	if !ok {
		return
	}
	var body taskCreateRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	callID, err := taskCallID(r, body.RequestID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if rejectClosedStatus(w, body.Status) {
		return
	}
	parent, err := optionalTaskID(body.ParentTaskID, "parentTaskId")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	in := tasklog.CreateInput{
		Title: body.Title, Status: body.Status, ParentTaskID: parent,
		Origin: tasklog.OriginHuman,
		// The caller key makes a create retry converge on the same minted card
		// through task_cards.idempotency_key + the task.created payload field.
		IdempotencyKey: callID,
	}
	if parent != nil {
		// A human-created child stays in the path session; cross-session tree
		// links belong to the tool-side LinkSubagent/fork flows.
		in.ParentSessionID = &sessionID
	}
	card, err := s.cfg.TaskWrites.Create(r.Context(),
		kernel.Scope{TenantID: tenantID, SessionID: sessionID}, in, callID)
	if err != nil {
		s.writeTaskError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": taskCardView(card, false)})
}

func (s *Server) updateTask(w http.ResponseWriter, r *http.Request) {
	tenantID, sessionID, ok := s.taskWriteTarget(w, r)
	if !ok {
		return
	}
	taskID, ok := taskFrom(w, r)
	if !ok {
		return
	}
	var body taskUpdateRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	callID, err := taskCallID(r, body.RequestID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Status != nil && rejectClosedStatus(w, *body.Status) {
		return
	}
	parent, err := optionalTaskID(body.ParentTaskID, "parentTaskId")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	update := tasklog.UpdateInput{Title: body.Title, Status: body.Status, ParentTaskID: parent}
	if parent != nil {
		update.ParentSessionID = &sessionID
	}
	card, err := s.cfg.TaskWrites.Update(r.Context(),
		kernel.Scope{TenantID: tenantID, SessionID: sessionID}, taskID, update, callID)
	if err != nil {
		s.writeTaskError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": taskCardView(card, false)})
}

func (s *Server) closeTask(w http.ResponseWriter, r *http.Request) {
	tenantID, sessionID, ok := s.taskWriteTarget(w, r)
	if !ok {
		return
	}
	taskID, ok := taskFrom(w, r)
	if !ok {
		return
	}
	var body taskCloseRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	callID, err := taskCallID(r, body.RequestID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	card, err := s.cfg.TaskWrites.Close(r.Context(),
		kernel.Scope{TenantID: tenantID, SessionID: sessionID}, taskID, body.Reason, callID)
	if err != nil {
		s.writeTaskError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": taskCardView(card, false)})
}

func (s *Server) noteTask(w http.ResponseWriter, r *http.Request) {
	tenantID, sessionID, ok := s.taskWriteTarget(w, r)
	if !ok {
		return
	}
	taskID, ok := taskFrom(w, r)
	if !ok {
		return
	}
	var body taskNoteRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	callID, err := taskCallID(r, body.RequestID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	event, err := s.cfg.TaskWrites.Note(r.Context(),
		kernel.Scope{TenantID: tenantID, SessionID: sessionID}, taskID, body.Text, callID)
	if err != nil {
		s.writeTaskError(w, err)
		return
	}
	at := event.CreatedAt
	if !at.IsZero() {
		at = at.UTC()
	}
	writeJSON(w, http.StatusCreated, map[string]any{"note": TaskNoteView{
		TaskID: event.TaskID.String(),
		Kind:   event.Kind,
		Seq:    event.Seq,
		At:     at,
		Text:   strings.TrimSpace(body.Text),
	}})
}

// writeTaskError maps the task log's typed refusals onto the product API's
// status codes. A missing card (including another tenant's) is a 404; a key
// conflict is the 409 the idempotency contract promises; everything else stays
// a redacted 500.
func (s *Server) writeTaskError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tasklog.ErrInvalidTaskID),
		errors.Is(err, tasklog.ErrInvalidEvent),
		errors.Is(err, tasklog.ErrInvalidStatus),
		errors.Is(err, tasklog.ErrTaskCycle),
		errors.Is(err, tasklog.ErrTaskRequired),
		errors.Is(err, tasklog.ErrTaskKeyInvalid),
		errors.Is(err, kernel.ErrInvalidRequest):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, tasklog.ErrTaskNotFound),
		errors.Is(err, kernel.ErrNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, kernel.ErrKeyConflict),
		errors.Is(err, tasklog.ErrIdempotencyConflict),
		errors.Is(err, tasklog.ErrCardClosed):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, tasklog.ErrNoBackend):
		writeErr(w, http.StatusServiceUnavailable, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
