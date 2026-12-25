// PGStore's external-session and run-pin seams.
//
// External-session writes never create a runs row, so an external session is
// structurally unclaimable; a pristine native session may be promoted, while a
// native session with history is refused (ErrExternalConflict). Marking a
// backend unavailable touches only non-closed external sessions of that backend
// and writes no event: Keel never fabricates a recovery for them.
package kernel

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// externalColumns is the shared select list of the external marks.
const externalColumns = `tenant_id, session_id, state_owner,
	COALESCE(external_backend, ''), COALESCE(external_ref, ''),
	COALESCE(external_status, ''), COALESCE(metering, ''), COALESCE(external_recovery, ''),
	created_at, COALESCE(external_updated_at, updated_at)`

// scanExternal reads one external marks row.
func scanExternal(row storage.Row) (ExternalSession, error) {
	var out ExternalSession
	if err := row.Scan(&out.Scope.TenantID, &out.Scope.SessionID, &out.ExternalMarks.StateOwner,
		&out.ExternalMarks.Backend, &out.ExternalMarks.Ref, &out.ExternalMarks.Status,
		&out.ExternalMarks.Metering, &out.ExternalMarks.Recovery,
		&out.CreatedAt, &out.UpdatedAt); err != nil {
		return ExternalSession{}, err
	}
	return out, nil
}

// UpsertExternalSession creates an external session or refreshes its marks.
// The whole check runs in one transaction that locks the session row, so two
// concurrent opens cannot race the pristine check.
func (s *PGStore) UpsertExternalSession(ctx context.Context, scope Scope, marks ExternalMarks) (ExternalSession, error) {
	var out ExternalSession
	err := s.retryTx(ctx, func() error {
		var err error
		out, err = s.upsertExternalSession(ctx, scope, marks)
		return err
	})
	if err != nil {
		return ExternalSession{}, err
	}
	return out, nil
}

func (s *PGStore) upsertExternalSession(ctx context.Context, scope Scope, marks ExternalMarks) (ExternalSession, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return ExternalSession{}, fmt.Errorf("kernel: external begin: %w", pgFail(err))
	}
	defer tx.Rollback(ctx)

	var (
		stateOwner string
		nextSeq    int64
		curBackend *string
		curRef     *string
		curStatus  *string
	)
	err = tx.QueryRow(ctx,
		`SELECT state_owner, next_seq, external_backend, external_ref, external_status FROM sessions
		 WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		scope.TenantID, scope.SessionID).Scan(&stateOwner, &nextSeq, &curBackend, &curRef, &curStatus)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		if _, err := tx.Exec(ctx,
			`INSERT INTO sessions (tenant_id, session_id, state_owner, external_backend,
			                       external_ref, external_status, metering, external_recovery,
			                       external_updated_at)
			 VALUES ($1, $2, 'external', $3, NULLIF($4, ''), $5, $6, NULLIF($7, ''), now())`,
			scope.TenantID, scope.SessionID, marks.Backend, marks.Ref,
			marks.Status, marks.Metering, marks.Recovery); err != nil {
			return ExternalSession{}, fmt.Errorf("kernel: external insert: %w", pgFail(err))
		}
	case err != nil:
		return ExternalSession{}, fmt.Errorf("kernel: external lock session: %w", pgFail(err))
	case stateOwner == StateOwnerExternal:
		// An existing external session may only be refreshed idempotently by
		// its own handle. The marks are the single fact of "who owns this
		// session": overwriting them would strand the previous backend session
		// (never closed, still projecting into this log under its old ref) and
		// silently answer every later query with the wrong owner. A different
		// backend or reference is therefore a conflict, and closed is terminal
		// (the same rule SetExternalStatus enforces).
		var curBackendV, curRefV, curStatusV string
		if curBackend != nil {
			curBackendV = *curBackend
		}
		if curRef != nil {
			curRefV = *curRef
		}
		if curStatus != nil {
			curStatusV = *curStatus
		}
		if curStatusV == ExternalStatusClosed {
			return ExternalSession{}, fmt.Errorf("kernel: external session %s is closed: %w", scope, ErrExternalConflict)
		}
		if marks.Backend != curBackendV {
			return ExternalSession{}, fmt.Errorf("kernel: external session %s belongs to backend %q, not %q: %w",
				scope, curBackendV, marks.Backend, ErrExternalConflict)
		}
		ref := marks.Ref
		if ref == "" {
			ref = curRefV // an unspecified ref never erases a known one
		}
		if curRefV != "" && ref != curRefV {
			return ExternalSession{}, fmt.Errorf("kernel: external session %s is bound to ref %q, not %q: %w",
				scope, curRefV, ref, ErrExternalConflict)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET external_ref = NULLIF($3, ''), external_status = $4,
			                     metering = $5, external_recovery = NULLIF($6, ''),
			                     external_updated_at = now(), updated_at = now()
			 WHERE tenant_id = $1 AND session_id = $2 AND state_owner = 'external'`,
			scope.TenantID, scope.SessionID, ref,
			marks.Status, marks.Metering, marks.Recovery); err != nil {
			return ExternalSession{}, fmt.Errorf("kernel: external update: %w", pgFail(err))
		}
	default:
		// A native session may only be promoted while it is pristine: nothing
		// in the log, no run row, no submission. Anything else is already owned
		// by the native flow and must not be dressed up as external.
		var history bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions
			                WHERE tenant_id = $1 AND session_id = $2 AND next_seq > 1)
			        OR EXISTS (SELECT 1 FROM runs WHERE tenant_id = $1 AND session_id = $2)
			        OR EXISTS (SELECT 1 FROM submissions WHERE tenant_id = $1 AND session_id = $2)`,
			scope.TenantID, scope.SessionID).Scan(&history); err != nil {
			return ExternalSession{}, fmt.Errorf("kernel: external history probe: %w", pgFail(err))
		}
		if history {
			return ExternalSession{}, fmt.Errorf("kernel: session %s is a native session with history: %w", scope, ErrExternalConflict)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET state_owner = 'external', external_backend = $3,
			                     external_ref = NULLIF($4, ''), external_status = $5,
			                     metering = $6, external_recovery = NULLIF($7, ''),
			                     external_updated_at = now(), updated_at = now()
			 WHERE tenant_id = $1 AND session_id = $2`,
			scope.TenantID, scope.SessionID, marks.Backend, marks.Ref,
			marks.Status, marks.Metering, marks.Recovery); err != nil {
			return ExternalSession{}, fmt.Errorf("kernel: external update: %w", pgFail(err))
		}
	}

	row := tx.QueryRow(ctx,
		`SELECT `+externalColumns+` FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		scope.TenantID, scope.SessionID)
	out, err := scanExternal(row)
	if err != nil {
		return ExternalSession{}, fmt.Errorf("kernel: external read back: %w", pgFail(err))
	}
	if err := tx.Commit(ctx); err != nil {
		return ExternalSession{}, fmt.Errorf("kernel: external commit: %w", pgFail(err))
	}
	return out, nil
}

// SetExternalStatus updates the external_status of an external session. A
// closed session stays closed (reopening is a new session on the backend).
func (s *PGStore) SetExternalStatus(ctx context.Context, scope Scope, status string) error {
	return s.retryTx(ctx, func() error {
		tag, err := s.db.Exec(ctx,
			`UPDATE sessions SET external_status = $3, external_updated_at = now(), updated_at = now()
			 WHERE tenant_id = $1 AND session_id = $2
			   AND state_owner = 'external'
			   AND (external_status IS NULL OR external_status <> 'closed' OR $3 = 'closed')`,
			scope.TenantID, scope.SessionID, status)
		if err != nil {
			return fmt.Errorf("kernel: external status: %w", pgFail(err))
		}
		if tag.RowsAffected() == 0 {
			// Explain: absent session, native session, or a closed session.
			var owner string
			var current *string
			err := s.db.QueryRow(ctx,
				`SELECT state_owner, external_status FROM sessions
				 WHERE tenant_id = $1 AND session_id = $2`,
				scope.TenantID, scope.SessionID).Scan(&owner, &current)
			if errors.Is(err, storage.ErrNotFound) {
				return fmt.Errorf("kernel: external status: %w", ErrNotFound)
			}
			if err != nil {
				return fmt.Errorf("kernel: external status probe: %w", pgFail(err))
			}
			if owner != StateOwnerExternal {
				return fmt.Errorf("kernel: session %s is not external: %w", scope, ErrExternalConflict)
			}
			return fmt.Errorf("kernel: session %s is closed: %w", scope, ErrExternalConflict)
		}
		return nil
	})
}

// MarkBackendUnavailable marks every open session of a backend unavailable and
// reports how many rows changed. No event is written; the status is the fact.
func (s *PGStore) MarkBackendUnavailable(ctx context.Context, tenantID uuid.UUID, backend string) (int64, error) {
	var n int64
	err := s.retryTx(ctx, func() error {
		tag, err := s.db.Exec(ctx,
			`UPDATE sessions SET external_status = 'backend-unavailable',
			                     external_updated_at = now(), updated_at = now()
			 WHERE tenant_id = $1 AND state_owner = 'external' AND external_backend = $2
			   AND external_status IS DISTINCT FROM 'closed'
			   AND external_status IS DISTINCT FROM 'backend-unavailable'`,
			tenantID, backend)
		if err != nil {
			return fmt.Errorf("kernel: mark backend unavailable: %w", pgFail(err))
		}
		n = tag.RowsAffected()
		return nil
	})
	return n, err
}

// GetExternalSession reads one session's marks. found=false means the session
// row does not exist (including another tenant's).
func (s *PGStore) GetExternalSession(ctx context.Context, scope Scope) (ExternalSession, bool, error) {
	row := s.db.QueryRow(ctx,
		`SELECT `+externalColumns+` FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		scope.TenantID, scope.SessionID)
	out, err := scanExternal(row)
	if errors.Is(err, storage.ErrNotFound) {
		return ExternalSession{}, false, nil
	}
	if err != nil {
		return ExternalSession{}, false, fmt.Errorf("kernel: external read: %w", pgFail(err))
	}
	return out, true, nil
}

// ListExternalSessions lists a tenant's external sessions, newest first.
func (s *PGStore) ListExternalSessions(ctx context.Context, tenantID uuid.UUID) ([]ExternalSession, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+externalColumns+` FROM sessions
		 WHERE tenant_id = $1 AND state_owner = 'external'
		 ORDER BY COALESCE(external_updated_at, updated_at) DESC, session_id`,
		tenantID)
	if err != nil {
		return nil, fmt.Errorf("kernel: list external sessions: %w", pgFail(err))
	}
	defer rows.Close()
	var out []ExternalSession
	for rows.Next() {
		session, err := scanExternal(rows)
		if err != nil {
			return nil, fmt.Errorf("kernel: scan external session: %w", pgFail(err))
		}
		out = append(out, session)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// PinRunLoadout writes the loadout pin under the session lock, only for the
// current claim. A stale owner cannot re-pin a run the new owner has claimed.
func (s *PGStore) PinRunLoadout(ctx context.Context, lease Lease, loadoutID string, revision int64) error {
	return s.retryTx(ctx, func() error {
		tx, err := s.db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("kernel: pin begin: %w", pgFail(err))
		}
		defer tx.Rollback(ctx)
		state, ok, err := lockSessionLease(ctx, tx, lease.Scope)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("kernel: pin: %w", ErrNotFound)
		}
		if err := checkToken(state, lease.Token); err != nil {
			return fmt.Errorf("kernel: pin: %w", err)
		}
		tag, err := tx.Exec(ctx,
			`UPDATE run_attempts
			    SET loadout_id = NULLIF($3, ''), loadout_revision = $4
			  WHERE tenant_id = $1
			    AND attempt_id = (
			        SELECT a.attempt_id FROM run_attempts a
			         WHERE a.tenant_id = $1
			           AND a.run_id = (SELECT s.head_run_id FROM sessions s
			                            WHERE s.tenant_id = $1 AND s.session_id = $2)
			         ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1)`,
			lease.Scope.TenantID, lease.Scope.SessionID, loadoutID, revision)
		if err != nil {
			return fmt.Errorf("kernel: pin write: %w", pgFail(err))
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("kernel: pin: %w", ErrNoRunnable)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: pin commit: %w", pgFail(err))
		}
		return nil
	})
}

// RecordRead writes the attempt's load high-water mark under the session lock,
// fenced by the claim and monotonic (GREATEST): a killed attempt still leaves
// its read point behind, and a delayed lower write cannot rewind it.
func (s *PGStore) RecordRead(ctx context.Context, lease Lease, watermark int64) error {
	return s.retryTx(ctx, func() error {
		tx, err := s.db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("kernel: record read begin: %w", pgFail(err))
		}
		defer tx.Rollback(ctx)
		state, ok, err := lockSessionLease(ctx, tx, lease.Scope)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("kernel: record read: %w", ErrNotFound)
		}
		if err := checkToken(state, lease.Token); err != nil {
			return fmt.Errorf("kernel: record read: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE runs SET read_watermark = GREATEST(read_watermark, $3), updated_at = now()
			 WHERE tenant_id = $1
			   AND run_id = (SELECT s.head_run_id FROM sessions s
			                  WHERE s.tenant_id = $1 AND s.session_id = $2)`,
			lease.Scope.TenantID, lease.Scope.SessionID, watermark); err != nil {
			return fmt.Errorf("kernel: record read: %w", pgFail(err))
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: record read commit: %w", pgFail(err))
		}
		return nil
	})
}

// ReadRunPin answers the run row's pin.
func (s *PGStore) ReadRunPin(ctx context.Context, scope Scope) (RunPin, bool, error) {
	var (
		out RunPin
	)
	err := s.db.QueryRow(ctx,
		`SELECT r.status, r.attempt_count, r.cursor_seq,
		        COALESCE((SELECT a.loadout_id FROM run_attempts a
		                   WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                   ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1), ''),
		        COALESCE((SELECT a.loadout_revision FROM run_attempts a
		                   WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                   ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1), 0),
		        COALESCE((SELECT a.loadout_generation FROM run_attempts a
		                   WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                   ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1), 0),
		        CASE WHEN r.status = 'running' THEN COALESCE((SELECT a.owner FROM run_attempts a
		                   WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                   ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1), '') ELSE '' END,
		        CASE WHEN r.status = 'running' THEN COALESCE((SELECT a.lease_epoch FROM run_attempts a
		                   WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                   ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1), 0) ELSE 0 END,
		        CASE WHEN r.status IN ('done', 'failed', 'canceled') THEN COALESCE((SELECT a.lease_epoch FROM run_attempts a
		                   WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                   ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1), 0) ELSE 0 END,
		        r.pending_input, r.read_watermark
		 FROM runs r
		 WHERE r.tenant_id = $1
		   AND r.run_id = COALESCE((SELECT s.head_run_id FROM sessions s
		                            WHERE s.tenant_id = $1 AND s.session_id = $2),
		                           (SELECT s.last_run_id FROM sessions s
		                            WHERE s.tenant_id = $1 AND s.session_id = $2))
		 LIMIT 1`,
		scope.TenantID, scope.SessionID).
		Scan(&out.Status, &out.Attempts, &out.Cursor,
			&out.LoadoutID, &out.LoadoutRevision, &out.LoadoutGeneration,
			&out.Owner, &out.Epoch, &out.LoadoutOwnerEpoch,
			&out.PendingInput, &out.ReadWatermark)
	if errors.Is(err, storage.ErrNotFound) {
		exists, probeErr := s.SessionExists(ctx, scope.TenantID, scope.SessionID)
		if probeErr != nil {
			return RunPin{}, false, probeErr
		}
		if !exists {
			return RunPin{}, false, fmt.Errorf("kernel: run pin: %w", ErrNotFound)
		}
		return RunPin{}, false, nil
	}
	if err != nil {
		return RunPin{}, false, fmt.Errorf("kernel: run pin: %w", pgFail(err))
	}
	out.Scope = scope
	return out, true, nil
}
