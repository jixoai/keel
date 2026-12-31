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

	return s.sqlite.recordSubagentLink(ctx, link)

}

// SubagentLink reads one session's projected link. found=false covers both "a
// root session" and "no such session"; callers that need existence ask
// SessionInfo first.
func (s *Store) SubagentLink(ctx context.Context, tenantID, childID uuid.UUID) (SubagentLinkRow, bool, error) {
	if tenantID == uuid.Nil || childID == uuid.Nil {
		return SubagentLinkRow{}, false, nil
	}

	return s.sqlite.subagentLink(ctx, tenantID, childID)

}

// SubagentChildren lists a session's direct children, oldest first. Archived
// children are excluded: they are deleted from the user's view and from the
// live tree.
func (s *Store) SubagentChildren(ctx context.Context, tenantID, parentSessionID uuid.UUID) ([]SubagentLinkRow, error) {
	if tenantID == uuid.Nil || parentSessionID == uuid.Nil {
		return nil, nil
	}

	return s.sqlite.subagentChildren(ctx, tenantID, parentSessionID)

}

// DeleteSubagentLink clears the projection of a spawn that never committed its
// first input (a ghost link). The ledger fact does not exist, so no delegation
// exists; leaving the row would make a retry answer a session that never ran.
func (s *Store) DeleteSubagentLink(ctx context.Context, tenantID, childID uuid.UUID) error {
	if tenantID == uuid.Nil || childID == uuid.Nil {
		return nil
	}

	return s.sqlite.deleteSubagentLink(ctx, tenantID, childID)

}

// CountActiveSubagentChildren counts the direct children of one session whose
// run is still live. "Active" is the run row's queued/pending/running state:
// it survives a restart (a resumed child is pending again) and a finished child
// does not occupy a width slot.
func (s *Store) CountActiveSubagentChildren(ctx context.Context, tenantID, parentSessionID uuid.UUID) (int, error) {

	// SQLite-executed SQL spells its placeholders ?N; PostgreSQL keeps $N.
	return s.sqlite.countActiveSubagent(ctx, tenantID,
		`AND s.subagent_parent_session_id = ?2`, parentSessionID.String())

}

// CountActiveSubagentSessions counts the tenant's live sessions of one mode
// (the mode concurrency guard).
func (s *Store) CountActiveSubagentSessions(ctx context.Context, tenantID uuid.UUID, modeID string) (int, error) {

	return s.sqlite.countActiveSubagent(ctx, tenantID,
		`AND s.subagent_mode = ?2`, modeID)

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

	return s.sqlite.getSessionInfo(ctx, tenantID, sessionID)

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

	return s.sqlite.setSessionState(ctx, tenantID, sessionID, state)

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

	return s.sqlite.subagentTree(ctx, tenantID, rootSessionID)

}

// CancelQueuedRun stops a queued/pending session head through the durable
// lifecycle stop protocol (BeginStop), so the Run gets a run_cancels tombstone,
// a terminal canceled status, a run.canceled event and the session head is
// promoted or cleared by the same transaction. A running attempt is not
// stopped here (RunControl owns in-process cancellation).
func (s *Store) CancelQueuedRun(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (bool, string, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return false, "", ErrNoSession
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "cancelled"
	}
	var (
		runID  uuid.UUID
		status string
	)
	err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
		state, err := e.readSession(ctx, sessionID)
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSession) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: cancel queued run read: %w", err)
		}
		id := state.HeadRunID
		if id == nil {
			id = state.LastRunID
		}
		if id == nil {
			return nil
		}
		run, err := e.getRun(ctx, *id, false)
		if errors.Is(err, ErrRunNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: cancel queued run read: %w", err)
		}
		runID, status = run.RunID, run.Status
		return nil
	})
	if err != nil {
		return false, "", err
	}
	if runID == uuid.Nil {
		return false, "", nil
	}
	if status != RunStatusQueued && status != RunStatusPending {
		return false, status, nil
	}
	stop, err := s.BeginStop(ctx, BeginStopRequest{
		TenantID: tenantID, RequestID: "legacy-cancel:" + uuid.NewString(),
		Scope: StopScope{Kind: StopScopeRun, RunID: &runID}, Reason: reason,
	})
	if err != nil {
		return false, "", err
	}
	for _, target := range stop.Targets {
		if target.RunID == runID && target.Terminal {
			// Legacy CancelQueuedRun callers (RunControl/subtree) read the
			// reason from last_error; the durable Stop API deliberately does
			// not write it there.
			if err := s.runLifecycleTx(ctx, tenantID, func(e *lcEngine) error {
				q := fmt.Sprintf(`UPDATE runs SET last_error = %s WHERE tenant_id = %s AND run_id = %s`,
					e.d.p(1), e.d.p(2), e.d.p(3))
				_, err := e.tx.Exec(ctx, q, reason, e.d.uuidArg(tenantID), e.d.uuidArg(runID))
				return err
			}); err != nil {
				return false, "", err
			}
			return true, target.StatusAfter, nil
		}
	}
	if row, err := s.GetRunRecord(ctx, tenantID, runID); err == nil {
		return false, row.Status, nil
	}
	return false, "", nil
}
