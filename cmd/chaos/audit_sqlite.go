//go:build !windows

// SQLite audit reader for the chaos harness.
//
// The runtime kernel binds only github.com/liustack/sqlite, so the harness
// reads the durable audit facts from the SQLite files the runtime wrote:
// the control file carries runtime_instances and handoffs (control schema v2),
// while sessions/runs live in the per-tenant file under <control>.tenants/
// <tenant-id>.db. Timestamps are Unix microseconds (INTEGER) in SQLite; the
// PostgreSQL queries used to_timestamp()/time.Time scans, so the SQLite reader
// converts them explicitly.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/liustack/sqlite"

	"github.com/jixoai/keel/internal/handoff"
)

type sqliteAudit struct {
	controlPath string
	tenantDir   string
	control     *sql.DB
}

func sqlitePathFromDSN(dsn string) (string, error) {
	trimmed := strings.TrimSpace(dsn)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		return "", fmt.Errorf("refusing PostgreSQL DSN: the kernel binds only github.com/liustack/sqlite and cmd/runtime rejects postgres; pass a sqlite:<path> DSN")
	}
	if !strings.HasPrefix(lower, "sqlite:") {
		return "", fmt.Errorf("sqlite audit: want a sqlite:<path> DSN (got %q)", dsn)
	}
	raw := strings.TrimSpace(trimmed[len("sqlite:"):])
	switch {
	case strings.HasPrefix(raw, "///"):
		raw = raw[2:]
	case strings.HasPrefix(raw, "//"):
		raw = strings.TrimPrefix(raw, "//")
	}
	return raw, nil
}

func openSQLiteAudit(ctx context.Context, dsn string) (*sqliteAudit, error) {
	controlPath, err := sqlitePathFromDSN(dsn)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", controlPath)
	if err != nil {
		return nil, fmt.Errorf("open control database: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping control database: %w", err)
	}
	// The store resolves the tenant directory to an absolute path
	// (<control>.tenants); resolve here too so a relative DSN still finds the
	// tenant files.
	absControl, err := filepath.Abs(controlPath)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("resolve control path: %w", err)
	}
	return &sqliteAudit{
		controlPath: controlPath,
		tenantDir:   absControl + ".tenants",
		control:     db,
	}, nil
}

func (a *sqliteAudit) Close() {
	if a != nil && a.control != nil {
		_ = a.control.Close()
	}
}

func (a *sqliteAudit) tenantDB(tenant string) (*sql.DB, error) {
	path := filepath.Join(a.tenantDir, tenant+".db")
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("tenant file %s: %w", path, err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	return db, nil
}

func microsToTime(v sql.NullInt64) time.Time {
	if !v.Valid || v.Int64 == 0 {
		return time.Time{}
	}
	return time.UnixMicro(v.Int64).UTC()
}

func (a *sqliteAudit) sessionLeases(ctx context.Context, sessions []*sessionState) (map[string]int64, map[string]string, error) {
	epochs := make(map[string]int64, len(sessions))
	owners := make(map[string]string, len(sessions))
	byTenant := map[string][]*sessionState{}
	for _, s := range sessions {
		byTenant[s.tenant] = append(byTenant[s.tenant], s)
	}
	for tenant, list := range byTenant {
		db, err := a.tenantDB(tenant)
		if err != nil {
			return nil, nil, err
		}
		for _, s := range list {
			var owner sql.NullString
			var epoch int64
			err := db.QueryRowContext(ctx,
				`SELECT owner, owner_epoch FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
				s.tenant, s.session).Scan(&owner, &epoch)
			if err != nil {
				_ = db.Close()
				return nil, nil, fmt.Errorf("session %s: %w", shortID(s.session), err)
			}
			epochs[s.session] = epoch
			owners[s.session] = owner.String
		}
		_ = db.Close()
	}
	return epochs, owners, nil
}

func (a *sqliteAudit) runtimeAudit(ctx context.Context, runtimeID string) (runtimeAudit, error) {
	var a0 runtimeAudit
	var drainMode sql.NullString
	var drainAt, stoppedAt, readyAt sql.NullInt64
	err := a.control.QueryRowContext(ctx,
		`SELECT status, COALESCE(drain_mode, ''),
		        drain_started_at, stopped_at, ready_at
		 FROM runtime_instances WHERE runtime_id = ?1`, runtimeID).
		Scan(&a0.Status, &drainMode, &drainAt, &stoppedAt, &readyAt)
	if err != nil {
		return runtimeAudit{}, err
	}
	a0.DrainMode = drainMode.String
	a0.HasDrain = drainAt.Valid
	a0.DrainAt = microsToTime(drainAt)
	a0.HasStopped = stoppedAt.Valid
	a0.StoppedAt = microsToTime(stoppedAt)
	a0.HasReady = readyAt.Valid
	a0.ReadyAt = microsToTime(readyAt)
	return a0, nil
}

func (a *sqliteAudit) drainAudit(ctx context.Context, runtimeID string) (drainAudit, bool, error) {
	var a0 drainAudit
	var finishedAt sql.NullInt64
	err := a.control.QueryRowContext(ctx,
		`SELECT status, finished_at
		 FROM handoffs
		 WHERE from_runtime = ?1 AND session_id IS NULL AND mode = ?2
		 ORDER BY started_at DESC LIMIT 1`, runtimeID, string(handoff.ModeHandoff)).
		Scan(&a0.Status, &finishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return drainAudit{}, false, nil
	}
	if err != nil {
		return drainAudit{}, false, err
	}
	a0.Finished = finishedAt.Valid
	a0.FinishedAt = microsToTime(finishedAt)
	return a0, true, nil
}

func (a *sqliteAudit) adoptionCount(ctx context.Context, runtimeID string, since time.Time) (int, error) {
	if runtimeID == "" {
		return 0, nil
	}
	var n int
	err := a.control.QueryRowContext(ctx,
		`SELECT count(*) FROM handoffs
		 WHERE to_runtime = ?1 AND session_id IS NOT NULL
		   AND to_epoch > from_epoch AND started_at >= ?2`,
		runtimeID, since.UTC().UnixMicro()).Scan(&n)
	return n, err
}

func (a *sqliteAudit) runReadState(ctx context.Context, tenant, session string) (int64, bool, error) {
	db, err := a.tenantDB(tenant)
	if err != nil {
		return 0, false, err
	}
	defer db.Close()
	var watermark int64
	var pending int64
	err = db.QueryRowContext(ctx,
		`SELECT read_watermark, pending_input FROM runs
		 WHERE tenant_id = ?1 AND session_id = ?2 ORDER BY updated_at DESC LIMIT 1`,
		tenant, session).Scan(&watermark, &pending)
	if err != nil {
		return 0, false, err
	}
	return watermark, pending != 0, nil
}
