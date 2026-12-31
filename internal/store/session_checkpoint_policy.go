package store

// Per-session checkpoint policy overrides (change keel-checkpoint). The stored
// document is opaque JSON: internal/compaction owns its schema and the server
// always narrows it against the tenant policy before use. This file only keeps
// the durable row and its monotonic revision, so a policy write is a plain
// upsert and a reader can detect a concurrent update.

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// SessionCheckpointPolicy is one stored override row. Policy is the raw JSON
// document; Revision increases on every accepted write (it is an update counter,
// not a compare-and-swap token).
type SessionCheckpointPolicy struct {
	Policy   json.RawMessage
	Revision int64
}

// GetSessionCheckpointPolicy reads a session's override. found=false with a nil
// error means the session exists but has no override (the tenant policy
// applies). ErrNoSession means the tenant/session pair does not exist.
func (s *Store) GetSessionCheckpointPolicy(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionCheckpointPolicy, bool, error) {

	return s.sqlite.getSessionCheckpointPolicy(ctx, tenantID, sessionID)

}

// DeleteSessionCheckpointPolicy removes a session's override. Clearing the
// override is a delete, not an empty document: a row that no longer narrows
// anything must not keep a revision or be mistaken for a stored policy. A
// missing (or foreign-tenant) session answers ErrNoSession; a session with no
// override is a no-op.
func (s *Store) DeleteSessionCheckpointPolicy(ctx context.Context, tenantID, sessionID uuid.UUID) error {

	return s.sqlite.deleteSessionCheckpointPolicy(ctx, tenantID, sessionID)

}

// SetSessionCheckpointPolicy upserts a session's override and bumps its
// revision. A missing (or foreign-tenant) session answers ErrNoSession: the
// guarded INSERT cannot create an override for a session that does not exist.
func (s *Store) SetSessionCheckpointPolicy(ctx context.Context, tenantID, sessionID uuid.UUID, document json.RawMessage) (int64, error) {

	return s.sqlite.setSessionCheckpointPolicy(ctx, tenantID, sessionID, document)

}
