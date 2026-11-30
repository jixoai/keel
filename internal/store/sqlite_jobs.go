//go:build sqlite

package store

// SQLite implementation of the durable bash-job facts (keel.shell's
// timeout-to-background jobs). The rows live in the tenant file (schema v12)
// beside the session they belong to; there is no shared control table for
// tenant data. Every statement carries tenant_id and runs through the tenant
// boundary (BEGIN IMMEDIATE for writes, a WAL read for reads), so a job row can
// never cross a tenant and a limit check is serialized by the file's writer
// lock instead of PostgreSQL's advisory lock.
//
// Operator scans (converge with a nil tenant) walk the initialized tenant
// catalog exactly like the other global SQLite sweeps; each per-file statement
// still filters tenant_id.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteBashJobColumns is the tenant-file projection. Nullable columns are
// scanned through sql.Null* values; UUIDs stay TEXT and times INTEGER
// microseconds.
const sqliteBashJobColumns = `tenant_id, job_id, session_id, group_key, command, cwd,
	status, exit_code, stdout_blob_id, stderr_blob_id,
	stdout_bytes, stderr_bytes, stdout_head, stdout_tail, stderr_head, stderr_tail,
	output_truncated, reason, created_at, started_at, finished_at`

func scanSQLiteBashJob(row interface{ Scan(...any) error }) (BashJob, error) {
	var (
		job         BashJob
		tenantText  string
		jobText     string
		sessionText sql.NullString
		exitCode    sql.NullInt64
		stdoutText  sql.NullString
		stderrText  sql.NullString
		truncated   int64
		createdAt   int64
		startedAt   int64
		finishedAt  sql.NullInt64
	)
	if err := row.Scan(
		&tenantText, &jobText, &sessionText, &job.GroupKey, &job.Command, &job.Cwd,
		&job.Status, &exitCode, &stdoutText, &stderrText,
		&job.StdoutBytes, &job.StderrBytes, &job.StdoutHead, &job.StdoutTail, &job.StderrHead, &job.StderrTail,
		&truncated, &job.Reason, &createdAt, &startedAt, &finishedAt,
	); err != nil {
		return BashJob{}, err
	}
	tenantID, err := uuid.Parse(tenantText)
	if err != nil {
		return BashJob{}, fmt.Errorf("store: parse bash job tenant id: %w", err)
	}
	jobID, err := uuid.Parse(jobText)
	if err != nil {
		return BashJob{}, fmt.Errorf("store: parse bash job id: %w", err)
	}
	job.TenantID = tenantID
	job.JobID = jobID
	if sessionText.Valid && sessionText.String != "" {
		parsed, err := uuid.Parse(sessionText.String)
		if err != nil {
			return BashJob{}, fmt.Errorf("store: parse bash job session id: %w", err)
		}
		job.SessionID = &parsed
	}
	if exitCode.Valid {
		value := int(exitCode.Int64)
		job.ExitCode = &value
	}
	if stdoutText.Valid && stdoutText.String != "" {
		parsed, err := uuid.Parse(stdoutText.String)
		if err != nil {
			return BashJob{}, fmt.Errorf("store: parse bash job stdout blob id: %w", err)
		}
		job.StdoutBlobID = &parsed
	}
	if stderrText.Valid && stderrText.String != "" {
		parsed, err := uuid.Parse(stderrText.String)
		if err != nil {
			return BashJob{}, fmt.Errorf("store: parse bash job stderr blob id: %w", err)
		}
		job.StderrBlobID = &parsed
	}
	job.OutputTruncated = truncated != 0
	job.CreatedAt = microTime(createdAt)
	job.StartedAt = microTime(startedAt)
	if finishedAt.Valid {
		value := microTime(finishedAt.Int64)
		job.FinishedAt = &value
	}
	return job, nil
}

func nullableUUIDText(id *uuid.UUID) any {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	return id.String()
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

// createBashJob reserves a running job. The limit checks and the insert run in
// one BEGIN IMMEDIATE transaction, so two concurrent starts serialize on the
// tenant file's writer lock exactly like PostgreSQL's advisory lock.
func (b *sqliteBackend) createBashJob(ctx context.Context, job BashJob, maxGlobal, maxGroup int) error {
	if job.JobID == uuid.Nil {
		return errors.New("store: bash job needs an id")
	}
	if job.Status == "" {
		job.Status = BashJobRunning
	}
	now := microsNow()
	createdAt := job.CreatedAt
	if createdAt.IsZero() {
		createdAt = microTime(now)
	}
	startedAt := job.StartedAt
	if startedAt.IsZero() {
		startedAt = createdAt
	}
	if err := b.tenantScoped(ctx, job.TenantID, func(tx TenantTx) error {
		if maxGlobal > 0 {
			var running int
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM bash_jobs WHERE tenant_id = $1 AND status = 'running'`,
				job.TenantID.String()).Scan(&running); err != nil {
				return err
			}
			if running >= maxGlobal {
				return ErrBashJobLimit
			}
		}
		if maxGroup > 0 && job.GroupKey != "" {
			var running int
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM bash_jobs
				  WHERE tenant_id = $1 AND group_key = $2 AND status = 'running'`,
				job.TenantID.String(), job.GroupKey).Scan(&running); err != nil {
				return err
			}
			if running >= maxGroup {
				return ErrBashJobLimit
			}
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO bash_jobs (tenant_id, job_id, session_id, group_key, command, cwd, status,
			                       exit_code, stdout_blob_id, stderr_blob_id, stdout_bytes, stderr_bytes,
			                       stdout_head, stdout_tail, stderr_head, stderr_tail, output_truncated, reason,
			                       created_at, started_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
			job.TenantID.String(), job.JobID.String(), nullableUUIDText(job.SessionID), job.GroupKey,
			job.Command, job.Cwd, job.Status, nullableInt(job.ExitCode),
			nullableUUIDText(job.StdoutBlobID), nullableUUIDText(job.StderrBlobID),
			job.StdoutBytes, job.StderrBytes, job.StdoutHead, job.StdoutTail, job.StderrHead, job.StderrTail,
			boolInt(job.OutputTruncated), job.Reason, createdAt.UnixMicro(), startedAt.UnixMicro())
		return err
	}); err != nil {
		if tenantRouteAbsent(err) {
			return ErrNoTenant
		}
		return err
	}
	return nil
}

func (b *sqliteBackend) finishBashJob(ctx context.Context, tenantID, jobID uuid.UUID, finish BashJobFinish) (bool, error) {
	if finish.Status == BashJobRunning || finish.Status == "" {
		return false, errors.New("store: finish bash job needs a terminal status")
	}
	var affected int64
	err := b.tenantScoped(ctx, tenantID, func(tx TenantTx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE bash_jobs
			    SET status = $3, exit_code = $4, stdout_blob_id = $5, stderr_blob_id = $6,
			        stdout_bytes = $7, stderr_bytes = $8, stdout_head = $9, stdout_tail = $10,
			        stderr_head = $11, stderr_tail = $12, output_truncated = $13, reason = $14,
			        finished_at = $15
			  WHERE tenant_id = $1 AND job_id = $2 AND status = 'running'`,
			tenantID.String(), jobID.String(), finish.Status, nullableInt(finish.ExitCode),
			nullableUUIDText(finish.StdoutBlobID), nullableUUIDText(finish.StderrBlobID),
			finish.StdoutBytes, finish.StderrBytes, finish.StdoutHead, finish.StdoutTail,
			finish.StderrHead, finish.StderrTail, boolInt(finish.OutputTruncated), finish.Reason, microsNow())
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return false, nil
		}
		return false, err
	}
	return affected == 1, nil
}

func (b *sqliteBackend) updateBashJobProgress(ctx context.Context, tenantID, jobID uuid.UUID, stdoutHead, stdoutTail, stderrHead, stderrTail string, stdoutBytes, stderrBytes int64, truncated bool) (bool, error) {
	var affected int64
	err := b.tenantScoped(ctx, tenantID, func(tx TenantTx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE bash_jobs
			    SET stdout_head = $3, stdout_tail = $4, stderr_head = $5, stderr_tail = $6,
			        stdout_bytes = $7, stderr_bytes = $8, output_truncated = $9
			  WHERE tenant_id = $1 AND job_id = $2 AND status = 'running'`,
			tenantID.String(), jobID.String(), stdoutHead, stdoutTail, stderrHead, stderrTail,
			stdoutBytes, stderrBytes, boolInt(truncated))
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return false, nil
		}
		return false, err
	}
	return affected == 1, nil
}

func (b *sqliteBackend) getBashJob(ctx context.Context, tenantID, jobID uuid.UUID) (BashJob, error) {
	var (
		job   BashJob
		found bool
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		row, err := scanSQLiteBashJob(q.QueryRow(ctx,
			`SELECT `+sqliteBashJobColumns+` FROM bash_jobs WHERE tenant_id = $1 AND job_id = $2`,
			tenantID.String(), jobID.String()))
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		job = row
		found = true
		return nil
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return BashJob{}, ErrNoBashJob
		}
		return BashJob{}, err
	}
	if !found {
		return BashJob{}, ErrNoBashJob
	}
	return job, nil
}

func (b *sqliteBackend) listBashJobs(ctx context.Context, tenantID uuid.UUID, status string, limit int) ([]BashJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	query := `SELECT ` + sqliteBashJobColumns + ` FROM bash_jobs WHERE tenant_id = $1`
	args := []any{tenantID.String()}
	if status != "" {
		query += ` AND status = $2`
		args = append(args, status)
	}
	query += fmt.Sprintf(` ORDER BY CASE WHEN status = 'running' THEN 0 ELSE 1 END, created_at DESC LIMIT %d`, limit)
	var out []BashJob
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			job, err := scanSQLiteBashJob(rows)
			if err != nil {
				return err
			}
			out = append(out, job)
		}
		return rows.Err()
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) runningBashJobsBySession(ctx context.Context, tenantID, sessionID uuid.UUID) ([]BashJob, error) {
	var out []BashJob
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+sqliteBashJobColumns+`
			   FROM bash_jobs
			  WHERE tenant_id = $1 AND session_id = $2 AND status = 'running'
			  ORDER BY created_at`,
			tenantID.String(), sessionID.String())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			job, err := scanSQLiteBashJob(rows)
			if err != nil {
				return err
			}
			out = append(out, job)
		}
		return rows.Err()
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

// convergeRunningBashJobs marks running jobs terminal. A nil tenant converges
// every initialized tenant file; a named tenant converges exactly that file.
// The rows are returned as they were converged.
func (b *sqliteBackend) convergeRunningBashJobs(ctx context.Context, tenantID *uuid.UUID, status, reason string) ([]BashJob, error) {
	if status == "" || status == BashJobRunning {
		return nil, errors.New("store: converge needs a terminal status")
	}
	if tenantID != nil {
		return b.convergeTenantBashJobs(ctx, *tenantID, status, reason)
	}
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return nil, err
	}
	var out []BashJob
	for _, id := range tenants {
		converged, err := b.convergeTenantBashJobs(ctx, id, status, reason)
		if err != nil {
			return nil, err
		}
		out = append(out, converged...)
	}
	return out, nil
}

func (b *sqliteBackend) convergeTenantBashJobs(ctx context.Context, tenantID uuid.UUID, status, reason string) ([]BashJob, error) {
	var out []BashJob
	err := b.tenantScoped(ctx, tenantID, func(tx TenantTx) error {
		rows, err := tx.Query(ctx,
			`UPDATE bash_jobs
			    SET status = $2, reason = $3, finished_at = $4
			  WHERE tenant_id = $1 AND status = 'running'
			  RETURNING `+sqliteBashJobColumns,
			tenantID.String(), status, reason, microsNow())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			job, err := scanSQLiteBashJob(rows)
			if err != nil {
				return err
			}
			out = append(out, job)
		}
		return rows.Err()
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

func (b *sqliteBackend) sessionActive(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
	var active bool
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var found int64
		if err := q.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions
			                 WHERE tenant_id = $1 AND session_id = $2 AND archived_at IS NULL)`,
			tenantID.String(), sessionID.String()).Scan(&found); err != nil {
			return err
		}
		active = found != 0
		return nil
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return false, nil
		}
		return false, err
	}
	return active, nil
}

// sessionOwner is the edge's pre-commit class check over the tenant file.
func (b *sqliteBackend) sessionOwner(ctx context.Context, tenantID, sessionID uuid.UUID) (string, bool, error) {
	var (
		owner string
		found bool
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rowErr := q.QueryRow(ctx,
			`SELECT COALESCE(state_owner, 'keel') FROM sessions
			  WHERE tenant_id = $1 AND session_id = $2`,
			tenantID.String(), sessionID.String()).Scan(&owner)
		if errors.Is(rowErr, storage.ErrNotFound) {
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		found = true
		return nil
	})
	if err != nil {
		if tenantRouteAbsent(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("store: session owner: %w", err)
	}
	return owner, found, nil
}

// tenantRouteAbsent reports a tenant that cannot be routed to a file (nil
// scope or an uncatalogued tenant). A bash job under it cannot exist, so the
// reads answer exactly like a missing row instead of leaking the routing error.
func tenantRouteAbsent(err error) bool {
	return errors.Is(err, ErrNoTenantScope) || errors.Is(err, ErrNoTenant)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
