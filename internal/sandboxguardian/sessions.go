package sandboxguardian

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sandbox"
	"github.com/jixoai/keel/internal/store"
)

// ErrNoParentSession reports that the caller's session chain contains no
// session owned by the sandbox owner. The guardian transport turns it into
// sandbox.ErrGuardianUnavailable, which the runner reports as
// guardian_unavailable (a denial).
var ErrNoParentSession = errors.New("sandboxguardian: no owning parent session")

// maxGuardianChainDepth bounds the parent walk. A spawn chain deeper than this
// is corrupt (or a cycle); the request fails closed instead of looping.
const maxGuardianChainDepth = 64

// SessionResolver resolves the session a guardian decision must be opened on:
// the highest session in the caller's sub-agent parent chain owned by the
// sandbox owner. The parent (not the blocked child that issued the request) is
// the conversation that can answer.
type SessionResolver interface {
	GuardianSession(ctx context.Context, tenantID, callerSessionID uuid.UUID, owner sandbox.Owner) (uuid.UUID, error)
}

// StoreSessions is the production resolver over the durable session rows. It
// reads the sub-agent parent projection and the ownership columns; a session
// with no ownership columns falls back to its owner relation exactly like
// accesswire.SessionPrincipal does.
type StoreSessions struct {
	Store *store.Store
}

// GuardianSession implements SessionResolver.
//
// The chain is walked from the caller to the root, then the highest matching
// session wins: in a spawn chain parent -> child, the parent session is the
// free conversation, while the child is the one blocked inside the sandbox
// run. A bot-owned sandbox prefers a session owned by that Bot; if none exists,
// the owning account's session is accepted (the same bot-OR-account rule the
// definition's owns() applies).
func (s StoreSessions) GuardianSession(ctx context.Context, tenantID, callerSessionID uuid.UUID, owner sandbox.Owner) (uuid.UUID, error) {
	if s.Store == nil || tenantID == uuid.Nil || callerSessionID == uuid.Nil {
		return uuid.Nil, ErrNoParentSession
	}
	chain, err := s.chain(ctx, tenantID, callerSessionID)
	if err != nil {
		return uuid.Nil, err
	}
	if owner.BotID != "" {
		for index := len(chain) - 1; index >= 0; index-- {
			ownership, accountID, err := s.ownership(ctx, tenantID, chain[index])
			if err != nil {
				return uuid.Nil, err
			}
			if ownership.BotID == "" && accountID == uuid.Nil {
				continue
			}
			if ownership.BotID == owner.BotID {
				return chain[index], nil
			}
		}
	}
	if owner.AccountID != uuid.Nil {
		for index := len(chain) - 1; index >= 0; index-- {
			ownership, accountID, err := s.ownership(ctx, tenantID, chain[index])
			if err != nil {
				return uuid.Nil, err
			}
			if accountID == owner.AccountID || ownership.AccountID == owner.AccountID {
				return chain[index], nil
			}
		}
	}
	return uuid.Nil, ErrNoParentSession
}

// chain returns the caller's session and its ancestors, caller first, root
// last. A missing link or a missing session row ends the walk; the sessions
// collected so far are still considered.
func (s StoreSessions) chain(ctx context.Context, tenantID, callerSessionID uuid.UUID) ([]uuid.UUID, error) {
	chain := []uuid.UUID{callerSessionID}
	seen := map[uuid.UUID]bool{callerSessionID: true}
	current := callerSessionID
	for depth := 0; depth < maxGuardianChainDepth; depth++ {
		link, found, err := s.Store.SubagentLink(ctx, tenantID, current)
		if err != nil {
			return nil, fmt.Errorf("read subagent link: %w", err)
		}
		if !found {
			break
		}
		parent := link.ParentSessionID
		if parent == uuid.Nil || seen[parent] {
			break
		}
		chain = append(chain, parent)
		seen[parent] = true
		current = parent
	}
	return chain, nil
}

// ownership reads one session's ownership tuple, falling back to the owner
// relation for pre-A4 rows with null ownership columns. A session that no
// longer exists contributes nothing; a store failure is an error (fail closed).
func (s StoreSessions) ownership(ctx context.Context, tenantID, sessionID uuid.UUID) (store.SessionOwnership, uuid.UUID, error) {
	ownership, err := s.Store.GetSessionOwnership(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.SessionOwnership{}, uuid.Nil, nil
		}
		return store.SessionOwnership{}, uuid.Nil, fmt.Errorf("read session ownership: %w", err)
	}
	accountID := ownership.AccountID
	if accountID == uuid.Nil {
		owner, found, err := s.Store.SessionOwnerAccount(ctx, tenantID, sessionID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return ownership, uuid.Nil, nil
			}
			return store.SessionOwnership{}, uuid.Nil, fmt.Errorf("read session owner relation: %w", err)
		}
		if found {
			accountID = owner
		}
	}
	return ownership, accountID, nil
}
