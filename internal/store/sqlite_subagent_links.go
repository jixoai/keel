package store

// Sub-agent spawn-link and external-session projections on the tenant file
// (tenant schema v17).
//
// Both are projections over the sessions row, exactly like PostgreSQL's
// sessions columns: the semantic spawn link lives in the child's first
// user.message (read by harnessext.DurableSubagentLink), and the external marks
// gate the native queue. The SQL mirrors internal/store/subagent_links.go and
// internal/store/external.go with the tenant-file conventions (TEXT uuids,
// INTEGER Unix microseconds, explicit tenant_id predicates).
//
// Isolation: every statement runs inside the tenant's own file, so a foreign
// tenant's session can never be read or written even though the SQL still
// carries tenant_id (the trigger guard is the database backstop).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

// --- sub-agent spawn-link projection ---------------------------------------

func (b *sqliteBackend) recordSubagentLink(ctx context.Context, link SubagentLinkRow) error {
	if link.TenantID == uuid.Nil || link.SessionID == uuid.Nil || link.ParentSessionID == uuid.Nil {
		return errors.New("store: subagent link needs tenant, child and parent")
	}
	if link.Depth < 1 {
		return errors.New("store: subagent link needs a positive depth")
	}
	if link.ModeID == "" {
		return errors.New("store: subagent link needs a mode")
	}
	if link.MaxDepth == 0 || link.MaxDepth < -1 {
		return errors.New("store: subagent link needs maxDepth -1 or a positive cap")
	}
	if link.MaxChildren < 0 {
		return errors.New("store: subagent link maxChildren must be non-negative")
	}
	var budget any
	if len(link.Budget) > 0 {
		if !json.Valid(link.Budget) {
			return errors.New("store: subagent link budget is not JSON")
		}
		budget = string(link.Budget)
	}
	now := microsNow()
	var linkConflict bool
	err := b.withTenantWrite(ctx, link.TenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE sessions
			    SET subagent_parent_session_id = ?3, subagent_depth = ?4, subagent_mode = ?5,
			        subagent_max_depth = ?6, subagent_max_children = ?7, subagent_budget = ?8,
			        spawn_parent_session_id = COALESCE(spawn_parent_session_id, ?3),
			        lineage_root_run_id = COALESCE(lineage_root_run_id,
			            (SELECT lineage_root_run_id FROM sessions p
			              WHERE p.tenant_id = ?1 AND p.session_id = ?3)),
			        updated_at = ?9
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND (subagent_parent_session_id IS NULL OR subagent_parent_session_id = ?3)`,
			link.TenantID.String(), link.SessionID.String(), link.ParentSessionID.String(),
			link.Depth, link.ModeID, link.MaxDepth, link.MaxChildren, budget, now)
		if err != nil {
			return fmt.Errorf("store: record subagent link: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		// No row updated: either the child's session row does not exist yet (the
		// projection is written before the child's first input, exactly like
		// PostgreSQL's upsert on a bare sessions row), or it already belongs to
		// another origin.
		var exists int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
			link.TenantID.String(), link.SessionID.String()).Scan(&exists); err != nil {
			return fmt.Errorf("store: record subagent link: %w", err)
		}
		if exists == 0 {
			inserted, err := tx.Exec(ctx,
				`INSERT INTO sessions (tenant_id, session_id, next_seq, state,
				                       subagent_parent_session_id, subagent_depth, subagent_mode,
				                       subagent_max_depth, subagent_max_children, subagent_budget,
				                       spawn_parent_session_id, lineage_root_run_id,
				                       created_at, updated_at)
				 VALUES (?1, ?2, 1, 'active', ?3, ?4, ?5, ?6, ?7, ?8, ?3,
				         (SELECT lineage_root_run_id FROM sessions p
				           WHERE p.tenant_id = ?1 AND p.session_id = ?3), ?9, ?9)
				 ON CONFLICT (tenant_id, session_id) DO NOTHING`,
				link.TenantID.String(), link.SessionID.String(), link.ParentSessionID.String(),
				link.Depth, link.ModeID, link.MaxDepth, link.MaxChildren, budget, now)
			if err != nil {
				return fmt.Errorf("store: record subagent link: %w", err)
			}
			if inserted.RowsAffected() == 1 {
				return nil
			}
		}
		// The row exists and already names another origin. An idempotent replay
		// of the same link is fine; a re-point is refused.
		existing, found, err := sqliteSubagentLink(ctx, tx, link.TenantID, link.SessionID)
		if err != nil {
			return err
		}
		if found && existing.ParentSessionID == link.ParentSessionID &&
			existing.Depth == link.Depth && existing.ModeID == link.ModeID {
			return nil
		}
		linkConflict = true
		return nil
	})
	if err != nil {
		return err
	}
	if linkConflict {
		return fmt.Errorf("store: session %s already belongs to another sub-agent origin", link.SessionID)
	}
	return nil
}

func sqliteSubagentLink(ctx context.Context, q storage.RowQueryer, tenantID, childID uuid.UUID) (SubagentLinkRow, bool, error) {
	var (
		parent      string
		depth       sql.NullInt64
		mode        sql.NullString
		maxDepth    int64
		maxChildren int64
		budget      sql.NullString
	)
	err := q.QueryRow(ctx,
		`SELECT subagent_parent_session_id, subagent_depth, subagent_mode,
		        COALESCE(subagent_max_depth, 0), COALESCE(subagent_max_children, 0),
		        subagent_budget
		   FROM sessions
		  WHERE tenant_id = ?1 AND session_id = ?2
		    AND subagent_parent_session_id IS NOT NULL`,
		tenantID.String(), childID.String()).
		Scan(&parent, &depth, &mode, &maxDepth, &maxChildren, &budget)
	if errors.Is(err, ErrNotFound) {
		return SubagentLinkRow{}, false, nil
	}
	if err != nil {
		return SubagentLinkRow{}, false, fmt.Errorf("store: read subagent link: %w", err)
	}
	parentID, err := uuid.Parse(parent)
	if err != nil {
		return SubagentLinkRow{}, false, fmt.Errorf("store: read subagent link: %w", err)
	}
	row := SubagentLinkRow{
		TenantID: tenantID, SessionID: childID, ParentSessionID: parentID,
		Depth: int(depth.Int64), ModeID: mode.String,
		MaxDepth: int(maxDepth), MaxChildren: int(maxChildren),
	}
	if budget.Valid {
		row.Budget = json.RawMessage(budget.String)
	}
	return row, true, nil
}

func (b *sqliteBackend) subagentLink(ctx context.Context, tenantID, childID uuid.UUID) (SubagentLinkRow, bool, error) {
	if tenantID == uuid.Nil || childID == uuid.Nil {
		return SubagentLinkRow{}, false, nil
	}
	var (
		row   SubagentLinkRow
		found bool
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		row, found, err = sqliteSubagentLink(ctx, q, tenantID, childID)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return SubagentLinkRow{}, false, nil
		}
		return SubagentLinkRow{}, false, err
	}
	return row, found, nil
}

func (b *sqliteBackend) subagentChildren(ctx context.Context, tenantID, parentSessionID uuid.UUID) ([]SubagentLinkRow, error) {
	if tenantID == uuid.Nil || parentSessionID == uuid.Nil {
		return nil, nil
	}
	out := make([]SubagentLinkRow, 0)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT session_id, subagent_depth, subagent_mode,
			        COALESCE(subagent_max_depth, 0), COALESCE(subagent_max_children, 0), subagent_budget
			   FROM sessions
			  WHERE tenant_id = ?1 AND subagent_parent_session_id = ?2
			    AND archived_at IS NULL
			  ORDER BY created_at, session_id
			  LIMIT ?3`,
			tenantID.String(), parentSessionID.String(), MaxSubagentChildren)
		if err != nil {
			return fmt.Errorf("store: list subagent children: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				rawChild    string
				depth       sql.NullInt64
				mode        sql.NullString
				maxDepth    int64
				maxChildren int64
				budget      sql.NullString
			)
			if err := rows.Scan(&rawChild, &depth, &mode, &maxDepth, &maxChildren, &budget); err != nil {
				return fmt.Errorf("store: scan subagent child: %w", err)
			}
			childID, err := uuid.Parse(rawChild)
			if err != nil {
				return fmt.Errorf("store: scan subagent child: %w", err)
			}
			row := SubagentLinkRow{
				TenantID: tenantID, SessionID: childID, ParentSessionID: parentSessionID,
				Depth: int(depth.Int64), ModeID: mode.String,
				MaxDepth: int(maxDepth), MaxChildren: int(maxChildren),
			}
			if budget.Valid {
				row.Budget = json.RawMessage(budget.String)
			}
			out = append(out, row)
		}
		return rows.Err()
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) deleteSubagentLink(ctx context.Context, tenantID, childID uuid.UUID) error {
	if tenantID == uuid.Nil || childID == uuid.Nil {
		return nil
	}
	now := microsNow()
	return b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE sessions
			    SET subagent_parent_session_id = NULL, subagent_depth = NULL,
			        subagent_mode = NULL, subagent_max_depth = NULL,
			        subagent_max_children = NULL, subagent_budget = NULL, updated_at = ?3
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), childID.String(), now); err != nil {
			return fmt.Errorf("store: delete subagent link: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) countActiveSubagent(ctx context.Context, tenantID uuid.UUID, filter string, arg any) (int, error) {
	if tenantID == uuid.Nil {
		return 0, nil
	}
	var count int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*)
			   FROM sessions s
			   JOIN runs r ON r.tenant_id = s.tenant_id AND r.session_id = s.session_id
			  WHERE s.tenant_id = ?1
			    AND s.archived_at IS NULL
			    AND r.status IN ('queued', 'pending', 'running') `+filter,
			tenantID.String(), arg).Scan(&count)
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return 0, nil
		}
		return 0, fmt.Errorf("store: count active subagent sessions: %w", err)
	}
	return int(count), nil
}

func (b *sqliteBackend) subagentTree(ctx context.Context, tenantID, rootSessionID uuid.UUID) ([]SubagentTreeRow, error) {
	if tenantID == uuid.Nil || rootSessionID == uuid.Nil {
		return nil, nil
	}
	out := make([]SubagentTreeRow, 0)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`WITH RECURSIVE tree AS (
			    SELECT session_id, subagent_parent_session_id, subagent_depth, subagent_mode,
			           COALESCE(subagent_max_depth, 0) AS subagent_max_depth,
			           COALESCE(subagent_max_children, 0) AS subagent_max_children,
			           subagent_budget, COALESCE(bot_id, '') AS bot_id, archived_at, created_at, 0 AS level
			      FROM sessions
			     WHERE tenant_id = ?1 AND session_id = ?2
			    UNION ALL
			    SELECT c.session_id, c.subagent_parent_session_id, c.subagent_depth, c.subagent_mode,
			           COALESCE(c.subagent_max_depth, 0) AS subagent_max_depth,
			           COALESCE(c.subagent_max_children, 0) AS subagent_max_children,
			           c.subagent_budget, COALESCE(c.bot_id, '') AS bot_id, c.archived_at, c.created_at, t.level + 1
			      FROM sessions c
			      JOIN tree t ON c.tenant_id = ?1 AND c.subagent_parent_session_id = t.session_id
			     WHERE t.level < 1024
			)
			SELECT t.session_id, t.subagent_parent_session_id, COALESCE(t.subagent_depth, 0),
			       COALESCE(t.subagent_mode, ''), t.subagent_max_depth, t.subagent_max_children,
			       t.subagent_budget, t.bot_id, COALESCE(r.status, ''), t.created_at
			  FROM tree t
			  LEFT JOIN runs r ON r.tenant_id = ?1 AND r.session_id = t.session_id
			 WHERE t.level > 0 AND t.archived_at IS NULL
			 ORDER BY t.subagent_depth, t.created_at, t.session_id
			 LIMIT ?3`,
			tenantID.String(), rootSessionID.String(), MaxSubagentChildren)
		if err != nil {
			return fmt.Errorf("store: read subagent tree: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				row         SubagentTreeRow
				rawSession  string
				parent      sql.NullString
				depth       sql.NullInt64
				mode        sql.NullString
				maxDepth    int64
				maxChildren int64
				budget      sql.NullString
				botID       string
				runState    string
				createdAt   int64
			)
			if err := rows.Scan(&rawSession, &parent, &depth, &mode, &maxDepth, &maxChildren,
				&budget, &botID, &runState, &createdAt); err != nil {
				return fmt.Errorf("store: scan subagent tree: %w", err)
			}
			sessionID, err := uuid.Parse(rawSession)
			if err != nil {
				return fmt.Errorf("store: scan subagent tree: %w", err)
			}
			row.SessionID = sessionID
			if parent.Valid {
				parentID, err := uuid.Parse(parent.String)
				if err != nil {
					return fmt.Errorf("store: scan subagent tree: %w", err)
				}
				row.ParentSessionID = parentID
			}
			row.Depth = int(depth.Int64)
			row.ModeID = mode.String
			row.MaxDepth = int(maxDepth)
			row.MaxChildren = int(maxChildren)
			if budget.Valid {
				row.Budget = json.RawMessage(budget.String)
			}
			row.BotID = botID
			row.RunStatus = runState
			row.CreatedAt = microTime(createdAt)
			out = append(out, row)
		}
		return rows.Err()
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

// --- external-session projection ------------------------------------------

const sqliteExternalColumns = `tenant_id, session_id, state_owner,
	COALESCE(external_backend, ''), COALESCE(external_ref, ''),
	COALESCE(external_status, ''), COALESCE(metering, ''), COALESCE(external_recovery, ''),
	created_at, COALESCE(external_updated_at, updated_at)`

type sqliteRowScanner interface{ Scan(dest ...any) error }

func scanSQLiteExternalSession(row sqliteRowScanner) (ExternalSession, error) {
	var (
		out                   ExternalSession
		rawTenant, rawSession string
		createdAt, updatedAt  int64
	)
	if err := row.Scan(&rawTenant, &rawSession, &out.StateOwner, &out.Backend, &out.Ref,
		&out.Status, &out.Metering, &out.Recovery, &createdAt, &updatedAt); err != nil {
		return ExternalSession{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return ExternalSession{}, err
	}
	sessionID, err := uuid.Parse(rawSession)
	if err != nil {
		return ExternalSession{}, err
	}
	out.TenantID = tenantID
	out.SessionID = sessionID
	out.CreatedAt = microTime(createdAt)
	out.UpdatedAt = microTime(updatedAt)
	return out, nil
}

func (b *sqliteBackend) getExternalSession(ctx context.Context, tenantID, sessionID uuid.UUID) (ExternalSession, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return ExternalSession{}, false, nil
	}
	var (
		out   ExternalSession
		found bool
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanSQLiteExternalSession(q.QueryRow(ctx,
			`SELECT `+sqliteExternalColumns+` FROM sessions
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()))
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return ExternalSession{}, false, nil
		}
		return ExternalSession{}, false, fmt.Errorf("store: external read: %w", err)
	}
	return out, found, nil
}

func (b *sqliteBackend) listExternalSessions(ctx context.Context, tenantID uuid.UUID) ([]ExternalSession, error) {
	if tenantID == uuid.Nil {
		return nil, nil
	}
	var out []ExternalSession
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+sqliteExternalColumns+` FROM sessions
			  WHERE tenant_id = ?1 AND state_owner = 'external'
			  ORDER BY COALESCE(external_updated_at, updated_at) DESC, session_id`,
			tenantID.String())
		if err != nil {
			return fmt.Errorf("store: list external sessions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			session, err := scanSQLiteExternalSession(rows)
			if err != nil {
				return fmt.Errorf("store: scan external session: %w", err)
			}
			out = append(out, session)
		}
		return rows.Err()
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) createExternalSession(ctx context.Context, tenantID, sessionID uuid.UUID, marks ExternalMarks) (ExternalSession, error) {
	normalized, err := marks.normalize()
	if err != nil {
		return ExternalSession{}, fmt.Errorf("store: external session: %w", err)
	}
	now := microsNow()
	var out ExternalSession
	err = b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		var (
			stateOwner string
			curBackend sql.NullString
			curRef     sql.NullString
			curStatus  sql.NullString
		)
		queryErr := tx.QueryRow(ctx,
			`SELECT state_owner, external_backend, external_ref, external_status FROM sessions
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).
			Scan(&stateOwner, &curBackend, &curRef, &curStatus)
		switch {
		case errors.Is(queryErr, ErrNotFound):
			if _, err := tx.Exec(ctx,
				`INSERT INTO sessions (tenant_id, session_id, next_seq, state, state_owner,
				                       external_backend, external_ref, external_status, metering,
				                       external_recovery, external_updated_at, created_at, updated_at)
				 VALUES (?1, ?2, 1, 'active', 'external', ?3, NULLIF(?4, ''), ?5, ?6,
				         NULLIF(?7, ''), ?8, ?8, ?8)`,
				tenantID.String(), sessionID.String(), normalized.Backend, normalized.Ref,
				normalized.Status, normalized.Metering, normalized.Recovery, now); err != nil {
				return fmt.Errorf("store: external insert: %w", err)
			}
		case queryErr != nil:
			return fmt.Errorf("store: external lock session: %w", queryErr)
		case stateOwner == StateOwnerExternal:
			// Idempotent refresh only (pinned to the kernel's rules): a different
			// backend or reference would strand the previous backend session and
			// silently rewrite who owns the log; closed is terminal.
			curBackendV, curRefV, curStatusV := curBackend.String, curRef.String, curStatus.String
			if curStatusV == ExternalStatusClosed {
				return fmt.Errorf("store: external session %s/%s is closed: %w", tenantID, sessionID, ErrExternalConflict)
			}
			if normalized.Backend != curBackendV {
				return fmt.Errorf("store: external session %s/%s belongs to backend %q, not %q: %w",
					tenantID, sessionID, curBackendV, normalized.Backend, ErrExternalConflict)
			}
			ref := normalized.Ref
			if ref == "" {
				ref = curRefV // an unspecified ref never erases a known one
			}
			if curRefV != "" && ref != curRefV {
				return fmt.Errorf("store: external session %s/%s is bound to ref %q, not %q: %w",
					tenantID, sessionID, curRefV, ref, ErrExternalConflict)
			}
			if _, err := tx.Exec(ctx,
				`UPDATE sessions SET external_ref = NULLIF(?3, ''), external_status = ?4,
				                     metering = ?5, external_recovery = NULLIF(?6, ''),
				                     external_updated_at = ?7, updated_at = ?7
				  WHERE tenant_id = ?1 AND session_id = ?2 AND state_owner = 'external'`,
				tenantID.String(), sessionID.String(), ref, normalized.Status,
				normalized.Metering, normalized.Recovery, now); err != nil {
				return fmt.Errorf("store: external update: %w", err)
			}
		default:
			var cases int64
			if err := tx.QueryRow(ctx,
				`SELECT
				   (SELECT count(*) FROM sessions
				     WHERE tenant_id = ?1 AND session_id = ?2 AND next_seq > 1)
				 + (SELECT count(*) FROM runs WHERE tenant_id = ?1 AND session_id = ?2)
				 + (SELECT count(*) FROM submissions WHERE tenant_id = ?1 AND session_id = ?2)`,
				tenantID.String(), sessionID.String()).Scan(&cases); err != nil {
				return fmt.Errorf("store: external history probe: %w", err)
			}
			if cases > 0 {
				return fmt.Errorf("store: session %s/%s has native history: %w", tenantID, sessionID, ErrExternalConflict)
			}
			if _, err := tx.Exec(ctx,
				`UPDATE sessions SET state_owner = 'external', external_backend = ?3,
				                     external_ref = NULLIF(?4, ''), external_status = ?5,
				                     metering = ?6, external_recovery = NULLIF(?7, ''),
				                     external_updated_at = ?8, updated_at = ?8
				  WHERE tenant_id = ?1 AND session_id = ?2`,
				tenantID.String(), sessionID.String(), normalized.Backend, normalized.Ref,
				normalized.Status, normalized.Metering, normalized.Recovery, now); err != nil {
				return fmt.Errorf("store: external update: %w", err)
			}
		}
		readBack, readErr := scanSQLiteExternalSession(tx.QueryRow(ctx,
			`SELECT `+sqliteExternalColumns+` FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()))
		if readErr != nil {
			return fmt.Errorf("store: external read back: %w", readErr)
		}
		out = readBack
		return nil
	})
	if err != nil {
		return ExternalSession{}, err
	}
	return out, nil
}

func (b *sqliteBackend) setExternalStatus(ctx context.Context, tenantID, sessionID uuid.UUID, status string) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return fmt.Errorf("store: external status: %w", ErrNoSession)
	}
	now := microsNow()
	var failure error
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE sessions SET external_status = ?3, external_updated_at = ?4, updated_at = ?4
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND state_owner = 'external'
			    AND (external_status IS NULL OR external_status <> 'closed' OR ?3 = 'closed')`,
			tenantID.String(), sessionID.String(), status, now)
		if err != nil {
			return fmt.Errorf("store: external status: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		var (
			owner   string
			current sql.NullString
		)
		err = tx.QueryRow(ctx,
			`SELECT state_owner, external_status FROM sessions
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&owner, &current)
		if errors.Is(err, ErrNotFound) {
			failure = fmt.Errorf("store: external status: %w", ErrNoSession)
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: external status probe: %w", err)
		}
		if owner != StateOwnerExternal {
			failure = fmt.Errorf("store: session %s/%s is not external: %w", tenantID, sessionID, ErrExternalConflict)
			return nil
		}
		failure = fmt.Errorf("store: session %s/%s is closed: %w", tenantID, sessionID, ErrExternalConflict)
		return nil
	})
	if err != nil {
		return err
	}
	return failure
}

func (b *sqliteBackend) markBackendUnavailable(ctx context.Context, tenantID uuid.UUID, backend string) (int64, error) {
	if tenantID == uuid.Nil {
		return 0, nil
	}
	now := microsNow()
	var changed int64
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE sessions SET external_status = 'backend-unavailable',
			                     external_updated_at = ?3, updated_at = ?3
			  WHERE tenant_id = ?1 AND state_owner = 'external' AND external_backend = ?2
			    AND COALESCE(external_status, '') NOT IN ('closed', 'backend-unavailable')`,
			tenantID.String(), backend, now)
		if err != nil {
			return fmt.Errorf("store: mark backend unavailable: %w", err)
		}
		changed = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return changed, nil
}

// --- session info projection ---------------------------------------------

// setSessionState records the collaboration lifecycle on the tenant session row.
// It mirrors the PostgreSQL UPDATE exactly: an unknown session is ErrNoSession,
// not a silently successful no-op.
func (b *sqliteBackend) setSessionState(ctx context.Context, tenantID, sessionID uuid.UUID, state string) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return ErrNoSession
	}
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE sessions SET state = ?3, updated_at = ?4
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), state, microsNow())
		if err != nil {
			return fmt.Errorf("store: set session state: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNoSession
		}
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		// PostgreSQL's UPDATE cannot see a foreign/missing tenant either; both
		// backends answer the session-shaped not-found error.
		return ErrNoSession
	}
	return err
}

func (b *sqliteBackend) getSessionInfo(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionInfo, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return SessionInfo{}, ErrNoSession
	}
	var info SessionInfo
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var (
			botID    sql.NullString
			state    sql.NullString
			archived sql.NullInt64
		)
		if err := q.QueryRow(ctx,
			`SELECT bot_id, state, archived_at
			   FROM sessions
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).
			Scan(&botID, &state, &archived); err != nil {
			return err
		}
		// COALESCE(state, 'active') exactly: only a NULL state falls back; an
		// empty string stays empty, like PostgreSQL's own answer.
		info = SessionInfo{
			TenantID: tenantID, SessionID: sessionID,
			BotID:    botID.String,
			State:    "active",
			Archived: archived.Valid,
		}
		if state.Valid {
			info.State = state.String
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) || errors.Is(err, ErrNotFound) {
			return SessionInfo{}, ErrNoSession
		}
		return SessionInfo{}, fmt.Errorf("store: read session info: %w", err)
	}
	return info, nil
}
