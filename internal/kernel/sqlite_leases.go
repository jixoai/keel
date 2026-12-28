package kernel

// Fenced session leases on SQLite.
//
// The session row is the lease authority, exactly as in PostgreSQL: owner,
// owner_epoch and lease_until live on sessions, and the same-named runs columns
// are a mirror written only inside the transaction that holds the tenant file's
// writer lock. SQLite has no pg_advisory_xact_lock and no SELECT ... FOR UPDATE;
// BEGIN IMMEDIATE (store.BeginTenantTransaction) is the serialization point.
// Every mutation therefore runs in exactly one tenant transaction, every
// statement carries tenant_id, and no transaction spans files.
//
// The global ClaimLease is a fan-out, not a cross-file transaction: the control
// catalog names the initialized tenant files, each file's oldest claimable run
// is a candidate, and the globally oldest candidate (updated_at, tenant_id,
// session_id) is claimed inside that one file's transaction. A candidate that
// stops being claimable between the snapshot and the guarded write (another
// writer settled or re-leased it) is skipped and the scan repeats, bounded by
// PGStore's claimScanAttempts. Fairness is PostgreSQL's: claims order by the
// run's updated_at, so an idle old run is served before a newer one, and a
// claim never takes a run whose session lease is live (that run is running).
//
// Lease expiry is strict (`lease_until < now`) like PGStore. Claimable means a
// pending run, or a running run whose mirror lease is null or expired. External
// sessions are never claimable, whatever the queue table says.
//
// The read point is the dedicated runs.read_watermark column (tenant schema
// v8): a finish writes the read-through this attempt proved without folding it
// into cursor_seq, and a claim delivers it so the successor presents unread
// input last — the same two monotonic columns PGStore maintains.
//
// The run-loadout pin lives in the tenant runs row (schema v9):
// PinRunLoadout records the claim's snapshot id/revision under the session
// lock, a new claim clears the previous owner's pin, and FinishLease records
// the id/revision/generation/owner epoch it settled under in the same
// transaction as the settle. ReadRunPin and RecordRead complete the
// RunPinStore seam (sqlite_pins.go).
//
// Claim-time placement admission is part of this file (sqliteClaimLocked ->
// store.AdmitPendingRunAtClaimTx with sqlite=true); placement groups, slots,
// promotion and queue fairness live in internal/placement's SQLiteStore over
// the same tenant files, and compaction tasks live in sqlite.go.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteLeaseQuerier is the single-row read surface shared by a live tenant
// transaction and a non-transactional tenant read handle.
type sqliteLeaseQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) storage.Row
}

// sqliteClaimablePredicate mirrors PGStore's claimablePredicate with a bound
// expiry instant instead of now(); alias qualifies every column for a joined
// scan ("" for the single-table guarded write). The predicate guards both the
// candidate read and the claim write, so a run settled between them cannot be
// resurrected.
func sqliteClaimablePredicate(alias, now string) string {
	return alias + `status IN ('pending', 'running') AND NOT EXISTS (
		SELECT 1 FROM run_cancels c
		 WHERE c.tenant_id = ` + alias + `tenant_id AND c.run_id = ` + alias + `run_id) AND (` + alias + `status = 'pending' OR (` + alias + `status = 'running' AND NOT EXISTS (
		SELECT 1 FROM run_attempts la
		 WHERE la.tenant_id = ` + alias + `tenant_id AND la.run_id = ` + alias + `run_id
		   AND la.status IN ('running', 'canceling')
		   AND la.lease_until IS NOT NULL AND la.lease_until > ` + now + `)))`
}

// sqliteClaimCandidateSQL is one tenant file's oldest claimable run. The join
// to sessions makes the session authority (expired lease, not external) part of
// claimability, exactly like PGStore's claimCandidate; the runs predicate is
// re-validated by the guarded claim write.
var sqliteClaimCandidateSQL = `SELECT r.session_id, r.updated_at
	FROM runs r
	JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
	                AND s.head_run_id = r.run_id
	WHERE r.tenant_id = ?1
	  AND (` + sqliteClaimablePredicate("r.", "?2") + `)
	  AND (s.lease_until IS NULL OR s.lease_until < ?2)
	  AND s.state_owner <> 'external'
	ORDER BY r.updated_at, r.session_id
	LIMIT 1`

// sqliteClaimCandidateWithPlacementSQL restricts the global scan to Runs this
// worker may advance: a missing placement (claim records placement_unavailable
// for the reconciler), an expired placement, or a live placement held by this
// worker; another worker's live placement is skipped so the global loop cannot
// bounce the Run between queued and pending.
var sqliteClaimCandidateWithPlacementSQL = `SELECT r.session_id, r.updated_at
	FROM runs r
	JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
	                AND s.head_run_id = r.run_id
	LEFT JOIN session_placement p ON p.tenant_id = r.tenant_id AND p.session_id = r.session_id
	WHERE r.tenant_id = ?1
	  AND (` + sqliteClaimablePredicate("r.", "?2") + `)
	  AND (s.lease_until IS NULL OR s.lease_until < ?2)
	  AND s.state_owner <> 'external'
	  AND (p.session_id IS NULL OR p.lease_until <= ?2 OR p.worker_id = ?3)
	ORDER BY r.updated_at, r.session_id
	LIMIT 1`

// sqliteLeaseState reads the fencing authority of one session. ok=false means
// the session row does not exist. The zero state is not "no lease": a settled
// session still carries the last holder in Lease while Found is false, matching
// PGStore's sessionLease.
func sqliteLeaseState(ctx context.Context, q sqliteLeaseQuerier, scope Scope, nowMicros int64) (LeaseState, bool, error) {
	var (
		owner string
		epoch int64
		found int64
		live  int64
		until sql.NullInt64
		state LeaseState
	)
	err := q.QueryRow(ctx,
		`SELECT COALESCE(owner, ''), owner_epoch,
		        COALESCE(owner IS NOT NULL AND lease_until IS NOT NULL, 0),
		        COALESCE(lease_until > ?3, 0),
		        lease_until
		 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String(), nowMicros).
		Scan(&owner, &epoch, &found, &live, &until)
	if errors.Is(err, storage.ErrNotFound) {
		return LeaseState{}, false, nil
	}
	if err != nil {
		return LeaseState{}, false, fmt.Errorf("kernel: session lease: %w", sqliteFail(err))
	}
	state.Found = found != 0
	state.Live = live != 0
	lease := Lease{Scope: scope, Token: OwnerToken{Owner: owner, Epoch: epoch}}
	if until.Valid {
		lease.Until = time.UnixMicro(until.Int64).UTC()
	} else {
		// PGStore reads a NULL lease_until as the epoch, keeping the time field
		// non-zero for a settled row.
		lease.Until = time.UnixMicro(0).UTC()
	}
	state.Lease = lease
	return state, true, nil
}

// sqliteLockSessionLease is the Finish/Release entry: the tenant transaction
// already holds the writer lock, so the existence probe and the authority read
// are one statement. ok=false is a missing session (ErrNotFound at the verb).
func sqliteLockSessionLease(ctx context.Context, q sqliteLeaseQuerier, scope Scope, nowMicros int64) (LeaseState, bool, error) {
	return sqliteLeaseState(ctx, q, scope, nowMicros)
}

// sqliteLeaseCandidate is one tenant file's oldest claimable row. It is a hint;
// the claim transaction re-verifies the full predicate under the writer lock.
type sqliteLeaseCandidate struct {
	tenantID  uuid.UUID
	sessionID uuid.UUID
	updatedAt int64
}

// ClaimLease claims the globally oldest claimable run over the initialized
// tenant files. One call claims one run. Each attempt takes a fresh candidate
// snapshot and tries only its globally oldest entry, so a candidate that lost
// its race makes the next attempt re-scan (exactly PGStore's claimScanAttempts
// loop) instead of trying a staler entry from an obsolete snapshot.
func (s *SQLiteStore) ClaimLease(ctx context.Context, owner string, ttl time.Duration) (Lease, error) {
	var lastErr error
	for attempt := 0; attempt < claimScanAttempts; attempt++ {
		nowMicros := time.Now().UnixMicro()
		candidates, err := s.claimCandidates(ctx, nowMicros, owner)
		if err != nil {
			return Lease{}, fmt.Errorf("kernel: claim: %w", err)
		}
		if len(candidates) == 0 {
			return Lease{}, fmt.Errorf("kernel: claim: %w", ErrNoRunnable)
		}
		lease, claimed, err := s.claimCandidate(ctx, candidates[0], owner, ttl, nowMicros)
		if err != nil {
			return Lease{}, fmt.Errorf("kernel: claim: %w", err)
		}
		if claimed {
			return lease, nil
		}
		lastErr = errClaimCandidateLost
	}
	return Lease{}, fmt.Errorf("kernel: claim: %w (candidate kept changing: %v)", ErrNoRunnable, lastErr)
}

// claimCandidates reads each initialized tenant file's oldest claimable run and
// merges them into one global (updated_at, tenant_id, session_id) order. One
// `now` is used for every file, so lease expiry is evaluated at one instant,
// matching a single PostgreSQL statement's now().
func (s *SQLiteStore) claimCandidates(ctx context.Context, nowMicros int64, owner string) ([]sqliteLeaseCandidate, error) {
	tenants, err := s.st.ListInitializedTenantIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("kernel: claim candidate: %w", sqliteFail(err))
	}
	candidates := make([]sqliteLeaseCandidate, 0, len(tenants))
	for _, tenantID := range tenants {
		var (
			rawSession string
			updatedAt  int64
			found      bool
		)
		err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
			var scanErr error
			if s.placementEnabled {
				scanErr = q.QueryRow(ctx, sqliteClaimCandidateWithPlacementSQL,
					tenantID.String(), nowMicros, owner).Scan(&rawSession, &updatedAt)
			} else {
				scanErr = q.QueryRow(ctx, sqliteClaimCandidateSQL,
					tenantID.String(), nowMicros).Scan(&rawSession, &updatedAt)
			}
			if errors.Is(scanErr, storage.ErrNotFound) {
				return nil
			}
			if scanErr != nil {
				return scanErr
			}
			found = true
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("kernel: claim candidate: %w", sqliteFail(err))
		}
		if !found {
			continue
		}
		sessionID, err := uuid.Parse(rawSession)
		if err != nil {
			return nil, fmt.Errorf("kernel: claim candidate: invalid session id %q: %w", rawSession, err)
		}
		candidates = append(candidates, sqliteLeaseCandidate{
			tenantID: tenantID, sessionID: sessionID, updatedAt: updatedAt,
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].updatedAt != candidates[j].updatedAt {
			return candidates[i].updatedAt < candidates[j].updatedAt
		}
		if candidates[i].tenantID != candidates[j].tenantID {
			return candidates[i].tenantID.String() < candidates[j].tenantID.String()
		}
		return candidates[i].sessionID.String() < candidates[j].sessionID.String()
	})
	return candidates, nil
}

// claimCandidate claims one hint inside its own tenant file. The candidate
// predicate is re-read under BEGIN IMMEDIATE, so a row another writer settled
// (or re-leased) is a lost candidate, never a resurrected run.
func (s *SQLiteStore) claimCandidate(ctx context.Context, candidate sqliteLeaseCandidate, owner string, ttl time.Duration, nowMicros int64) (Lease, bool, error) {
	txn, err := s.st.BeginTenantTransaction(ctx, candidate.tenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			// The catalog named a tenant that vanished between the scan and the
			// claim; its candidate is gone, not a store failure.
			return Lease{}, false, nil
		}
		return Lease{}, false, fmt.Errorf("kernel: claim begin: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	var one int64
	err = txn.QueryRow(ctx,
		`SELECT 1 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = ?1 AND r.session_id = ?2
		   AND (`+sqliteClaimablePredicate("r.", "?3")+`)
		   AND (s.lease_until IS NULL OR s.lease_until < ?3)
		   AND s.state_owner <> 'external'`,
		candidate.tenantID.String(), candidate.sessionID.String(), nowMicros).Scan(&one)
	if errors.Is(err, storage.ErrNotFound) {
		return Lease{}, false, nil
	}
	if err != nil {
		return Lease{}, false, fmt.Errorf("kernel: claim candidate: %w", sqliteFail(err))
	}
	scope := Scope{TenantID: candidate.tenantID, SessionID: candidate.sessionID}
	tenantLimit, err := s.placementTenantLimit(ctx, scope.TenantID)
	if err != nil {
		return Lease{}, false, err
	}
	lease, err := s.sqliteClaimLocked(ctx, txn, scope, owner, ttl, nowMicros, tenantLimit)
	if errors.Is(err, errClaimCandidateLost) {
		return Lease{}, false, nil
	}
	if errors.Is(err, errClaimPlacementBlocked) {
		if commitErr := txn.Commit(ctx); commitErr != nil {
			return Lease{}, false, fmt.Errorf("kernel: claim commit: %w", sqliteFail(commitErr))
		}
		return Lease{}, false, nil
	}
	if err != nil {
		return Lease{}, false, err
	}
	if err := txn.Commit(ctx); err != nil {
		return Lease{}, false, fmt.Errorf("kernel: claim commit: %w", sqliteFail(err))
	}
	return lease, true, nil
}

func (s *SQLiteStore) placementTenantLimit(ctx context.Context, tenantID uuid.UUID) (int, error) {
	if !s.placementEnabled || s.tenantRunLimit == nil {
		return 0, nil
	}
	limit, err := s.tenantRunLimit(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("kernel: resolve tenant run limit: %w", err)
	}
	return limit, nil
}

// ClaimScope claims one specific session. The transaction checks the session
// row (existence, external mark), the authority lease and the runs mirror, then
// performs the same guarded claim as the global path.
func (s *SQLiteStore) ClaimScope(ctx context.Context, scope Scope, owner string, ttl time.Duration) (Lease, error) {
	nowMicros := time.Now().UnixMicro()
	txn, err := s.st.BeginTenantTransaction(ctx, scope.TenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrNotFound)
		}
		return Lease{}, fmt.Errorf("kernel: claim scope begin: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	var (
		next       int64
		stateOwner string
	)
	err = txn.QueryRow(ctx,
		`SELECT next_seq, COALESCE(state_owner, 'keel') FROM sessions
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String()).Scan(&next, &stateOwner)
	if errors.Is(err, storage.ErrNotFound) {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrNotFound)
	}
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: lock session: %w", sqliteFail(err))
	}
	// Fail closed even if a dirty run row exists: an external session is never
	// claimable, whatever the queue table says.
	if stateOwner == StateOwnerExternal {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
	}
	state, ok, err := sqliteLockSessionLease(ctx, txn, scope, nowMicros)
	if err != nil {
		return Lease{}, err
	}
	if !ok {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrNotFound)
	}
	if state.Live {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrLeaseHeld)
	}
	// The mirror is written under this same writer lock, so a healthy database
	// agrees with the authority; checking it too fails closed instead of
	// overwriting a run some writer still holds.
	var mirrorLive int64
	err = txn.QueryRow(ctx,
		`SELECT COALESCE(r.status = 'running' AND EXISTS (
		         SELECT 1 FROM run_attempts la
		          WHERE la.tenant_id = r.tenant_id AND la.run_id = r.run_id
		            AND la.status IN ('running', 'canceling')
		            AND la.lease_until IS NOT NULL AND la.lease_until > ?3
		     ), 0)
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = ?1 AND r.session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String(), nowMicros).Scan(&mirrorLive)
	if errors.Is(err, storage.ErrNotFound) {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
	}
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim scope run: %w", sqliteFail(err))
	}
	if mirrorLive != 0 {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrLeaseHeld)
	}
	tenantLimit, err := s.placementTenantLimit(ctx, scope.TenantID)
	if err != nil {
		return Lease{}, err
	}
	lease, err := s.sqliteClaimLocked(ctx, txn, scope, owner, ttl, nowMicros, tenantLimit)
	if errors.Is(err, errClaimPlacementBlocked) {
		if commitErr := txn.Commit(ctx); commitErr != nil {
			return Lease{}, fmt.Errorf("kernel: claim scope commit: %w", sqliteFail(commitErr))
		}
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
	}
	if errors.Is(err, errClaimCandidateLost) {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", ErrNoRunnable)
	}
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim scope: %w", err)
	}
	if err := txn.Commit(ctx); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim scope commit: %w", sqliteFail(err))
	}
	return lease, nil
}

// sqliteClaimLocked performs the claim in an open tenant transaction: read the
// run facts it delivers, apply claim-time placement admission to a pending
// head, bump the session epoch, then claim the run row under the same
// claimable predicate as the candidate scan. The delivered read point is
// runs.read_watermark (v8), exactly as PGStore's claim reads it.
func (s *SQLiteStore) sqliteClaimLocked(ctx context.Context, txn *store.TenantTransaction, scope Scope, owner string, ttl time.Duration, nowMicros int64, tenantLimit int) (Lease, error) {
	var (
		rawRunID      string
		previous      string
		pendingInput  int64
		readWatermark int64
	)
	err := txn.QueryRow(ctx,
		`SELECT r.run_id, r.status, r.pending_input, r.read_watermark
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = ?1 AND r.session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String()).
		Scan(&rawRunID, &previous, &pendingInput, &readWatermark)
	if errors.Is(err, storage.ErrNotFound) {
		return Lease{}, errClaimCandidateLost
	}
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim pending input: %w", sqliteFail(err))
	}
	runID, err := uuid.Parse(rawRunID)
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim run id: %w", err)
	}
	if previous == RunStatusPending && s.placementEnabled {
		decision, err := store.AdmitPendingRunAtClaimTx(ctx, txn, true,
			scope.TenantID, scope.SessionID, runID, owner, 0, tenantLimit,
			time.UnixMicro(nowMicros).UTC(),
			store.ClaimAdmissionOptions{PlacementTTL: ttl, MemoryEstimator: s.placementMemoryEstimator})
		if err != nil {
			return Lease{}, fmt.Errorf("kernel: placement admission: %w", sqliteFail(err))
		}
		if decision.Blocked {
			return Lease{}, errClaimPlacementBlocked
		}
		if decision.GroupID != nil {
			if _, err := txn.Exec(ctx,
				`UPDATE runs SET group_id = ?3 WHERE tenant_id = ?1 AND run_id = ?2`,
				scope.TenantID.String(), runID.String(), decision.GroupID.String()); err != nil {
				return Lease{}, fmt.Errorf("kernel: stamp placement group: %w", sqliteFail(err))
			}
		}
	}

	leaseUntil := nowMicros + ttl.Microseconds()
	tag, err := txn.Exec(ctx,
		`UPDATE sessions SET owner = ?3, owner_epoch = owner_epoch + 1,
		                     lease_until = ?4, updated_at = ?5
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String(), owner, leaseUntil, nowMicros)
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim epoch: %w", sqliteFail(err))
	}
	if tag.RowsAffected() == 0 {
		return Lease{}, errClaimCandidateLost
	}
	var (
		epoch int64
		until int64
	)
	err = txn.QueryRow(ctx,
		`SELECT owner_epoch, lease_until FROM sessions
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String()).Scan(&epoch, &until)
	if errors.Is(err, storage.ErrNotFound) {
		return Lease{}, errClaimCandidateLost
	}
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim epoch: %w", sqliteFail(err))
	}
	// Guarded write: update the head Run only while it is claimable.
	tag, err = txn.Exec(ctx,
		`UPDATE runs SET status = 'running', attempt_count = attempt_count + 1,
		                 updated_at = ?3
		 WHERE tenant_id = ?1 AND run_id = ?2
		   AND status IN ('pending', 'running')
		   AND NOT EXISTS (SELECT 1 FROM run_cancels c
		                    WHERE c.tenant_id = runs.tenant_id AND c.run_id = runs.run_id)
		   AND (status = 'pending' OR (status = 'running' AND NOT EXISTS (
		       SELECT 1 FROM run_attempts la
		        WHERE la.tenant_id = runs.tenant_id AND la.run_id = runs.run_id
		          AND la.status IN ('running', 'canceling')
		          AND la.lease_until IS NOT NULL AND la.lease_until > ?3)))`,
		scope.TenantID.String(), runID.String(), nowMicros)
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: claim run: %w", sqliteFail(err))
	}
	if tag.RowsAffected() == 0 {
		return Lease{}, errClaimCandidateLost
	}
	if _, err := txn.Exec(ctx,
		`UPDATE run_attempts SET status = 'abandoned', outcome = 'abandoned',
		        lease_until = NULL, ended_at = ?3
		  WHERE tenant_id = ?1 AND run_id = ?2 AND status IN ('running', 'canceling')`,
		scope.TenantID.String(), runID.String(), nowMicros); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim abandon attempt: %w", sqliteFail(err))
	}
	var maxAttemptEpoch int64
	if err := txn.QueryRow(ctx,
		`SELECT COALESCE(MAX(lease_epoch), 0) FROM run_attempts
		  WHERE tenant_id = ?1 AND run_id = ?2`,
		scope.TenantID.String(), runID.String()).Scan(&maxAttemptEpoch); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim next attempt epoch: %w", sqliteFail(err))
	}
	attemptEpoch := epoch
	if attemptEpoch <= maxAttemptEpoch {
		attemptEpoch = maxAttemptEpoch + 1
	}
	attemptID := uuid.New()
	if _, err := txn.Exec(ctx,
		`INSERT INTO run_attempts (tenant_id, attempt_id, run_id, owner, lease_epoch,
		        status, lease_until, started_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, 'running', ?6, ?7)`,
		scope.TenantID.String(), attemptID.String(), runID.String(), owner, attemptEpoch,
		leaseUntil, nowMicros); err != nil {
		return Lease{}, fmt.Errorf("kernel: claim attempt: %w", sqliteFail(err))
	}
	return Lease{
		Scope:         scope,
		Token:         OwnerToken{Owner: owner, Epoch: epoch},
		Until:         time.UnixMicro(until).UTC(),
		RunID:         runID,
		AttemptID:     attemptID,
		LeaseEpoch:    attemptEpoch,
		PendingInput:  pendingInput != 0,
		ReadWatermark: readWatermark,
		Reclaimed:     previous == RunStatusRunning,
	}, nil
}

// RenewLease conditionally extends the lease on owner+epoch and mirrors it on
// the run row. A missing row is classified like PGStore: missing session
// ErrNotFound, token mismatch ErrStaleEpoch, lapsed lease ErrLeaseExpired.
func (s *SQLiteStore) RenewLease(ctx context.Context, lease Lease, ttl time.Duration) (Lease, error) {
	nowMicros := time.Now().UnixMicro()
	until := nowMicros + ttl.Microseconds()
	txn, err := s.st.BeginTenantTransaction(ctx, lease.Scope.TenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return Lease{}, fmt.Errorf("kernel: renew: %w", ErrNotFound)
		}
		return Lease{}, fmt.Errorf("kernel: renew begin: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	tag, err := txn.Exec(ctx,
		`UPDATE sessions SET lease_until = ?3, updated_at = ?4
		 WHERE tenant_id = ?1 AND session_id = ?2
		   AND owner = ?5 AND owner_epoch = ?6 AND lease_until > ?4`,
		lease.Scope.TenantID.String(), lease.Scope.SessionID.String(), until, nowMicros,
		lease.Token.Owner, lease.Token.Epoch)
	if err != nil {
		return Lease{}, fmt.Errorf("kernel: renew: %w", sqliteFail(err))
	}
	if tag.RowsAffected() == 0 {
		state, ok, stateErr := sqliteLeaseState(ctx, txn, lease.Scope, nowMicros)
		if stateErr != nil {
			return Lease{}, stateErr
		}
		if !ok {
			return Lease{}, fmt.Errorf("kernel: renew: %w", ErrNotFound)
		}
		return Lease{}, fmt.Errorf("kernel: renew: %w", checkToken(state, lease.Token))
	}
	if _, err := txn.Exec(ctx,
		`UPDATE run_attempts SET lease_until = ?3
		 WHERE tenant_id = ?1 AND status IN ('running', 'canceling')
		   AND run_id = (SELECT s.head_run_id FROM sessions s
		                  WHERE s.tenant_id = ?1 AND s.session_id = ?2)`,
		lease.Scope.TenantID.String(), lease.Scope.SessionID.String(), until); err != nil {
		return Lease{}, fmt.Errorf("kernel: renew attempt: %w", sqliteFail(err))
	}
	if err := txn.Commit(ctx); err != nil {
		return Lease{}, fmt.Errorf("kernel: renew commit: %w", sqliteFail(err))
	}
	return Lease{Scope: lease.Scope, Token: lease.Token, Until: time.UnixMicro(until).UTC(),
		RunID: lease.RunID, AttemptID: lease.AttemptID, LeaseEpoch: lease.LeaseEpoch}, nil
}

// FinishLease settles the run in one tenant transaction: validate the token
// against the authority, apply PostgreSQL's outcome policy (done / requeue /
// failed), write the attempt's cursor and proven read point independently,
// record the loadout identity the attempt settled under, and clear both
// leases. The loadout write is PostgreSQL's recordRunLoadoutLocked: a zero
// id/revision/generation keeps the earlier value, while OwnerEpoch is always
// refreshed from the settled token (Kernel.Finish fills it when the caller
// leaves it zero).
func (s *SQLiteStore) FinishLease(ctx context.Context, req FinishRequest) error {
	nowMicros := time.Now().UnixMicro()
	scope := req.Lease.Scope
	txn, err := s.st.BeginTenantTransaction(ctx, scope.TenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return fmt.Errorf("kernel: finish: %w", ErrNotFound)
		}
		return fmt.Errorf("kernel: finish begin: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	state, ok, err := sqliteLockSessionLease(ctx, txn, scope, nowMicros)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("kernel: finish: %w", ErrNotFound)
	}
	if err := checkToken(state, req.Lease.Token); err != nil {
		return fmt.Errorf("kernel: finish: %w", err)
	}
	var (
		rawRunID     string
		runStatus    string
		tombstone    int64
		attempts     int64
		pendingInput int64
		oldWatermark int64
	)
	err = txn.QueryRow(ctx,
		`SELECT r.run_id, r.status, COALESCE(EXISTS (
		        SELECT 1 FROM run_cancels c
		         WHERE c.tenant_id = r.tenant_id AND c.run_id = r.run_id), 0),
		        r.attempt_count, r.pending_input, r.read_watermark
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = ?1 AND r.session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String()).
		Scan(&rawRunID, &runStatus, &tombstone, &attempts, &pendingInput, &oldWatermark)
	if errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("kernel: finish: %w", ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("kernel: finish run read: %w", sqliteFail(err))
	}
	if tombstone != 0 || runStatus == RunStatusCanceling || runStatus == RunStatusCanceled {
		runID, parseErr := uuid.Parse(rawRunID)
		if parseErr != nil {
			return fmt.Errorf("kernel: finish canceled run id: %w", parseErr)
		}
		reason := "canceled"
		if req.Err != nil {
			reason = req.Err.Error()
		}
		if err := store.FinalizeCanceledRunTx(ctx, txn, true, scope.TenantID, scope.SessionID,
			store.CanceledRunFinalizeRequest{RunID: runID, AttemptStatus: store.AttemptStatusCanceled,
				AttemptOutcome: store.CancelOutcomeAttemptCanceled, Reason: reason},
			time.UnixMicro(nowMicros).UTC()); err != nil {
			return fmt.Errorf("kernel: finish canceled run: %w", sqliteFail(err))
		}
		if err := txn.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: finish commit: %w", sqliteFail(err))
		}
		return nil
	}
	moreInput := false
	if !req.Cancelled {
		// A cancelled attempt is terminal: the input it did not answer is not a
		// re-queue trigger.
		moreInput = sqliteUnreadInput(ctx, txn, req, pendingInput != 0)
	}
	status := finishStatus(req.Err, int(attempts), req.MaxAttempts, moreInput, req.Cancelled)
	lastError := ""
	if req.Err != nil {
		lastError = req.Err.Error()
	}
	readWatermark := oldWatermark
	switch {
	case req.ReadThrough > 0:
		readWatermark = req.ReadThrough
	case req.Err == nil:
		readWatermark = req.probeAfter()
	}
	if readWatermark < oldWatermark {
		// The read record is monotonic: a delayed or coarse write never rewinds
		// it.
		readWatermark = oldWatermark
	}
	pendingFlag := int64(0)
	if moreInput {
		pendingFlag = 1
	}
	// cursor_seq is the attempt's cursor; read_watermark is the proven read
	// point. They are independent monotonic columns, exactly as in PGStore's
	// settleLocked: the cursor takes MAX(cursor_seq, req.Cursor) and the
	// watermark takes the read-through this attempt proved (never the cursor).
	if _, err := txn.Exec(ctx,
		`UPDATE runs SET status = ?3, cursor_seq = MAX(cursor_seq, ?4),
		                 last_error = NULLIF(?5, ''), pending_input = ?6,
		                 read_watermark = ?7, updated_at = ?8
		 WHERE tenant_id = ?1
		   AND run_id = (SELECT s.head_run_id FROM sessions s
		                  WHERE s.tenant_id = ?1 AND s.session_id = ?2)`,
		scope.TenantID.String(), scope.SessionID.String(), status,
		req.Cursor, lastError, pendingFlag, readWatermark, nowMicros); err != nil {
		return fmt.Errorf("kernel: settle run: %w", sqliteFail(err))
	}
	attemptStatus, attemptOutcome := "settled", "done"
	switch status {
	case RunStatusFailed:
		attemptStatus, attemptOutcome = "failed", "failed"
	case RunStatusPending:
		if lastError != "" {
			attemptStatus, attemptOutcome = "failed", "failed"
		} else {
			attemptStatus, attemptOutcome = "settled", "pending"
		}
	}
	if _, err := txn.Exec(ctx,
		`UPDATE run_attempts SET status = ?3, outcome = ?4,
		        lease_until = NULL, ended_at = ?5
		  WHERE tenant_id = ?1 AND status IN ('running', 'canceling')
		    AND run_id = (SELECT s.head_run_id FROM sessions s
		                   WHERE s.tenant_id = ?1 AND s.session_id = ?2)`,
		scope.TenantID.String(), scope.SessionID.String(), attemptStatus, attemptOutcome, nowMicros); err != nil {
		return fmt.Errorf("kernel: settle attempt: %w", sqliteFail(err))
	}
	if _, err := txn.Exec(ctx,
		`UPDATE sessions SET lease_until = NULL, updated_at = ?3
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String(), nowMicros); err != nil {
		return fmt.Errorf("kernel: clear lease: %w", sqliteFail(err))
	}
	// The loadout identity is written under the same session lock as the
	// settle, so it cannot describe a different attempt than the one that
	// settled the run (PG recordRunLoadoutLocked parity).
	if _, err := txn.Exec(ctx,
		`UPDATE run_attempts
		    SET loadout_id = COALESCE(NULLIF(?3, ''), loadout_id),
		        loadout_revision = CASE WHEN ?4 <> 0 THEN ?4 ELSE loadout_revision END,
		        loadout_generation = CASE WHEN ?5 <> 0 THEN ?5 ELSE loadout_generation END
		  WHERE tenant_id = ?1
		    AND attempt_id = (
		        SELECT a.attempt_id FROM run_attempts a
		         WHERE a.tenant_id = ?1
		           AND a.run_id = (SELECT s.head_run_id FROM sessions s
		                            WHERE s.tenant_id = ?1 AND s.session_id = ?2)
		         ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1)`,
		scope.TenantID.String(), scope.SessionID.String(),
		req.Loadout.ID, req.Loadout.Revision, req.Loadout.Generation); err != nil {
		return fmt.Errorf("kernel: record run loadout: %w", sqliteFail(err))
	}
	if status == RunStatusDone || status == RunStatusFailed {
		if err := store.PromoteTerminalHeadTx(ctx, txn, true, scope.TenantID, scope.SessionID, time.UnixMicro(nowMicros).UTC()); err != nil {
			return fmt.Errorf("kernel: promote terminal head: %w", sqliteFail(err))
		}
	}
	if err := txn.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: finish commit: %w", sqliteFail(err))
	}
	return nil
}

// sqliteUnreadInput is PGStore.unreadInput's probe with SQLite JSON functions:
// a user.message above the probe point is unread unless a later assistant
// message lists its seq in inputSeqs and did not fail/abort. A probe failure
// keeps the flag rather than clearing it — a stranded input is worse than a
// redundant turn.
func sqliteUnreadInput(ctx context.Context, q sqliteLeaseQuerier, req FinishRequest, flagNow bool) bool {
	if req.Err != nil {
		// A failed attempt leaves the flag set: the input may be unanswered even
		// though the log holds nothing newer.
		return true
	}
	var more int64
	err := q.QueryRow(ctx,
		`SELECT EXISTS (
		    SELECT 1 FROM events u
		    WHERE u.tenant_id = ?1 AND u.session_id = ?2
		      AND u.seq > ?3 AND u.kind = ?4
		      AND NOT EXISTS (
		          SELECT 1 FROM runs other
		          WHERE other.tenant_id = u.tenant_id AND other.session_id = u.session_id
		            AND other.start_seq = u.seq
		            AND other.run_id <> (SELECT s.head_run_id FROM sessions s
		                                  WHERE s.tenant_id = u.tenant_id AND s.session_id = u.session_id))
		      AND NOT EXISTS (
		          SELECT 1 FROM events a
		          WHERE a.tenant_id = u.tenant_id AND a.session_id = u.session_id
		            AND a.kind = ?5 AND a.seq > u.seq
		            AND CASE WHEN json_valid(a.payload)
		                     THEN EXISTS (SELECT 1 FROM json_each(a.payload, '$.inputSeqs') AS input
		                                  WHERE input.value = u.seq)
		                     ELSE 0 END = 1
		            AND COALESCE(CASE WHEN json_valid(a.payload)
		                              THEN json_extract(a.payload, '$.stopReason') END, '')
		                NOT IN ('error', 'aborted')
		      ))`,
		req.Lease.Scope.TenantID.String(), req.Lease.Scope.SessionID.String(),
		req.probeAfter(), string(KindUserMessage), string(KindAssistantMessage)).Scan(&more)
	if err != nil {
		return flagNow
	}
	return more != 0
}

// ReleaseLease gives a claim back without settling the run: the lease is
// cleared and the run returns to pending with its unread-input fact intact.
// The token is fenced exactly like Finish.
func (s *SQLiteStore) ReleaseLease(ctx context.Context, scope Scope, token OwnerToken) error {
	nowMicros := time.Now().UnixMicro()
	txn, err := s.st.BeginTenantTransaction(ctx, scope.TenantID)
	if err != nil {
		if sqliteTenantAbsent(err) {
			return fmt.Errorf("kernel: release: %w", ErrNotFound)
		}
		return fmt.Errorf("kernel: release begin: %w", sqliteFail(err))
	}
	defer func() { _ = txn.Close() }()

	state, ok, err := sqliteLockSessionLease(ctx, txn, scope, nowMicros)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("kernel: release: %w", ErrNotFound)
	}
	if err := checkToken(state, token); err != nil {
		return fmt.Errorf("kernel: release: %w", err)
	}
	var (
		rawRunID      string
		runStatus     string
		tombstone     int64
		pendingInput  int64
		readWatermark int64
	)
	if err := txn.QueryRow(ctx,
		`SELECT r.run_id, r.status, COALESCE(EXISTS (
		        SELECT 1 FROM run_cancels c
		         WHERE c.tenant_id = r.tenant_id AND c.run_id = r.run_id), 0),
		        r.pending_input, r.read_watermark
		 FROM runs r
		 JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
		                AND s.head_run_id = r.run_id
		 WHERE r.tenant_id = ?1 AND r.session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String()).Scan(&rawRunID, &runStatus, &tombstone, &pendingInput, &readWatermark); err != nil {
		return fmt.Errorf("kernel: release pending input: %w", sqliteFail(err))
	}
	if tombstone != 0 || runStatus == RunStatusCanceling || runStatus == RunStatusCanceled {
		runID, parseErr := uuid.Parse(rawRunID)
		if parseErr != nil {
			return fmt.Errorf("kernel: release canceled run id: %w", parseErr)
		}
		if err := store.FinalizeCanceledRunTx(ctx, txn, true, scope.TenantID, scope.SessionID,
			store.CanceledRunFinalizeRequest{RunID: runID, AttemptStatus: store.AttemptStatusAbandoned,
				AttemptOutcome: store.CancelOutcomeAttemptAbandoned, Reason: "released"},
			time.UnixMicro(nowMicros).UTC()); err != nil {
			return fmt.Errorf("kernel: release canceled run: %w", sqliteFail(err))
		}
		if err := txn.Commit(ctx); err != nil {
			return fmt.Errorf("kernel: release commit: %w", sqliteFail(err))
		}
		return nil
	}
	if _, err := txn.Exec(ctx,
		`UPDATE run_attempts SET status = 'abandoned', outcome = 'abandoned',
		        lease_until = NULL, ended_at = ?3
		  WHERE tenant_id = ?1 AND status IN ('running', 'canceling')
		    AND run_id = (SELECT s.head_run_id FROM sessions s
		                   WHERE s.tenant_id = ?1 AND s.session_id = ?2)`,
		scope.TenantID.String(), scope.SessionID.String(), nowMicros); err != nil {
		return fmt.Errorf("kernel: release abandon attempt: %w", sqliteFail(err))
	}
	if _, err := txn.Exec(ctx,
		`UPDATE runs SET status = 'pending', last_error = NULL,
		                 pending_input = ?3, read_watermark = ?4, updated_at = ?5
		 WHERE tenant_id = ?1
		   AND run_id = (SELECT s.head_run_id FROM sessions s
		                  WHERE s.tenant_id = ?1 AND s.session_id = ?2)`,
		scope.TenantID.String(), scope.SessionID.String(), pendingInput, readWatermark, nowMicros); err != nil {
		return fmt.Errorf("kernel: settle run: %w", sqliteFail(err))
	}
	if _, err := txn.Exec(ctx,
		`UPDATE sessions SET lease_until = NULL, updated_at = ?3
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		scope.TenantID.String(), scope.SessionID.String(), nowMicros); err != nil {
		return fmt.Errorf("kernel: clear lease: %w", sqliteFail(err))
	}
	if err := txn.Commit(ctx); err != nil {
		return fmt.Errorf("kernel: release commit: %w", sqliteFail(err))
	}
	return nil
}

// FindLease reads the session's fencing state without taking the writer lock.
// A missing session (or an unroutable tenant) answers the zero state, matching
// PGStore; Kernel.LeaseState probes SessionExists first and reports ErrNotFound.
func (s *SQLiteStore) FindLease(ctx context.Context, scope Scope) (LeaseState, error) {
	nowMicros := time.Now().UnixMicro()
	var (
		state    LeaseState
		found    bool
		stateErr error
	)
	err := s.st.TenantRead(ctx, scope.TenantID, func(q store.TenantQuerier) error {
		var ok bool
		state, ok, stateErr = sqliteLeaseState(ctx, q, scope, nowMicros)
		if stateErr != nil {
			return stateErr
		}
		found = ok
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return LeaseState{}, nil
		}
		return LeaseState{}, fmt.Errorf("kernel: find lease: %w", sqliteFail(err))
	}
	if !found {
		return LeaseState{}, nil
	}
	return state, nil
}
