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

func TestFailedMountSecretIsTypedAndNamesTheMount(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./local.db"

[[storage.mounts]]
name = "core-pg"
engine = "postgres"
dsn_env = "CORE_PG_DSN"

[[storage.mounts]]
name = "extra-pg"
engine = "postgres"
dsn_env = "EXTRA_PG_DSN"
schema = "extra_schema"
`)
	_, err := projectConfig(t, global, root, map[string]string{"CORE_PG_DSN": "postgres://core"})
	var secretErr *SecretError
	if !errors.As(err, &secretErr) {
		t.Fatalf("error = %v, want *SecretError", err)
	}
	// The SECOND mount's variable is missing; the error names its position.
	if secretErr.Key != "storage.mounts[2].dsn_env" || secretErr.Env != "EXTRA_PG_DSN" {
		t.Fatalf("SecretError = %+v, want the second mount", secretErr)
	}
	if strings.Contains(err.Error(), "postgres://") {
		t.Fatalf("secret error leaks a value: %v", err)
	}
}

func TestPerMountSecretsAreIsolated(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./local.db"

[[storage.mounts]]
name = "core-pg"
engine = "postgres"
dsn_env = "CORE_PG_DSN"

[[storage.mounts]]
name = "board-pg"
engine = "postgres"
dsn_env = "BOARD_PG_DSN"
schema = "board_schema"
`)
	project, err := projectConfig(t, global, root, map[string]string{
		"CORE_PG_DSN":  "postgres://core-db",
		"BOARD_PG_DSN": "postgres://board-db",
	})
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if got, ok := project.Secrets.DSNFor("core-pg"); !ok || got != "postgres://core-db" {
		t.Fatalf("core secret = %q", got)
	}
	if got, ok := project.Secrets.DSNFor("board-pg"); !ok || got != "postgres://board-db" {
		t.Fatalf("board secret = %q", got)
	}
	if _, ok := project.Secrets.DSNFor("local"); ok {
		t.Fatal("a sqlite mount has no DSN")
	}
	// The core is SQLite, so the legacy single-DSN mirror stays empty even
	// though external postgres mounts have resolved DSNs.
	if project.Secrets.DSN != "" {
		t.Fatalf("legacy DSN mirror = %q, want empty for a SQLite core", project.Secrets.DSN)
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
		{
			name: "two postgres mounts one env and schema",
			body: `version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./keel.db"

[[storage.mounts]]
name = "a"
engine = "postgres"
dsn_env = "PG_DSN"
schema = "keel_core"

[[storage.mounts]]
name = "b"
engine = "postgres"
dsn_env = "PG_DSN"
schema = "keel_core"
`,
			want: "same location",
		},
		{
			name: "two postgres mounts one env different schema",
			body: `version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./keel.db"

[[storage.mounts]]
name = "a"
engine = "postgres"
dsn_env = "PG_DSN"
schema = "keel_core"

[[storage.mounts]]
name = "b"
engine = "postgres"
dsn_env = "PG_DSN"
schema = "keel_board"
`,
			want: "",
		},
		{
			name: "one sqlite one postgres never collide",
			body: `version = 1

[storage]
core_mount = "a"

[[storage.mounts]]
name = "a"
engine = "sqlite"
path = "./keel.db"

[[storage.mounts]]
name = "b"
engine = "postgres"
dsn_env = "PG_DSN"
`,
			want: "",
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

func TestMountPostgresSchemaIsNotResolvedAsAPath(t *testing.T) {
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

[[storage.mounts]]
name = "pg"
engine = "postgres"
dsn_env = "PG_DSN"
schema = "keel_team"

[storage.mounts.namespaces]
board = "adopted_board"
`)
	project, err := projectConfig(t, global, root, map[string]string{"PG_DSN": "postgres://localhost/keel"})
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	mount := project.Config.Storage.Mounts[1]
	if mount.Postgres.Schema != "keel_team" {
		t.Fatalf("schema = %q, want the identifier unchanged", mount.Postgres.Schema)
	}
	if mount.Namespaces["board"] != "adopted_board" {
		t.Fatalf("board schema override = %q", mount.Namespaces["board"])
	}
}

// TestPostgresCoreMountIsRejected pins the Owner decision (issue #679): the
// contract kernel binds only github.com/liustack/sqlite, so storage.core_mount
// MUST name a sqlite mount. A postgres mount remains legal as an external
// provider for board/superagent/plugins namespaces.
func TestPostgresCoreMountIsRejected(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "team-pg"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "PG_DSN"
`)
	_, err := projectConfig(t, global, root, map[string]string{"PG_DSN": "postgres://localhost/keel"})
	if !errors.Is(err, storageengine.ErrPostgresCoreMount) {
		t.Fatalf("error = %v, want ErrPostgresCoreMount", err)
	}
	var configErr *Error
	if !errors.As(err, &configErr) || configErr.Key != "storage.core_mount" {
		t.Fatalf("error key = %+v, want storage.core_mount", configErr)
	}
	if !strings.Contains(err.Error(), "board/superagent/plugins") {
		t.Fatalf("error does not explain the allowed use: %v", err)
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
