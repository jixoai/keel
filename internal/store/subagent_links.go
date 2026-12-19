// Sub-agent spawn links (change keel-collab-subagent).
//
// The semantic link lives in the child's first user.message (mode,
// parentSessionId, depth) and is read by harnessext.DurableSubagentLink. The
// columns on sessions are its queryable projection — the same pattern the fork
// origin uses (fork_parent_session_id): the guarded Host needs direct-children
// counts and a restart-safe depth without replaying every child ledger.
//
// A fork writes nothing here: a fork is a ledger branch, not a delegation, and
// it does not consume sub-agent depth or width.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// SubagentLinkRow is one projected spawn link.
type SubagentLinkRow struct {
	TenantID        uuid.UUID
	SessionID       uuid.UUID
	ParentSessionID uuid.UUID
	ModeID          string
	Depth           int
	// MaxDepth is the subtree depth cap in force at spawn time (-1 unlimited,
	// otherwise a positive cap). MaxChildren is the direct-children cap.
	MaxDepth    int
	MaxChildren int
	// Budget is the effective per-child budget the Host resolved.
	Budget json.RawMessage
	// RunStatus is filled by the tree/read projections ("" when not asked).
	RunStatus string
}

// MaxSubagentChildren bounds one listing of a session's direct children. The
// mode caps active children far below it; the bound exists so one corrupt or
// historical parent can never turn a read into an unbounded scan.
const MaxSubagentChildren = 1000

// RecordSubagentLink writes the projection before the child's first input.
// Writing the same link twice is idempotent; re-pointing a child at a different
// parent is refused (a deterministic child id must not move between origins).
func (s *Store) RecordSubagentLink(ctx context.Context, link SubagentLinkRow) error {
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
	var budget []byte
	if len(link.Budget) > 0 {
		budget = link.Budget
		if !json.Valid(budget) {
			return errors.New("store: subagent link budget is not JSON")
		}
	}
	if s.sqlite != nil {
		return s.sqlite.recordSubagentLink(ctx, link)
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (tenant_id, session_id, subagent_parent_session_id, subagent_depth,
		                      subagent_mode, subagent_max_depth, subagent_max_children, subagent_budget)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, session_id) DO UPDATE
		   SET subagent_parent_session_id = EXCLUDED.subagent_parent_session_id,
		       subagent_depth = EXCLUDED.subagent_depth,
		       subagent_mode = EXCLUDED.subagent_mode,
		       subagent_max_depth = EXCLUDED.subagent_max_depth,
		       subagent_max_children = EXCLUDED.subagent_max_children,
		       subagent_budget = EXCLUDED.subagent_budget,
		       updated_at = now()
		 WHERE sessions.subagent_parent_session_id IS NULL
		    OR sessions.subagent_parent_session_id = EXCLUDED.subagent_parent_session_id`,
		link.TenantID, link.SessionID, link.ParentSessionID, link.Depth, link.ModeID,
		link.MaxDepth, link.MaxChildren, budget)
	if err != nil {
		return fmt.Errorf("store: record subagent link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		existing, found, readErr := s.SubagentLink(ctx, link.TenantID, link.SessionID)
		if readErr != nil {
			return readErr
		}
		if found && existing.ParentSessionID == link.ParentSessionID && existing.Depth == link.Depth && existing.ModeID == link.ModeID {
			return nil
		}
		return fmt.Errorf("store: session %s already belongs to another sub-agent origin", link.SessionID)
	}
	return nil
}

// SubagentLink reads one session's projected link. found=false covers both "a
// root session" and "no such session"; callers that need existence ask
// SessionInfo first.
func (s *Store) SubagentLink(ctx context.Context, tenantID, childID uuid.UUID) (SubagentLinkRow, bool, error) {
	if tenantID == uuid.Nil || childID == uuid.Nil {
		return SubagentLinkRow{}, false, nil
	}
	if s.sqlite != nil {
		return s.sqlite.subagentLink(ctx, tenantID, childID)
	}
	var (
		parent      uuid.UUID
		depth       int
		mode        string
		maxDepth    int
		maxChildren int
		budget      []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT subagent_parent_session_id, subagent_depth, subagent_mode,
		       COALESCE(subagent_max_depth, 0), COALESCE(subagent_max_children, 0),
		       subagent_budget
		  FROM sessions
		 WHERE tenant_id = $1 AND session_id = $2
		   AND subagent_parent_session_id IS NOT NULL`,
		tenantID, childID).Scan(&parent, &depth, &mode, &maxDepth, &maxChildren, &budget)
	if errors.Is(err, ErrNotFound) {
		return SubagentLinkRow{}, false, nil
	}
	if err != nil {
		return SubagentLinkRow{}, false, fmt.Errorf("store: read subagent link: %w", err)
	}
	return SubagentLinkRow{
		TenantID: tenantID, SessionID: childID, ParentSessionID: parent,
		ModeID: mode, Depth: depth, MaxDepth: maxDepth, MaxChildren: maxChildren,
		Budget: append(json.RawMessage(nil), budget...),
	}, true, nil
}

// SubagentChildren lists a session's direct children, oldest first. Archived
// children are excluded: they are deleted from the user's view and from the
// live tree.
func (s *Store) SubagentChildren(ctx context.Context, tenantID, parentSessionID uuid.UUID) ([]SubagentLinkRow, error) {
	if tenantID == uuid.Nil || parentSessionID == uuid.Nil {
		return nil, nil
	}
	if s.sqlite != nil {
		return s.sqlite.subagentChildren(ctx, tenantID, parentSessionID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT session_id, subagent_depth, subagent_mode,
		       COALESCE(subagent_max_depth, 0), COALESCE(subagent_max_children, 0), subagent_budget
		  FROM sessions
		 WHERE tenant_id = $1 AND subagent_parent_session_id = $2
		   AND archived_at IS NULL
		 ORDER BY created_at, session_id
		 LIMIT $3`,
		tenantID, parentSessionID, MaxSubagentChildren)
	if err != nil {
		return nil, fmt.Errorf("store: list subagent children: %w", err)
	}
	defer rows.Close()
	out := make([]SubagentLinkRow, 0)
	for rows.Next() {
		var (
			childID     uuid.UUID
			depth       int
			mode        string
			maxDepth    int
			maxChildren int
			budget      []byte
		)
		if err := rows.Scan(&childID, &depth, &mode, &maxDepth, &maxChildren, &budget); err != nil {
			return nil, fmt.Errorf("store: scan subagent child: %w", err)
		}
		out = append(out, SubagentLinkRow{
			TenantID: tenantID, SessionID: childID, ParentSessionID: parentSessionID,
			ModeID: mode, Depth: depth, MaxDepth: maxDepth, MaxChildren: maxChildren,
			Budget: append(json.RawMessage(nil), budget...),
		})
	}
	return out, rows.Err()
}

// DeleteSubagentLink clears the projection of a spawn that never committed its
// first input (a ghost link). The ledger fact does not exist, so no delegation
// exists; leaving the row would make a retry answer a session that never ran.
func (s *Store) DeleteSubagentLink(ctx context.Context, tenantID, childID uuid.UUID) error {
	if tenantID == uuid.Nil || childID == uuid.Nil {
		return nil
	}
	if s.sqlite != nil {
		return s.sqlite.deleteSubagentLink(ctx, tenantID, childID)
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions
		   SET subagent_parent_session_id = NULL,
		       subagent_depth = NULL,
		       subagent_mode = NULL,
		       subagent_max_depth = NULL,
		       subagent_max_children = NULL,
		       subagent_budget = NULL,
		       updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, childID)
	if err != nil {
		return fmt.Errorf("store: delete subagent link: %w", err)
	}
	return nil
}

// CountActiveSubagentChildren counts the direct children of one session whose
// run is still live. "Active" is the run row's queued/pending/running state:
// it survives a restart (a resumed child is pending again) and a finished child
// does not occupy a width slot.
func (s *Store) CountActiveSubagentChildren(ctx context.Context, tenantID, parentSessionID uuid.UUID) (int, error) {
	if s.sqlite != nil {
		// SQLite-executed SQL spells its placeholders ?N; PostgreSQL keeps $N.
		return s.sqlite.countActiveSubagent(ctx, tenantID,
			`AND s.subagent_parent_session_id = ?2`, parentSessionID.String())
	}
	return s.countActiveSubagent(ctx, tenantID,
		`AND s.subagent_parent_session_id = $2`, parentSessionID)
}

// CountActiveSubagentSessions counts the tenant's live sessions of one mode
// (the mode concurrency guard).
func (s *Store) CountActiveSubagentSessions(ctx context.Context, tenantID uuid.UUID, modeID string) (int, error) {
	if s.sqlite != nil {
		return s.sqlite.countActiveSubagent(ctx, tenantID,
			`AND s.subagent_mode = ?2`, modeID)
	}
	return s.countActiveSubagent(ctx, tenantID,
		`AND s.subagent_mode = $2`, modeID)
}

func (s *Store) countActiveSubagent(ctx context.Context, tenantID uuid.UUID, filter string, arg any) (int, error) {
	if s == nil {
		return 0, nil
	}
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		  FROM sessions s
		  JOIN runs r ON r.tenant_id = s.tenant_id AND r.session_id = s.session_id
		 WHERE s.tenant_id = $1
		   AND s.archived_at IS NULL
		   AND r.status IN ('queued', 'pending', 'running') `+filter,
		tenantID, arg).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("store: count active subagent sessions: %w", err)
	}
	return count, nil
}

// SessionInfo is the session row projection the collaboration SessionIndex
// needs (existence, owning Bot, state and the soft-delete mark).
type SessionInfo struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	BotID     string
	State     string
	Archived  bool
}

// GetSessionInfo reads one session row. ErrNoSession covers both a missing row
// and a row of another tenant.
func (s *Store) GetSessionInfo(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionInfo, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return SessionInfo{}, ErrNoSession
	}
	if s.sqlite != nil {
		return s.sqlite.getSessionInfo(ctx, tenantID, sessionID)
	}
	var (
		botID    string
		state    string
		archived bool
	)
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(bot_id, ''), COALESCE(state, 'active'), archived_at IS NOT NULL
		  FROM sessions
		 WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&botID, &state, &archived)
	if errors.Is(err, ErrNotFound) {
		return SessionInfo{}, ErrNoSession
	}
	if err != nil {
		return SessionInfo{}, fmt.Errorf("store: read session info: %w", err)
	}
	return SessionInfo{TenantID: tenantID, SessionID: sessionID, BotID: botID, State: state, Archived: archived}, nil
}

// SetSessionState records the collaboration lifecycle on the session row
// (active/done/failed/cancelled). It is the durable counterpart of the Host's
// SessionIndex.SetState: a cancelled/failed session is no longer an active
// parent.
func (s *Store) SetSessionState(ctx context.Context, tenantID, sessionID uuid.UUID, state string) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return ErrNoSession
	}
	switch state {
	case "active", "done", "failed", "cancelled":
	default:
		return fmt.Errorf("store: session state %q is not in the closed vocabulary", state)
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE sessions SET state = $3, updated_at = now()
		  WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID, state)
	if err != nil {
		return fmt.Errorf("store: set session state: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNoSession
	}
	return nil
}

// SubagentTreeRow is one node of the durable sub-agent tree projection.
type SubagentTreeRow struct {
	SessionID       uuid.UUID
	ParentSessionID uuid.UUID
	ModeID          string
	Depth           int
	MaxDepth        int
	MaxChildren     int
	Budget          json.RawMessage
	BotID           string
	RunStatus       string
	CreatedAt       time.Time
}

// SubagentTree reads the spawned descendants of one session from the durable
// projection. It is the restart-safe tree the registry cannot provide: the
// in-process SubagentRunner index is cold after a restart while these rows
// survive. Forks are absent by construction (they never write the columns), so
// the tree is the delegation tree only.
func (s *Store) SubagentTree(ctx context.Context, tenantID, rootSessionID uuid.UUID) ([]SubagentTreeRow, error) {
	if tenantID == uuid.Nil || rootSessionID == uuid.Nil {
		return nil, nil
	}
	if s.sqlite != nil {
		return s.sqlite.subagentTree(ctx, tenantID, rootSessionID)
	}
	rows, err := s.pool.Query(ctx, `
		WITH RECURSIVE tree AS (
		    SELECT session_id, subagent_parent_session_id, subagent_depth, subagent_mode,
		           COALESCE(subagent_max_depth, 0) AS subagent_max_depth,
		           COALESCE(subagent_max_children, 0) AS subagent_max_children,
		           subagent_budget, COALESCE(bot_id, '') AS bot_id, archived_at, created_at, 0 AS level
		      FROM sessions
		     WHERE tenant_id = $1 AND session_id = $2
		    UNION ALL
		    SELECT c.session_id, c.subagent_parent_session_id, c.subagent_depth, c.subagent_mode,
		           COALESCE(c.subagent_max_depth, 0) AS subagent_max_depth,
		           COALESCE(c.subagent_max_children, 0) AS subagent_max_children,
		           c.subagent_budget, COALESCE(c.bot_id, '') AS bot_id, c.archived_at, c.created_at, t.level + 1
		      FROM sessions c
		      JOIN tree t ON c.tenant_id = $1 AND c.subagent_parent_session_id = t.session_id
		     WHERE t.level < 1024
		)
		SELECT t.session_id, t.subagent_parent_session_id, COALESCE(t.subagent_depth, 0),
		       COALESCE(t.subagent_mode, ''), t.subagent_max_depth, t.subagent_max_children,
		       t.subagent_budget, t.bot_id, COALESCE(r.status, ''), t.created_at
		  FROM tree t
		  LEFT JOIN runs r ON r.tenant_id = $1 AND r.session_id = t.session_id
		 WHERE t.level > 0 AND t.archived_at IS NULL
		 ORDER BY t.subagent_depth, t.created_at, t.session_id
		 LIMIT $3`,
		tenantID, rootSessionID, MaxSubagentChildren)
	if err != nil {
		return nil, fmt.Errorf("store: read subagent tree: %w", err)
	}
	defer rows.Close()
	out := make([]SubagentTreeRow, 0)
	for rows.Next() {
		var (
			row         SubagentTreeRow
			parent      *uuid.UUID
			depth       int
			mode        string
			maxDepth    int
			maxChildren int
			budget      []byte
			botID       string
			runState    string
		)
		if err := rows.Scan(&row.SessionID, &parent, &depth, &mode, &maxDepth, &maxChildren,
			&budget, &botID, &runState, &row.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan subagent tree: %w", err)
		}
		if parent != nil {
			row.ParentSessionID = *parent
		}
		row.Depth = depth
		row.ModeID = mode
		row.MaxDepth = maxDepth
		row.MaxChildren = maxChildren
		row.Budget = append(json.RawMessage(nil), budget...)
		row.BotID = botID
		row.RunStatus = runState
		out = append(out, row)
	}
	return out, rows.Err()
}

// CancelQueuedRun stops a run that has not started executing yet. Only a queued
// or pending row is cancelled; a running attempt is the RunControl's job (a
// process that does not own it must not pretend it stopped). The row becomes
// failed with the cancellation reason, so no worker will claim it. A newer
// input can enqueue a new turn, which is a new request, not the cancelled one.
func (s *Store) CancelQueuedRun(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (bool, string, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return false, "", ErrNoSession
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "cancelled"
	}
	var (
		updated     bool
		finalStatus string
	)
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.lockSession(ctx, sessionID)
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: cancel queued run: %w", err)
		}
		runID := state.HeadRunID
		if runID == nil {
			runID = state.LastRunID
		}
		if runID == nil {
			return nil
		}
		run, err := e.getRun(ctx, *runID, true)
		if errors.Is(err, ErrRunNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: cancel queued run: %w", err)
		}
		if run.Status != RunStatusQueued && run.Status != RunStatusPending {
			finalStatus = run.Status
			return nil
		}
		now := e.now()
		qc := fmt.Sprintf(`UPDATE session_run_queue SET status = 'canceled'
			WHERE tenant_id = %s AND run_id = %s AND status = 'queued'`,
			e.d.p(1), e.d.p(2))
		if _, err := e.tx.Exec(ctx, qc, e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)); err != nil {
			return fmt.Errorf("store: cancel queued queue row: %w", err)
		}
		uq := fmt.Sprintf(`UPDATE runs SET status = 'failed', queue_reason = NULL,
			queue_block_reason = NULL, last_error = %s, updated_at = %s
			WHERE tenant_id = %s AND run_id = %s AND status IN ('queued', 'pending')`,
			e.d.p(1), e.d.p(2), e.d.p(3), e.d.p(4))
		if _, err := e.tx.Exec(ctx, uq, reason, e.d.timeArg(now),
			e.d.uuidArg(tenantID), e.d.uuidArg(run.RunID)); err != nil {
			return fmt.Errorf("store: cancel queued run update: %w", err)
		}
		updated = true
		finalStatus = "failed"
		if state.HeadRunID != nil && *state.HeadRunID == run.RunID {
			if err := e.promoteHeadLocked(ctx, &state, "cancel_queued"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, "", err
	}
	if updated {
		return true, "failed", nil
	}
	if finalStatus == "" {
		return false, "", nil
	}
	return false, finalStatus, nil
}
