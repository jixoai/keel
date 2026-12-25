package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// MemoryStore keeps provenance rows in process memory. It is the test double
// and the degraded no-database mode; a restart loses its rows.
type MemoryStore struct {
	mu   sync.Mutex
	rows map[string]Record
}

// NewMemoryStore builds an empty in-memory provenance store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{rows: make(map[string]Record)}
}

// Create inserts a row unless the decision already has one.
func (s *MemoryStore) Create(_ context.Context, row Record) (Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := recordKey(row.TenantID, row.SessionID, row.DecisionID)
	if existing, ok := s.rows[key]; ok {
		return copyRecord(existing), false, nil
	}
	s.rows[key] = copyRecord(row)
	return copyRecord(row), true, nil
}

// Get reads one row.
func (s *MemoryStore) Get(_ context.Context, tenantID, sessionID, decisionID uuid.UUID) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[recordKey(tenantID.String(), sessionID.String(), decisionID.String())]
	if !ok {
		return Record{}, ErrNotFound
	}
	return copyRecord(row), nil
}

// List returns the session's rows, newest first.
func (s *MemoryStore) List(_ context.Context, tenantID, sessionID uuid.UUID) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, 0)
	for _, row := range s.rows {
		if row.TenantID == tenantID.String() && row.SessionID == sessionID.String() {
			out = append(out, copyRecord(row))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// Save replaces an existing row.
func (s *MemoryStore) Save(_ context.Context, row Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := recordKey(row.TenantID, row.SessionID, row.DecisionID)
	if _, ok := s.rows[key]; !ok {
		return ErrNotFound
	}
	s.rows[key] = copyRecord(row)
	return nil
}

// PostgresStore persists provenance rows through the core store, which owns the
// SQL for both PostgreSQL and SQLite. The historical name is kept because
// cmd/keel constructs it; it holds no pool and the same value serves a SQLite
// tenant file (internal/store/approval_provenance.go, tenant schema v6).
type PostgresStore struct {
	core *store.Store
}

// NewPostgresStore wraps an opened store. The store selects the dialect.
func NewPostgresStore(st *store.Store) *PostgresStore {
	return &PostgresStore{core: st}
}

// Create inserts a row unless the decision already has one.
func (s *PostgresStore) Create(ctx context.Context, row Record) (Record, bool, error) {
	tenantID, sessionID, decisionID, err := parseIDs(row)
	if err != nil {
		return Record{}, false, err
	}
	ctxJSON, err := marshalContext(row.Context)
	if err != nil {
		return Record{}, false, err
	}
	stored, created, err := s.core.CreateApprovalProvenance(ctx, store.ApprovalProvenanceRow{
		TenantID: tenantID, SessionID: sessionID, DecisionID: decisionID,
		Kind: row.Kind, Mode: row.Mode, Status: row.Status, OptionID: row.OptionID,
		Text: row.Text, Validated: row.Validated, Escape: row.Escape, Actor: row.Actor,
		Channel: row.Channel, Context: ctxJSON,
		RunID: optionalUUID(row.RunID), AttemptID: optionalUUID(row.AttemptID),
		ClosedReason: row.ClosedReason, OpenedAt: row.OpenedAt,
		DeliveredAt: row.DeliveredAt, AnsweredAt: row.AnsweredAt, UpdatedAt: row.UpdatedAt,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Record{}, false, ErrNotFound
		}
		return Record{}, false, fmt.Errorf("approval: create provenance: %w", err)
	}
	return recordFromStore(stored), created, nil
}

// Get reads one row.
func (s *PostgresStore) Get(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (Record, error) {
	row, err := s.core.GetApprovalProvenance(ctx, tenantID, sessionID, decisionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Record{}, ErrNotFound
		}
		return Record{}, fmt.Errorf("approval: get provenance: %w", err)
	}
	return recordFromStore(row), nil
}

// List returns the session's rows, newest first.
func (s *PostgresStore) List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]Record, error) {
	rows, err := s.core.ListApprovalProvenance(ctx, tenantID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("approval: list provenance: %w", err)
	}
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, recordFromStore(row))
	}
	return out, nil
}

// Save rewrites the mutable columns of a row.
func (s *PostgresStore) Save(ctx context.Context, row Record) error {
	tenantID, sessionID, decisionID, err := parseIDs(row)
	if err != nil {
		return err
	}
	ctxJSON, err := marshalContext(row.Context)
	if err != nil {
		return err
	}
	if err := s.core.SaveApprovalProvenance(ctx, store.ApprovalProvenanceRow{
		TenantID: tenantID, SessionID: sessionID, DecisionID: decisionID,
		Kind: row.Kind, Mode: row.Mode, Status: row.Status, OptionID: row.OptionID,
		Text: row.Text, Validated: row.Validated, Escape: row.Escape, Actor: row.Actor,
		Channel: row.Channel, Context: ctxJSON,
		RunID: optionalUUID(row.RunID), AttemptID: optionalUUID(row.AttemptID),
		ClosedReason: row.ClosedReason, OpenedAt: row.OpenedAt,
		DeliveredAt: row.DeliveredAt, AnsweredAt: row.AnsweredAt, UpdatedAt: row.UpdatedAt,
	}); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("approval: save provenance: %w", err)
	}
	return nil
}

// recordFromStore translates a store row into the package record.
func recordFromStore(row store.ApprovalProvenanceRow) Record {
	record := Record{
		TenantID:     row.TenantID.String(),
		SessionID:    row.SessionID.String(),
		DecisionID:   row.DecisionID.String(),
		Kind:         row.Kind,
		Mode:         row.Mode,
		Status:       row.Status,
		OptionID:     row.OptionID,
		Text:         row.Text,
		Validated:    row.Validated,
		Escape:       row.Escape,
		Actor:        row.Actor,
		Channel:      row.Channel,
		ClosedReason: row.ClosedReason,
		Context:      DecodeContext(row.Context),
		OpenedAt:     row.OpenedAt,
		DeliveredAt:  row.DeliveredAt,
		AnsweredAt:   row.AnsweredAt,
		UpdatedAt:    row.UpdatedAt,
	}
	if row.RunID != nil {
		record.RunID = row.RunID.String()
	}
	if row.AttemptID != nil {
		record.AttemptID = row.AttemptID.String()
	}
	return record
}

// optionalUUID turns a Record's string identity into the nullable store column.
// An invalid string is treated as absent rather than failing the audit write;
// validateIDs already owns the required tenant/session/decision identities.
func optionalUUID(raw string) *uuid.UUID {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil || parsed == uuid.Nil {
		return nil
	}
	return &parsed
}

func parseIDs(row Record) (uuid.UUID, uuid.UUID, uuid.UUID, error) {
	tenantID, err := uuid.Parse(row.TenantID)
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, fmt.Errorf("%w: tenantId must be a UUID", ErrInvalid)
	}
	sessionID, err := uuid.Parse(row.SessionID)
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, fmt.Errorf("%w: sessionId must be a UUID", ErrInvalid)
	}
	decisionID, err := uuid.Parse(row.DecisionID)
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, fmt.Errorf("%w: decisionId must be a UUID", ErrInvalid)
	}
	return tenantID, sessionID, decisionID, nil
}

func marshalContext(context map[string]string) (json.RawMessage, error) {
	if len(context) == 0 {
		return json.RawMessage("{}"), nil
	}
	raw, err := json.Marshal(context)
	if err != nil {
		return nil, fmt.Errorf("approval: encode context: %w", err)
	}
	return raw, nil
}

func recordKey(tenantID, sessionID, decisionID string) string {
	return tenantID + ":" + sessionID + ":" + decisionID
}

func copyRecord(row Record) Record {
	if row.Context != nil {
		context := make(map[string]string, len(row.Context))
		for key, value := range row.Context {
			context[key] = value
		}
		row.Context = context
	}
	if row.OpenedAt != nil {
		at := *row.OpenedAt
		row.OpenedAt = &at
	}
	if row.DeliveredAt != nil {
		at := *row.DeliveredAt
		row.DeliveredAt = &at
	}
	if row.AnsweredAt != nil {
		at := *row.AnsweredAt
		row.AnsweredAt = &at
	}
	return row
}
