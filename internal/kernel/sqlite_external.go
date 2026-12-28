package kernel

// ExternalStore on SQLite: the durable marks of a session whose state an
// external backend owns (external-gateway spec).
//
// The marks live on the tenant file's sessions row (tenant schema v17), the
// same columns PostgreSQL holds. This file delegates to the store's SQLite
// external-session methods (internal/store/sqlite_subagent_links.go), so the
// kernel and the store layer cannot drift: both write the same columns, enforce
// the same closed-terminal / backend-and-ref-pinned rules and map a native
// session with history to the conflict sentinel.
//
// An external session has no runs row, so ClaimLease / ClaimScope can never
// return it and store.EnqueueRun refuses to create one.

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

var _ ExternalStore = (*SQLiteStore)(nil)

// sqliteExternalScope maps a kernel store error onto the kernel's external
// vocabulary: a missing/foreign session is ErrNotFound, a history conflict is
// ErrExternalConflict, everything else stays a store failure.
func sqliteExternalError(scope Scope, err error) error {
	switch {
	case errors.Is(err, store.ErrExternalConflict):
		return fmt.Errorf("kernel: external session %s: %w", scope, ErrExternalConflict)
	case errors.Is(err, store.ErrNoSession), errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrNoTenant):
		return fmt.Errorf("kernel: external session %s: %w", scope, ErrNotFound)
	default:
		return fmt.Errorf("kernel: external session %s: %w", scope, err)
	}
}

func kernelExternalSession(stored store.ExternalSession) ExternalSession {
	return ExternalSession{
		Scope: Scope{TenantID: stored.TenantID, SessionID: stored.SessionID},
		ExternalMarks: ExternalMarks{
			StateOwner: stored.StateOwner,
			Backend:    stored.Backend,
			Ref:        stored.Ref,
			Status:     stored.Status,
			Metering:   stored.Metering,
			Recovery:   stored.Recovery,
		},
		CreatedAt: stored.CreatedAt,
		UpdatedAt: stored.UpdatedAt,
	}
}

func storeExternalMarks(marks ExternalMarks) store.ExternalMarks {
	return store.ExternalMarks{
		StateOwner: marks.StateOwner,
		Backend:    marks.Backend,
		Ref:        marks.Ref,
		Status:     marks.Status,
		Metering:   marks.Metering,
		Recovery:   marks.Recovery,
	}
}

// UpsertExternalSession creates an external session or refreshes its marks.
func (s *SQLiteStore) UpsertExternalSession(ctx context.Context, scope Scope, marks ExternalMarks) (ExternalSession, error) {
	stored, err := s.st.CreateExternalSession(ctx, scope.TenantID, scope.SessionID, storeExternalMarks(marks))
	if err != nil {
		return ExternalSession{}, sqliteExternalError(scope, err)
	}
	return kernelExternalSession(stored), nil
}

// SetExternalStatus updates the external_status of an external session. Closed
// is terminal: reopening it is a new session on the backend.
func (s *SQLiteStore) SetExternalStatus(ctx context.Context, scope Scope, status string) error {
	if err := s.st.SetExternalStatus(ctx, scope.TenantID, scope.SessionID, status); err != nil {
		return sqliteExternalError(scope, err)
	}
	return nil
}

// MarkBackendUnavailable marks every non-closed external session of a backend
// backend-unavailable and reports how many rows changed.
func (s *SQLiteStore) MarkBackendUnavailable(ctx context.Context, tenantID uuid.UUID, backend string) (int64, error) {
	n, err := s.st.MarkBackendUnavailable(ctx, tenantID, backend)
	if err != nil {
		return 0, fmt.Errorf("kernel: mark backend unavailable: %w", err)
	}
	return n, nil
}

// GetExternalSession reads one session's marks.
func (s *SQLiteStore) GetExternalSession(ctx context.Context, scope Scope) (ExternalSession, bool, error) {
	stored, found, err := s.st.GetExternalSession(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		return ExternalSession{}, false, sqliteExternalError(scope, err)
	}
	if !found {
		return ExternalSession{}, false, nil
	}
	return kernelExternalSession(stored), true, nil
}

// ListExternalSessions lists a tenant's external sessions, newest first.
func (s *SQLiteStore) ListExternalSessions(ctx context.Context, tenantID uuid.UUID) ([]ExternalSession, error) {
	stored, err := s.st.ListExternalSessions(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("kernel: list external sessions: %w", err)
	}
	out := make([]ExternalSession, 0, len(stored))
	for _, session := range stored {
		out = append(out, kernelExternalSession(session))
	}
	return out, nil
}
