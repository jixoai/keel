package harnessext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// decisionTaskKind is the bookkeeping kind used for decision rows. It is not an
// event kind: decisions never enter the kernel's event log. Reusing the tasks
// table keeps the schema untouched (no migration, no new table) while giving
// the answer journal a durable home.
const decisionTaskKind = "keel.decision"

// decisionDoc is the Input document of a decision task row.
type decisionDoc struct {
	RequestID string `json:"requestId"`
	// RunID/AttemptID keep the durable execution attribution with the question
	// (the tasks row needs no schema change).
	RunID         string             `json:"runId,omitempty"`
	AttemptID     string             `json:"attemptId,omitempty"`
	Kind          string             `json:"kind"`
	Prompt        string             `json:"prompt"`
	Options       []DecisionOption   `json:"options,omitempty"`
	Questions     []DecisionQuestion `json:"questions,omitempty"`
	AllowFreeText bool               `json:"allowFreeText,omitempty"`
	// Answers persists the per-question answers of a multi-question decision.
	// The Input document is rewritten on every Save, so a partial lock survives
	// a restart without a schema change.
	Answers map[string]DecisionAnswer `json:"answers,omitempty"`
	// Sensitive is the opener-declared masking marker. Omitted/false is the
	// plain-input default.
	Sensitive bool      `json:"sensitive,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Deadline  time.Time `json:"deadline"`
	// Paused/PausedAt persist the server-owned countdown freeze. The remaining
	// time is Deadline - PausedAt; a paused row never expires.
	Paused   bool       `json:"paused,omitempty"`
	PausedAt *time.Time `json:"pausedAt,omitempty"`
}

// decisionJournal is the Checkpoint document of a decision task row.
type decisionJournal struct {
	Events []DecisionEvent `json:"events"`
}

// MemoryDecisionStore keeps decisions in process memory. It is the test double
// and the degraded no-database mode; a restart loses its rows.
type MemoryDecisionStore struct {
	mu   sync.Mutex
	rows map[string]DecisionRow
}

// NewMemoryDecisionStore builds an empty in-memory store.
func NewMemoryDecisionStore() *MemoryDecisionStore {
	return &MemoryDecisionStore{rows: make(map[string]DecisionRow)}
}

// Create inserts a row unless the same decision already exists.
func (s *MemoryDecisionStore) Create(_ context.Context, row DecisionRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := decisionKey(row.TenantID, row.SessionID, row.DecisionID)
	if _, exists := s.rows[key]; exists {
		return nil
	}
	s.rows[key] = copyDecisionRow(row)
	return nil
}

// Get reads one row.
func (s *MemoryDecisionStore) Get(_ context.Context, tenantID, sessionID, decisionID uuid.UUID) (DecisionRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[decisionKey(tenantID, sessionID, decisionID)]
	if !ok {
		return DecisionRow{}, ErrDecisionNotFound
	}
	return copyDecisionRow(row), nil
}

// Save replaces an existing row.
func (s *MemoryDecisionStore) Save(_ context.Context, row DecisionRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := decisionKey(row.TenantID, row.SessionID, row.DecisionID)
	if _, ok := s.rows[key]; !ok {
		return ErrDecisionNotFound
	}
	s.rows[key] = copyDecisionRow(row)
	return nil
}

// List returns the session's rows.
func (s *MemoryDecisionStore) List(_ context.Context, tenantID, sessionID uuid.UUID) ([]DecisionRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]DecisionRow, 0)
	for _, row := range s.rows {
		if row.TenantID == tenantID && row.SessionID == sessionID {
			out = append(out, copyDecisionRow(row))
		}
	}
	return out, nil
}

// ListOpenDecisions returns the tenant's open decision rows after the keyset
// cursor, in creation order. It is the bounded recovery-sweep page.
func (s *MemoryDecisionStore) ListOpenDecisions(_ context.Context, tenantID uuid.UUID, afterCreated time.Time, afterID uuid.UUID, limit int) ([]DecisionRow, error) {
	if limit <= 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := make([]DecisionRow, 0)
	for _, row := range s.rows {
		if row.TenantID != tenantID || row.Status != DecisionOpen {
			continue
		}
		if row.CreatedAt.Before(afterCreated) ||
			(row.CreatedAt.Equal(afterCreated) && row.DecisionID.String() <= afterID.String()) {
			continue
		}
		rows = append(rows, copyDecisionRow(row))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].DecisionID.String() < rows[j].DecisionID.String()
		}
		return rows[i].CreatedAt.Before(rows[j].CreatedAt)
	})
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

func copyDecisionRow(row DecisionRow) DecisionRow {
	row.Options = append([]DecisionOption(nil), row.Options...)
	row.Questions = copyDecisionQuestions(row.Questions)
	row.Answers = copyDecisionAnswers(row.Answers)
	events := make([]DecisionEvent, len(row.Events))
	for i, event := range row.Events {
		events[i] = event
		if event.Answer != nil {
			answer := *event.Answer
			events[i].Answer = &answer
		}
	}
	row.Events = events
	if row.Answer != nil {
		answer := *row.Answer
		row.Answer = &answer
	}
	if row.AnsweredAt != nil {
		at := *row.AnsweredAt
		row.AnsweredAt = &at
	}
	if row.PausedAt != nil {
		at := *row.PausedAt
		row.PausedAt = &at
	}
	return row
}

// TasksDecisionStore persists decision rows through internal/store's tasks
// bookkeeping table. It is the production store: durable answers, no schema
// change, no event-kind change.
type TasksDecisionStore struct {
	store *store.Store
}

// NewTasksDecisionStore wraps a store.
func NewTasksDecisionStore(st *store.Store) *TasksDecisionStore {
	return &TasksDecisionStore{store: st}
}

// Create inserts the decision as a task row (idempotent by decision id).
func (s *TasksDecisionStore) Create(ctx context.Context, row DecisionRow) error {
	input, err := encodeDecisionDoc(row)
	if err != nil {
		return err
	}
	checkpoint, err := json.Marshal(decisionJournal{Events: row.Events})
	if err != nil {
		return fmt.Errorf("harnessext: encode decision journal: %w", err)
	}
	_, err = s.store.CreateTask(ctx, store.TaskRow{
		TenantID:   row.TenantID,
		SessionID:  row.SessionID,
		TaskID:     row.DecisionID,
		Kind:       decisionTaskKind,
		Version:    1,
		Input:      input,
		Checkpoint: checkpoint,
		Outcome:    encodeAnswer(row.Answer),
		Status:     string(row.Status),
		StartedAt:  &row.CreatedAt,
		EndedAt:    row.AnsweredAt,
	})
	if err != nil {
		return fmt.Errorf("harnessext: create decision row: %w", err)
	}
	return nil
}

// Get reads one decision row, reconstructing it from the task columns.
func (s *TasksDecisionStore) Get(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (DecisionRow, error) {
	task, err := s.store.GetTask(ctx, tenantID, sessionID, decisionID)
	if err != nil {
		if errors.Is(err, store.ErrTaskNotFound) {
			return DecisionRow{}, ErrDecisionNotFound
		}
		return DecisionRow{}, err
	}
	if task.Kind != decisionTaskKind {
		return DecisionRow{}, ErrDecisionNotFound
	}
	return decodeDecisionTask(task)
}

// Save rewrites the mutable columns of the decision row.
func (s *TasksDecisionStore) Save(ctx context.Context, row DecisionRow) error {
	// SaveTask replaces every mutable column, so the open document must be
	// re-encoded here too: omitting it would wipe requestId/prompt/options/
	// deadline on the first answer (the row would still say "answered" while
	// losing what was asked).
	input, err := encodeDecisionDoc(row)
	if err != nil {
		return err
	}
	checkpoint, err := json.Marshal(decisionJournal{Events: row.Events})
	if err != nil {
		return fmt.Errorf("harnessext: encode decision journal: %w", err)
	}
	if err := s.store.SaveTask(ctx, store.TaskRow{
		TenantID:   row.TenantID,
		SessionID:  row.SessionID,
		TaskID:     row.DecisionID,
		Kind:       decisionTaskKind,
		Version:    1,
		Input:      input,
		Checkpoint: checkpoint,
		Outcome:    encodeAnswer(row.Answer),
		Status:     string(row.Status),
		StartedAt:  &row.CreatedAt,
		EndedAt:    row.AnsweredAt,
	}); err != nil {
		if errors.Is(err, store.ErrTaskNotFound) {
			return ErrDecisionNotFound
		}
		return err
	}
	return nil
}

// List returns every decision row of the session.
func (s *TasksDecisionStore) List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]DecisionRow, error) {
	tasks, err := s.store.ListTasks(ctx, tenantID, sessionID, false)
	if err != nil {
		return nil, err
	}
	out := make([]DecisionRow, 0, len(tasks))
	for _, task := range tasks {
		if task.Kind != decisionTaskKind {
			continue
		}
		row, err := decodeDecisionTask(task)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// ListOpenDecisions returns one tenant's open decision rows after the keyset
// cursor, oldest first. The run-canceled recovery sweep pages through it to
// find questions whose owning Run was stopped while the process was down;
// ordinary reads stay session-scoped.
func (s *TasksDecisionStore) ListOpenDecisions(ctx context.Context, tenantID uuid.UUID, afterCreated time.Time, afterID uuid.UUID, limit int) ([]DecisionRow, error) {
	tasks, err := s.store.ListTasksByKindStatusAfter(ctx, tenantID, decisionTaskKind, string(DecisionOpen), afterCreated, afterID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]DecisionRow, 0, len(tasks))
	for _, task := range tasks {
		row, err := decodeDecisionTask(task)
		if err != nil {
			return nil, err
		}
		// The keyset cursor is the tasks row's created_at (the DB ordering key),
		// not the document's broker clock. They can differ by microseconds; using
		// the document clock here would re-read the same first page forever.
		row.CreatedAt = task.CreatedAt
		out = append(out, row)
	}
	return out, nil
}

// encodeDecisionDoc renders the immutable question (the task row's Input
// document).
func encodeDecisionDoc(row DecisionRow) (json.RawMessage, error) {
	raw, err := json.Marshal(decisionDoc{
		RequestID:     row.RequestID,
		RunID:         row.RunID,
		AttemptID:     row.AttemptID,
		Kind:          row.Kind,
		Prompt:        row.Prompt,
		Options:       row.Options,
		Questions:     row.Questions,
		AllowFreeText: row.AllowFreeText,
		Answers:       row.Answers,
		Sensitive:     row.Sensitive,
		CreatedAt:     row.CreatedAt,
		Deadline:      row.Deadline,
		Paused:        row.Paused,
		PausedAt:      row.PausedAt,
	})
	if err != nil {
		return nil, fmt.Errorf("harnessext: encode decision: %w", err)
	}
	return raw, nil
}

func encodeAnswer(answer *DecisionAnswer) json.RawMessage {
	if answer == nil {
		return nil
	}
	raw, err := json.Marshal(answer)
	if err != nil {
		return nil
	}
	return raw
}

func decodeDecisionTask(task store.TaskRow) (DecisionRow, error) {
	var doc decisionDoc
	if len(task.Input) > 0 {
		if err := json.Unmarshal(task.Input, &doc); err != nil {
			return DecisionRow{}, fmt.Errorf("harnessext: decode decision %s: %w", task.TaskID, err)
		}
	}
	var journal decisionJournal
	if len(task.Checkpoint) > 0 {
		if err := json.Unmarshal(task.Checkpoint, &journal); err != nil {
			return DecisionRow{}, fmt.Errorf("harnessext: decode decision journal %s: %w", task.TaskID, err)
		}
	}
	row := DecisionRow{
		TenantID:      task.TenantID,
		SessionID:     task.SessionID,
		DecisionID:    task.TaskID,
		RequestID:     doc.RequestID,
		RunID:         doc.RunID,
		AttemptID:     doc.AttemptID,
		Kind:          doc.Kind,
		Prompt:        doc.Prompt,
		Options:       doc.Options,
		Questions:     copyDecisionQuestions(doc.Questions),
		Answers:       copyDecisionAnswers(doc.Answers),
		AllowFreeText: doc.AllowFreeText,
		Sensitive:     doc.Sensitive,
		Status:        DecisionStatus(task.Status),
		CreatedAt:     doc.CreatedAt,
		Deadline:      doc.Deadline,
		Paused:        doc.Paused,
		PausedAt:      doc.PausedAt,
		AnsweredAt:    task.EndedAt,
		Events:        journal.Events,
	}
	if row.CreatedAt.IsZero() && task.StartedAt != nil {
		row.CreatedAt = *task.StartedAt
	}
	if len(task.Outcome) > 0 {
		var answer DecisionAnswer
		if err := json.Unmarshal(task.Outcome, &answer); err != nil {
			return DecisionRow{}, fmt.Errorf("harnessext: decode decision answer %s: %w", task.TaskID, err)
		}
		row.Answer = &answer
	}
	if row.Kind == "" {
		row.Kind = "approval"
	}
	if row.Status == "" {
		row.Status = DecisionOpen
	}
	return row, nil
}
