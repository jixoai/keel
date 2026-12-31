// Session ownership (change keel-bot-identity-access, A4.1).
//
// A session belongs to exactly one Bot and, through that Bot's Profile, to one
// Account (L10). created_by_account_id records the initiator (the human or
// trigger that asked), which is not necessarily the owner. The owner relation
// is written in the same transaction so "default private" is true from the
// first row: no other account has a relation until it is explicitly shared.
//
// The columns already exist (A1 added them nullable); this file closes the
// write contract without changing the schema.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// isDecisionModelKind reports whether a stored Bot model kind names the
// decision family. It is deliberately case-insensitive and trims whitespace:
// rows written before the HTTP write path normalized modelKind may still hold
// "Decision", "DECISION" or a padded value, and those are the same model.
func isDecisionModelKind(kind string) bool {
	return strings.EqualFold(strings.TrimSpace(kind), "decision")
}

// SessionOwnership is the ownership tuple of one session.
type SessionOwnership struct {
	TenantID uuid.UUID
	// SessionID is the session row identity.
	SessionID uuid.UUID
	// BotID is the owning Bot handle.
	BotID string
	// AccountID is the Bot's owner account (derived from its Profile).
	AccountID uuid.UUID
	// CreatedByAccountID is the initiator. It may equal AccountID.
	CreatedByAccountID uuid.UUID
	// TeamBotID is the optional mission snapshot (a TeamBot start).
	TeamBotID string
}

// CreateOwnedSession creates a session with its ownership and owner relation.
//
// The Bot's archived state and owner account are re-checked here rather than
// trusted from the caller: a Bot archived between the request check and this
// write must refuse the new session, and a Bot may never be attributed to an
// account other than the one named by its Profile. Repeating the same ownership
// is idempotent; changing it for a live session is ErrConflict.
func (s *Store) CreateOwnedSession(ctx context.Context, ownership SessionOwnership) error {

	return s.sqlite.createOwnedSession(ctx, ownership)

	// Idempotent repeat of the same ownership and the same creator. A
	// different created-by is a conflict: repeating someone else's
	// ownership must never mint an editor relation for the caller.

	// The session was created unowned by the pre-A4 path (POST
	// /v1/sessions without a bot, or a UI shell that creates first). A
	// legacy account-owned session has only an owner relation. Claim it
	// atomically; an existing owner relation may only belong to the
	// claiming creator, and a concurrent claim loses the WHERE bot_id IS
	// NULL race.

	// Default private: the owner relation grants the Bot's account. A non-owner
	// creator (the human that started the conversation on the Bot) also gets an
	// editor relation so they can read and continue the session they started
	// (issue #715). The owner relation stays with the Bot's Account (L10), and
	// the creator tuple's created_by names the creator itself, which marks it as
	// an ownership-derived self-grant: the "shared" predicates exclude that
	// (relation=editor AND subject_id=created_by) shape, so only real shares to
	// another account count as shared.

}

// verifyClaimableSessionOwner guards the claim branch of CreateOwnedSession. A
// legacy account-owned session has an owner relation but no ownership columns;
// a claim (attaching it to a Bot) must not take it away from that owner unless
// the claimer is the owner. A session with no owner relation at all (the pre-A4
// unowned row) stays claimable. When the claimer is the owner, the legacy owner
// relation is rewritten to the creator's editor relation (the Bot's Account
// becomes the sole owner), preserving the claimer's access.
func verifyClaimableSessionOwner(ctx context.Context, tx storage.Tx, ownership SessionOwnership) error {
	rows, err := tx.Query(ctx,
		`SELECT subject_id FROM resource_relations
		  WHERE tenant_id = $1 AND resource_type = 'session' AND resource_id = $2
		    AND relation = $3 AND subject_type = $4`,
		ownership.TenantID, ownership.SessionID.String(), RelationOwner, RelationSubjectAccount)
	if err != nil {
		return identityWriteError("create owned session", err)
	}
	var owners []uuid.UUID
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return identityWriteError("create owned session", err)
		}
		owner, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			rows.Close()
			return identityWriteError("create owned session", parseErr)
		}
		owners = append(owners, owner)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return identityWriteError("create owned session", err)
	}
	rows.Close()
	for _, owner := range owners {
		if owner == ownership.CreatedByAccountID {
			continue
		}
		return conflictIdentity("create owned session",
			"session %s already has an owner relation for account %s; claim refused",
			ownership.SessionID, owner)
	}
	if len(owners) == 1 && owners[0] != ownership.AccountID {
		// The claimer was the legacy account owner: convert that owner tuple to
		// the creator editor self-grant below so the Bot's Account is the sole
		// owner (L10) while the claimer keeps read/write access.
		if _, err := tx.Exec(ctx,
			`DELETE FROM resource_relations
			  WHERE tenant_id = $1 AND resource_type = 'session' AND resource_id = $2
			    AND relation = $3 AND subject_type = $4 AND subject_id = $5`,
			ownership.TenantID, ownership.SessionID.String(), RelationOwner,
			RelationSubjectAccount, ownership.CreatedByAccountID.String()); err != nil {
			return identityWriteError("create owned session", err)
		}
	}
	return nil
}

// CreateAccountOwnedSession creates the pre-A4 session shape (no Bot) and
// writes the caller's owner relation in one transaction. It is the "create
// without botId" path: the session is private to the creating account, and the
// relation gate can authorize its single-resource routes.
//
// A session already owned by a Bot is a conflict (the create must name that
// Bot); an existing unowned session is claimed; repeating the same claim is
// idempotent. A different account can never take over an existing owner.
func (s *Store) CreateAccountOwnedSession(ctx context.Context, tenantID, sessionID, accountID uuid.UUID) error {

	return s.sqlite.createAccountOwnedSession(ctx, tenantID, sessionID, accountID)

}

// CreateSessionLikeParent creates a child session (sub-agent spawn/fork) with
// the parent's owner: the child belongs to the same Bot/account as the parent,
// or to the account named by the parent's owner relation for a legacy
// account-owned session. The child's single-resource routes then authorize by
// the same relation as the parent.
//
// A parent with neither ownership columns nor an owner relation is refused: a
// child whose owner is unknowable must not exist (fail closed).
func (s *Store) CreateSessionLikeParent(ctx context.Context, tenantID, parentSessionID, childSessionID uuid.UUID) error {
	if tenantID == uuid.Nil || parentSessionID == uuid.Nil || childSessionID == uuid.Nil {
		return invalidIdentity("inherit session owner", "tenant, parent and child ids are required")
	}
	parent, err := s.GetSessionOwnership(ctx, tenantID, parentSessionID)
	if err != nil {
		return err
	}
	if parent.BotID != "" || parent.AccountID != uuid.Nil {
		inherited := parent
		inherited.SessionID = childSessionID
		if inherited.CreatedByAccountID == uuid.Nil {
			inherited.CreatedByAccountID = parent.AccountID
		}
		if err := s.CreateOwnedSession(ctx, inherited); err != nil {
			return err
		}
		return s.inheritAccessMode(ctx, tenantID, parentSessionID, childSessionID)
	}
	owner, found, err := s.SessionOwnerAccount(ctx, tenantID, parentSessionID)
	if err != nil {
		return err
	}
	if !found {
		return conflictIdentity("inherit session owner",
			"parent session %s has no owner relation to inherit", parentSessionID)
	}
	if err := s.CreateAccountOwnedSession(ctx, tenantID, childSessionID, owner); err != nil {
		return err
	}
	return s.inheritAccessMode(ctx, tenantID, parentSessionID, childSessionID)
}

// inheritAccessMode copies the parent session's access mode onto a freshly
// created child (change keel-composer-model-context-access, #745). A missing
// parent row (an unusable parent already refused above) or the default mode is
// a no-op: the child already starts at `ask`.
func (s *Store) inheritAccessMode(ctx context.Context, tenantID, parentSessionID, childSessionID uuid.UUID) error {
	mode, err := s.GetSessionAccessMode(ctx, tenantID, parentSessionID)
	if err != nil {
		if errors.Is(err, ErrNoSession) {
			return nil
		}
		return err
	}
	return s.SetChildAccessMode(ctx, tenantID, childSessionID, mode)
}

// CreateSpawnedSession creates the child session of a delegation. When botID
// names a member Bot, the child belongs to that Bot and its Profile's Account:
// the member runs with its own Account permissions and Harness, while
// created_by keeps the original initiator. A bindingless spawn (empty botID)
// keeps the pre-delegation behavior and inherits the parent's ownership.
//
// The team mission snapshot rides along: a member session inside a TeamBot run
// still records the TeamBot it was started for.
func (s *Store) CreateSpawnedSession(ctx context.Context, tenantID, parentSessionID, childSessionID uuid.UUID, botID string) error {
	botID = strings.TrimSpace(botID)
	if botID == "" {
		return s.CreateSessionLikeParent(ctx, tenantID, parentSessionID, childSessionID)
	}
	if tenantID == uuid.Nil || parentSessionID == uuid.Nil || childSessionID == uuid.Nil {
		return invalidIdentity("create spawned session", "tenant, parent and child ids are required")
	}
	parent, err := s.GetSessionOwnership(ctx, tenantID, parentSessionID)
	if err != nil {
		return err
	}
	bot, err := s.GetBot(ctx, tenantID, botID)
	if err != nil {
		return err
	}
	profile, err := s.GetProfile(ctx, tenantID, bot.ProfileID)
	if err != nil {
		return err
	}
	createdBy := parent.CreatedByAccountID
	if createdBy == uuid.Nil {
		createdBy = parent.AccountID
	}
	if err := s.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenantID, SessionID: childSessionID,
		BotID: botID, AccountID: profile.AccountID,
		CreatedByAccountID: createdBy, TeamBotID: parent.TeamBotID,
	}); err != nil {
		return err
	}
	if err := s.inheritAccessMode(ctx, tenantID, parentSessionID, childSessionID); err != nil {
		return err
	}
	// The delegating account observes the child it spawned (the run page's
	// sub-agent DAG reads child sessions through session.read). The member stays
	// the owner; this is an explicit parent -> child viewer relation, not a
	// second owner.
	if parent.AccountID != uuid.Nil && parent.AccountID != profile.AccountID {
		if _, err := s.PutResourceRelation(ctx, ResourceRelation{
			TenantID: tenantID, ResourceType: "session", ResourceID: childSessionID.String(),
			Relation: RelationViewer, SubjectType: RelationSubjectAccount,
			SubjectID: parent.AccountID.String(), CreatedBy: createdBy,
		}); err != nil {
			return err
		}
	}
	return nil
}

// SessionOwnerAccount returns the account named by a session's owner relation.
// found=false is a session with no account owner tuple.
func (s *Store) SessionOwnerAccount(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error) {

	return s.sqlite.sessionOwnerAccount(ctx, tenantID, sessionID)

}

// GetSessionOwnership reads a session's ownership. A missing or foreign session
// is ErrNotFound.
func (s *Store) GetSessionOwnership(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionOwnership, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return SessionOwnership{}, invalidIdentity("get session ownership", "tenant and session ids are required")
	}

	return s.sqlite.getSessionOwnership(ctx, tenantID, sessionID)

}

type ownershipQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) storage.Row
}

func readSessionOwnership(ctx context.Context, q ownershipQuerier, tenantID, sessionID uuid.UUID) (SessionOwnership, error) {
	var (
		ownership SessionOwnership
		botID     *string
		accountID *uuid.UUID
		createdBy *uuid.UUID
		teamBotID *string
	)
	err := q.QueryRow(ctx,
		`SELECT tenant_id, session_id, bot_id, account_id, created_by_account_id, team_bot_id
		   FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&ownership.TenantID, &ownership.SessionID,
		&botID, &accountID, &createdBy, &teamBotID)
	if errors.Is(err, ErrNotFound) {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	if err != nil {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	if botID != nil {
		ownership.BotID = *botID
	}
	if accountID != nil {
		ownership.AccountID = *accountID
	}
	if createdBy != nil {
		ownership.CreatedByAccountID = *createdBy
	}
	if teamBotID != nil {
		ownership.TeamBotID = *teamBotID
	}
	return ownership, nil
}

// verifySessionOwnerTargets checks the referenced Bot (and optional TeamBot) in
// the same transaction as the write.
func verifySessionOwnerTargets(ctx context.Context, tx storage.Tx, ownership SessionOwnership) error {
	var (
		archived  bool
		ownerAcct uuid.UUID
		modelKind string
	)
	err := tx.QueryRow(ctx,
		`SELECT b.archived, p.account_id, b.model_kind
		   FROM bots b
		   JOIN profiles p ON p.tenant_id = b.tenant_id AND p.profile_id = b.profile_id
		  WHERE b.tenant_id = $1 AND b.bot_id = $2`,
		ownership.TenantID, ownership.BotID).Scan(&archived, &ownerAcct, &modelKind)
	if errors.Is(err, ErrNotFound) {
		return identityWriteError("create owned session", err)
	}
	if err != nil {
		return identityWriteError("create owned session", err)
	}
	if archived {
		return fmt.Errorf("%w: bot %q is archived and refuses new sessions", ErrConflict, ownership.BotID)
	}
	if isDecisionModelKind(modelKind) {
		return fmt.Errorf("%w: bot %q is a decision model; call it through the decision_ask tool",
			ErrDecisionModelSessionSubject, ownership.BotID)
	}
	if ownerAcct != ownership.AccountID {
		return conflictIdentity("create owned session",
			"bot %q belongs to account %s, not %s", ownership.BotID, ownerAcct, ownership.AccountID)
	}
	if ownership.TeamBotID != "" {
		var teamArchived bool
		err := tx.QueryRow(ctx,
			`SELECT archived FROM team_bots WHERE tenant_id = $1 AND team_bot_id = $2`,
			ownership.TenantID, ownership.TeamBotID).Scan(&teamArchived)
		if errors.Is(err, ErrNotFound) {
			return identityWriteError("create owned session", err)
		}
		if err != nil {
			return identityWriteError("create owned session", err)
		}
		if teamArchived {
			return fmt.Errorf("%w: team bot %q is archived and refuses new sessions", ErrConflict, ownership.TeamBotID)
		}
	}
	return nil
}
