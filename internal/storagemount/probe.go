package storagemount

// Read-only mount probes. Both engines are checked without opening a keel
// store, migrating, or creating anything: a probe of an unbound mount must leave
// no trace on disk or in the database. A postgres probe serves external
// non-core mounts (board/superagent/plugins); postgres can never be the core
// mount (storageengine.ValidateMounts refuses it).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/storageengine"
)

// probeSQLite stats the control file and checks that its directory is usable.
// A missing control file is healthy-but-empty only for a mount that has never
// been opened; the probe reports that as a detail rather than creating it.
func probeSQLite(mount storageengine.MountSpec) (string, error) {
	path := strings.TrimSpace(mount.SQLite.Path)
	if path == "" {
		return "", fmt.Errorf("mount %q has no control path", mount.Name)
	}
	info, err := os.Stat(path)
	notExist := errors.Is(err, os.ErrNotExist)
	if err != nil && !notExist {
		return "", fmt.Errorf("control file %s: %w", path, err)
	}
	// The directory must exist and accept a create; that is the one thing a
	// future open needs. It is checked without writing a probe file: the mode
	// bits plus a directory stat answer the question on a readable filesystem.
	dir := filepath.Dir(path)
	dirInfo, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("control directory %s: %w", dir, err)
	}
	if !dirInfo.IsDir() {
		return "", fmt.Errorf("control directory %s is not a directory", dir)
	}
	if notExist {
		if !dirWritable(dirInfo) {
			return "", fmt.Errorf("control directory %s is not writable; a first open would fail", dir)
		}
		return "control file does not exist yet (a first open will create it)", nil
	}
	if info.IsDir() {
		return "", fmt.Errorf("control path %s is a directory, not a database file", path)
	}
	return fmt.Sprintf("control file present (%d bytes)", info.Size()), nil
}

// dirWritable reports whether the mode bits allow the owner to create a file.
// It is a cheap pre-flight; the authoritative check is the first open, and this
// probe deliberately does not create a temp file to test it.
func dirWritable(info os.FileInfo) bool {
	return info.Mode().Perm()&0o200 != 0
}

// probePostgres parses the DSN, opens a short-lived pool, pings, and closes it.
// It never runs DDL and never touches a schema, so probing an undeclared board
// mount cannot create anything.
func probePostgres(ctx context.Context, mount storageengine.MountSpec, dsn map[string]string) (string, error) {
	raw := strings.TrimSpace(dsn[mount.Name])
	if raw == "" {
		// A missing DSN is a configuration fact, not a database outage: report
		// it as unavailable without echoing a value.
		return "", fmt.Errorf("environment variable %s is not set", mount.Postgres.DSNEnv)
	}
	cfg, err := pgxpool.ParseConfig(postgresDSNWithSchema(raw, mount.Postgres.Schema))
	if err != nil {
		return "", fmt.Errorf("parse DSN for %s: %w", mount.Postgres.DSNEnv, err)
	}
	// Probe pools are deliberately tiny and short: this is a health check, not
	// a work load, and an unreachable server must time out quickly.
	cfg.MaxConns = 1
	cfg.MinConns = 0
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	pool, err := pgxpool.NewWithConfig(pingCtx, cfg)
	if err != nil {
		return "", fmt.Errorf("connect %s: %w", mount.Postgres.DSNEnv, err)
	}
	defer pool.Close()
	if err := pool.Ping(pingCtx); err != nil {
		return "", fmt.Errorf("ping %s: %w", mount.Postgres.DSNEnv, err)
	}
	schema := strings.TrimSpace(mount.Postgres.Schema)
	if schema == "" {
		schema = "public"
	}
	return "ping ok (core schema " + schema + ")", nil
}
