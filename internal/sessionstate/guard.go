// Package sessionstate is the single authority for whether a session accepts
// content/execution writes (change keel-session-freeze).
//
// It owns exactly one decision: missing → archived → frozen. Archive wins when
// both states are present. HTTP status/code mapping lives in the API layers;
// handlers must call RequireWritable instead of re-implementing the checks.
package sessionstate

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

var (
	// ErrSessionNotFound means the session does not exist for this tenant (a
	// foreign session is deliberately indistinguishable).
	ErrSessionNotFound = store.ErrNoSession
	// ErrSessionArchived means the session was soft-deleted and is read-only.
	ErrSessionArchived = errors.New("session is archived; it is read-only")
	// ErrSessionFrozen means the session is frozen and is read-only.
	ErrSessionFrozen = errors.New("session is frozen; it is read-only")
	// ErrStoreUnavailable means the caller did not wire the store. It is not a
	// writable fallback: production must provide the store.
	ErrStoreUnavailable = errors.New("session state store is not wired")
)

// RequireWritable returns nil only when the session exists and is neither
// archived nor frozen. Archive takes precedence over freeze by contract.
func RequireWritable(ctx context.Context, st *store.Store, tenantID, sessionID uuid.UUID) error {
	if st == nil {
		return ErrStoreUnavailable
	}
	state, err := st.ReadSessionWriteState(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNoTenant) || errors.Is(err, store.ErrNoTenantScope) {
			return ErrSessionNotFound
		}
		return err
	}
	if !state.Exists {
		return ErrSessionNotFound
	}
	if state.Archived {
		return ErrSessionArchived
	}
	if state.Frozen() {
		return ErrSessionFrozen
	}
	return nil
}
