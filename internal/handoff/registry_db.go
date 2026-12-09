// DBRegistry: the durable handoff audit (runtime_instances + handoffs) over
// the storage contract.
//
// PostgreSQL keeps the embedded schema and the SET LOCAL / advisory-lock
// migration discipline; SQLite relies on the adapter-owned control schema
// (version 2) and never runs PostgreSQL DDL here. In both cases the registry
// owns only control-level tables: runtime_instances and handoffs are not
// tenant-file tables, so no registry statement opens a tenant database.
package handoff

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

//go:embed schema/*.sql
var handoffSchemaFS embed.FS

// Dialect names the storage dialect a registry runs on. It mirrors the store
// package's backend vocabulary without importing store: store's test files
// import handoff, so a production import here would make that test graph
// cyclic.
type Dialect string

const (
	// DialectPostgres is the pgadapter control database.
	DialectPostgres Dialect = "postgres"
	// DialectSQLite is the sqliteadapter control database. Its schema is
	// adapter-owned; the registry never runs PostgreSQL SQL on it.
	DialectSQLite Dialect = "sqlite"
)

// DBRegistry is the durable Registry over a control-database contract handle.
type DBRegistry struct {
	db      storage.DB
	dialect Dialect
}

var _ Registry = (*DBRegistry)(nil)

// NewRegistry builds the registry over db, the control database. It must be
// handed the control handle (Store.ControlDB), never a tenant-file handle.
//
// migrate applies the registry's additive PostgreSQL schema (the same
// advisory-locked DDL as before). SQLite skips it: the adapter-owned control
// schema version 2 already carries runtime_instances and handoffs, and running
// the embedded PostgreSQL statements there would be PostgreSQL SQL on SQLite.
func NewRegistry(ctx context.Context, db storage.DB, dialect Dialect, migrate bool) (*DBRegistry, error) {
	if db == nil {
		return nil, errors.New("handoff: registry database is required")
	}
	switch dialect {
	case DialectPostgres, DialectSQLite:
	default:
		return nil, fmt.Errorf("handoff: unknown registry dialect %q", dialect)
	}
	if dialect == DialectSQLite {
		// One SQL text serves both dialects; the SQLite handle normalizes the
		// PostgreSQL $N markers to SQLite's portable ?N form, keeping the index
		// and the argument order unchanged.
		db = storage.RebindSQLite(db)
	}
	r := &DBRegistry{db: db, dialect: dialect}
	if migrate {
		if err := r.Migrate(ctx); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Migrate applies every file in schema/ in lexical order on PostgreSQL,
// retrying transient deadlock/serialization/lock failures. On SQLite it is a
// no-op: the adapter owns the control schema.
func (r *DBRegistry) Migrate(ctx context.Context) error {
	if r.dialect == DialectSQLite {
		return nil
	}
	entries, err := fs.ReadDir(handoffSchemaFS, "schema")
	if err != nil {
		return fmt.Errorf("handoff: read migrations: %w", err)
	}
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		if err := r.migrateOnce(ctx, entries); err != nil {
			lastErr = err
			// The adapter normalizes 40P01/40001/55P03 to storage.ErrTransient;
			// callers never inspect driver codes.
			if !errors.Is(err, storage.ErrTransient) {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(50+attempt*75) * time.Millisecond):
			}
			continue
		}
		return nil
	}
	return lastErr
}

// migrateSessionSettings is the same SET LOCAL discipline store and kernel use:
// the timeout-free session belongs to the migration transaction only, and a
// lock wait is bounded by lock_timeout instead of the 5s statement timeout.
const migrateSessionSettings = "SET LOCAL statement_timeout = 0; SET LOCAL lock_timeout = '30s'"

func (r *DBRegistry) migrateOnce(ctx context.Context, entries []fs.DirEntry) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("handoff: migrate begin: %w", err)
	}
	defer tx.Rollback(ctx)
	// Same discipline as store/kernel migrations: DDL cost is bounded by the
	// data, not by the request-path statement timeout. SET LOCAL keeps the
	// timeout-free session inside this transaction; lock_timeout bounds a lock
	// wait and the adapter maps 55P03 to storage.ErrTransient, so a busy
	// database backs off instead of failing boot.
	if _, err := tx.Exec(ctx, migrateSessionSettings); err != nil {
		return fmt.Errorf("handoff: migrate settings: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(714322)"); err != nil {
		return fmt.Errorf("handoff: migrate lock: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ddl, err := handoffSchemaFS.ReadFile("schema/" + entry.Name())
		if err != nil {
			return fmt.Errorf("handoff: read %s: %w", entry.Name(), err)
		}
		if _, err := tx.Exec(ctx, string(ddl)); err != nil {
			return fmt.Errorf("handoff: migrate %s: %w", entry.Name(), err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("handoff: migrate commit: %w", err)
	}
	return nil
}

// runtimeColumns is the one column list SaveRuntime/Runtime/Runtimes share.
const runtimeColumns = `runtime_id, loadout_id, loadout_revision, status, drain_mode, drain_deadline,
	        in_flight_runs, started_at, ready_at, drain_started_at, stopped_at, reason`

// handoffColumns is the one column list SaveHandoff/Handoff/ListHandoffs share.
const handoffColumns = `handoff_id, tenant_id, session_id, mode, from_runtime, to_runtime,
	        from_epoch, to_epoch, loadout_id, loadout_revision, status,
	        in_flight_runs, started_at, finished_at, detail`

// SaveRuntime upserts one runtime row.
func (r *DBRegistry) SaveRuntime(ctx context.Context, rec RuntimeRecord) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO runtime_instances (runtime_id, loadout_id, loadout_revision, status,
		                                drain_mode, drain_deadline, in_flight_runs,
		                                started_at, ready_at, drain_started_at, stopped_at, reason)
		 VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7,
		         $8, $9, $10, $11, NULLIF($12, ''))
		 ON CONFLICT (runtime_id) DO UPDATE SET
		     loadout_id = EXCLUDED.loadout_id,
		     loadout_revision = EXCLUDED.loadout_revision,
		     status = EXCLUDED.status,
		     drain_mode = EXCLUDED.drain_mode,
		     drain_deadline = EXCLUDED.drain_deadline,
		     in_flight_runs = EXCLUDED.in_flight_runs,
		     ready_at = COALESCE(runtime_instances.ready_at, EXCLUDED.ready_at),
		     drain_started_at = COALESCE(EXCLUDED.drain_started_at, runtime_instances.drain_started_at),
		     stopped_at = COALESCE(EXCLUDED.stopped_at, runtime_instances.stopped_at),
		     reason = EXCLUDED.reason`,
		rec.RuntimeID, rec.LoadoutID, rec.Revision, rec.Status, string(rec.Mode),
		r.nullableTime(rec.Deadline), rec.InFlight, r.nullableTime(rec.StartedAt),
		r.nullableTime(rec.ReadyAt), r.nullableTime(rec.DrainAt), r.nullableTime(rec.StoppedAt),
		rec.Reason)
	if err != nil {
		return fmt.Errorf("handoff: save runtime: %w", err)
	}
	return nil
}

// Runtime reads one runtime row.
func (r *DBRegistry) Runtime(ctx context.Context, runtimeID string) (RuntimeRecord, error) {
	rec, err := r.scanRuntime(r.db.QueryRow(ctx,
		`SELECT `+runtimeColumns+` FROM runtime_instances WHERE runtime_id = $1`, runtimeID))
	if errors.Is(err, storage.ErrNotFound) {
		return RuntimeRecord{}, ErrUnknownRuntime
	}
	if err != nil {
		return RuntimeRecord{}, fmt.Errorf("handoff: read runtime: %w", err)
	}
	return rec, nil
}

// Runtimes lists runtime rows, newest first.
func (r *DBRegistry) Runtimes(ctx context.Context, limit int) ([]RuntimeRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.Query(ctx,
		`SELECT `+runtimeColumns+` FROM runtime_instances
		 ORDER BY started_at DESC, runtime_id LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("handoff: list runtimes: %w", err)
	}
	defer rows.Close()
	var out []RuntimeRecord
	for rows.Next() {
		rec, err := r.scanRuntime(rows)
		if err != nil {
			return nil, fmt.Errorf("handoff: scan runtime: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// SaveHandoff inserts one handoff row.
func (r *DBRegistry) SaveHandoff(ctx context.Context, rec HandoffRecord) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO handoffs (handoff_id, tenant_id, session_id, mode, from_runtime, to_runtime,
		                       from_epoch, to_epoch, loadout_id, loadout_revision, status,
		                       in_flight_runs, started_at, finished_at, detail)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		 ON CONFLICT (handoff_id) DO UPDATE SET
		     status = EXCLUDED.status,
		     in_flight_runs = EXCLUDED.in_flight_runs,
		     finished_at = EXCLUDED.finished_at,
		     detail = EXCLUDED.detail`,
		rec.ID, r.nullableID(rec.TenantID), r.nullableID(rec.SessionID), string(rec.Mode),
		rec.FromRuntime, rec.ToRuntime, rec.FromEpoch, rec.ToEpoch, rec.LoadoutID, rec.Revision,
		rec.Status, rec.InFlight, r.nullableTime(rec.StartedAt), r.nullableTime(rec.FinishedAt),
		rec.Detail)
	if err != nil {
		return fmt.Errorf("handoff: save handoff: %w", err)
	}
	return nil
}

// FinishHandoff closes a started handoff row.
func (r *DBRegistry) FinishHandoff(ctx context.Context, id, status string, inFlight int, detail string, at time.Time) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE handoffs SET status = $2, in_flight_runs = $3, detail = $4, finished_at = $5
		 WHERE handoff_id = $1`, id, status, inFlight, detail, r.timeValue(at))
	if err != nil {
		return fmt.Errorf("handoff: finish handoff: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownHandoff
	}
	return nil
}

// Handoff reads one row.
func (r *DBRegistry) Handoff(ctx context.Context, id string) (HandoffRecord, error) {
	rec, err := r.scanHandoff(r.db.QueryRow(ctx,
		`SELECT `+handoffColumns+` FROM handoffs WHERE handoff_id = $1`, id))
	if errors.Is(err, storage.ErrNotFound) {
		return HandoffRecord{}, ErrUnknownHandoff
	}
	if err != nil {
		return HandoffRecord{}, fmt.Errorf("handoff: read handoff: %w", err)
	}
	return rec, nil
}

// ListHandoffs lists rows matching the query, newest first.
func (r *DBRegistry) ListHandoffs(ctx context.Context, q HandoffQuery) ([]HandoffRecord, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	// PostgreSQL needs the ::uuid cast to type a possibly-NULL parameter;
	// SQLite stores UUIDs as TEXT and rejects the cast, so the filter text is
	// the only dialect-specific SQL here.
	filter := ` WHERE ($1::uuid IS NULL OR tenant_id = $1)
		   AND ($2::uuid IS NULL OR session_id = $2)`
	if r.dialect == DialectSQLite {
		filter = ` WHERE ($1 IS NULL OR tenant_id = $1)
		   AND ($2 IS NULL OR session_id = $2)`
	}
	rows, err := r.db.Query(ctx,
		`SELECT `+handoffColumns+` FROM handoffs`+filter+`
		   AND ($3 = '' OR from_runtime = $3)
		   AND ($4 = '' OR to_runtime = $4)
		 ORDER BY started_at DESC, handoff_id LIMIT $5`,
		r.nullableID(q.TenantID), r.nullableID(q.SessionID), q.FromRuntime, q.ToRuntime, limit)
	if err != nil {
		return nil, fmt.Errorf("handoff: list handoffs: %w", err)
	}
	defer rows.Close()
	var out []HandoffRecord
	for rows.Next() {
		rec, err := r.scanHandoff(rows)
		if err != nil {
			return nil, fmt.Errorf("handoff: scan handoff: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *DBRegistry) scanRuntime(row storage.Row) (RuntimeRecord, error) {
	if r.dialect == DialectSQLite {
		return scanRuntimeSQLite(row)
	}
	return scanRuntimePostgres(row)
}

func scanRuntimePostgres(row storage.Row) (RuntimeRecord, error) {
	var (
		rec      RuntimeRecord
		mode     *string
		deadline *time.Time
		readyAt  *time.Time
		drainAt  *time.Time
		stopAt   *time.Time
		reason   *string
	)
	if err := row.Scan(&rec.RuntimeID, &rec.LoadoutID, &rec.Revision, &rec.Status, &mode, &deadline,
		&rec.InFlight, &rec.StartedAt, &readyAt, &drainAt, &stopAt, &reason); err != nil {
		return RuntimeRecord{}, err
	}
	fillRuntime(&rec, mode, deadline, readyAt, drainAt, stopAt, reason)
	return rec, nil
}

// scanRuntimeSQLite reads the INTEGER Unix-microsecond columns explicitly: the
// control schema declares them INTEGER, so the driver does not convert them
// into time.Time.
func scanRuntimeSQLite(row storage.Row) (RuntimeRecord, error) {
	var (
		rec      RuntimeRecord
		mode     sql.NullString
		reason   sql.NullString
		deadline sql.NullInt64
		readyAt  sql.NullInt64
		drainAt  sql.NullInt64
		stopAt   sql.NullInt64
		started  int64
	)
	if err := row.Scan(&rec.RuntimeID, &rec.LoadoutID, &rec.Revision, &rec.Status, &mode, &deadline,
		&rec.InFlight, &started, &readyAt, &drainAt, &stopAt, &reason); err != nil {
		return RuntimeRecord{}, err
	}
	rec.StartedAt = microTime(started)
	fillRuntime(&rec, nullStringPtr(mode), nullTimePtr(deadline), nullTimePtr(readyAt),
		nullTimePtr(drainAt), nullTimePtr(stopAt), nullStringPtr(reason))
	return rec, nil
}

func fillRuntime(rec *RuntimeRecord, mode *string, deadline, readyAt, drainAt, stopAt *time.Time, reason *string) {
	if mode != nil {
		rec.Mode = Mode(*mode)
	}
	if deadline != nil {
		rec.Deadline = *deadline
	}
	if readyAt != nil {
		rec.ReadyAt = *readyAt
	}
	if drainAt != nil {
		rec.DrainAt = *drainAt
	}
	if stopAt != nil {
		rec.StoppedAt = *stopAt
	}
	if reason != nil {
		rec.Reason = *reason
	}
}

func (r *DBRegistry) scanHandoff(row storage.Row) (HandoffRecord, error) {
	if r.dialect == DialectSQLite {
		return scanHandoffSQLite(row)
	}
	return scanHandoffPostgres(row)
}

func scanHandoffPostgres(row storage.Row) (HandoffRecord, error) {
	var (
		rec      HandoffRecord
		mode     string
		tenant   *uuid.UUID
		session  *uuid.UUID
		finished *time.Time
	)
	if err := row.Scan(&rec.ID, &tenant, &session, &mode, &rec.FromRuntime, &rec.ToRuntime,
		&rec.FromEpoch, &rec.ToEpoch, &rec.LoadoutID, &rec.Revision, &rec.Status,
		&rec.InFlight, &rec.StartedAt, &finished, &rec.Detail); err != nil {
		return HandoffRecord{}, err
	}
	rec.Mode = Mode(mode)
	if tenant != nil {
		rec.TenantID = *tenant
	}
	if session != nil {
		rec.SessionID = *session
	}
	if finished != nil {
		rec.FinishedAt = *finished
	}
	return rec, nil
}

func scanHandoffSQLite(row storage.Row) (HandoffRecord, error) {
	var (
		rec      HandoffRecord
		mode     string
		tenant   sql.NullString
		session  sql.NullString
		started  int64
		finished sql.NullInt64
	)
	if err := row.Scan(&rec.ID, &tenant, &session, &mode, &rec.FromRuntime, &rec.ToRuntime,
		&rec.FromEpoch, &rec.ToEpoch, &rec.LoadoutID, &rec.Revision, &rec.Status,
		&rec.InFlight, &started, &finished, &rec.Detail); err != nil {
		return HandoffRecord{}, err
	}
	rec.Mode = Mode(mode)
	if tenant.Valid && tenant.String != "" {
		parsed, err := uuid.Parse(tenant.String)
		if err != nil {
			return HandoffRecord{}, err
		}
		rec.TenantID = parsed
	}
	if session.Valid && session.String != "" {
		parsed, err := uuid.Parse(session.String)
		if err != nil {
			return HandoffRecord{}, err
		}
		rec.SessionID = parsed
	}
	rec.StartedAt = microTime(started)
	if finished.Valid {
		rec.FinishedAt = microTime(finished.Int64)
	}
	return rec, nil
}

// timeValue binds a time for the selected dialect: PostgreSQL takes time.Time;
// SQLite binds the INTEGER Unix microseconds its control schema declares. It
// never turns a zero time into NULL (FinishHandoff writes what it is given).
func (r *DBRegistry) timeValue(t time.Time) any {
	if r.dialect == DialectSQLite {
		return t.UnixMicro()
	}
	return t
}

// nullableTime renders a zero time as NULL, so the columns keep their semantics
// ("never happened") instead of storing the zero timestamp.
func (r *DBRegistry) nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return r.timeValue(t)
}

// nullableID binds a zero UUID as NULL. PostgreSQL compares the uuid column
// against the typed value; SQLite stores UUIDs as canonical TEXT.
func (r *DBRegistry) nullableID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	if r.dialect == DialectSQLite {
		return id.String()
	}
	return id
}

func microTime(micros int64) time.Time { return time.UnixMicro(micros).UTC() }

func nullStringPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func nullTimePtr(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := microTime(v.Int64)
	return &t
}
