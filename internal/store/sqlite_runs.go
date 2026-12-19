// Tenant-local run queue, lease and supervisor reads on SQLite.
//
// Every tenant-scoped method goes through that tenant's file and carries
// tenant_id in its own SQL. Claim transitions (claim / renew / finish / requeue
// / cancel / park) run inside one BEGIN IMMEDIATE transaction on exactly one
// tenant file: SQLite's writer lock serializes the read-then-update sequence,
// so there is no FOR UPDATE SKIP LOCKED emulation and no unsafe read-modify
// write. No transaction spans files.
//
// ClaimRun, CountPendingRuns and ListSupervisorRuns are operator paths in the
// PostgreSQL API (their SQL has no tenant predicate). SQLite has one file per
// tenant, so these three are explicit global scans: the control catalog names
// the initialized tenant files, each file is read on its own, and a claim is
// still a single-file transaction. Candidate ordering reproduces PostgreSQL's
// global ORDER BY updated_at by merging the per-file oldest candidates; the
// candidate read is only a hint, and the claim re-verifies the row's status and
// lease inside the write transaction. A deployment with many tenants pays one
// file read per tenant per claim (documented lite-profile limit).
//
// Everything else in the supervisor/run family that is not listed here keeps
// failing closed through failClosedDB: event JSON predicates
// (ResumeAttemptCount/AutoResumeCount/...). Placement admission/promotion is
// not a Store method: internal/placement has its own tenant-file store
// (placement.NewSQLiteStore) over TenantTransaction/TenantQuery.
// The kernel's fenced session-lease authority is a separate seam implemented
// by kernel.SQLiteStore (internal/kernel/sqlite_leases.go).

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

const sqliteRunColumns = `tenant_id, session_id, status, lease_until, attempts, cursor_seq,
	COALESCE(last_error, '')`

// sqliteClaimableRun lists the rows ClaimRun may take. It mirrors PostgreSQL's
// predicate exactly: a pending row, or a running row whose lease is null or
// strictly in the past. The session must not be external.
const sqliteClaimableRunWhere = `(runs.status = 'pending'
	OR (runs.status = 'running' AND (runs.lease_until IS NULL OR runs.lease_until < ?3)))
	AND EXISTS (SELECT 1 FROM sessions s
	            WHERE s.tenant_id = runs.tenant_id
	              AND s.session_id = runs.session_id
	              AND s.state_owner <> 'external')`

func leaseMicros(lease time.Duration) int64 { return lease.Microseconds() }

func scanSQLiteRun(row storage.Row) (Run, error) {
	var (
		r                Run
		rawTenant        string
		rawSession       string
		leaseUntilMicros sql.NullInt64
	)
	if err := row.Scan(&rawTenant, &rawSession, &r.Status, &leaseUntilMicros,
		&r.Attempts, &r.CursorSeq, &r.LastError); err != nil {
		return Run{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return Run{}, err
	}
	sessionID, err := uuid.Parse(rawSession)
	if err != nil {
		return Run{}, err
	}
	r.TenantID = tenantID
	r.SessionID = sessionID
	if leaseUntilMicros.Valid {
		lease := microTime(leaseUntilMicros.Int64)
		r.LeaseUntil = &lease
	}
	return r, nil
}

// initializedTenantIDs is the explicit operator scan the global methods use.
// Only initialized catalog rows are returned: an uninitialized tenant has no
// file (tenant files are created lazily), so it cannot hold a run. A missing
// initialized file is refused by tenantDB instead of being treated as empty.
func (b *sqliteBackend) initializedTenantIDs(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := b.control.Query(ctx,
		`SELECT tenant_id FROM tenant_databases WHERE initialized = 1 ORDER BY tenant_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		tenantID, err := uuid.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("tenant database catalog has an invalid tenant id %q: %w", raw, err)
		}
		out = append(out, tenantID)
	}
	return out, rows.Err()
}

// --- enqueue --------------------------------------------------------------

func (b *sqliteBackend) enqueueRun(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		// BEGIN IMMEDIATE already holds the writer lock, which serializes this
		// read with any promotion writer on the session row (the PostgreSQL
		// path's FOR UPDATE serves the same role).
		var stateOwner string
		err := tx.QueryRow(ctx,
			`SELECT COALESCE(state_owner, 'keel') FROM sessions
			 WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&stateOwner)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		if stateOwner == StateOwnerExternal {
			return ErrExternalSession
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO runs (tenant_id, session_id, status, run_generation, attempt_automatic, run_generation_assigned, run_wake_generation, created_at, updated_at)
			 VALUES (?1, ?2, 'pending', 1, 0, 0, 0, ?3, ?3)
			 ON CONFLICT (tenant_id, session_id) DO UPDATE
			 SET status = CASE WHEN runs.status = 'running' THEN 'running'
			                   WHEN runs.status = 'queued' THEN 'queued'
			                   ELSE 'pending' END,
			     run_generation = CASE
			         WHEN runs.status IN ('done', 'failed') THEN runs.run_generation + 1
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input = 1
			              AND (runs.run_wake_generation < runs.run_generation OR runs.run_generation_assigned = 0)
			             THEN runs.run_generation + 1
			         ELSE runs.run_generation END,
			     run_generation_assigned = CASE
			         WHEN runs.status IN ('done', 'failed') THEN 1
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input = 1
			              AND (runs.run_wake_generation < runs.run_generation OR runs.run_generation_assigned = 0)
			             THEN 1
			         ELSE runs.run_generation_assigned END,
			     run_wake_generation = CASE
			         WHEN runs.status IN ('done', 'failed') THEN runs.run_generation + 1
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input = 1
			              AND (runs.run_wake_generation < runs.run_generation OR runs.run_generation_assigned = 0)
			             THEN runs.run_generation + 1
			         ELSE runs.run_wake_generation END,
			     attempt_automatic = CASE
			         WHEN runs.status IN ('done', 'failed') THEN 0
			         WHEN runs.status IN ('queued', 'pending') AND runs.pending_input = 1
			              AND (runs.run_wake_generation < runs.run_generation OR runs.run_generation_assigned = 0)
			             THEN 0
			         ELSE runs.attempt_automatic END,
			     updated_at = ?3`,
			tenantID.String(), sessionID.String(), microsNow()); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("store: enqueue run: %w", err)
	}
	return nil
}

// --- claim ----------------------------------------------------------------

// sqliteRunCandidate is one tenant file's oldest claimable row. It is a hint;
// claimCandidate re-verifies the predicate inside the write transaction.
type sqliteRunCandidate struct {
	tenantID  uuid.UUID
	sessionID uuid.UUID
	updatedAt int64
}

// claimRun preserves PostgreSQL's global fairness by ordering every tenant
// file's oldest claimable row by (updated_at, tenant_id, session_id) and
// attempting them in that order. A lost race to another process makes the
// conditional claim affect zero rows; the scan is then repeated (bounded), so
// no candidate is skipped by a read that went stale.
func (b *sqliteBackend) claimRun(ctx context.Context, lease time.Duration) (Run, error) {
	const passes = 4
	for pass := 0; pass < passes; pass++ {
		now := microsNow()
		candidates, err := b.claimCandidates(ctx, now)
		if err != nil {
			return Run{}, fmt.Errorf("store: claim run: %w", err)
		}
		if len(candidates) == 0 {
			return Run{}, ErrNoRun
		}
		for _, candidate := range candidates {
			run, claimed, err := b.claimCandidate(ctx, candidate, lease, now)
			if err != nil {
				return Run{}, fmt.Errorf("store: claim run: %w", err)
			}
			if claimed {
				return run, nil
			}
		}
		// Every candidate lost its race; rescan (a row may have become
		// claimable after the first snapshot).
	}
	return Run{}, ErrNoRun
}

func (b *sqliteBackend) claimCandidates(ctx context.Context, now int64) ([]sqliteRunCandidate, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return nil, err
	}
	candidates := make([]sqliteRunCandidate, 0, len(tenants))
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		var (
			rawSession string
			updatedAt  int64
		)
		// The same `now` is used for every file so lease expiry is evaluated at
		// one instant, matching a single PostgreSQL statement's now().
		err = db.QueryRow(ctx,
			`SELECT runs.session_id, runs.updated_at
			   FROM runs
			  WHERE runs.tenant_id = ?1
			    AND (runs.status = 'pending'
			         OR (runs.status = 'running'
			             AND (runs.lease_until IS NULL OR runs.lease_until < ?2)))
			    AND EXISTS (SELECT 1 FROM sessions s
			                WHERE s.tenant_id = runs.tenant_id
			                  AND s.session_id = runs.session_id
			                  AND s.state_owner <> 'external')
			  ORDER BY runs.updated_at ASC, runs.session_id ASC
			  LIMIT 1`,
			tenantID.String(), now).Scan(&rawSession, &updatedAt)
		release()
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sessionID, err := uuid.Parse(rawSession)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, sqliteRunCandidate{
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

// claimCandidate claims one row in its tenant file. The SELECT and UPDATE share
// one BEGIN IMMEDIATE transaction, so the row cannot change between the
// authoritative predicate re-check and the update.
func (b *sqliteBackend) claimCandidate(ctx context.Context, candidate sqliteRunCandidate, lease time.Duration, now int64) (Run, bool, error) {
	var (
		run     Run
		claimed bool
	)
	err := b.withTenantWrite(ctx, candidate.tenantID, func(db *sqliteadapter.Tx) error {
		tx, err := db.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()

		var previousStatus string
		err = tx.QueryRow(ctx,
			`SELECT runs.status FROM runs
			  WHERE runs.tenant_id = ?1 AND runs.session_id = ?2
			    AND `+sqliteClaimableRunWhere,
			candidate.tenantID.String(), candidate.sessionID.String(), now).Scan(&previousStatus)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		nowMicros := microsNow()
		leaseUntil := nowMicros + leaseMicros(lease)
		tag, err := tx.Exec(ctx,
			`UPDATE runs
			    SET status = 'running', lease_until = ?4, attempts = attempts + 1, updated_at = ?3
			  WHERE runs.tenant_id = ?1 AND runs.session_id = ?2
			    AND `+sqliteClaimableRunWhere,
			candidate.tenantID.String(), candidate.sessionID.String(), nowMicros, leaseUntil)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return nil
		}
		run, err = scanSQLiteRun(tx.QueryRow(ctx,
			`SELECT `+sqliteRunColumns+` FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
			candidate.tenantID.String(), candidate.sessionID.String()))
		if err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		run.Reclaimed = previousStatus == RunRunning
		claimed = true
		return nil
	})
	if err != nil {
		return Run{}, false, err
	}
	if !claimed {
		return Run{}, false, nil
	}
	return run, true, nil
}

// --- lease renewal --------------------------------------------------------

func (b *sqliteBackend) renewLease(ctx context.Context, tenantID, sessionID uuid.UUID, lease time.Duration) error {
	now := microsNow()
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		if _, err := db.Exec(ctx,
			`UPDATE runs SET lease_until = ?3, updated_at = ?4
			 WHERE tenant_id = ?1 AND session_id = ?2 AND status = 'running'`,
			tenantID.String(), sessionID.String(), now+leaseMicros(lease), now); err != nil {
			return fmt.Errorf("store: renew lease: %w", err)
		}
		return nil
	})
}

// --- finish ---------------------------------------------------------------

func (b *sqliteBackend) finishRunAfter(ctx context.Context, tenantID, sessionID uuid.UUID, cursor, readThrough int64, runErr error, maxAttempts, expectedAttempts int) (string, error) {
	if readThrough <= 0 || readThrough > cursor {
		readThrough = cursor
	}
	status := RunDone
	lastError := ""
	if runErr != nil {
		lastError = runErr.Error()
		status = RunPending
		if maxAttempts > 0 && expectedAttempts >= maxAttempts {
			status = RunFailed
		}
	}
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		// The probe and the guarded update share one write transaction. PostgreSQL
		// runs them in two statements; making them atomic here can only remove the
		// race where input committed in between, never change the documented
		// outcome (newer input after readThrough keeps the run pending).
		if runErr == nil {
			var more int64
			if err := tx.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM events
				                WHERE tenant_id = ?1 AND session_id = ?2
				                  AND seq > ?3 AND kind = 'user.message')`,
				tenantID.String(), sessionID.String(), readThrough).Scan(&more); err != nil {
				return fmt.Errorf("store: check pending input: %w", err)
			}
			if more != 0 {
				status = RunPending
			}
		}
		tag, err := tx.Exec(ctx,
			`UPDATE runs
			    SET status = ?3,
			        cursor_seq = CASE WHEN cursor_seq > ?4 THEN cursor_seq ELSE ?4 END,
			        last_error = NULLIF(?5, ''), lease_until = NULL, updated_at = ?7
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND status = 'running' AND attempts = ?6`,
			tenantID.String(), sessionID.String(), status, cursor, lastError, expectedAttempts, microsNow())
		if err != nil {
			return fmt.Errorf("store: finish run: %w", err)
		}
		if tag.RowsAffected() == 0 {
			var (
				currentStatus   string
				currentAttempts int
			)
			err := tx.QueryRow(ctx,
				`SELECT status, attempts FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
				tenantID.String(), sessionID.String()).Scan(&currentStatus, &currentAttempts)
			if errors.Is(err, ErrNotFound) {
				return fmt.Errorf("%w: run not found", ErrStaleRun)
			}
			if err != nil {
				return fmt.Errorf("store: finish run: inspect stale row: %w", err)
			}
			return fmt.Errorf("%w: have status=%s attempts=%d, want running attempts=%d",
				ErrStaleRun, currentStatus, currentAttempts, expectedAttempts)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return status, nil
}

// --- reads ----------------------------------------------------------------

func (b *sqliteBackend) getRun(ctx context.Context, tenantID, sessionID uuid.UUID) (Run, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return Run{}, fmt.Errorf("store: get run: %w", err)
	}
	defer release()
	run, err := scanSQLiteRun(db.QueryRow(ctx,
		`SELECT `+sqliteRunColumns+` FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String()))
	if errors.Is(err, ErrNotFound) {
		return Run{}, ErrNoRun
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: get run: %w", err)
	}
	return run, nil
}

// --- resume ---------------------------------------------------------------

func (b *sqliteBackend) requeueRun(ctx context.Context, tenantID, sessionID uuid.UUID) (RequeueOutcome, error) {
	var outcome RequeueOutcome
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tx, err := db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("store: requeue begin: %w", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()

		var (
			status     string
			attempts   int
			leaseUntil sql.NullInt64
		)
		err = tx.QueryRow(ctx,
			`SELECT status, attempts, lease_until FROM runs
			 WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&status, &attempts, &leaseUntil)
		if errors.Is(err, ErrNotFound) {
			outcome = RequeueOutcome{Status: "no_run"}
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: requeue read: %w", err)
		}
		switch status {
		case RunRunning:
			if leaseUntil.Valid && leaseUntil.Int64 > microsNow() {
				outcome = RequeueOutcome{Status: "running", Attempts: attempts}
				return nil
			}
			// A running row whose lease expired is a crashed attempt: requeue it.
		case RunPending:
			outcome = RequeueOutcome{Status: "pending", Attempts: attempts}
			return nil
		case RunQueued:
			// A placement-queued run is already waiting for a slot; a resume must
			// not bypass the queue by making it pending. "pending" is the resume
			// vocabulary's "already enqueued, nothing to do".
			outcome = RequeueOutcome{Status: "pending", Attempts: attempts}
			return nil
		case RunDone:
			outcome = RequeueOutcome{Status: "done", Attempts: attempts}
			return nil
		case RunFailed:
			// Resumable.
		default:
			return fmt.Errorf("store: requeue unknown run status %q", status)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE runs
			    SET status = 'pending', attempts = 0, pending_input = 1,
			        run_generation = run_generation + 1, attempt_automatic = 1,
			        run_generation_assigned = 1, run_wake_generation = run_generation + 1,
			        lease_until = NULL, last_error = NULL, updated_at = ?3
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), microsNow()); err != nil {
			return fmt.Errorf("store: requeue update: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("store: requeue commit: %w", err)
		}
		outcome = RequeueOutcome{Status: "requeued", Attempts: 0}
		return nil
	})
	if err != nil {
		return RequeueOutcome{}, err
	}
	return outcome, nil
}

// --- cancel / park --------------------------------------------------------

func (b *sqliteBackend) cancelQueuedRun(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (bool, string, error) {
	var updated bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE runs
			    SET status = 'failed', last_error = ?3, lease_until = NULL, updated_at = ?4
			  WHERE tenant_id = ?1 AND session_id = ?2 AND status IN ('queued', 'pending')`,
			tenantID.String(), sessionID.String(), reason, microsNow())
		if err != nil {
			return fmt.Errorf("store: cancel queued run: %w", err)
		}
		updated = tag.RowsAffected() > 0
		return nil
	})
	if err != nil {
		return false, "", err
	}
	if updated {
		return true, RunFailed, nil
	}
	run, err := b.getRun(ctx, tenantID, sessionID)
	if errors.Is(err, ErrNoRun) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return false, run.Status, nil
}

func (b *sqliteBackend) parkRun(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (bool, error) {
	now := microsNow()
	var parked bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE runs
			    SET status = 'failed', lease_until = NULL, last_error = ?3, updated_at = ?4
			  WHERE tenant_id = ?1 AND session_id = ?2
			    AND (status = 'pending'
			         OR (status = 'running'
			             AND (lease_until IS NULL OR lease_until < ?4)))`,
			tenantID.String(), sessionID.String(), reason, now)
		if err != nil {
			return fmt.Errorf("store: park run: %w", err)
		}
		parked = tag.RowsAffected() > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	return parked, nil
}

// --- queue depth ----------------------------------------------------------

// countPendingRuns is the explicit cross-tenant operator read: PostgreSQL has
// one runs table, SQLite has one file per tenant, so the count is the sum of
// each initialized tenant file's pending rows.
func (b *sqliteBackend) countPendingRuns(ctx context.Context) (int64, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: count pending runs: %w", err)
	}
	var total int64
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return 0, fmt.Errorf("store: count pending runs: %w", err)
		}
		var n int64
		err = db.QueryRow(ctx,
			`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND status = 'pending'`,
			tenantID.String()).Scan(&n)
		release()
		if err != nil {
			return 0, fmt.Errorf("store: count pending runs: %w", err)
		}
		total += n
	}
	return total, nil
}

// --- supervisor -----------------------------------------------------------

func (b *sqliteBackend) cancelRunAttempt(ctx context.Context, tenantID, sessionID uuid.UUID, generation int64, reason string) (bool, string, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return false, "", fmt.Errorf("store: cancel run attempt: %w", err)
	}
	defer release()
	result, err := db.Exec(ctx, `
		UPDATE runs
		   SET status = 'failed', last_error = ?4, lease_until = NULL, updated_at = ?5
		 WHERE tenant_id = ?1 AND session_id = ?2 AND run_generation = ?3
		   AND status IN ('queued', 'pending')`,
		tenantID.String(), sessionID.String(), generation, reason, microsNow())
	if err != nil {
		return false, "", fmt.Errorf("store: cancel run attempt: %w", err)
	}
	if result.RowsAffected() > 0 {
		return true, "failed", nil
	}
	var (
		status     string
		currentGen int64
	)
	err = db.QueryRow(ctx,
		`SELECT status, run_generation FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String()).Scan(&status, &currentGen)
	if errors.Is(err, ErrNotFound) {
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("store: read run attempt: %w", err)
	}
	return false, status, nil
}

// listNonTerminalRunScopes lists queued/pending/running scopes for one tenant.
func (b *sqliteBackend) listNonTerminalRunScopes(ctx context.Context, tenantID uuid.UUID) ([]RunScope, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list non-terminal run scopes: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx, `
		SELECT session_id, run_generation, attempt_automatic, updated_at
		  FROM runs
		 WHERE tenant_id = ?1
		   AND status IN ('queued', 'pending', 'running')
		 ORDER BY updated_at ASC`, tenantID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list non-terminal run scopes: %w", err)
	}
	defer rows.Close()
	out := make([]RunScope, 0, 16)
	for rows.Next() {
		var (
			raw        string
			generation int64
			automatic  int64
			updatedAt  int64
		)
		if err := rows.Scan(&raw, &generation, &automatic, &updatedAt); err != nil {
			return nil, fmt.Errorf("store: scan non-terminal run scope: %w", err)
		}
		sessionID, err := uuid.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("store: parse non-terminal run session: %w", err)
		}
		out = append(out, RunScope{
			TenantID:         tenantID,
			SessionID:        sessionID,
			AttemptID:        fmt.Sprintf("%d", generation),
			RunGeneration:    generation,
			AttemptAutomatic: automatic != 0,
			UpdatedAt:        time.UnixMicro(updatedAt).UTC(),
		})
	}
	return out, rows.Err()
}

// listSupervisorRuns merges per-tile pages into the global
// (updated_at, tenant_id, session_id) order. Each file is read with the same
// predicate and a LIMIT, so the global top N is contained in the union of the
// per-file top N pages; the merge then sorts and truncates. A cursor filters
// every file before the merge, which keeps the keyset property global.
func (b *sqliteBackend) listSupervisorRuns(ctx context.Context, limit int, after *SupervisorCursor) ([]SupervisorRun, error) {
	if limit <= 0 {
		limit = 200
	}
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list supervisor runs: %w", err)
	}
	now := microsNow()
	failedCutoff := now - supervisorFailedLookback.Microseconds()
	out := make([]SupervisorRun, 0, limit)
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("store: list supervisor runs: %w", err)
		}
		q := `SELECT ` + sqliteRunColumns + `, updated_at
		       FROM runs
		      WHERE tenant_id = ?1
		        AND (status IN ('pending', 'running')
		             OR (status = 'failed' AND updated_at >= ?2))`
		args := []any{tenantID.String(), failedCutoff}
		if after != nil {
			q += ` AND (updated_at > ?3
			            OR (updated_at = ?3
			                AND (tenant_id > ?4
			                     OR (tenant_id = ?4 AND session_id > ?5))))`
			args = append(args, after.UpdatedAt.UnixMicro(), after.TenantID.String(), after.SessionID.String())
		}
		args = append(args, limit)
		q += fmt.Sprintf(` ORDER BY updated_at ASC, tenant_id, session_id LIMIT ?%d`, len(args))
		rows, err := db.Query(ctx, q, args...)
		if err != nil {
			release()
			return nil, fmt.Errorf("store: list supervisor runs: %w", err)
		}
		var (
			page    []SupervisorRun
			scanErr error
		)
		for rows.Next() {
			var (
				run              SupervisorRun
				rawTenant        string
				rawSession       string
				leaseUntilMicros sql.NullInt64
				updatedAt        int64
			)
			if err := rows.Scan(&rawTenant, &rawSession, &run.Status, &leaseUntilMicros,
				&run.Attempts, &run.CursorSeq, &run.LastError, &updatedAt); err != nil {
				scanErr = err
				break
			}
			run.TenantID, scanErr = uuid.Parse(rawTenant)
			if scanErr != nil {
				break
			}
			run.SessionID, scanErr = uuid.Parse(rawSession)
			if scanErr != nil {
				break
			}
			if leaseUntilMicros.Valid {
				lease := microTime(leaseUntilMicros.Int64)
				run.LeaseUntil = &lease
			}
			run.UpdatedAt = microTime(updatedAt)
			page = append(page, run)
		}
		if scanErr == nil {
			scanErr = rows.Err()
		}
		rows.Close()
		release()
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan supervisor run: %w", scanErr)
		}
		out = append(out, page...)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.Before(out[j].UpdatedAt)
		}
		if out[i].TenantID != out[j].TenantID {
			return out[i].TenantID.String() < out[j].TenantID.String()
		}
		return out[i].SessionID.String() < out[j].SessionID.String()
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
