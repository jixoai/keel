// External sessions at the store layer (external-gateway spec: 外部会话数据模型).
//
// internal/kernel.SQLiteStore owns the kernel-side seam of the same columns
// (the runtime path); this file is the thin store-level surface for callers
// that hold a *store.Store — admin listings, the gateway wiring — and it pins
// the same rules:
//
//   - an external session never gets a runs row, so store.EnqueueRun refuses it
//     (ErrExternalSession) and no native claim can return it;
//   - a pristine native session (no events, no run row, no submission) may be
//     promoted; a native session with history is refused (ErrExternalConflict);
//   - marking a backend unavailable only touches non-closed external sessions
//     of that backend and writes no event: no native recovery is fabricated.
//
// external_store_test.go runs both layers against the same database and asserts
// they agree, so the two implementations cannot drift silently.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// State owners (pinned against internal/kernel by a test).
const (
	StateOwnerKeel     = "keel"
	StateOwnerExternal = "external"
)

// External statuses.
const (
	ExternalStatusOpening     = "opening"
	ExternalStatusActive      = "active"
	ExternalStatusUnavailable = "backend-unavailable"
	ExternalStatusClosed      = "closed"
)

// Metering marks.
const (
	MeteringExternal = "external"
	MeteringNone     = "none"
)

// ErrExternalConflict reports that a session cannot be used as an external
// session: it is a native session with history.
var ErrExternalConflict = errors.New("store: session is already a native session")

// ErrExternalSession reports a native queue/run operation against a session
// marked external.
var ErrExternalSession = errors.New("store: session is an external session")

// ExternalMarks is the persisted mark set of an external session. The zero
// value normalizes to state_owner=external, status=active, metering=none.
type ExternalMarks struct {
	StateOwner string
	Backend    string
	Ref        string
	Status     string
	Metering   string
	Recovery   string
}

func (m ExternalMarks) normalize() (ExternalMarks, error) {
	if m.StateOwner == "" {
		m.StateOwner = StateOwnerExternal
	}
	if m.StateOwner != StateOwnerExternal {
		return ExternalMarks{}, fmt.Errorf("external sessions must be marked external, got state owner %q", m.StateOwner)
	}
	if m.Backend == "" {
		return ExternalMarks{}, errors.New("external_backend is required")
	}
	if m.Status == "" {
		m.Status = ExternalStatusActive
	}
	switch m.Status {
	case ExternalStatusOpening, ExternalStatusActive, ExternalStatusUnavailable, ExternalStatusClosed:
	default:
		return ExternalMarks{}, fmt.Errorf("unknown external status %q", m.Status)
	}
	if m.Metering == "" {
		m.Metering = MeteringNone
	}
	if m.Metering != MeteringExternal && m.Metering != MeteringNone {
		return ExternalMarks{}, fmt.Errorf("unknown metering mark %q", m.Metering)
	}
	return m, nil
}

// ExternalSession is one external session's persisted marks.
type ExternalSession struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	ExternalMarks
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CompatMode reports whether the session is an external (compatibility)
// session, for which Keel claims no native recovery.
func (s ExternalSession) CompatMode() bool { return s.StateOwner != StateOwnerKeel }

const externalColumns = `tenant_id, session_id, state_owner,
	COALESCE(external_backend, ''), COALESCE(external_ref, ''),
	COALESCE(external_status, ''), COALESCE(metering, ''), COALESCE(external_recovery, ''),
	created_at, COALESCE(external_updated_at, updated_at)`

func scanExternalSession(row storage.Row) (ExternalSession, error) {
	var out ExternalSession
	err := row.Scan(&out.TenantID, &out.SessionID, &out.StateOwner, &out.Backend, &out.Ref,
		&out.Status, &out.Metering, &out.Recovery, &out.CreatedAt, &out.UpdatedAt)
	return out, err
}

// CreateExternalSession creates or refreshes an external session. It never
// creates a runs row.
func (s *Store) CreateExternalSession(ctx context.Context, tenantID, sessionID uuid.UUID, marks ExternalMarks) (ExternalSession, error) {
	normalized, err := marks.normalize()
	if err != nil {
		return ExternalSession{}, fmt.Errorf("store: external session: %w", err)
	}

	return s.sqlite.createExternalSession(ctx, tenantID, sessionID, normalized)

}

func (s *Store) SetExternalStatus(ctx context.Context, tenantID, sessionID uuid.UUID, status string) error {

	return s.sqlite.setExternalStatus(ctx, tenantID, sessionID, status)

}

// MarkBackendUnavailable marks every open session of a backend unavailable and
// reports how many rows changed.
func (s *Store) MarkBackendUnavailable(ctx context.Context, tenantID uuid.UUID, backend string) (int64, error) {

	return s.sqlite.markBackendUnavailable(ctx, tenantID, backend)

}

// GetExternalSession reads one session's marks. found=false means the session
// row does not exist (including another tenant's).
func (s *Store) GetExternalSession(ctx context.Context, tenantID, sessionID uuid.UUID) (ExternalSession, bool, error) {

	return s.sqlite.getExternalSession(ctx, tenantID, sessionID)

}

// SessionOwner reads the session's state_owner. found=false means the session
// row does not exist (including another tenant's). The edge uses it as a
// pre-commit class check: an external session must reject native input before
// the kernel appends anything, instead of committing and then failing to queue
// a run.
func (s *Store) SessionOwner(ctx context.Context, tenantID, sessionID uuid.UUID) (string, bool, error) {

	return s.sqlite.sessionOwner(ctx, tenantID, sessionID)

}

// ListExternalSessions lists a tenant's external sessions, newest first.
func (s *Store) ListExternalSessions(ctx context.Context, tenantID uuid.UUID) ([]ExternalSession, error) {

	return s.sqlite.listExternalSessions(ctx, tenantID)

}

// retryTx replays a whole transaction on transient failures (deadlock,
// serialization failure, lock unavailable), mirroring the kernel's budget.
func retryTx(ctx context.Context, fn func() error) error {
	return retryTxBudget(ctx, 6, fn)
}

// retryTxBudget is retryTx with an explicit attempt budget. The queue-wake
// path uses a longer one: a concurrent migration (ALTER TABLE) holds ACCESS
// EXCLUSIVE on runs/sessions, and the wake statement's own lock order can
// deadlock with it, so the survivor has to outlast the migration's own retry
// loop.
func retryTxBudget(ctx context.Context, budget int, fn func() error) error {
	var lastErr error
	for attempt := 0; attempt < budget; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err
		if !isRetryableTx(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(30+attempt*80) * time.Millisecond):
		}
	}
	return lastErr
}
