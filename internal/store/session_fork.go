package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessionfork"
)

// RecordSessionFork writes the fork origin of a child session. It is called
// before the child's first input; the write is idempotent for the same fact
// (a retried fork with the same child id converges instead of failing).
//
// The columns are a reference: no parent event, manifest row or byte is copied.
// A child session that already exists for another parent is refused, so a
// deterministic child id can never be re-pointed at a second origin.
func (s *Store) RecordSessionFork(ctx context.Context, tenantID, sessionID uuid.UUID, fact sessionfork.Fact) error {

	return s.sqlite.recordSessionFork(ctx, tenantID, sessionID, fact)

	// Either the session is missing or it already belongs to another
	// origin. Both are refusals, never a silent re-point.

}

// SessionFork reads the fork origin of a session. found=false means the
// session exists but is not a fork; ErrNoSession means it does not exist.
func (s *Store) SessionFork(ctx context.Context, tenantID, sessionID uuid.UUID) (sessionfork.Fact, bool, error) {

	return s.sqlite.sessionFork(ctx, tenantID, sessionID)

}

// ClearSessionFork removes the fork origin of a session. It is the rollback of
// a fork that never started: the child keeps its ledger (append-only) but no
// longer claims a parent prefix it never ran under.
func (s *Store) ClearSessionFork(ctx context.Context, tenantID, sessionID uuid.UUID) error {

	return s.sqlite.clearSessionFork(ctx, tenantID, sessionID)

}

// EnsureSessionActive revives a session archived by a rolled-back fork retry.
// It is only called on the deterministic child id of a fork attempt; a normal
// spawn never touches archived_at.
func (s *Store) EnsureSessionActive(ctx context.Context, tenantID, sessionID uuid.UUID) error {

	return s.sqlite.ensureSessionActive(ctx, tenantID, sessionID)

}

// DeleteSessionIfEmpty removes a session only when nothing durable refers to
// it: no event, no run, no task card, no placement, no submission and no
// checkpoint policy override. A fork that failed before any card/input leaves
// exactly such a row; a session with ledger facts is archived instead, never
// deleted (the ledger is the audit truth).
func (s *Store) DeleteSessionIfEmpty(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {

	return s.sqlite.deleteSessionIfEmpty(ctx, tenantID, sessionID)

}
