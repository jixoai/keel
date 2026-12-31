package deploymentconfig

// Tests for the mount schema: strict decoding, legacy-key refusal, per-mount
// secrets, cross-mount uniqueness and path origins. The older
// load_test.go cases cover the surrounding document; this file owns the
// [[storage.mounts]] contract.

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/storageengine"
)

func TestLegacyStorageKeysAreRefusedWithExample(t *testing.T) {
	cases := map[string]string{
		"storage.backend":                          "version = 1\n[storage]\nbackend = \"postgres\"\n",
		"storage.profile":                          "version = 1\n[storage]\nprofile = \"single\"\n",
		"storage.dsn_env":                          "version = 1\n[storage]\ndsn_env = \"KEEL_DSN\"\n",
		"storage.sqlite_control":                   "version = 1\n[storage]\nsqlite_control = \"control.db\"\n",
		"storage.sqlite_tenants":                   "version = 1\n[storage]\nsqlite_tenants = \"tenants\"\n",
		"storage.sqlite_busy_timeout":              "version = 1\n[storage]\nsqlite_busy_timeout = \"5s\"\n",
		"storage.wal_limit":                        "version = 1\n[storage]\nwal_limit = \"64MiB\"\n",
		"storage.sqlite_fail_closed_on_sync_error": "version = 1\n[storage]\nsqlite_fail_closed_on_sync_error = true\n",
		"storage.disable_rls":                      "version = 1\n[storage]\ndisable_rls = true\n",
	}
	for wantKey, body := range cases {
		t.Run(wantKey, func(t *testing.T) {
			global := globalFor(t, t.TempDir(), "version = 1\n")
			root := t.TempDir()
			writeConfig(t, filepath.Join(root, ProjectFileName), body)
			_, err := projectConfig(t, global, root, map[string]string{"KEEL_DSN": "postgres://localhost/keel"})
			if err == nil {
				t.Fatalf("%s was accepted", wantKey)
			}
			var configErr *Error
			if !errors.As(err, &configErr) {
				t.Fatalf("%s: error = %v, want *Error", wantKey, err)
			}
			if configErr.Key != wantKey {
				t.Fatalf("%s: error key = %q, want the exact key", wantKey, configErr.Key)
			}
			// The message must be a replacement instruction, not a decode error.
			if !strings.Contains(err.Error(), "[[storage.mounts]]") ||
				!strings.Contains(err.Error(), `core_mount = "local"`) {
				t.Fatalf("%s: error does not carry a mount example: %v", wantKey, err)
			}
			// The old value is not translated into a mount.
			if strings.Contains(err.Error(), "was translated") {
				t.Fatalf("%s: error claims a translation: %v", wantKey, err)
			}
		})
	}
}

func TestMountCrossUniqueness(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "two sqlite mounts one path",
			body: `version = 1

[storage]
core_mount = "a"

[[storage.mounts]]
name = "a"
engine = "sqlite"
path = "./same.db"

[[storage.mounts]]
name = "b"
engine = "sqlite"
path = "./same.db"
`,
			want: "same location",
		},
		{
			name: "two sqlite mounts same path different spelling",
			body: `version = 1

[storage]
core_mount = "a"

[[storage.mounts]]
name = "a"
engine = "sqlite"
path = "./data/../same.db"

[[storage.mounts]]
name = "b"
engine = "sqlite"
path = "./same.db"
`,
			want: "same location",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			global := globalFor(t, t.TempDir(), "version = 1\n")
			root := t.TempDir()
			writeConfig(t, filepath.Join(root, ProjectFileName), test.body)
			_, err := projectConfig(t, global, root, map[string]string{"PG_DSN": "postgres://localhost/keel"})
			if test.want == "" {
				if err != nil {
					t.Fatalf("valid mount set rejected: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("duplicate location accepted")
			}
			if !errors.Is(err, ErrDuplicateMountLocation) {
				t.Fatalf("error = %v, want ErrDuplicateMountLocation", err)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error %q does not mention %q", err, test.want)
			}
		})
	}
}

func TestMountNamespacesOverrideResolvesLikeAPath(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"

[storage.mounts.namespaces]
board = "../adopted/board.db"
superagent = "./superagent.db"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	mount := project.Config.Storage.Mounts[0]
	if got, want := mount.Namespaces["board"], filepath.Join(filepath.Dir(root), "adopted", "board.db"); got != want {
		t.Fatalf("board override = %q, want %q", got, want)
	}
	if got, want := mount.Namespaces["superagent"], filepath.Join(root, "superagent.db"); got != want {
		t.Fatalf("superagent override = %q, want %q", got, want)
	}
}

func TestRemovedPostgresMountKeysAreRefusedByName(t *testing.T) {
	cases := []struct{ key, body string }{
		{"dsn_env", "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"./keel.db\"\ndsn_env = \"PG_DSN\"\n"},
		{"schema", "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"./keel.db\"\nschema = \"keel_team\"\n"},
		{"profile", "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"./keel.db\"\nprofile = \"cluster\"\n"},
		{"max_conns", "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"./keel.db\"\nmax_conns = 8\n"},
		{"disable_rls", "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"./keel.db\"\ndisable_rls = true\n"},
	}
	for _, test := range cases {
		t.Run(test.key, func(t *testing.T) {
			global := globalFor(t, t.TempDir(), "version = 1\n")
			root := t.TempDir()
			writeConfig(t, filepath.Join(root, ProjectFileName), test.body)
			_, err := projectConfig(t, global, root, nil)
			if err == nil {
				t.Fatalf("%s was accepted", test.key)
			}
			if !strings.Contains(err.Error(), test.key+" was removed") {
				t.Fatalf("%s: error = %v, want the removed key named", test.key, err)
			}
			var configErr *Error
			if !errors.As(err, &configErr) || configErr.Key != "storage.mounts[0]."+test.key {
				t.Fatalf("%s: error key = %+v", test.key, configErr)
			}
		})
	}
}

// TestPostgresEngineIsRefused pins the Owner decision (issue #749): the
// postgres engine is removed completely; engine = "postgres" is refused at
// config load with a typed unknown-engine error before anything is opened.
func TestPostgresEngineIsRefused(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "team-pg"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
`)
	_, err := projectConfig(t, global, root, nil)
	if err == nil {
		t.Fatal("engine=postgres accepted; the engine is removed")
	}
	if !errors.Is(err, storageengine.ErrUnknownEngine) {
		t.Fatalf("error = %v, want ErrUnknownEngine", err)
	}
	var configErr *Error
	if !errors.As(err, &configErr) || configErr.Key != "storage.mounts[0]" {
		t.Fatalf("error key = %+v, want storage.mounts[0]", configErr)
	}
	if !strings.Contains(err.Error(), "sqlite") {
		t.Fatalf("error does not name sqlite as the supported engine: %v", err)
	}
}

func TestMountDurationsAndLimitsRoundTrip(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./keel.db"
tenants = "./tenants"
busy_timeout = "2500ms"
wal_limit = "8MiB"
synchronous = "full"
fail_closed_on_sync_error = true
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	mount := project.Config.Storage.Mounts[0].SQLite
	if mount.BusyTimeout != 2500*time.Millisecond {
		t.Fatalf("busy_timeout = %s", mount.BusyTimeout)
	}
	if mount.WALLimit == nil || *mount.WALLimit != 8<<20 {
		t.Fatalf("wal_limit = %v", mount.WALLimit)
	}
	if mount.Synchronous != "full" {
		t.Fatalf("synchronous = %q (normalized case must be left to the engine)", mount.Synchronous)
	}
	if mount.FailClosedOnSyncError == nil || !*mount.FailClosedOnSyncError {
		t.Fatalf("fail_closed = %v", mount.FailClosedOnSyncError)
	}
}

func TestCoreMountAbsentFromDeclaredMounts(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "missing"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./keel.db"
`)
	_, err := projectConfig(t, global, root, nil)
	if err == nil {
		t.Fatal("unknown core mount accepted")
	}
	if !errors.Is(err, storageengine.ErrUnknownCoreMount) {
		t.Fatalf("error = %v, want ErrUnknownCoreMount", err)
	}
	// No database file is created by loading a config.
	if _, statErr := filepath.Glob(filepath.Join(root, "keel.db")); statErr != nil {
		t.Fatalf("glob: %v", statErr)
	}
}
