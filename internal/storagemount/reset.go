package storagemount

// `keel storage reset-core`: the one explicit, backed-up identity reset.
//
// The boot guard refuses to serve a core database whose deployment id disagrees
// with the anchor. That guard is what stops a mis-pointed core from being
// initialized as a new deployment, but it also means an operator who really did
// move or rename the core has no way forward. This procedure is that way, and it
// is deliberately the only one: an anchor is never rewritten silently.
//
// # What it does
//
//  1. Plan the core mount and its layout from the CURRENT config, refusing a
//     PostgreSQL core (Keel cannot file-backup an external database; the
//     operator takes a pg_dump and points a fresh DSN at a new deployment
//     instead).
//  2. Back up every core-mount SQLite database — control, board, superagent and
//     each tenant file — plus the anchor, before anything is opened for writing.
//     Each database is snapshotted with VACUUM INTO over a read-only handle, so
//     a running process holding the WAL cannot make the backup inconsistent. A
//     file that is not a SQLite database at all is copied verbatim (it has no
//     WAL); a real SQLite database that cannot be snapshotted aborts the reset
//     rather than copying a live WAL set. The method used per file is recorded
//     in <backup>/manifest.json.
//  3. Open the core store with StoreConfig (never through Open, which enforces
//     the anchor this command exists to replace) and run the registry migration.
//     The registry must already be initialized: bindings and revision are
//     preserved, never reset.
//  4. Mint a new random deployment_id and reconcile core_mount and core_identity
//     to the CURRENT configured mount and canonical location in one transaction.
//     This is what lets the command recover a renamed/moved core: the next boot
//     would otherwise still fail reconcileCoreMeta on the old values.
//  5. Rewrite the anchor with the new triple.
//
// No data is deleted and no binding changes: only the identity is re-minted.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storageregistry"
	"github.com/jixoai/keel/internal/store"
)

// resetSnapshotAvailable reports whether this binary can snapshot SQLite files
// (the -tags sqlite build registers the driver; see reset_sqlite.go). The
// default PostgreSQL artifact omits the driver on purpose (binary-size gate),
// so reset-core refuses with a typed error there instead of a "unknown driver".
var resetSnapshotAvailable bool

// resetSnapshot takes one consistent copy of a SQLite database. reset_sqlite.go
// installs it; a build without the driver keeps it nil.
var resetSnapshot func(ctx context.Context, src, dest string) error

// Reset errors. Each is an actionable refusal.
var (
	// ErrResetPostgresCore reports a reset against a PostgreSQL core mount. Keel
	// does not file-backup an external database; the operator takes a pg_dump and
	// then points a fresh DSN at a new deployment instead.
	ErrResetPostgresCore = errors.New("storagemount: reset-core supports only a SQLite core mount")
	// ErrResetBackupDir reports a missing, unusable or overlapping backup
	// directory.
	ErrResetBackupDir = errors.New("storagemount: invalid reset backup directory")
	// ErrResetUninitialized reports a core database whose binding registry was
	// never seeded. A reset preserves a matrix; there is none to preserve.
	ErrResetUninitialized = errors.New("storagemount: core registry is not initialized; start the deployment once before resetting")
	// ErrResetBackupFailed reports a database that could not be backed up
	// consistently. Nothing is modified when this is returned.
	ErrResetBackupFailed = errors.New("storagemount: consistent backup failed; nothing was reset")
	// ErrResetCoreMissing reports a configured core database file that does not
	// exist. A reset is not a way to create a core database: opening an absent
	// path would create an empty one under the existing anchor, which is exactly
	// the situation the boot guard refuses.
	ErrResetCoreMissing = errors.New("storagemount: core database does not exist")
)

// Backup methods recorded in the manifest.
const (
	// ResetBackupVacuumInto is a consistent SQLite snapshot.
	ResetBackupVacuumInto = "vacuum-into"
	// ResetBackupFileCopy is a verbatim copy of a file that is not a SQLite
	// database (it has no WAL to be inconsistent with).
	ResetBackupFileCopy = "file-copy"
	// ResetBackupAbsent marks a source that does not exist yet.
	ResetBackupAbsent = "absent"
)

// ResetCorePlan is what a reset would touch, computed from the current config
// without opening anything.
type ResetCorePlan struct {
	CoreMount  string
	Engine     storageengine.Kind
	Identity   string
	AnchorPath string
	// Sources are the core-mount files and directories the backup phase reads.
	// A directory entry is the tenant directory; its files are snapshotted
	// individually.
	Sources []ResetSource

	layout Layout
}

// ResetSource is one on-disk backup source.
type ResetSource struct {
	Path   string
	Dir    bool
	Exists bool
}

// ResetCoreOutcome is the result of a completed reset.
type ResetCoreOutcome struct {
	// BackupPath is the absolute <backupDir>/<timestamp> directory. It is set
	// whenever the backup directory was created, even if the reset then failed.
	BackupPath string
	// DeploymentID is the new random identity (empty until the anchor is
	// installed); CoreMount is the mount it belongs to.
	DeploymentID string
	CoreMount    string
	// BindingsRevision is the preserved global revision.
	BindingsRevision int64
}

// ResetBackupRecord is one manifest row: what was backed up, where, by which
// method, and how large it is.
type ResetBackupRecord struct {
	Source string `json:"source"`
	Backup string `json:"backup,omitempty"`
	Method string `json:"method"`
	Size   int64  `json:"size,omitempty"`
}

// resetManifest is the backup directory's index.
type resetManifest struct {
	CreatedAt string              `json:"createdAt"`
	CoreMount string              `json:"coreMount"`
	Files     []ResetBackupRecord `json:"files"`
}

// PlanResetCore validates the current config for a reset and enumerates what the
// backup phase reads. It opens nothing, so it is safe to call with the same
// document a failed boot used. A PostgreSQL core is refused with
// ErrResetPostgresCore.
func PlanResetCore(cfg Config) (ResetCorePlan, error) {
	coreName := strings.TrimSpace(cfg.CoreMount)
	if coreName == "" {
		return ResetCorePlan{}, fmt.Errorf("storagemount: core mount is required")
	}
	mount, ok := mountByName(cfg.Mounts, coreName)
	if !ok {
		return ResetCorePlan{}, fmt.Errorf("storagemount: core mount %q is not declared", coreName)
	}
	if mount.Engine != storageengine.KindSQLite {
		return ResetCorePlan{}, fmt.Errorf(
			"%w: core mount %q is a %s mount; Keel cannot back up an external database. Take an external pg_dump of the core schema, then point a fresh DSN (a new PostgreSQL database or schema) at a new deployment instead",
			ErrResetPostgresCore, coreName, mount.Engine)
	}
	// The same uniqueness pass Open applies: a reset must not open one file as
	// two mounts.
	if err := checkMountUniqueness(cfg.Mounts); err != nil {
		return ResetCorePlan{}, err
	}
	layout, err := NewLayout(mount)
	if err != nil {
		return ResetCorePlan{}, err
	}
	identity, err := Identity(mount)
	if err != nil {
		return ResetCorePlan{}, err
	}
	anchorPath, err := resolveAnchorPath(cfg.IdentityFile)
	if err != nil {
		return ResetCorePlan{}, err
	}
	plan := ResetCorePlan{
		CoreMount:  coreName,
		Engine:     mount.Engine,
		Identity:   identity,
		AnchorPath: anchorPath,
		layout:     layout,
	}
	for _, source := range []struct {
		path string
		dir  bool
	}{
		{layout.Core(), false},
		{layout.Tenants(), true},
		{layout.Board(), false},
		{layout.Superagent(), false},
		{anchorPath, false},
	} {
		if source.path == "" {
			continue
		}
		info, err := os.Stat(source.path)
		exists := err == nil
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return ResetCorePlan{}, fmt.Errorf("storagemount: inspect backup source %s: %w", source.path, err)
		}
		if exists && source.dir != info.IsDir() {
			kind := "file"
			if source.dir {
				kind = "directory"
			}
			return ResetCorePlan{}, fmt.Errorf("%w: %s is not the expected %s", ErrResetBackupDir, source.path, kind)
		}
		plan.Sources = append(plan.Sources, ResetSource{Path: source.path, Dir: source.dir, Exists: exists})
	}
	return plan, nil
}

// ResetCore performs the reset and returns the backup directory it wrote before
// any database was modified. On a failure the backup path is still returned
// when one was created, so an operator can inspect what was captured.
func ResetCore(ctx context.Context, cfg Config, deps Deps, backupDir string) (string, error) {
	outcome, err := ResetCoreResult(ctx, cfg, deps, backupDir)
	return outcome.BackupPath, err
}

// ResetCoreResult is ResetCore with the new identity and preserved revision, so
// the CLI can print them without a second read.
func ResetCoreResult(ctx context.Context, cfg Config, deps Deps, backupDir string) (ResetCoreOutcome, error) {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	plan, err := PlanResetCore(cfg)
	if err != nil {
		return ResetCoreOutcome{}, err
	}
	// The core control file must already exist. Opening an absent path would
	// have store.Open create an empty database, which is a side effect on a
	// mis-pointed core and the one situation the boot guard exists to refuse.
	if !resetCoreExists(plan) {
		return ResetCoreOutcome{}, fmt.Errorf(
			"%w: %s; restore the database (moving the anchor with it) or run reset-core against the database that holds this deployment",
			ErrResetCoreMissing, plan.layout.Core())
	}
	backupRoot, err := prepareResetBackupDir(plan, backupDir)
	if err != nil {
		return ResetCoreOutcome{}, err
	}
	outcome := ResetCoreOutcome{BackupPath: backupRoot, CoreMount: plan.CoreMount}

	records, err := backupResetSources(ctx, plan, backupRoot)
	if err != nil {
		// The backup directory stays on disk (partial); name it so nothing looks
		// complete.
		return outcome, fmt.Errorf("%w (partial backup at %s): %w", ErrResetBackupFailed, backupRoot, err)
	}
	manifest := resetManifest{
		CreatedAt: now().UTC().Format(time.RFC3339), CoreMount: plan.CoreMount, Files: records,
	}
	if err := writeResetManifest(backupRoot, manifest); err != nil {
		return outcome, fmt.Errorf("%w: %w", ErrResetBackupFailed, err)
	}

	// Only now, with a complete backup on disk, may the core database be opened
	// for writing. StoreConfig + store.Open deliberately bypass the anchor
	// pre-flight: this command exists to replace the anchor.
	coreMount, _ := mountByName(cfg.Mounts, plan.CoreMount)
	storeCfg, err := coreStoreConfig(coreMount, plan.layout, cfg.DSNs, deps)
	if err != nil {
		return outcome, err
	}
	openStore := deps.OpenStore
	if openStore == nil {
		openStore = func(ctx context.Context, cfg store.Config) (coreStore, error) {
			return store.Open(ctx, cfg)
		}
	}
	core, err := openStore(ctx, storeCfg)
	if err != nil {
		return outcome, fmt.Errorf("storagemount: open core mount %q for reset: %w", plan.CoreMount, err)
	}
	// Every error path below closes the store; a deferred close would hide the
	// CloseError the SQLite adapter latches on a checkpoint failure.
	control := core.ControlDB()
	if control == nil {
		core.Close()
		return outcome, fmt.Errorf("storagemount: core mount %q exposes no control database", plan.CoreMount)
	}
	dialect := storageregistry.Dialect(core.Backend())
	if dialect != storageregistry.DialectSQLite {
		core.Close()
		return outcome, fmt.Errorf("%w: core mount %q reported backend %q", ErrResetPostgresCore, plan.CoreMount, core.Backend())
	}
	if err := core.Migrate(ctx); err != nil {
		core.Close()
		return outcome, fmt.Errorf("storagemount: migrate core mount %q: %w", plan.CoreMount, err)
	}
	if err := storageregistry.Migrate(ctx, control, dialect); err != nil {
		core.Close()
		return outcome, fmt.Errorf("storagemount: migrate registry: %w", err)
	}
	if err := storageregistry.CheckSchema(ctx, control, dialect); err != nil {
		core.Close()
		return outcome, fmt.Errorf("storagemount: reset refuses this core database: %w", err)
	}
	existing, err := storageregistry.GetBindings(ctx, control, dialect)
	if err != nil {
		core.Close()
		return outcome, err
	}
	if len(existing.Bindings) == 0 {
		core.Close()
		return outcome, fmt.Errorf("%w: %s has no binding rows", ErrResetUninitialized, plan.AnchorPath)
	}
	deploymentID := uuid.NewString()
	revision, resetErr := storageregistry.ResetIdentity(ctx, control, dialect,
		deploymentID, plan.CoreMount, plan.Identity)
	if resetErr == nil {
		// A reset is itself an identity change worth an audit row (it is not a
		// binding write): the detail carries the new id, never a secret.
		resetErr = storageregistry.AppendAudit(ctx, control, dialect, storageregistry.AuditEntry{
			Actor: "reset-core", Action: storageregistry.ActionResetIdentity, Result: storageregistry.ResultOK,
			Detail: `{"deployment_id":"` + deploymentID + `"}`,
		})
	}
	if resetErr != nil {
		core.Close()
		return outcome, fmt.Errorf("storagemount: reset identity: %w", resetErr)
	}
	// The store must be closed before the anchor is installed: a failure between
	// the two leaves a database with a new id and an old anchor, and boot still
	// refuses to guess.
	core.Close()
	if err := core.CloseError(); err != nil {
		return outcome, fmt.Errorf("storagemount: close core mount %q after reset: %w", plan.CoreMount, err)
	}

	anchor := Anchor{
		DeploymentID: deploymentID, CoreMount: plan.CoreMount, CoreIdentity: plan.Identity,
		CreatedAt: now().UTC().Format(time.RFC3339),
	}
	if err := writeAnchor(plan.AnchorPath, anchor); err != nil {
		return outcome, fmt.Errorf("storagemount: write anchor %s: %w", plan.AnchorPath, err)
	}
	// Read the anchor back so the reported identity is what is actually on disk.
	installed, err := readAnchor(plan.AnchorPath)
	if err != nil {
		return outcome, err
	}
	outcome.DeploymentID = installed.DeploymentID
	outcome.BindingsRevision = revision
	logger.Info("core identity reset",
		"mount", plan.CoreMount, "deployment_id", installed.DeploymentID,
		"bindings_revision", revision, "backup", backupRoot, "anchor", plan.AnchorPath)
	return outcome, nil
}

// resetCoreExists reports whether the configured core control file is present.
// PlanResetCore already stat-ed it; the source order is core first, but the
// helper does not rely on that ordering.
func resetCoreExists(plan ResetCorePlan) bool {
	for _, source := range plan.Sources {
		if !source.Dir && source.Path == plan.layout.Core() {
			return source.Exists
		}
	}
	return false
}

// prepareResetBackupDir creates <backupDir>/<timestamp> (0700) and refuses a
// directory that overlaps the live core files.
func prepareResetBackupDir(plan ResetCorePlan, backupDir string) (string, error) {
	raw := strings.TrimSpace(backupDir)
	if raw == "" {
		return "", fmt.Errorf("%w: a backup directory is required", ErrResetBackupDir)
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("%w: resolve %s: %v", ErrResetBackupDir, raw, err)
	}
	if err := checkBackupOverlap(abs, plan); err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", fmt.Errorf("%w: create %s: %v", ErrResetBackupDir, abs, err)
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	for attempt := 1; attempt <= 1000; attempt++ {
		name := stamp
		if attempt > 1 {
			name = fmt.Sprintf("%s-%d", stamp, attempt)
		}
		path := filepath.Join(abs, name)
		// Mkdir (not MkdirAll) is the collision check: only the loser of a
		// concurrent reset retries, and an existing directory is never reused.
		if err := os.Mkdir(path, 0o700); err == nil {
			return path, nil
		} else if !errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("%w: create %s: %v", ErrResetBackupDir, path, err)
		}
	}
	return "", fmt.Errorf("%w: could not allocate a timestamp under %s", ErrResetBackupDir, abs)
}

// checkBackupOverlap refuses a backup directory that the reset would then read
// back as live data:
//
//   - the tenant directory is the one source this command crawls, so a backup
//     directory inside it would nest the backup inside its own input;
//   - a source file path itself is never a directory (it would be overwritten).
//
// A sibling directory under the core data directory is allowed: the reset never
// crawls the core directory, so a backup there cannot be mistaken for a
// database.
func checkBackupOverlap(backupAbs string, plan ResetCorePlan) error {
	// The core data directory is where the live control file lives. A backup
	// root equal to it would place the copies beside (and in a `rm -rf data`
	// blast radius of) the live set the reset is protecting.
	if coreDir := filepath.Dir(plan.layout.Core()); coreDir != "" && filepath.Clean(backupAbs) == filepath.Clean(coreDir) {
		return fmt.Errorf("%w: %s is the core data directory; choose a directory outside it",
			ErrResetBackupDir, backupAbs)
	}
	for _, source := range plan.Sources {
		if filepath.Clean(backupAbs) == filepath.Clean(source.Path) {
			return fmt.Errorf("%w: %s is a live storage %s; choose a directory outside it",
				ErrResetBackupDir, backupAbs, map[bool]string{true: "directory", false: "file"}[source.Dir])
		}
		if !source.Dir {
			continue
		}
		if withinDir(backupAbs, source.Path) {
			return fmt.Errorf("%w: %s is inside the live tenant directory %s; choose a directory outside it",
				ErrResetBackupDir, backupAbs, source.Path)
		}
	}
	return nil
}

// withinDir reports whether path is dir or inside it.
func withinDir(path, dir string) bool {
	path = filepath.Clean(path)
	dir = filepath.Clean(dir)
	if path == dir {
		return true
	}
	return strings.HasPrefix(path, dir+string(filepath.Separator))
}

// backupResetSources snapshots every source under backupRoot. It returns one
// manifest record per file (directories expand to their files).
func backupResetSources(ctx context.Context, plan ResetCorePlan, backupRoot string) ([]ResetBackupRecord, error) {
	var records []ResetBackupRecord
	// Manifest names are reserved before any source is copied: a source whose
	// basename is manifest.json (or repeats another source's basename) must not
	// silently overwrite an earlier backup.
	used := map[string]bool{filepath.Join(backupRoot, "manifest.json"): true}
	for _, source := range plan.Sources {
		if !source.Exists {
			records = append(records, ResetBackupRecord{Source: source.Path, Method: ResetBackupAbsent})
			continue
		}
		if source.Dir {
			entries, err := os.ReadDir(source.Path)
			if err != nil {
				return records, fmt.Errorf("read tenant directory %s: %w", source.Path, err)
			}
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				if entry.IsDir() || isSQLiteSidecar(entry.Name()) {
					// A -wal/-shm/-journal belongs to its database and is
					// superseded by the consistent snapshot; copying it would be
					// exactly the live-WAL bug this command avoids.
					continue
				}
				names = append(names, entry.Name())
			}
			sort.Strings(names)
			destDir := filepath.Join(backupRoot, "tenants")
			if err := os.MkdirAll(destDir, 0o700); err != nil {
				return records, err
			}
			for _, name := range names {
				record, err := backupOneFile(ctx, filepath.Join(source.Path, name), uniqueBackupDest(destDir, name, used))
				if err != nil {
					return records, err
				}
				records = append(records, record)
			}
			continue
		}
		record, err := backupOneFile(ctx, source.Path, uniqueBackupDest(backupRoot, filepath.Base(source.Path), used))
		if err != nil {
			return records, err
		}
		records = append(records, record)
	}
	return records, nil
}

// uniqueBackupDest returns a destination under destDir that no earlier record
// has claimed. A namespaces override can point two mounts at files with the same
// basename, and a tenant file can be named anything; a second write to the same
// path would destroy the first backup.
func uniqueBackupDest(destDir, name string, used map[string]bool) string {
	candidate := filepath.Join(destDir, name)
	if !used[candidate] {
		used[candidate] = true
		return candidate
	}
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	extension := filepath.Ext(name)
	for index := 2; ; index++ {
		candidate = filepath.Join(destDir, fmt.Sprintf("%s-%d%s", stem, index, extension))
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}

// backupOneFile backs one file up consistently. A SQLite database is
// snapshotted with VACUUM INTO over a read-only handle; a file that is not a
// SQLite database is copied verbatim; a SQLite database that cannot be
// snapshotted aborts.
func backupOneFile(ctx context.Context, src, dest string) (ResetBackupRecord, error) {
	record := ResetBackupRecord{Source: src, Backup: dest}
	info, err := os.Stat(src)
	if err != nil {
		return record, fmt.Errorf("stat %s: %w", src, err)
	}
	if info.IsDir() {
		return record, fmt.Errorf("%s is a directory, not a file", src)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return record, err
	}
	// Remove a stale destination from a previous attempt: VACUUM INTO refuses an
	// existing target.
	_ = os.Remove(dest)

	if looksLikeSQLite(src) {
		if !resetSnapshotAvailable || resetSnapshot == nil {
			return record, fmt.Errorf("snapshot %s: this binary has no SQLite driver (build with -tags sqlite); it cannot take a consistent backup", src)
		}
		if err := resetSnapshot(ctx, src, dest); err != nil {
			// Never fall back to a byte copy of a live SQLite database: its WAL
			// may hold the only copy of a recent commit.
			return record, fmt.Errorf("snapshot %s with VACUUM INTO: %w (a live WAL cannot be copied consistently; stop the deployment and retry)", src, err)
		}
		record.Method = ResetBackupVacuumInto
	} else {
		if walSize(src) > 0 {
			return record, fmt.Errorf("%s has a non-empty WAL but is not a readable SQLite database; refusing an inconsistent copy", src)
		}
		if err := copyFile(src, dest); err != nil {
			return record, fmt.Errorf("copy %s: %w", src, err)
		}
		record.Method = ResetBackupFileCopy
	}
	if info, err := os.Stat(dest); err == nil {
		record.Size = info.Size()
	}
	return record, nil
}

// looksLikeSQLite reports the SQLite file header. A file that lacks it is not a
// database this reset could snapshot; it is copied instead.
func looksLikeSQLite(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	header := make([]byte, len(sqliteHeader))
	if _, err := io.ReadFull(file, header); err != nil {
		return false
	}
	return string(header) == sqliteHeader
}

// sqliteHeader is the first 16 bytes of every SQLite database file.
const sqliteHeader = "SQLite format 3\x00"

// walSize is the size of a database's -wal sibling, 0 when absent.
func walSize(path string) int64 {
	info, err := os.Stat(path + "-wal")
	if err != nil {
		return 0
	}
	return info.Size()
}

// isSQLiteSidecar reports the WAL/SHM/journal files that belong to a database.
func isSQLiteSidecar(name string) bool {
	return strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") ||
		strings.HasSuffix(name, "-journal")
}

// copyFile copies src to dest with owner-only permissions.
func copyFile(src, dest string) error {
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		return err
	}
	return target.Close()
}

// writeResetManifest installs the manifest atomically, so an interrupted reset
// never leaves a half-written index.
func writeResetManifest(backupRoot string, manifest resetManifest) error {
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dest := filepath.Join(backupRoot, "manifest.json")
	temp, err := os.CreateTemp(backupRoot, ".manifest-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tempName, 0o600); err != nil {
		return err
	}
	return os.Rename(tempName, dest)
}

// ReadAnchor reads the on-disk identity anchor. It is the operator-facing read
// the CLI uses to print the installed identity.
func ReadAnchor(path string) (Anchor, error) { return readAnchor(path) }
