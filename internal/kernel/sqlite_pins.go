package kernel

// RunPinStore on SQLite: the claim's loadout pin and the attempt's proven read
// point.
//
// The pin is run-row state in the tenant file (schema v9) and every write is
// fenced exactly like a commit: the tenant transaction reads the session
// authority under the writer lock, checkToken validates owner+epoch, and only
// then does the run row change. A drained runtime cannot re-pin a run the new
// owner has already claimed, and a delayed read record cannot rewind a newer
// one.
//
// ReadRunPin answers from the run row, not from the session authority: owner
// and epoch are the run mirror (cleared on settle), while status, attempts,
// cursor, loadout and the read facts are the run's own columns. That is PGStore
// ReadRunPin's shape; a missing session is ErrNotFound, a session without a run
// row is found=false.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

var _ RunPinStore = (*SQLiteStore)(nil)

// PinRunLoadout writes the loadout id/revision on the claimed run under the
// session lock. A stale token is rejected with the lease vocabulary
// (ErrLeaseLost / ErrLeaseExpired / ErrStaleEpoch); a session that exists but
// has no run row is ErrNoRunnable, matching PGStore.
func (s *SQLiteStore) PinRunLoadout(ctx context.Context, lease Lease, loadoutID string, revision int64) error {
	nowMicros := time.Now().UnixMicro()
	txn, err := s.st.BeginTenantTransaction(ctx, lease.Scope.TenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return fmt.Errorf("kernel: pin: %w", ErrNotFound)
		}
		return fmt.Errorf("kernel: pin begin: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	state, ok, err := sqliteLockSessionLease(ctx, txn, lease.Scope, nowMicros)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("kernel: pin: %w", ErrNotFound)
	}
	if err := checkToken(state, lease.Token); err != nil {
		return fmt.Errorf("kernel: pin: %w", err)
	}
	tag, err := txn.Exec(ctx,
		`UPDATE run_attempts
		    SET loadout_id = ?3, loadout_revision = ?4
		  WHERE tenant_id = ?1
		    AND attempt_id = (
		        SELECT a.attempt_id FROM run_attempts a
		         WHERE a.tenant_id = ?1
		           AND a.run_id = (SELECT s.head_run_id FROM sessions s
		                            WHERE s.tenant_id = ?1 AND s.session_id = ?2)
		         ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1)`,
		lease.Scope.TenantID.String(), lease.Scope.SessionID.String(), loadoutID, revision)
	if err != nil {
		return fmt.Errorf("kernel: pin write: %w", sqliteFail(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("kernel: pin: %w", ErrNoRunnable)
	}
	if err := txn.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: pin commit: %w", sqliteFail(err))
	}
	return nil
}

// RecordRead writes the attempt's load high-water mark under the session lock,
// fenced by the claim and monotonic: a killed attempt still leaves its read
// point behind, and a delayed lower write cannot rewind it.
func (s *SQLiteStore) RecordRead(ctx context.Context, lease Lease, watermark int64) error {
	nowMicros := time.Now().UnixMicro()
	txn, err := s.st.BeginTenantTransaction(ctx, lease.Scope.TenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return fmt.Errorf("kernel: record read: %w", ErrNotFound)
		}
		return fmt.Errorf("kernel: record read begin: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	state, ok, err := sqliteLockSessionLease(ctx, txn, lease.Scope, nowMicros)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("kernel: record read: %w", ErrNotFound)
	}
	if err := checkToken(state, lease.Token); err != nil {
		return fmt.Errorf("kernel: record read: %w", err)
	}
	if _, err := txn.Exec(ctx,
		`UPDATE runs SET read_watermark = MAX(read_watermark, ?3), updated_at = ?4
		 WHERE tenant_id = ?1
		   AND run_id = (SELECT s.head_run_id FROM sessions s
		                  WHERE s.tenant_id = ?1 AND s.session_id = ?2)`,
		lease.Scope.TenantID.String(), lease.Scope.SessionID.String(), watermark, nowMicros); err != nil {
		return fmt.Errorf("kernel: record read: %w", sqliteFail(err))
	}
	if err := txn.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: record read commit: %w", sqliteFail(err))
	}
	return nil
}

// ReadRunPin answers the run row's pin.
func (s *SQLiteStore) ReadRunPin(ctx context.Context, scope Scope) (RunPin, bool, error) {
	var (
		out     RunPin
		pending int64
		found   bool
		rowErr  error
	)
	err := s.st.TenantRead(ctx, scope.TenantID, func(q store.TenantQuerier) error {
		rowErr = q.QueryRow(ctx,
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
			 WHERE r.tenant_id = ?1
			   AND r.run_id = COALESCE((SELECT s.head_run_id FROM sessions s
			                            WHERE s.tenant_id = ?1 AND s.session_id = ?2),
			                           (SELECT s.last_run_id FROM sessions s
			                            WHERE s.tenant_id = ?1 AND s.session_id = ?2))
			 LIMIT 1`,
			scope.TenantID.String(), scope.SessionID.String()).
			Scan(&out.Status, &out.Attempts, &out.Cursor,
				&out.LoadoutID, &out.LoadoutRevision, &out.LoadoutGeneration,
				&out.Owner, &out.Epoch, &out.LoadoutOwnerEpoch,
				&pending, &out.ReadWatermark)
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return RunPin{}, false, fmt.Errorf("kernel: run pin: %w", ErrNotFound)
		}
		return RunPin{}, false, fmt.Errorf("kernel: run pin: %w", sqliteFail(err))
	}
	if !found {
		exists, probeErr := s.SessionExists(ctx, scope.TenantID, scope.SessionID)
		if probeErr != nil {
			return RunPin{}, false, probeErr
		}
		if !exists {
			return RunPin{}, false, fmt.Errorf("kernel: run pin: %w", ErrNotFound)
		}
		return RunPin{}, false, nil
	}
	out.PendingInput = pending != 0
	out.Scope = scope
	return out, true, nil
}
