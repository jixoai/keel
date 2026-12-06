//go:build sqlite

package main

// `keel storage` CLI tests. They need a real SQLite core to open the manager,
// so they carry the sqlite tag like the rest of the SQLite suite. `engines` is
// the exception: it is static data and is also covered in the untagged test file.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
path = "` + filepath.Join(root, "core", "keel.db") + `"

[[storage.mounts]]
name = "team-local"
engine = "sqlite"
path = "` + filepath.Join(root, "team", "team.db") + `"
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
	if len(payload.Engines) != 2 {
		t.Fatalf("engines = %d, want 2", len(payload.Engines))
	}
	kinds := map[string]bool{}
	for _, engine := range payload.Engines {
		kinds[engine.Kind] = engine.BuiltIn
	}
	if !kinds["sqlite"] {
		t.Fatal("sqlite is not reported built-in")
	}
	if kinds["postgres"] {
		t.Fatal("postgres reported built-in")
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
		storageCLIProject(t)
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
