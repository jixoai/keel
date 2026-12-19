// Tenant-file operator scans for the legacy run queue projections on SQLite:
// ClaimRun, CountPendingRuns and ListSupervisorRuns.
//
// Every tenant-scoped lifecycle mutation (Run creation, queue/head promotion,
// attempt fenced finish, stop, requeue/park/cancel) is implemented once in
// lifecycle_engine.go / lifecycle_*.go over one tenant transaction, so this
// file only carries the three cross-tenant reads PostgreSQL serves from one
// global table. SQLite has one file per tenant: the control catalog names the
// initialized tenant files, each file is read on its own, and a claim is still
// a single-file BEGIN IMMEDIATE transaction. Candidate ordering reproduces
// PostgreSQL's global ORDER BY updated_at by merging the per-file oldest
// candidates; the candidate read is only a hint, and the claim re-verifies the
// head/attempt predicate inside the write transaction. A deployment with many
// tenants pays one file read per tenant per claim (documented lite-profile
// limit).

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
)

func leaseMicros(lease time.Duration) int64 { return lease.Microseconds() }

// sqliteHeadClaimableWhere mirrors PostgreSQL's legacy claim predicate on the
// durable schema: the run is the session head, the session is not external, no
// stop tombstone exists, and the run is pending or its last attempt's lease is
// null/expired.
const sqliteHeadClaimableWhere = `s.state_owner <> 'external'
	AND s.head_run_id = r.run_id
	AND NOT EXISTS (SELECT 1 FROM run_cancels c
	                WHERE c.tenant_id = r.tenant_id AND c.run_id = r.run_id)
	AND (r.status = 'pending'
	     OR (r.status = 'running' AND NOT EXISTS (
	         SELECT 1 FROM run_attempts a
	          WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
	            AND a.status IN ('running', 'canceling')
	            AND a.lease_until IS NOT NULL AND a.lease_until > ?3)))`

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

// --- claim ----------------------------------------------------------------

// sqliteRunCandidate is one tenant file's oldest claimable head run. It is a
// hint; claimCandidate re-verifies the predicate inside the write transaction.
type sqliteRunCandidate struct {
	tenantID  uuid.UUID
	sessionID uuid.UUID
	updatedAt int64
}

// claimRun preserves PostgreSQL's global fairness by ordering every tenant
// file's oldest claimable head row by (updated_at, tenant_id, session_id) and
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
		// The same `now` is used for every file so attempt lease expiry is
		// evaluated at one instant, matching a single PostgreSQL statement's now().
		err = db.QueryRow(ctx,
			`SELECT r.session_id, r.updated_at
			   FROM runs r
			   JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
			  WHERE r.tenant_id = ?1
			    AND (`+sqliteHeadClaimableWhere+`)
			  ORDER BY r.updated_at ASC, r.session_id ASC
			  LIMIT 1`,
			tenantID.String(), 0, now).Scan(&rawSession, &updatedAt)
		release()
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row, err := uuid.Parse(rawSession)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, sqliteRunCandidate{
			tenantID: tenantID, sessionID: row, updatedAt: updatedAt,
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

// claimCandidate claims one head row in its tenant file. The SELECT and UPDATE
// share one BEGIN IMMEDIATE transaction, so the row cannot change between the
// authoritative predicate re-check and the update. The new attempt gets the
// next monotonic lease_epoch for the Run.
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

		var (
			runIDStr       string
			previousStatus string
		)
		err = tx.QueryRow(ctx,
			`SELECT r.run_id, r.status FROM runs r
			   JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
			  WHERE r.tenant_id = ?1 AND r.session_id = ?2
			    AND (`+sqliteHeadClaimableWhere+`)`,
			candidate.tenantID.String(), candidate.sessionID.String(), now).
			Scan(&runIDStr, &previousStatus)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		nowMicros := microsNow()
		leaseUntil := nowMicros + leaseMicros(lease)
		if _, err := tx.Exec(ctx,
			`UPDATE run_attempts SET status = 'abandoned', outcome = 'abandoned',
			        lease_until = NULL, ended_at = ?3
			  WHERE tenant_id = ?1 AND run_id = ?2 AND status IN ('running', 'canceling')`,
			candidate.tenantID.String(), runIDStr, nowMicros); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx,
			`UPDATE runs
			    SET status = 'running', attempt_count = attempt_count + 1, updated_at = ?3
			  WHERE tenant_id = ?1 AND run_id = ?2
			    AND status IN ('pending', 'running')`,
			candidate.tenantID.String(), runIDStr, nowMicros)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return nil
		}
		var nextEpoch int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(MAX(lease_epoch), 0) + 1 FROM run_attempts
			  WHERE tenant_id = ?1 AND run_id = ?2`,
			candidate.tenantID.String(), runIDStr).Scan(&nextEpoch); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO run_attempts (tenant_id, attempt_id, run_id, owner, lease_epoch,
			        status, lease_until, started_at)
			 VALUES (?1, ?2, ?3, 'legacy', ?4, 'running', ?5, ?6)`,
			candidate.tenantID.String(), uuid.New().String(), runIDStr, nextEpoch,
			leaseUntil, nowMicros); err != nil {
			return err
		}
		var (
			status   string
			attempts int
			cursor   int64
			lastErr  string
		)
		if err := tx.QueryRow(ctx,
			`SELECT status, attempt_count, cursor_seq, COALESCE(last_error, '') FROM runs
			  WHERE tenant_id = ?1 AND run_id = ?2`,
			candidate.tenantID.String(), runIDStr).Scan(&status, &attempts, &cursor, &lastErr); err != nil {
			return err
		}
		until := microTime(leaseUntil)
		run = Run{
			TenantID: candidate.tenantID, SessionID: candidate.sessionID, Status: status,
			LeaseUntil: &until, Attempts: attempts, CursorSeq: cursor,
			LastError: lastErr, Reclaimed: previousStatus == RunRunning,
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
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

// --- queue depth ----------------------------------------------------------

// countPendingRuns is the explicit cross-tenant operator read: PostgreSQL has
// one runs table, SQLite has one file per tenant, so the count is the sum of
// each initialized tenant file's pending head rows.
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
			`SELECT count(*) FROM runs r
			   JOIN sessions s ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
			  WHERE r.tenant_id = ?1 AND s.head_run_id = r.run_id AND r.status = 'pending'`,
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

// listSupervisorRuns merges per-tile pages into the global
// (updated_at, tenant_id, session_id) order. Each file is read with the same
// head-run predicate and a LIMIT, so the global top N is contained in the union
// of the per-file top N pages; the merge then sorts and truncates. A cursor
// filters every file before the merge, which keeps the keyset property global.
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
		q := `SELECT r.tenant_id, r.session_id, r.status, r.attempt_count, r.cursor_seq,
		             COALESCE(r.last_error, ''), r.updated_at,
		             (SELECT a.lease_until FROM run_attempts a
		               WHERE a.tenant_id = r.tenant_id AND a.run_id = r.run_id
		                 AND a.status IN ('running', 'canceling')
		               ORDER BY a.lease_epoch DESC, a.attempt_id DESC LIMIT 1)
		        FROM runs r
		       WHERE r.tenant_id = ?1
		         AND (r.status IN ('pending', 'running')
		              OR (r.status = 'failed' AND r.updated_at >= ?2))`
		args := []any{tenantID.String(), failedCutoff}
		if after != nil {
			q += ` AND (r.updated_at > ?3
			            OR (r.updated_at = ?3
			                AND (r.tenant_id > ?4
			                     OR (r.tenant_id = ?4 AND r.session_id > ?5))))`
			args = append(args, after.UpdatedAt.UnixMicro(), after.TenantID.String(), after.SessionID.String())
		}
		args = append(args, limit)
		q += fmt.Sprintf(` ORDER BY r.updated_at ASC, r.tenant_id, r.session_id LIMIT ?%d`, len(args))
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
			if err := rows.Scan(&rawTenant, &rawSession, &run.Status, &run.Attempts,
				&run.CursorSeq, &run.LastError, &updatedAt, &leaseUntilMicros); err != nil {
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
