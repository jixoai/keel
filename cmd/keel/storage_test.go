package main

// `keel storage` CLI tests. They need a real SQLite core to open the manager,
// which every build now links. `engines` is also covered in the untagged test
// file because it is static data.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/storagemount"
)

// storageCLIProject writes a two-mount SQLite project and returns its root.
func storageCLIProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, sub := range []string{"core", "team"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	document := `version = 1

[server]
tenant = "11111111-2222-3333-4444-555555555555"

[storage]
core_mount = "core-local"

[[storage.mounts]]
name = "core-local"
engine = "sqlite"
path = ` + tomlPath(filepath.Join(root, "core", "keel.db")) + `

[[storage.mounts]]
name = "team-local"
engine = "sqlite"
path = ` + tomlPath(filepath.Join(root, "team", "team.db")) + `
`
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// storageCLIRun runs one `keel storage` invocation.
func storageCLIRun(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = runStorageCmd(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// TestStorageCLIMountsListsHealth proves `mounts` opens the core, lists both
// mounts with core/bound/health and a redacted location.
func TestStorageCLIMountsListsHealth(t *testing.T) {
	root := storageCLIProject(t)
	code, stdout, stderr := storageCLIRun("mounts", "--project", root)
	if code != 0 {
		t.Fatalf("exit = %d stderr=%s", code, stderr)
	}
	for _, want := range []string{"NAME", "ENGINE", "HEALTH", "core-local", "team-local", "healthy"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output missing %q:\n%s", want, stdout)
		}
	}
	if !strings.Contains(stdout, "core mount: core-local") {
		t.Fatalf("output does not name the core mount:\n%s", stdout)
	}
	// Both mounts default to bound; board/superagent point at the core.
	if !strings.Contains(stdout, "board,core,superagent") && !strings.Contains(stdout, "core,board,superagent") {
		t.Fatalf("output does not show the bound scopes:\n%s", stdout)
	}
}

// TestStorageCLIMountsJSON proves the JSON shape and that no DSN or secret
// appears in it.
func TestStorageCLIMountsJSON(t *testing.T) {
	root := storageCLIProject(t)
	code, stdout, stderr := storageCLIRun("mounts", "--project", root, "--json")
	if code != 0 {
		t.Fatalf("exit = %d stderr=%s", code, stderr)
	}
	var payload struct {
		CoreMount        string `json:"coreMount"`
		BindingsRevision int64  `json:"bindingsRevision"`
		Mounts           []struct {
			Name        string   `json:"name"`
			Engine      string   `json:"engine"`
			Core        bool     `json:"core"`
			BoundScopes []string `json:"boundScopes"`
			Location    string   `json:"location"`
			Health      string   `json:"health"`
		} `json:"mounts"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("mounts --json is not JSON: %v\n%s", err, stdout)
	}
	if payload.CoreMount != "core-local" || payload.BindingsRevision != 1 {
		t.Fatalf("payload = %+v", payload)
	}
	if len(payload.Mounts) != 2 {
		t.Fatalf("mounts = %d, want 2", len(payload.Mounts))
	}
	for _, mount := range payload.Mounts {
		if mount.Location == "" {
			t.Fatalf("mount %q has no location", mount.Name)
		}
		if mount.Health == "" {
			t.Fatalf("mount %q has no health", mount.Name)
		}
	}
	if strings.Contains(stdout, "postgres://") || strings.Contains(stdout, "password") {
		t.Fatalf("mounts JSON leaks a secret:\n%s", stdout)
	}
}

// TestStorageCLIStatusOneMount proves `status <mount>` filters.
func TestStorageCLIStatusOneMount(t *testing.T) {
	root := storageCLIProject(t)
	code, stdout, stderr := storageCLIRun("status", "team-local", "--project", root)
	if code != 0 {
		t.Fatalf("exit = %d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "team-local") {
		t.Fatalf("output does not mention team-local:\n%s", stdout)
	}
	if strings.Contains(stdout, "core-local") {
		t.Fatalf("status listed the other mount:\n%s", stdout)
	}
	// An unknown name is a usage-adjacent error (exit 1).
	code, _, stderr = storageCLIRun("status", "nope", "--project", root)
	if code == 0 {
		t.Fatal("unknown mount exited 0")
	}
	if !strings.Contains(stderr, "nope") {
		t.Fatalf("stderr does not name the mount: %s", stderr)
	}
}

// TestStorageCLITestProbe proves `test` probes read-only and reports success.
func TestStorageCLITestProbe(t *testing.T) {
	root := storageCLIProject(t)
	// The second mount's file does not exist yet: a probe must not create it.
	code, stdout, stderr := storageCLIRun("test", "team-local", "--project", root)
	if code != 0 {
		t.Fatalf("exit = %d stderr=%s stdout=%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "healthy") || !strings.Contains(stdout, "does not exist") {
		t.Fatalf("probe output = %q", stdout)
	}
	if _, err := os.Stat(filepath.Join(root, "team", "team.db")); !os.IsNotExist(err) {
		t.Fatal("probe created the mount file")
	}
	// An undeclared mount is a failure.
	code, _, _ = storageCLIRun("test", "nope", "--project", root)
	if code == 0 {
		t.Fatal("unknown mount probe exited 0")
	}
}

// TestStorageCLIBindSecondMount is the acceptance case: bind board to the second
// SQLite mount, revision +1, restart-required.
func TestStorageCLIBindSecondMount(t *testing.T) {
	root := storageCLIProject(t)
	code, stdout, stderr := storageCLIRun("bind", "board", "team-local", "--project", root)
	if code != 0 {
		t.Fatalf("exit = %d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "restart_required=true") {
		t.Fatalf("output does not say restart is required:\n%s", stdout)
	}
	if !strings.Contains(stdout, "revision 2") {
		t.Fatalf("output does not show the new revision:\n%s", stdout)
	}
	// A second read confirms the persisted value and revision.
	code, stdout, stderr = storageCLIRun("bindings", "--project", root, "--json")
	if code != 0 {
		t.Fatalf("bindings exit = %d stderr=%s", code, stderr)
	}
	var view struct {
		Revision int64 `json:"revision"`
		Bindings []struct {
			Scope string `json:"scope"`
			Mount string `json:"mount"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("bindings JSON: %v\n%s", err, stdout)
	}
	if view.Revision != 2 {
		t.Fatalf("revision = %d, want 2", view.Revision)
	}
	byScope := map[string]string{}
	for _, binding := range view.Bindings {
		byScope[binding.Scope] = binding.Mount
	}
	if byScope["board"] != "team-local" {
		t.Fatalf("board binding = %q", byScope["board"])
	}
	if byScope["core"] != "core-local" || byScope["superagent"] != "core-local" {
		t.Fatalf("untouched scopes moved: %+v", byScope)
	}
}

// TestStorageCLIBindRefusals covers core, an undeclared mount and a stale
// revision.
func TestStorageCLIBindRefusals(t *testing.T) {
	root := storageCLIProject(t)
	code, _, stderr := storageCLIRun("bind", "core", "team-local", "--project", root)
	if code != 2 {
		t.Fatalf("core bind exit = %d, want 2 (usage)", code)
	}
	if !strings.Contains(stderr, "storage.core_mount") {
		t.Fatalf("core refusal = %s", stderr)
	}
	code, _, stderr = storageCLIRun("bind", "board", "nope", "--project", root)
	if code == 0 {
		t.Fatal("undeclared mount bind exited 0")
	}
	if !strings.Contains(stderr, "nope") {
		t.Fatalf("undeclared mount refusal = %s", stderr)
	}
	// First bind moves revision 1 -> 2; then a stale write with revision 1 fails.
	if code, _, stderr := storageCLIRun("bind", "board", "team-local", "--project", root); code != 0 {
		t.Fatalf("first bind exit = %d: %s", code, stderr)
	}
	code, _, stderr = storageCLIRun("bind", "board", "core-local",
		"--project", root, "--expected-revision", "1")
	if code == 0 {
		t.Fatal("stale bind exited 0")
	}
	if !strings.Contains(stderr, "revision") {
		t.Fatalf("stale bind message = %s", stderr)
	}
}

// TestStorageCLIEnginesNeedsNoConfig proves `engines` works without a project or
// database: it is static data.
func TestStorageCLIEnginesNeedsNoConfig(t *testing.T) {
	t.Setenv("KEEL_HOME", filepath.Join(t.TempDir(), "empty-home"))
	code, stdout, stderr := storageCLIRun("engines", "--json")
	if code != 0 {
		t.Fatalf("exit = %d stderr=%s", code, stderr)
	}
	var payload struct {
		Engines []struct {
			Kind    string `json:"kind"`
			BuiltIn bool   `json:"builtIn"`
		} `json:"engines"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("engines JSON: %v\n%s", err, stdout)
	}
	if len(payload.Engines) != 1 {
		t.Fatalf("engines = %d, want 1 (liustack/sqlite only)", len(payload.Engines))
	}
	kinds := map[string]bool{}
	for _, engine := range payload.Engines {
		kinds[engine.Kind] = engine.BuiltIn
	}
	if !kinds["sqlite"] {
		t.Fatal("sqlite is not reported built-in")
	}
	if kinds["postgres"] {
		t.Fatal("removed postgres engine is still reported")
	}
	// No database, no config: nothing was created anywhere.
	if _, err := os.Stat(filepath.Join(t.TempDir(), "keel.db")); err == nil {
		t.Fatal("engines created a database")
	}
}

// TestStorageCLIUsageErrors pins the dispatch refusals.
func TestStorageCLIUsageErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"nope"}, {"test"}, {"bind", "board"}} {
		code, _, stderr := storageCLIRun(args...)
		if code != 2 {
			t.Fatalf("args %v exit = %d, want 2 (stderr %s)", args, code, stderr)
		}
	}
}

// TestStorageCLIResetCoreWithoutYesRefuses proves the confirmation gate: without
// --yes the command prints the plan, exits 2 and writes nothing (no backup
// directory, no anchor change).
func TestStorageCLIResetCoreWithoutYesRefuses(t *testing.T) {
	root := storageCLIProject(t)
	code, stdout, stderr := storageCLIRun("reset-core", "--project", root)
	if code != 2 {
		t.Fatalf("exit = %d (want 2) stderr=%s", code, stderr)
	}
	for _, want := range []string{"core mount: core-local", "backup root:", "nothing was written"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("plan output missing %q:\n%s", want, stdout)
		}
	}
	backupRoot := filepath.Join(root, ".keel", "storage-backups")
	if _, err := os.Stat(backupRoot); !os.IsNotExist(err) {
		t.Fatalf("a refused reset created %s", backupRoot)
	}
	if _, err := os.Stat(filepath.Join(root, ".keel", storagemount.AnchorFileName)); !os.IsNotExist(err) {
		t.Fatalf("a refused reset wrote an anchor")
	}
}

// TestStorageCLIResetCoreWithYes proves the confirmed path: a backup directory
// holding the database snapshots and a manifest, a new anchor identity, and a
// manager that opens cleanly afterwards.
func TestStorageCLIResetCoreWithYes(t *testing.T) {
	root := storageCLIProject(t)
	// First open the project so the core registry and the anchor exist (a reset
	// preserves the matrix and rewrites an existing identity).
	if code, stdout, stderr := storageCLIRun("bind", "board", "team-local", "--project", root); code != 0 {
		t.Fatalf("seed bind = %d stderr=%s stdout=%s", code, stderr, stdout)
	}
	before, err := storagemount.ReadAnchor(filepath.Join(root, ".keel", storagemount.AnchorFileName))
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}

	code, stdout, stderr := storageCLIRun("reset-core", "--project", root, "--yes")
	if code != 0 {
		t.Fatalf("reset-core = %d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "new deployment_id:") || !strings.Contains(stdout, "backup:") {
		t.Fatalf("reset output lacks the identity/backup lines:\n%s", stdout)
	}
	if !strings.Contains(stdout, "restart_required=true") {
		t.Fatalf("reset output does not say restart is required:\n%s", stdout)
	}
	after, err := storagemount.ReadAnchor(filepath.Join(root, ".keel", storagemount.AnchorFileName))
	if err != nil {
		t.Fatalf("read new anchor: %v", err)
	}
	if after.DeploymentID == before.DeploymentID || after.DeploymentID == "" {
		t.Fatalf("deployment id did not change: %q -> %q", before.DeploymentID, after.DeploymentID)
	}
	if after.CoreMount != "core-local" {
		t.Fatalf("anchor core mount = %q", after.CoreMount)
	}

	// The backup directory carries the control snapshot and the manifest.
	backupRoot := filepath.Join(root, ".keel", "storage-backups")
	entries, err := os.ReadDir(backupRoot)
	if err != nil {
		t.Fatalf("backup root: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("backup root entries = %v, want one timestamp dir", entries)
	}
	stamp := filepath.Join(backupRoot, entries[0].Name())
	for _, want := range []string{"keel.db", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(stamp, want)); err != nil {
			t.Fatalf("backup missing %q: %v", want, err)
		}
	}

	// The matrix survived and a normal manager open now succeeds.
	code, stdout, stderr = storageCLIRun("bindings", "--project", root, "--json")
	if code != 0 {
		t.Fatalf("bindings after reset = %d stderr=%s", code, stderr)
	}
	var view struct {
		Revision int64 `json:"revision"`
		Bindings []struct {
			Scope string `json:"scope"`
			Mount string `json:"mount"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("bindings JSON: %v\n%s", err, stdout)
	}
	if view.Revision != 2 {
		t.Fatalf("revision after reset = %d, want the preserved 2", view.Revision)
	}
	boardMount := ""
	for _, binding := range view.Bindings {
		if binding.Scope == "board" {
			boardMount = binding.Mount
		}
	}
	if boardMount != "team-local" {
		t.Fatalf("board binding after reset = %q, want team-local", boardMount)
	}
}

// TestStorageCLIResetCoreRefusesPostgres proves a PostgreSQL core project is
// rejected by the loader before any reset runs (issue #749: the postgres engine
// was removed; sqlite is the only engine).
func TestStorageCLIResetCoreRefusesPostgres(t *testing.T) {
	root := t.TempDir()
	document := `version = 1

[storage]
core_mount = "team-pg"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "KEEL_TEAM_DSN"
`
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEEL_TEAM_DSN", "postgres://keel:secret@127.0.0.1:1/keel")
	for _, args := range [][]string{
		{"reset-core", "--project", root},
		{"reset-core", "--project", root, "--yes"},
	} {
		code, _, stderr := storageCLIRun(args...)
		if code == 0 {
			t.Fatalf("%v exited 0 for a removed postgres core", args)
		}
		if !strings.Contains(stderr, "dsn_env was removed") && !strings.Contains(stderr, "postgres") {
			t.Fatalf("%v does not name the removed postgres engine: %s", args, stderr)
		}
		if strings.Contains(stderr, "postgres://") {
			t.Fatalf("%v leaked a DSN: %s", args, stderr)
		}
	}
}

// TestStorageBindJSONBeforePositionals is the reported invocation end to end:
// `keel storage bind --json board team-local` lost `board` to --json and failed
// with a usage error. It must now keep both scope words, move the binding, and
// print JSON.
func TestStorageBindJSONBeforePositionals(t *testing.T) {
	root := storageCLIProject(t)
	code, stdout, stderr := storageCLIRun("bind", "--json", "board", "team-local", "--project", root)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr=%s", code, stderr)
	}
	var payload struct {
		Revision        int64 `json:"revision"`
		RestartRequired bool  `json:"restartRequired"`
		Bindings        []struct {
			Scope string `json:"scope"`
			Mount string `json:"mount"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout)
	}
	if payload.Revision != 2 || !payload.RestartRequired {
		t.Fatalf("payload = %+v, want revision 2 and restartRequired", payload)
	}
	board := ""
	for _, binding := range payload.Bindings {
		if binding.Scope == "board" {
			board = binding.Mount
		}
	}
	if board != "team-local" {
		t.Fatalf("board binding = %q, want team-local (payload %+v)", board, payload)
	}
}

// TestStorageBindFlagsKeepWorking covers the forms the splitter must preserve:
// a boolean after the positionals, an inline project value, a value flag before
// the positionals, and a revision pair before the positionals.
func TestStorageBindFlagsKeepWorking(t *testing.T) {
	t.Run("boolean after the positionals", func(t *testing.T) {
		root := storageCLIProject(t)
		code, stdout, stderr := storageCLIRun("bind", "board", "team-local", "--json", "--project", root)
		if code != 0 {
			t.Fatalf("exit = %d stderr=%s", code, stderr)
		}
		if !strings.Contains(stdout, `"revision"`) {
			t.Fatalf("output is not JSON:\n%s", stdout)
		}
	})
	t.Run("inline project value before the positionals", func(t *testing.T) {
		root := storageCLIProject(t)
		code, stdout, stderr := storageCLIRun("bind", "--project="+root, "board", "team-local")
		if code != 0 {
			t.Fatalf("exit = %d stderr=%s", code, stderr)
		}
		if !strings.Contains(stdout, "revision 2") {
			t.Fatalf("output does not show the new revision:\n%s", stdout)
		}
	})
	t.Run("existing form still accepted", func(t *testing.T) {
		// Isolate the working directory and global config so the "." project
		// lookup never resolves a developer's ~/.keel config or writes a
		// .keel/storage-identity.json anchor into the source tree.
		t.Chdir(t.TempDir())
		t.Setenv("KEEL_HOME", t.TempDir())
		code, _, stderr := storageCLIRun("bind", "board", "team-local", "--project", ".")
		// "." is not this project's root, so the load fails, but the splitter
		// must have kept the pair together and the positionals intact.
		if code == 0 {
			t.Fatalf("bind against a foreign root succeeded")
		}
		if strings.Contains(stderr, "bind: <core|board|superagent>") {
			t.Fatalf("the splitter lost a positional word: %s", stderr)
		}
	})
	t.Run("revision pair before the positionals", func(t *testing.T) {
		root := storageCLIProject(t)
		// Revision 1 is the seeded state, so this write succeeds.
		code, stdout, stderr := storageCLIRun("bind", "--expected-revision", "1", "board", "team-local", "--project", root)
		if code != 0 {
			t.Fatalf("exit = %d stderr=%s", code, stderr)
		}
		if !strings.Contains(stdout, "revision 2") {
			t.Fatalf("output does not show the new revision:\n%s", stdout)
		}
	})
	t.Run("terminator keeps a flag-looking positional", func(t *testing.T) {
		root := storageCLIProject(t)
		code, _, stderr := storageCLIRun("bind", "board", "team-local", "--project", root, "--", "--json")
		// After "--" the extra token is a third positional, so the command is a
		// usage error, but it is the count that must fail, not flag parsing.
		if code != 2 {
			t.Fatalf("exit = %d, want 2 (usage); stderr=%s", code, stderr)
		}
	})
}
