//go:build sqlite

package storagemount

// Reset-core tests: the backed-up identity reset. They need real SQLite files
// (a snapshot must be a consistent database, not a copy of a fixture), so they
// carry the sqlite tag like the rest of the suite.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storageregistry"
)

// resetTestProject opens a manager over two SQLite mounts (core + team) and
// returns its config, deps and the core file paths.
func resetTestProject(t *testing.T) (Config, Deps, string, string) {
	t.Helper()
	dir := t.TempDir()
	corePath := filepath.Join(dir, "core", "keel.db")
	teamPath := filepath.Join(dir, "team", "team.db")
	for _, sub := range []string{"core", "team"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{
		CoreMount: "core-local",
		Mounts: []storageengine.MountSpec{
			sqliteCore("core-local", corePath),
			sqliteCore("team-local", teamPath),
		},
		IdentityFile: filepath.Join(dir, ".keel", AnchorFileName),
	}
	deps := Deps{TenantID: uuid.Nil, Logger: testLogger(t)}
	return cfg, deps, corePath, teamPath
}

// TestResetCoreRewritesIdentityAndPreservesBindings walks the full SQLite
// reset: a rebound matrix survives, the identity triple changes, the old data
// files remain, and the backup holds every core namespace plus the anchor.
func TestResetCoreRewritesIdentityAndPreservesBindings(t *testing.T) {
	cfg, deps, corePath, _ := resetTestProject(t)
	manager := openManager(t, cfg, deps)

	// Rebind board to the second mount so the reset has a matrix to preserve.
	revision, err := manager.PutBindings(context.Background(),
		map[string]string{storageregistry.ScopeBoard: "team-local"}, manager.Bindings().Revision, "test")
	if err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	oldID := mustDeploymentID(t, manager)
	oldAnchor, err := readAnchor(cfg.IdentityFile)
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}
	// The board/superagent namespaces are not opened by this slice's Manager.
	// A reset backs their files up if they exist, so the test materializes them
	// (as a real deployment would after a board/superagent boot).
	layout, err := NewLayout(cfg.Mounts[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{layout.Board(), layout.Superagent()} {
		createMarkerDatabase(t, path)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	backupDir := filepath.Join(t.TempDir(), "backups")
	outcome, err := ResetCoreResult(context.Background(), cfg, deps, backupDir)
	if err != nil {
		t.Fatalf("ResetCore: %v", err)
	}
	if outcome.DeploymentID == "" || outcome.DeploymentID == oldID {
		t.Fatalf("deployment id = %q, want a new id (old %q)", outcome.DeploymentID, oldID)
	}
	if outcome.BindingsRevision != revision {
		t.Fatalf("bindings revision = %d, want the preserved %d", outcome.BindingsRevision, revision)
	}
	if outcome.BackupPath == "" || !strings.HasPrefix(outcome.BackupPath, backupDir+string(filepath.Separator)) {
		t.Fatalf("backup path = %q", outcome.BackupPath)
	}

	// The anchor is rewritten with the new id and the current mount/identity.
	anchor, err := readAnchor(cfg.IdentityFile)
	if err != nil {
		t.Fatalf("read reset anchor: %v", err)
	}
	if anchor.DeploymentID != outcome.DeploymentID || anchor.DeploymentID == oldAnchor.DeploymentID {
		t.Fatalf("anchor id = %q, want %q", anchor.DeploymentID, outcome.DeploymentID)
	}
	if anchor.CoreMount != "core-local" || anchor.CoreIdentity != outcomeIdentity(t, cfg) {
		t.Fatalf("anchor = %+v", anchor)
	}

	// The old data files are untouched: a reset changes identity, not data.
	if info, err := os.Stat(corePath); err != nil || info.Size() == 0 {
		t.Fatalf("core file after reset: %v", err)
	}

	// Reopening through the normal Open path now succeeds: the database and the
	// anchor agree on the new identity.
	reopened := openManager(t, cfg, deps)
	if got := mustDeploymentID(t, reopened); got != outcome.DeploymentID {
		t.Fatalf("reopened id = %q, want %q", got, outcome.DeploymentID)
	}
	set := reopened.Bindings()
	if set.Revision != revision {
		t.Fatalf("reopened revision = %d, want %d", set.Revision, revision)
	}
	boards := 0
	for _, binding := range set.Bindings {
		if binding.Scope == storageregistry.ScopeBoard {
			if binding.Mount != "team-local" {
				t.Fatalf("board binding lost: %+v", binding)
			}
			boards++
		}
	}
	if boards != 1 {
		t.Fatalf("board rows = %d", boards)
	}

	// The backup holds the control file, every tenant file, board/superagent
	// and the anchor. The manifest records the method per file.
	entries, err := os.ReadDir(outcome.BackupPath)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, entry := range entries {
		names[entry.Name()] = true
	}
	for _, want := range []string{"keel.db", "keel.board.db", "keel.superagent.db", AnchorFileName, "manifest.json"} {
		if !names[want] {
			t.Fatalf("backup missing %q: %v", want, names)
		}
	}
	// The control backup is a real SQLite database that carries the bindings the
	// reset preserved.
	assertBackupHasBindings(t, filepath.Join(outcome.BackupPath, "keel.db"), revision)
	manifest := readResetManifest(t, outcome.BackupPath)
	methods := map[string]string{}
	for _, file := range manifest.Files {
		methods[filepath.Base(file.Source)] = file.Method
	}
	for _, want := range []string{"keel.db", "keel.board.db", "keel.superagent.db"} {
		if methods[want] != ResetBackupVacuumInto {
			t.Fatalf("%s backup method = %q, want vacuum-into", want, methods[want])
		}
	}
	// The anchor is a JSON file, not a database: verbatim copy.
	if methods[AnchorFileName] != ResetBackupFileCopy {
		t.Fatalf("anchor method = %q, want file-copy", methods[AnchorFileName])
	}
}

// TestResetCoreRecoversARenamedCore is the case the command exists for: the
// stored core_mount/core_identity no longer match the config, so a normal Open
// fails; reset-core reconciles them to the current values.
func TestResetCoreRecoversARenamedCore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keel.db")
	anchorPath := filepath.Join(dir, ".keel", AnchorFileName)
	if err := os.MkdirAll(filepath.Dir(anchorPath), 0o700); err != nil {
		t.Fatal(err)
	}
	mounts := []storageengine.MountSpec{sqliteCore("old-name", path)}
	cfg := Config{CoreMount: "old-name", Mounts: mounts, IdentityFile: anchorPath}
	deps := Deps{Logger: testLogger(t)}
	manager := openManager(t, cfg, deps)
	oldID := mustDeploymentID(t, manager)
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}

	// The operator renames the mount (same file) in config: boot refuses because
	// core_mount disagrees.
	renamed := Config{
		CoreMount:    "new-name",
		Mounts:       []storageengine.MountSpec{sqliteCore("new-name", path)},
		IdentityFile: anchorPath,
	}
	if _, err := Open(context.Background(), renamed, deps); !errors.Is(err, ErrIdentityMismatch) {
		t.Fatalf("renamed mount boot = %v, want ErrIdentityMismatch", err)
	}

	backupDir := filepath.Join(t.TempDir(), "backups")
	outcome, err := ResetCoreResult(context.Background(), renamed, deps, backupDir)
	if err != nil {
		t.Fatalf("ResetCore over a renamed mount: %v", err)
	}
	if outcome.CoreMount != "new-name" || outcome.DeploymentID == oldID {
		t.Fatalf("outcome = %+v (old id %q)", outcome, oldID)
	}
	anchor, err := readAnchor(anchorPath)
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}
	if anchor.CoreMount != "new-name" {
		t.Fatalf("anchor core mount = %q, want new-name", anchor.CoreMount)
	}

	// A normal boot now succeeds on the renamed mount.
	reopened := openManager(t, renamed, deps)
	if got := mustDeploymentID(t, reopened); got != outcome.DeploymentID {
		t.Fatalf("reopened id = %q, want %q", got, outcome.DeploymentID)
	}
	if reopened.Bindings().Revision < 1 {
		t.Fatalf("reopened revision = %d", reopened.Bindings().Revision)
	}
}

// TestResetCoreRecoversAMovedLocation covers the other half: the same mount name
// on a copied database at a new path. The location hash disagrees, so Open
// refuses until reset-core reconciles core_identity.
func TestResetCoreRecoversAMovedLocation(t *testing.T) {
	dir := t.TempDir()
	originalPath := filepath.Join(dir, "first", "keel.db")
	if err := os.MkdirAll(filepath.Dir(originalPath), 0o700); err != nil {
		t.Fatal(err)
	}
	anchorPath := filepath.Join(dir, ".keel", AnchorFileName)
	if err := os.MkdirAll(filepath.Dir(anchorPath), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := Config{CoreMount: "core-local", Mounts: []storageengine.MountSpec{sqliteCore("core-local", originalPath)}, IdentityFile: anchorPath}
	deps := Deps{Logger: testLogger(t)}
	manager := openManager(t, cfg, deps)
	_ = mustDeploymentID(t, manager)
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	// Copy the database (and its WAL) to a new location, like a manual move that
	// forgot the anchor.
	movedPath := filepath.Join(dir, "second", "keel.db")
	if err := os.MkdirAll(filepath.Dir(movedPath), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		raw, err := os.ReadFile(originalPath + suffix)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			t.Fatal(err)
		}
		if err := os.WriteFile(movedPath+suffix, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	moved := Config{CoreMount: "core-local", Mounts: []storageengine.MountSpec{sqliteCore("core-local", movedPath)}, IdentityFile: anchorPath}
	if _, err := Open(context.Background(), moved, deps); !errors.Is(err, ErrIdentityMismatch) {
		// err could also be a zero-anchor refusal; both are identity refusals.
		t.Fatalf("moved location boot = %v, want ErrIdentityMismatch", err)
	}
	outcome, err := ResetCoreResult(context.Background(), moved, deps, filepath.Join(t.TempDir(), "backups"))
	if err != nil {
		t.Fatalf("ResetCore over a moved location: %v", err)
	}
	anchor, err := readAnchor(anchorPath)
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}
	if anchor.DeploymentID != outcome.DeploymentID || anchor.CoreIdentity != outcomeIdentity(t, moved) {
		t.Fatalf("anchor after moved reset = %+v", anchor)
	}
	reopened := openManager(t, moved, deps)
	if got := mustDeploymentID(t, reopened); got != outcome.DeploymentID {
		t.Fatalf("reopened id = %q, want %q", got, outcome.DeploymentID)
	}
}

// TestResetCoreRefusesPostgresCore proves a PG core is refused with the typed
// boundary error instead of attempting an external backup.
func TestResetCoreRefusesPostgresCore(t *testing.T) {
	cfg := Config{
		CoreMount: "team-pg",
		Mounts: []storageengine.MountSpec{{
			Name: "team-pg", Engine: storageengine.KindPostgres,
			Postgres: &storageengine.PostgresSettings{DSNEnv: "KEEL_TEAM_DSN", Schema: "keel"},
		}},
		IdentityFile: filepath.Join(t.TempDir(), AnchorFileName),
	}
	_, err := PlanResetCore(cfg)
	if !errors.Is(err, ErrResetPostgresCore) {
		t.Fatalf("PlanResetCore = %v, want ErrResetPostgresCore", err)
	}
	if !strings.Contains(err.Error(), "pg_dump") {
		t.Fatalf("error does not name the PG boundary: %v", err)
	}
	_, err = ResetCoreResult(context.Background(), cfg, Deps{Logger: testLogger(t)}, filepath.Join(t.TempDir(), "backups"))
	if !errors.Is(err, ErrResetPostgresCore) {
		t.Fatalf("ResetCoreResult = %v, want ErrResetPostgresCore", err)
	}
}

// TestResetCoreRefusesAnUninitializedCore proves a fresh, never-started database
// is refused: there is no binding matrix to preserve.
func TestResetCoreRefusesAnUninitializedCore(t *testing.T) {
	dir := t.TempDir()
	cfg, deps, corePath, _ := resetTestProject(t)
	if err := os.MkdirAll(filepath.Dir(corePath), 0o700); err != nil {
		t.Fatal(err)
	}
	// A zero-length file: the adapter refuses a fresh migration on it, and the
	// reset must refuse before touching identity.
	if err := os.WriteFile(corePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ResetCoreResult(context.Background(), cfg, deps, filepath.Join(dir, "backups"))
	if err == nil {
		t.Fatal("reset of an uninitialized core succeeded")
	}
	if !errors.Is(err, ErrResetUninitialized) && !strings.Contains(err.Error(), "open") {
		t.Fatalf("err = %v, want a refusal", err)
	}
}

// TestResetCoreRefusesToWriteWithoutACompleteBackup proves an unusable backup
// target stops the reset before any write.
func TestResetCoreRefusesToWriteWithoutACompleteBackup(t *testing.T) {
	cfg, deps, _, _ := resetTestProject(t)
	manager := openManager(t, cfg, deps)
	oldID := mustDeploymentID(t, manager)
	// A tenant directory holding a file that is not a database and has a
	// non-empty WAL: there is no consistent copy to take.
	tenantDir, err := NewLayout(cfg.Mounts[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tenantDir.Tenants(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tenantDir.Tenants(), "broken.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tenantDir.Tenants(), "broken.db-wal"), []byte("live"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = ResetCoreResult(context.Background(), cfg, deps, filepath.Join(t.TempDir(), "backups"))
	if !errors.Is(err, ErrResetBackupFailed) {
		t.Fatalf("err = %v, want ErrResetBackupFailed", err)
	}
	anchor, err := readAnchor(cfg.IdentityFile)
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}
	if anchor.DeploymentID != oldID {
		t.Fatalf("a failed backup changed the anchor: %+v", anchor)
	}
}

// TestResetCoreRefusesAnOverlappingBackupDir proves a backup directory inside the
// tenant directory is refused.
func TestResetCoreRefusesAnOverlappingBackupDir(t *testing.T) {
	cfg, deps, _, _ := resetTestProject(t)
	manager := openManager(t, cfg, deps)
	layout, err := NewLayout(cfg.Mounts[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layout.Tenants(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = ResetCoreResult(context.Background(), cfg, deps, filepath.Join(layout.Tenants(), "backups"))
	if !errors.Is(err, ErrResetBackupDir) {
		t.Fatalf("err = %v, want ErrResetBackupDir", err)
	}
}

// TestResetCoreRequiresABackupDir proves an empty backup directory is refused.
func TestResetCoreRequiresABackupDir(t *testing.T) {
	cfg, deps, _, _ := resetTestProject(t)
	manager := openManager(t, cfg, deps)
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ResetCoreResult(context.Background(), cfg, deps, ""); !errors.Is(err, ErrResetBackupDir) {
		t.Fatalf("empty backup dir = %v, want ErrResetBackupDir", err)
	}
}

// --- helpers ---------------------------------------------------------------

// outcomeIdentity re-derives the identity the plan would write.
func outcomeIdentity(t *testing.T, cfg Config) string {
	t.Helper()
	mount, _ := mountByName(cfg.Mounts, cfg.CoreMount)
	identity, err := Identity(mount)
	if err != nil {
		t.Fatal(err)
	}
	return identity
}

// readResetManifest reads the backup index.
func readResetManifest(t *testing.T, backupPath string) resetManifest {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(backupPath, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest resetManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("manifest: %v (%s)", err, raw)
	}
	return manifest
}

// assertBackupHasBindings opens the backed-up control database and proves it
// carries the preserved matrix at the expected revision.
func assertBackupHasBindings(t *testing.T, path string, revision int64) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < len(sqliteHeader) || string(raw[:len(sqliteHeader)]) != sqliteHeader {
		t.Fatalf("%s is not a SQLite database", path)
	}
	// The reset's own read-only snapshot is enough for the test: the store's
	// schema is already present in the copy.
	db, err := sql.Open("sqlite", resetSnapshotReadOnlyDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM storage_bindings`).Scan(&count); err != nil {
		t.Fatalf("backup storage_bindings: %v", err)
	}
	if count != 3 {
		t.Fatalf("backup holds %d bindings, want 3", count)
	}
	var stored int64
	if err := db.QueryRow(`SELECT CAST(value AS INTEGER) FROM storage_meta WHERE key = $1`,
		storageregistry.KeyBindingsRevision).Scan(&stored); err != nil {
		t.Fatalf("backup revision: %v", err)
	}
	if stored != revision {
		t.Fatalf("backup revision = %d, want %d", stored, revision)
	}
}

// createMarkerDatabase writes a small real SQLite database at path, standing in
// for a board/superagent namespace file a real deployment would have created.
func createMarkerDatabase(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE marker(x); INSERT INTO marker VALUES(1)`); err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
}

// TestResetCoreRefusesAnAbsentCore proves a mis-pointed/absent core path is a
// refusal, not a fresh empty database: opening it would create one under the
// existing anchor, which is the boot guard's exact case.
func TestResetCoreRefusesAnAbsentCore(t *testing.T) {
	cfg, deps, corePath, _ := resetTestProject(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	if _, err := ResetCoreResult(context.Background(), cfg, deps, backupDir); !errors.Is(err, ErrResetCoreMissing) {
		t.Fatalf("absent core reset = %v, want ErrResetCoreMissing", err)
	}
	if _, err := os.Stat(corePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused reset created the core database")
	}
	if _, err := os.Stat(backupDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused reset created a backup directory")
	}
}

// TestResetCoreRefusesTheCoreDataDirectoryAsBackupRoot proves the live data
// directory itself cannot be the backup root.
func TestResetCoreRefusesTheCoreDataDirectoryAsBackupRoot(t *testing.T) {
	cfg, deps, corePath, _ := resetTestProject(t)
	manager := openManager(t, cfg, deps)
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ResetCoreResult(context.Background(), cfg, deps, filepath.Dir(corePath)); !errors.Is(err, ErrResetBackupDir) {
		t.Fatalf("core data dir as backup root = %v, want ErrResetBackupDir", err)
	}
}

// TestResetCoreKeepsDuplicateBasenamesDistinct proves two sources with the same
// file name (a namespaces override pointing board at another mount's file) are
// both backed up, not overwritten by each other.
func TestResetCoreKeepsDuplicateBasenamesDistinct(t *testing.T) {
	unit := backupResetSourcesNameCheck(t)
	used := map[string]bool{}
	first := uniqueBackupDest(unit, "keel.db", used)
	second := uniqueBackupDest(unit, "keel.db", used)
	if first == second {
		t.Fatalf("duplicate basenames resolved to one destination: %q", first)
	}
	if first != filepath.Join(unit, "keel.db") || second != filepath.Join(unit, "keel-2.db") {
		t.Fatalf("destinations = %q, %q", first, second)
	}
}

// backupResetSourcesNameCheck returns a scratch directory for the naming unit
// test.
func backupResetSourcesNameCheck(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}
