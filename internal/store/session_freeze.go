// Durable session freeze state (change keel-session-freeze).
//
// A non-null frozen_at is the lock. Freeze/unfreeze changes the session row,
// appends its `session.frozen` / `session.unfrozen` event and writes its audit
// row in ONE transaction, so the row, the ledger and the audit stream can never
// diverge and a read-after-write is linear. The event bus publish happens after
// that commit. Reads expose both archive and freeze state
// because the shared write guard needs to apply archive precedence.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store/storage"
)

// SessionFreezeState is the durable write-relevant state of one session.
// Exists is false for a missing or foreign session (the two are deliberately
// indistinguishable). FrozenAt is the lock time; the remaining fields are the
// actor, the grant scope used, and the reason recorded by the freeze.
type SessionFreezeState struct {
	Exists            bool
	Archived          bool
	FrozenAt          *time.Time
	FrozenByAccountID *uuid.UUID
	FrozenByScope     string
	FreezeReason      string
	// FrozenByDisplayName is populated only by the read projection (the guard
	// does not need it); it lets the open surface name the actor.
	FrozenByDisplayName string
}

// Frozen reports whether the lock is in force.
func (s SessionFreezeState) Frozen() bool { return s.FrozenAt != nil }

// ReadSessionWriteState reads archive + freeze facts in one query. It is the
// single read behind sessionstate.RequireWritable and the freeze projections.
func (s *Store) ReadSessionWriteState(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionFreezeState, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return SessionFreezeState{}, nil
	}
	if s.sqlite != nil {
		return s.readSessionWriteStateSQLite(ctx, tenantID, sessionID)
	}
	var (
		state      SessionFreezeState
		archivedAt sql.NullTime
		frozenAt   sql.NullTime
		frozenBy   *uuid.UUID
		scope      sql.NullString
		reason     sql.NullString
	)
	err := s.pool.QueryRow(ctx,
		`SELECT archived_at, frozen_at, frozen_by_account_id, frozen_by_scope, freeze_reason
		   FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&archivedAt, &frozenAt, &frozenBy, &scope, &reason)
	if errors.Is(err, ErrNotFound) {
		return SessionFreezeState{}, nil
	}
	if err != nil {
		return SessionFreezeState{}, fmt.Errorf("store: read session write state: %w", err)
	}
	state.Exists = true
	state.Archived = archivedAt.Valid
	if frozenAt.Valid {
		at := frozenAt.Time.UTC()
		state.FrozenAt = &at
		state.FrozenByAccountID = frozenBy
		state.FrozenByScope = scope.String
		state.FreezeReason = reason.String
	}
	return state, nil
}

func (s *Store) readSessionWriteStateSQLite(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionFreezeState, error) {
	var state SessionFreezeState
	err := s.TenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var (
			archivedAt sql.NullInt64
			frozenAt   sql.NullInt64
			frozenBy   sql.NullString
			scope      sql.NullString
			reason     sql.NullString
		)
		err := q.QueryRow(ctx,
			`SELECT archived_at, frozen_at, frozen_by_account_id, frozen_by_scope, freeze_reason
			   FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&archivedAt, &frozenAt, &frozenBy, &scope, &reason)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		state.Exists = true
		state.Archived = archivedAt.Valid
		if frozenAt.Valid {
			at := time.UnixMicro(frozenAt.Int64).UTC()
			state.FrozenAt = &at
			state.FrozenByScope = scope.String
			state.FreezeReason = reason.String
			if frozenBy.Valid && frozenBy.String != "" {
				if id, parseErr := uuid.Parse(frozenBy.String); parseErr == nil {
					state.FrozenByAccountID = &id
				}
			}
		}
		return nil
	})
	if err != nil {
		return SessionFreezeState{}, fmt.Errorf("store: read session write state: %w", err)
	}
	return state, nil
}

// ReadSessionFreezeProjection is the open-surface read: the guard state plus
// the freezing account's display name. The guard itself uses the cheaper
// ReadSessionWriteState, so this join never sits on the write hot path.
func (s *Store) ReadSessionFreezeProjection(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionFreezeState, error) {
	state, err := s.ReadSessionWriteState(ctx, tenantID, sessionID)
	if err != nil || !state.Exists || state.FrozenByAccountID == nil {
		return state, err
	}
	accountID := *state.FrozenByAccountID
	if s.sqlite != nil {
		err = s.TenantRead(ctx, tenantID, func(q TenantQuerier) error {
			var name string
			queryErr := q.QueryRow(ctx,
				`SELECT display_name FROM accounts WHERE tenant_id = ?1 AND account_id = ?2`,
				tenantID.String(), accountID.String()).Scan(&name)
			if errors.Is(queryErr, ErrNotFound) {
				return nil
			}
			if queryErr == nil {
				state.FrozenByDisplayName = name
			}
			return queryErr
		})
	} else {
		var name string
		queryErr := s.pool.QueryRow(ctx,
			`SELECT display_name FROM accounts WHERE tenant_id = $1 AND account_id = $2`,
			tenantID, accountID).Scan(&name)
		if errors.Is(queryErr, ErrNotFound) {
			return state, nil
		}
		if queryErr == nil {
			state.FrozenByDisplayName = name
		}
		err = queryErr
	}
	if err != nil {
		return SessionFreezeState{}, err
	}
	return state, nil
}

// SessionFreezeOptions carries one freeze/unfreeze request. AuthorizeUnfreeze
// runs while the session row is locked, before an unfreeze is applied, so the
// authority decision cannot race a concurrent re-freeze with a wider scope.
type SessionFreezeOptions struct {
	Freeze            bool
	ActorAccountID    uuid.UUID
	Scope             string
	Reason            string
	Now               time.Time
	AuthorizeUnfreeze func(recordedScope string) error
	// Audit, when non-nil, is written in THE SAME transaction as the session row
	// and its event. The caller supplies Kind/Result/Detail(action, scope,
	// reason); the store adds sessionId and changed. Committing it here is what
	// makes a read-after-write linear: a separate audit transaction could
	// commit after the freeze returned, so a reader could legitimately see the
	// freeze without its audit row (observed as a Windows-only failure).
	Audit *AuthEvent
}

// SetSessionFrozen atomically applies the requested freeze state and appends
// the corresponding event. Repeating the state already in force is a no-op:
// the current state is returned, changed=false, and no event is appended.
func (s *Store) SetSessionFrozen(ctx context.Context, tenantID, sessionID uuid.UUID, opts SessionFreezeOptions) (SessionFreezeState, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return SessionFreezeState{}, false, ErrNoSession
	}
	opts.Now = opts.Now.UTC()
	if s.sqlite != nil {
		return s.setSessionFrozenSQLite(ctx, tenantID, sessionID, opts)
	}
	return s.setSessionFrozenPG(ctx, tenantID, sessionID, opts)
}

func (s *Store) setSessionFrozenPG(ctx context.Context, tenantID, sessionID uuid.UUID, opts SessionFreezeOptions) (SessionFreezeState, bool, error) {
	freeze, actor, scope, reason, now := opts.Freeze, opts.ActorAccountID, opts.Scope, opts.Reason, opts.Now
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze begin: %w", err)
	}
	defer tx.Rollback(ctx)

	var (
		nextSeq    int64
		archivedAt sql.NullTime
		frozenAt   sql.NullTime
		frozenBy   *uuid.UUID
		oldScope   sql.NullString
		oldReason  sql.NullString
	)
	err = tx.QueryRow(ctx,
		`SELECT next_seq, archived_at, frozen_at, frozen_by_account_id, frozen_by_scope, freeze_reason
		   FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		tenantID, sessionID).Scan(&nextSeq, &archivedAt, &frozenAt, &frozenBy, &oldScope, &oldReason)
	if errors.Is(err, ErrNotFound) {
		return SessionFreezeState{}, false, ErrNoSession
	}
	if err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze lock: %w", err)
	}
	state := SessionFreezeState{Exists: true, Archived: archivedAt.Valid}
	if frozenAt.Valid {
		at := frozenAt.Time.UTC()
		state.FrozenAt = &at
		state.FrozenByAccountID = frozenBy
		state.FrozenByScope = oldScope.String
		state.FreezeReason = oldReason.String
	}
	if !freeze && state.Frozen() && opts.AuthorizeUnfreeze != nil {
		if err := opts.AuthorizeUnfreeze(state.FrozenByScope); err != nil {
			return state, false, err
		}
	}
	if state.Frozen() == freeze {
		if err := insertFreezeAudit(ctx, tx, false, tenantID, sessionID, opts.Audit, false, now); err != nil {
			return SessionFreezeState{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return SessionFreezeState{}, false, fmt.Errorf("store: freeze no-op commit: %w", err)
		}
		return state, false, nil
	}
	kind, payload, err := freezeEventPayload(sessionID, freeze, actor, scope, reason, now)
	if err != nil {
		return SessionFreezeState{}, false, err
	}
	if freeze {
		state.FrozenAt = &now
		state.FrozenByAccountID = uuidPtr(actor)
		state.FrozenByScope = scope
		state.FreezeReason = reason
		if _, err := tx.Exec(ctx,
			`UPDATE sessions
			     SET frozen_at = $3, frozen_by_account_id = $4, frozen_by_scope = $5,
			         freeze_reason = $6, next_seq = next_seq + 1, updated_at = $7
			   WHERE tenant_id = $1 AND session_id = $2`,
			tenantID, sessionID, now, uuidPtr(actor), scope, reason, now); err != nil {
			return SessionFreezeState{}, false, fmt.Errorf("store: freeze update: %w", err)
		}
	} else {
		state.FrozenAt = nil
		state.FrozenByAccountID = nil
		state.FrozenByScope = ""
		state.FreezeReason = ""
		if _, err := tx.Exec(ctx,
			`UPDATE sessions
			     SET frozen_at = NULL, frozen_by_account_id = NULL, frozen_by_scope = NULL,
			         freeze_reason = NULL, next_seq = next_seq + 1, updated_at = $3
			   WHERE tenant_id = $1 AND session_id = $2`,
			tenantID, sessionID, now); err != nil {
			return SessionFreezeState{}, false, fmt.Errorf("store: unfreeze update: %w", err)
		}
	}
	// The audit row goes in before the event insert on purpose: it makes the
	// transactional coupling observable (a later event failure must roll the
	// audit back too) instead of being the last thing written before Commit.
	if err := insertFreezeAudit(ctx, tx, false, tenantID, sessionID, opts.Audit, true, now); err != nil {
		return SessionFreezeState{}, false, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
		 VALUES ($1, $2, $3, $4, $5, NULL, $6)`,
		tenantID, sessionID, nextSeq, kind, payload, now); err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze commit: %w", err)
	}
	s.notifyEvent(kind)
	s.PublishSessionEvent(tenantID, sessionID, nextSeq)
	return state, true, nil
}

func (s *Store) setSessionFrozenSQLite(ctx context.Context, tenantID, sessionID uuid.UUID, opts SessionFreezeOptions) (SessionFreezeState, bool, error) {
	freeze, actor, scope, reason, now := opts.Freeze, opts.ActorAccountID, opts.Scope, opts.Reason, opts.Now
	tx, err := s.BeginTenantTransaction(ctx, tenantID)
	if err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze begin: %w", err)
	}
	defer tx.Close()

	var (
		nextSeq    int64
		archivedAt sql.NullInt64
		frozenAt   sql.NullInt64
		frozenBy   sql.NullString
		oldScope   sql.NullString
		oldReason  sql.NullString
	)
	err = tx.QueryRow(ctx,
		`SELECT next_seq, archived_at, frozen_at, frozen_by_account_id, frozen_by_scope, freeze_reason
		   FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String()).Scan(&nextSeq, &archivedAt, &frozenAt, &frozenBy, &oldScope, &oldReason)
	if errors.Is(err, ErrNotFound) {
		return SessionFreezeState{}, false, ErrNoSession
	}
	if err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze lock: %w", err)
	}
	state := SessionFreezeState{Exists: true, Archived: archivedAt.Valid}
	if frozenAt.Valid {
		at := time.UnixMicro(frozenAt.Int64).UTC()
		state.FrozenAt = &at
		state.FrozenByScope = oldScope.String
		state.FreezeReason = oldReason.String
		if frozenBy.Valid && frozenBy.String != "" {
			if id, parseErr := uuid.Parse(frozenBy.String); parseErr == nil {
				state.FrozenByAccountID = &id
			}
		}
	}
	if !freeze && state.Frozen() && opts.AuthorizeUnfreeze != nil {
		if err := opts.AuthorizeUnfreeze(state.FrozenByScope); err != nil {
			return state, false, err
		}
	}
	if state.Frozen() == freeze {
		if err := insertFreezeAudit(ctx, tx, true, tenantID, sessionID, opts.Audit, false, now); err != nil {
			return SessionFreezeState{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return SessionFreezeState{}, false, fmt.Errorf("store: freeze no-op commit: %w", err)
		}
		return state, false, nil
	}
	kind, payload, err := freezeEventPayload(sessionID, freeze, actor, scope, reason, now)
	if err != nil {
		return SessionFreezeState{}, false, err
	}
	micros := now.UnixMicro()
	if freeze {
		state.FrozenAt = &now
		state.FrozenByAccountID = uuidPtr(actor)
		state.FrozenByScope = scope
		state.FreezeReason = reason
		if _, err := tx.Exec(ctx,
			`UPDATE sessions
			     SET frozen_at = ?3, frozen_by_account_id = ?4, frozen_by_scope = ?5,
			         freeze_reason = ?6, next_seq = next_seq + 1, updated_at = ?7
			   WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), micros, actor.String(), scope, reason, micros); err != nil {
			return SessionFreezeState{}, false, fmt.Errorf("store: freeze update: %w", err)
		}
	} else {
		state.FrozenAt = nil
		state.FrozenByAccountID = nil
		state.FrozenByScope = ""
		state.FreezeReason = ""
		if _, err := tx.Exec(ctx,
			`UPDATE sessions
			     SET frozen_at = NULL, frozen_by_account_id = NULL, frozen_by_scope = NULL,
			         freeze_reason = NULL, next_seq = next_seq + 1, updated_at = ?3
			   WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), micros); err != nil {
			return SessionFreezeState{}, false, fmt.Errorf("store: unfreeze update: %w", err)
		}
	}
	if err := insertFreezeAudit(ctx, tx, true, tenantID, sessionID, opts.Audit, true, now); err != nil {
		return SessionFreezeState{}, false, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, NULL, ?6)`,
		tenantID.String(), sessionID.String(), nextSeq, kind, string(payload), micros); err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return SessionFreezeState{}, false, fmt.Errorf("store: freeze commit: %w", err)
	}
	s.notifyEvent(kind)
	s.PublishSessionEvent(tenantID, sessionID, nextSeq)
	return state, true, nil
}

// freezeAuditExecutor is the narrow transaction surface the audit insert
// needs. The PG transaction (storage.Tx) and the SQLite tenant transaction both
// satisfy it, so one helper covers both backends (only the placeholders differ).
type freezeAuditExecutor interface {
	Exec(ctx context.Context, query string, args ...any) (storage.Result, error)
}

// insertFreezeAudit writes one audit row inside the freeze transaction. A nil
// event is a no-op; changed records whether the state actually moved (an
// idempotent repeat is still one audit row per request). sqlite selects the
// placeholder dialect.
func insertFreezeAudit(ctx context.Context, tx freezeAuditExecutor, sqlite bool, tenantID, sessionID uuid.UUID, event *AuthEvent, changed bool, at time.Time) error {
	if event == nil {
		return nil
	}
	accountID, actorID, kind, result, err := freezeAuditRow(event)
	if err != nil {
		return err
	}
	detail, err := freezeAuditDetail(event, sessionID, changed)
	if err != nil {
		return err
	}
	if sqlite {
		var sqlAccount, sqlActor any
		if accountID != nil {
			sqlAccount = accountID.String()
		}
		if actorID != nil {
			sqlActor = actorID.String()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			tenantID.String(), sqlAccount, sqlActor, kind, result, string(detail), at.UnixMicro()); err != nil {
			return fmt.Errorf("store: freeze audit: %w", err)
		}
		return nil
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)`,
		tenantID, accountID, actorID, kind, result, detail, at); err != nil {
		return fmt.Errorf("store: freeze audit: %w", err)
	}
	return nil
}

// freezeAuditDetail completes the caller's audit detail with the facts only the
// store knows after the decision: the session and whether the state changed.
func freezeAuditDetail(event *AuthEvent, sessionID uuid.UUID, changed bool) ([]byte, error) {
	detail := map[string]any{}
	for key, value := range event.Detail {
		detail[key] = value
	}
	detail["sessionId"] = sessionID.String()
	detail["changed"] = changed
	raw, err := json.Marshal(detail)
	if err != nil {
		return nil, fmt.Errorf("store: marshal freeze audit detail: %w", err)
	}
	return raw, nil
}

// freezeAuditRow validates the caller-supplied audit row and returns its
// columns. An empty kind or a nil event is a caller bug, not a reason to skip
// the audit silently.
func freezeAuditRow(event *AuthEvent) (accountID, actorID *uuid.UUID, kind, result string, err error) {
	if event == nil {
		return nil, nil, "", "", nil
	}
	kind = strings.TrimSpace(event.Kind)
	if kind == "" {
		return nil, nil, "", "", invalidIdentity("freeze audit", "kind is required")
	}
	result = event.Result
	if result == "" {
		result = AuthResultOK
	}
	return event.AccountID, event.ActorAccountID, kind, result, nil
}

func freezeEventPayload(sessionID uuid.UUID, freeze bool, actor uuid.UUID, scope, reason string, at time.Time) (string, []byte, error) {
	kind := "session.unfrozen"
	if freeze {
		kind = "session.frozen"
	}
	payload := map[string]any{
		"sessionId": sessionID.String(),
		"scope":     scope,
		"reason":    reason,
		"at":        at.UTC().Format(time.RFC3339Nano),
	}
	if actor != uuid.Nil {
		payload["actorAccountId"] = actor.String()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", nil, fmt.Errorf("store: marshal %s: %w", kind, err)
	}
	return kind, raw, nil
}

func uuidPtr(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
