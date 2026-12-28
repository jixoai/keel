package deploymentconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/storageengine"
)

func writeConfig(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func envLookup(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
}

func globalFor(t *testing.T, dir, body string) *Global {
	t.Helper()
	path := writeConfig(t, filepath.Join(dir, "config.toml"), body)
	global, err := LoadGlobal(path, WithEnv(envLookup(nil)))
	if err != nil {
		t.Fatalf("LoadGlobal: %v", err)
	}
	return global
}

func projectConfig(t *testing.T, global *Global, root string, env map[string]string) (*Project, error) {
	t.Helper()
	return LoadProject(root, WithGlobal(global), WithEnv(envLookup(env)))
}

func TestPrecedenceGlobalProjectLocal(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[server]
addr = "127.0.0.1:1111"
auth = "local-only"
`)
	writeConfig(t, filepath.Join(root, "keel.toml"), `
version = 1

[server]
addr = "127.0.0.1:2222"
auth = "local-only"
`)
	writeConfig(t, filepath.Join(root, "keel.local.toml"), `
version = 1

[server]
addr = "127.0.0.1:3333"
auth = "local-only"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Config.Server.Addr != "127.0.0.1:3333" {
		t.Fatalf("addr = %q, want the local value", project.Config.Server.Addr)
	}
	source, ok := project.Evidence.Source("server.addr")
	if !ok || source.Layer != LayerLocal || source.File != filepath.Join(root, LocalFileName) || source.Dir != root {
		t.Fatalf("server.addr source = %+v, want local file in %s", source, root)
	}

	// Without the local layer the project value wins.
	if err := os.Remove(filepath.Join(root, LocalFileName)); err != nil {
		t.Fatal(err)
	}
	project, err = projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject without local: %v", err)
	}
	if project.Config.Server.Addr != "127.0.0.1:2222" {
		t.Fatalf("addr = %q, want the project value", project.Config.Server.Addr)
	}
	if source, _ := project.Evidence.Source("server.addr"); source.Layer != LayerProject {
		t.Fatalf("server.addr source = %+v, want project", source)
	}

	// Without keel.toml the global value is inherited.
	if err := os.Remove(filepath.Join(root, ProjectFileName)); err != nil {
		t.Fatal(err)
	}
	project, err = projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject without project file: %v", err)
	}
	if project.Config.Server.Addr != "127.0.0.1:1111" {
		t.Fatalf("addr = %q, want the global value", project.Config.Server.Addr)
	}
	if source, _ := project.Evidence.Source("server.addr"); source.Layer != LayerGlobal || source.File != global.Path {
		t.Fatalf("server.addr source = %+v, want global %s", source, global.Path)
	}
}

func TestProjectWithoutKeelTomlInheritsGlobalAndCreatesNothing(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[project]
name = "inherited"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"

[server]
auth = "local-only"
`)
	before, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 0 {
		t.Fatalf("project directory not empty before load: %v", before)
	}
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Config.Project.Name != "inherited" {
		t.Fatalf("name = %q, want inherited global value", project.Config.Project.Name)
	}
	if project.Config.Server.Auth != AuthLocalOnly {
		t.Fatalf("auth = %q", project.Config.Server.Auth)
	}
	if project.Config.Storage.CoreMount != "local" {
		t.Fatalf("core_mount = %q, want local", project.Config.Storage.CoreMount)
	}
	wantControl := filepath.Join(globalDir, "data", "control.db")
	if len(project.Config.Storage.Mounts) != 1 || project.Config.Storage.Mounts[0].SQLite == nil {
		t.Fatalf("mounts = %+v, want one sqlite mount", project.Config.Storage.Mounts)
	}
	if got := project.Config.Storage.Mounts[0].SQLite.Path; got != wantControl {
		t.Fatalf("mount path = %q, want %q (global file origin)", got, wantControl)
	}
	if got, want := project.Config.Storage.Mounts[0].SQLite.Tenants, filepath.Join(globalDir, "data", "tenants"); got != want {
		t.Fatalf("mount tenants = %q, want %q (global file origin)", got, want)
	}
	if project.Home != root {
		t.Fatalf("home = %q, want project root %q without roots", project.Home, root)
	}
	after, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("startup created files in the project directory: %v", after)
	}
}

func TestTablesDeepMergeScalarsOverride(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[modules.board]
enabled = true
file_hosts = ["files.example.com"]

[server]
auth = "local-only"
`)
	writeConfig(t, filepath.Join(root, LocalFileName), `
version = 1

[modules.board]
provider_hosts = ["api.example.com"]

[server]
tenant = "11111111-2222-3333-4444-555555555555"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if !project.Config.Modules.Board.Enabled {
		t.Fatal("board.enabled was lost in the table merge")
	}
	// The table merged: the project-declared host list survived while the local
	// overlay added the provider list.
	if len(project.Config.Modules.Board.FileHosts) != 1 ||
		project.Config.Modules.Board.FileHosts[0] != "files.example.com" {
		t.Fatalf("board.file_hosts = %+v, want the project value", project.Config.Modules.Board.FileHosts)
	}
	if len(project.Config.Modules.Board.ProviderHosts) != 1 ||
		project.Config.Modules.Board.ProviderHosts[0] != "api.example.com" {
		t.Fatalf("board.provider_hosts = %+v, want the local value", project.Config.Modules.Board.ProviderHosts)
	}
	if project.Config.Server.Auth != AuthLocalOnly {
		t.Fatalf("server.auth = %q, want the project value", project.Config.Server.Auth)
	}
	if project.Config.Server.Tenant != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("server.tenant = %q", project.Config.Server.Tenant)
	}
	if source, _ := project.Evidence.Source("modules.board.provider_hosts"); source.Layer != LayerLocal {
		t.Fatalf("board provider_hosts source = %+v, want local", source)
	}
}

func TestArraysReplaceWholesale(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[[plugins]]
id = "global-one"

[[plugins]]
id = "global-two"
`)
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
roots = ["a", "b"]

[[plugins]]
id = "project-one"

[[plugins]]
id = "project-two"
`)
	writeConfig(t, filepath.Join(root, LocalFileName), `
version = 1

[project]
roots = ["c"]

[[plugins]]
id = "local-one"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if len(project.Config.Project.Roots) != 1 || project.Config.Project.Roots[0] != filepath.Join(root, "c") {
		t.Fatalf("roots = %v, want exactly [%s]", project.Config.Project.Roots, filepath.Join(root, "c"))
	}
	if project.Home != filepath.Join(root, "c") {
		t.Fatalf("home = %q, want the first root", project.Home)
	}
	if len(project.Config.Plugins) != 1 || project.Config.Plugins[0].ID != "local-one" {
		t.Fatalf("plugins = %+v, want exactly the local list", project.Config.Plugins)
	}
	if project.Config.Plugins[0].Runtime != "" || !project.Config.Plugins[0].Enabled {
		t.Fatalf("plugin defaults = %+v, want runtime inferred at assembly and enabled", project.Config.Plugins[0])
	}
	if source, _ := project.Evidence.Source("plugins"); source.Layer != LayerLocal {
		t.Fatalf("plugins source = %+v, want local", source)
	}
}

func TestLocalProjectsListReplacesGlobalList(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[[projects]]
root = "./billing"

[[projects]]
root = "./analytics"
`)
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[[projects]]
root = "./only-project"
`)
	wantProject := filepath.Join(root, "only-project")
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if len(project.Config.Projects) != 1 || project.Config.Projects[0].Root != wantProject {
		t.Fatalf("projects = %+v, want exactly [%s]", project.Config.Projects, wantProject)
	}
	if len(global.Config.Projects) != 2 || global.Config.Projects[0].Root != filepath.Join(globalDir, "billing") {
		t.Fatalf("global projects = %+v, want paths resolved against %s", global.Config.Projects, globalDir)
	}
	if source, _ := project.Evidence.Source("projects"); source.Layer != LayerProject {
		t.Fatalf("projects source = %+v, want project", source)
	}
}

func TestPathsKeepDeclaringOrigin(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/global.db"
tenants = "./data/global-tenants"

[assembly]
file = "./global-assembly.toml"
`)
	if got := global.Config.Storage.Mounts[0].SQLite.Path; got != filepath.Join(globalDir, "data", "global.db") {
		t.Fatalf("global mount path = %q", got)
	}

	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/project.db"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if got, want := project.Config.Storage.Mounts[0].SQLite.Path, filepath.Join(root, "data", "project.db"); got != want {
		t.Fatalf("project mount path = %q, want %q", got, want)
	}
	// Inherited paths keep the global origin.
	if got, want := project.Config.Assembly.File, filepath.Join(globalDir, "global-assembly.toml"); got != want {
		t.Fatalf("assembly.file = %q, want %q", got, want)
	}

	// The local overlay resolves against the local file's directory too.
	writeConfig(t, filepath.Join(root, LocalFileName), `
version = 1

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./local.db"
`)
	project, err = projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject with local: %v", err)
	}
	if got, want := project.Config.Storage.Mounts[0].SQLite.Path, filepath.Join(root, "local.db"); got != want {
		t.Fatalf("local mount path = %q, want %q", got, want)
	}
	if source, _ := project.Evidence.Source("storage.mounts"); source.Layer != LayerLocal {
		t.Fatalf("mounts source = %+v, want local", source)
	}
}

func TestSiblingPathsAreAccepted(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	parent := filepath.Dir(root)
	global := globalFor(t, globalDir, `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./control.db"
tenants = "./tenants"
`)
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
roots = [".", "../shared-skills", "../shared-plugins"]

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "../outside.db"

[assembly]
file = "../assembly.toml"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	wantRoots := []string{
		root,
		filepath.Join(parent, "shared-skills"),
		filepath.Join(parent, "shared-plugins"),
	}
	if len(project.Config.Project.Roots) != len(wantRoots) {
		t.Fatalf("roots = %v, want %v", project.Config.Project.Roots, wantRoots)
	}
	for index, want := range wantRoots {
		if project.Config.Project.Roots[index] != want {
			t.Fatalf("roots[%d] = %q, want %q", index, project.Config.Project.Roots[index], want)
		}
	}
	if project.Home != root {
		t.Fatalf("home = %q, want %q", project.Home, root)
	}
	if got, want := project.Config.Storage.Mounts[0].SQLite.Path, filepath.Join(parent, "outside.db"); got != want {
		t.Fatalf("mount path = %q, want %q", got, want)
	}
	if got, want := project.Config.Assembly.File, filepath.Join(parent, "assembly.toml"); got != want {
		t.Fatalf("assembly.file = %q, want %q", got, want)
	}
}

func TestEmptyPathsClearAndAmbiguousAreRejected(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[assembly]
file = ""
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("an explicit empty optional path must clear, not fail: %v", err)
	}
	if project.Config.Assembly.File != "" {
		t.Fatalf("assembly.file = %q, want empty", project.Config.Assembly.File)
	}

	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[assembly]
file = "   "
`)
	var pathErr *PathError
	if _, err := projectConfig(t, global, root, nil); !errors.As(err, &pathErr) || !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("whitespace-only path error = %v, want *PathError/ErrInvalidPath", err)
	}

	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[assembly]
file = "bad\u0000path"
`)
	if _, err := projectConfig(t, global, root, nil); !errors.As(err, &pathErr) || !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("NUL path error = %v, want *PathError/ErrInvalidPath", err)
	}

	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
roots = ["a", ""]
`)
	_, err = projectConfig(t, global, root, nil)
	if !errors.As(err, &pathErr) || !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("empty root error = %v, want *PathError/ErrInvalidPath", err)
	}
	if !strings.Contains(pathErr.Reason, "roots[1]") {
		t.Fatalf("empty root reason = %q", pathErr.Reason)
	}
}

func TestExplicitFalseModulesAndPluginsAreHonored(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[modules]
identity = false
placement = false

[modules.board]
enabled = false

[modules.superagent]
enabled = false

[[plugins]]
id = "keel.board"
enabled = false
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Config.Modules.Identity || project.Config.Modules.Placement ||
		project.Config.Modules.Board.Enabled || project.Config.Modules.Superagent.Enabled {
		t.Fatalf("explicit false modules were not honored: %+v", project.Config.Modules)
	}
	if len(project.Config.Plugins) != 1 || project.Config.Plugins[0].Enabled {
		t.Fatalf("explicit false plugin was not honored: %+v", project.Config.Plugins)
	}
}

func TestMountBusyTimeoutClearsInherited(t *testing.T) {
	for _, clear := range []string{`""`, `"0s"`} {
		t.Run(clear, func(t *testing.T) {
			globalDir := t.TempDir()
			root := t.TempDir()
			global := globalFor(t, globalDir, `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./control.db"
tenants = "./tenants"
busy_timeout = "5s"
`)
			writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./control.db"
busy_timeout = `+clear+`
`)
			project, err := projectConfig(t, global, root, nil)
			if err != nil {
				t.Fatalf("clear busy timeout: %v", err)
			}
			if got := project.Config.Storage.Mounts[0].SQLite.BusyTimeout; got != 0 {
				t.Fatalf("busy_timeout = %s, want cleared", got)
			}
		})
	}
}

// TestBoardStorageKeysAreRefused pins the destructive config change: the board
// no longer owns a backend/DSN/path/schema, and each removed key is refused by
// exact name with the replacement command.
func TestBoardStorageKeysAreRefused(t *testing.T) {
	cases := []struct{ key, body string }{
		{"modules.board.backend", "version = 1\n[modules.board]\nenabled = true\nbackend = \"sqlite\"\n"},
		{"modules.board.profile", "version = 1\n[modules.board]\nenabled = true\nprofile = \"single\"\n"},
		{"modules.board.dsn_env", "version = 1\n[modules.board]\nenabled = true\ndsn_env = \"BOARD_DSN\"\n"},
		{"modules.board.sqlite_path", "version = 1\n[modules.board]\nenabled = true\nsqlite_path = \"board.db\"\n"},
		{"modules.board.sqlite_busy_timeout", "version = 1\n[modules.board]\nsqlite_busy_timeout = \"2s\"\n"},
		{"modules.board.schema", "version = 1\n[modules.board]\nenabled = true\nschema = \"board\"\n"},
	}
	for _, test := range cases {
		t.Run(test.key, func(t *testing.T) {
			global := globalFor(t, t.TempDir(), "version = 1\n")
			root := t.TempDir()
			writeConfig(t, filepath.Join(root, ProjectFileName), test.body)
			_, err := projectConfig(t, global, root, map[string]string{"BOARD_DSN": "postgres://board"})
			if err == nil {
				t.Fatalf("%s was accepted", test.key)
			}
			var configErr *Error
			if !errors.As(err, &configErr) || configErr.Key != test.key {
				t.Fatalf("%s: error = %v, want the exact key", test.key, err)
			}
			if !strings.Contains(err.Error(), "keel storage bind board") {
				t.Fatalf("%s: error does not point at the binding command: %v", test.key, err)
			}
		})
	}
}

// TestSuperagentStorageKeysAreRefused is the same contract for the super-agent.
func TestSuperagentStorageKeysAreRefused(t *testing.T) {
	cases := []struct{ key, body string }{
		{"modules.superagent.sqlite_path", "version = 1\n[modules.superagent]\nsqlite_path = \"superagent.db\"\n"},
		{"modules.superagent.schema", "version = 1\n[modules.superagent]\nschema = \"keel_superagent\"\n"},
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
			var configErr *Error
			if !errors.As(err, &configErr) || configErr.Key != test.key {
				t.Fatalf("%s: error = %v, want the exact key", test.key, err)
			}
			if !strings.Contains(err.Error(), "keel storage bind superagent") {
				t.Fatalf("%s: error does not point at the binding command: %v", test.key, err)
			}
		})
	}
}

func TestStorageMountArrayReplacesInherited(t *testing.T) {
	t.Run("sqlite to postgres", func(t *testing.T) {
		globalDir := t.TempDir()
		root := t.TempDir()
		global := globalFor(t, globalDir, `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./control.db"
tenants = "./tenants"
`)
		writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "team-pg"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "SWITCH_DSN"
schema = "keel_team"
`)
		_, err := projectConfig(t, global, root, map[string]string{"SWITCH_DSN": "postgres://switch"})
		if err == nil {
			t.Fatal("a postgres core_mount override was accepted; the kernel binds only sqlite")
		}
		if !errors.Is(err, storageengine.ErrPostgresCoreMount) {
			t.Fatalf("sqlite->postgres override error = %v, want ErrPostgresCoreMount", err)
		}
		var configErr *Error
		if !errors.As(err, &configErr) || configErr.Key != "storage.core_mount" {
			t.Fatalf("sqlite->postgres override key = %+v, want storage.core_mount", configErr)
		}
	})

	t.Run("postgres to sqlite", func(t *testing.T) {
		globalDir := t.TempDir()
		root := t.TempDir()
		global := globalFor(t, globalDir, `
version = 1

[storage]
core_mount = "team-pg"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "SWITCH_DSN"
`)
		writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./control.db"
tenants = "./tenants"
`)
		project, err := projectConfig(t, global, root, nil)
		if err != nil {
			t.Fatalf("postgres->sqlite override: %v", err)
		}
		if project.Config.Storage.CoreMount != "local" || project.Config.Storage.Mounts[0].Engine != "sqlite" {
			t.Fatalf("storage = %+v", project.Config.Storage)
		}
		// An inherited postgres mount is gone with the replaced array, so its
		// env reference is never resolved.
		if len(project.Secrets.MountDSNs) != 0 || project.Secrets.DSN != "" {
			t.Fatalf("an unused inherited mount DSN was resolved: %+v", project.Secrets)
		}
	})
}

func TestStrictDecoding(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")

	cases := []struct {
		name string
		file string
		body string
		want []string
	}{
		{
			name: "unknown field",
			file: LocalFileName,
			body: "version = 1\nnot_a_key = true\n",
			want: []string{"not_a_key"},
		},
		{
			name: "unknown table",
			file: LocalFileName,
			body: "version = 1\n[nope]\nkey = 1\n",
			want: []string{"nope"},
		},
		{
			name: "wrong type",
			file: LocalFileName,
			body: "version = 1\n[server]\naddr = 42\n",
			want: []string{"addr"},
		},
		{
			name: "literal secret rejected",
			file: LocalFileName,
			body: "version = 1\n[storage]\nbackend = \"postgres\"\ndsn = \"postgres://user:pass@db/keel\"\n",
			want: []string{"dsn"},
		},
		{
			name: "unsupported version",
			file: LocalFileName,
			body: "version = 2\n",
			want: []string{"version", "unsupported version 2"},
		},
		{
			name: "missing version",
			file: ProjectFileName,
			body: "[project]\nname = \"x\"\n",
			want: []string{"version", "required"},
		},
		{
			name: "bad auth enum",
			file: LocalFileName,
			body: "version = 1\n[server]\nauth = \"sometimes\"\n",
			want: []string{"server.auth", "sometimes"},
		},
		{
			name: "daemon settings in project file",
			file: ProjectFileName,
			body: "version = 1\n[daemon]\nrestart = \"never\"\n",
			want: []string{"daemon", "global config"},
		},
		{
			name: "bad storage enum",
			file: LocalFileName,
			body: "version = 1\n[storage]\nbackend = \"mysql\"\n",
			want: []string{"storage.backend", "was removed"},
		},
		{
			name: "bad storage profile",
			file: LocalFileName,
			body: "version = 1\n[storage]\nprofile = \"ha\"\n",
			want: []string{"storage.profile", "was removed"},
		},
		{
			name: "bad storage duration",
			file: LocalFileName,
			body: "version = 1\n[storage]\nsqlite_busy_timeout = \"soon\"\n",
			want: []string{"storage.sqlite_busy_timeout", "was removed"},
		},
		{
			name: "old board backend key",
			file: LocalFileName,
			body: "version = 1\n[modules.board]\nbackend = \"duckdb\"\n",
			want: []string{"modules.board.backend", "keel storage bind board"},
		},
		{
			name: "old board profile key",
			file: LocalFileName,
			body: "version = 1\n[modules.board]\nprofile = \"ha\"\n",
			want: []string{"modules.board.profile", "keel storage bind board"},
		},
		{
			name: "bad superagent source",
			file: LocalFileName,
			body: "version = 1\n[modules.superagent]\nsource = \"feishu\"\n",
			want: []string{"modules.superagent.source", "feishu"},
		},
		{
			name: "bad superagent interval",
			file: LocalFileName,
			body: "version = 1\n[modules.superagent]\ninterval = \"soon\"\n",
			want: []string{"modules.superagent.interval", "invalid"},
		},
		{
			name: "bad plugin runtime",
			file: LocalFileName,
			body: "version = 1\n[[plugins]]\nid = \"p\"\nruntime = \"wasm\"\n",
			want: []string{"plugins[0].runtime", "wasm"},
		},
		{
			name: "plugin without id",
			file: LocalFileName,
			body: "version = 1\n[[plugins]]\nruntime = \"inproc\"\n",
			want: []string{"plugins[0].id"},
		},
		{
			name: "project entry without root",
			file: LocalFileName,
			body: "version = 1\n[[projects]]\nisolate = true\n",
			want: []string{"projects[0].root"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			writeConfig(t, filepath.Join(root, ProjectFileName), "version = 1\n")
			writeConfig(t, filepath.Join(root, test.file), test.body)
			_, err := projectConfig(t, global, root, nil)
			if err == nil {
				t.Fatal("LoadProject succeeded, want a strict decode error")
			}
			var configErr *Error
			if !errors.As(err, &configErr) {
				t.Fatalf("error = %v, want *Error", err)
			}
			if configErr.File != filepath.Join(root, test.file) {
				t.Fatalf("error file = %q, want %q", configErr.File, filepath.Join(root, test.file))
			}
			for _, fragment := range test.want {
				if !strings.Contains(err.Error(), fragment) {
					t.Fatalf("error %q does not contain %q", err, fragment)
				}
			}
		})
	}
}

func TestSecretsFailClosedAndNeverAppear(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./local.db"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "KEEL_TEST_DSN"

`)

	_, err := projectConfig(t, global, root, nil)
	var secretErr *SecretError
	if !errors.As(err, &secretErr) {
		t.Fatalf("missing secret error = %v, want *SecretError", err)
	}
	if secretErr.Env != "KEEL_TEST_DSN" || secretErr.Key != "storage.mounts[1].dsn_env" {
		t.Fatalf("SecretError = %+v", secretErr)
	}
	if strings.Contains(err.Error(), "postgres://") {
		t.Fatalf("error leaks a secret value: %v", err)
	}

	project, err := projectConfig(t, global, root, map[string]string{
		"KEEL_TEST_DSN": "postgres://keel:super-secret@db/keel",
	})
	if err != nil {
		t.Fatalf("LoadProject with secrets: %v", err)
	}
	if dsn, ok := project.Secrets.DSNFor("team-pg"); !ok || dsn != "postgres://keel:super-secret@db/keel" {
		t.Fatalf("mount secret not resolved: %+v", project.Secrets.MountDSNs)
	}
	rendered := fmt.Sprintf("%+v", project.Config)
	if strings.Contains(rendered, "super-secret") {
		t.Fatalf("effective config contains a secret value: %s", rendered)
	}
	if project.Config.Storage.Mounts[1].Postgres.DSNEnv != "KEEL_TEST_DSN" {
		t.Fatalf("config should keep the env reference, got %q", project.Config.Storage.Mounts[1].Postgres.DSNEnv)
	}

	// An empty variable is the same failure as a missing one.
	_, err = projectConfig(t, global, root, map[string]string{
		"KEEL_TEST_DSN":       "   ",
		"KEEL_TEST_MCP_TOKEN": "mcp-secret",
	})
	if !errors.As(err, &secretErr) || secretErr.Env != "KEEL_TEST_DSN" {
		t.Fatalf("empty secret error = %v, want SecretError for KEEL_TEST_DSN", err)
	}
}

func TestMergedValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "legacy storage backend rejected",
			body: "version = 1\n[storage]\nbackend = \"postgres\"\n",
			want: "storage.backend",
		},
		{
			name: "legacy storage dsn_env rejected",
			body: "version = 1\n[storage]\ndsn_env = \"KEEL_TEST_DSN\"\n",
			want: "storage.dsn_env",
		},
		{
			name: "legacy sqlite_control rejected",
			body: "version = 1\n[storage]\nbackend = \"sqlite\"\n",
			want: "storage.backend",
		},
		{
			name: "legacy sqlite_tenants rejected",
			body: "version = 1\n[storage]\nsqlite_tenants = \"tenants\"\n",
			want: "storage.sqlite_tenants",
		},
		{
			name: "legacy storage profile rejected",
			body: "version = 1\n[storage]\nprofile = \"cluster\"\n",
			want: "storage.profile",
		},
		{
			name: "legacy storage disable_rls rejected",
			body: "version = 1\n[storage]\ndisable_rls = true\n",
			want: "storage.disable_rls",
		},
		{
			name: "legacy wal_limit rejected",
			body: "version = 1\n[storage]\nwal_limit = \"64MiB\"\n",
			want: "storage.wal_limit",
		},
		{
			name: "mount without engine",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\npath = \"control.db\"\n",
			want: "engine",
		},
		{
			name: "mount without name",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nengine = \"sqlite\"\npath = \"control.db\"\n",
			want: "name",
		},
		{
			name: "mount bad engine",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"mysql\"\npath = \"control.db\"\n",
			want: "mysql",
		},
		{
			name: "mount sqlite missing path",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\n",
			want: "path",
		},
		{
			name: "mount engine keys mixed",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"control.db\"\ndsn_env = \"KEEL_TEST_DSN\"\n",
			want: "postgres",
		},
		{
			name: "mount duplicate name",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"a.db\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"b.db\"\n",
			want: "declared twice",
		},
		{
			name: "mount core missing",
			body: "version = 1\n[storage]\ncore_mount = \"absent\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"a.db\"\n",
			want: "absent",
		},
		{
			name: "mount core mount without mounts",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n",
			want: "core_mount",
		},
		{
			name: "mount duplicate location",
			body: "version = 1\n[storage]\ncore_mount = \"a\"\n[[storage.mounts]]\nname = \"a\"\nengine = \"sqlite\"\npath = \"same.db\"\n[[storage.mounts]]\nname = \"b\"\nengine = \"sqlite\"\npath = \"same.db\"\n",
			want: "same location",
		},
		{
			name: "mount namespace collision",
			body: "version = 1\n[storage]\ncore_mount = \"a\"\n[[storage.mounts]]\nname = \"a\"\nengine = \"sqlite\"\npath = \"a.db\"\n[storage.mounts.namespaces]\nboard = \"shared.db\"\nsuperagent = \"shared.db\"\n",
			want: "same location",
		},
		{
			name: "mount bad schema",
			body: "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"local.db\"\n[[storage.mounts]]\nname = \"pg\"\nengine = \"postgres\"\ndsn_env = \"PG_DSN\"\nschema = \"Bad.Schema\"\n",
			want: "schema",
		},
		{
			name: "mount postgres core rejected",
			body: "version = 1\n[storage]\ncore_mount = \"pg\"\n[[storage.mounts]]\nname = \"pg\"\nengine = \"postgres\"\ndsn_env = \"PG_DSN\"\n",
			want: "postgres cannot be the core mount",
		},
		{
			// An enabled board no longer needs a backend: its mount binding
			// supplies storage, so the only board-local rule left is the host
			// allowlist.
			name: "board storage key refused",
			body: "version = 1\n[modules.board]\nenabled = true\nbackend = \"postgres\"\n",
			want: "keel storage bind board",
		},
		{
			name: "board empty host",
			body: "version = 1\n[modules.board]\nenabled = true\nfile_hosts = [\"a\", \"\"]\n",
			want: "file_hosts[1]",
		},
		{
			name: "superagent requires board",
			body: "version = 1\n[modules.board]\nenabled = false\n[modules.superagent]\nenabled = true\nsource = \"fixture\"\norchestrator_bot = \"o\"\nworker_bot = \"w\"\n",
			want: "requires modules.board",
		},
		{
			name: "superagent github repo required",
			body: "version = 1\n[modules.board]\nenabled = true\n[modules.superagent]\nenabled = true\nsource = \"github\"\norchestrator_bot = \"o\"\nworker_bot = \"w\"\n",
			want: "modules.superagent.repo",
		},
		{
			name: "superagent bots required",
			body: "version = 1\n[modules.board]\nenabled = true\n[modules.superagent]\nenabled = true\nsource = \"fixture\"\n",
			want: "orchestrator_bot",
		},
		{
			name: "superagent interval",
			body: "version = 1\n[modules.board]\nenabled = true\n[modules.superagent]\nenabled = true\nsource = \"fixture\"\norchestrator_bot = \"o\"\nworker_bot = \"w\"\ninterval = \"500ms\"\n",
			want: "at least 1s",
		},
		{
			name: "superagent session uuid",
			body: "version = 1\n[modules.board]\nenabled = true\n[modules.superagent]\nenabled = true\nsource = \"fixture\"\norchestrator_bot = \"o\"\nworker_bot = \"w\"\norchestrator_session = \"not-a-uuid\"\n",
			want: "UUID",
		},
		{
			name: "empty actor",
			body: "version = 1\n[modules.board]\nenabled = true\n[modules.superagent]\nenabled = true\nsource = \"fixture\"\norchestrator_bot = \"o\"\nworker_bot = \"w\"\nallowed_actors = [\"a\", \"\"]\n",
			want: "allowed_actors[1]",
		},
		{
			name: "negative board limit",
			body: "version = 1\n[modules.board]\nenabled = true\nmax_files = -1\n",
			want: "max_files",
		},
		{
			name: "invalid board duration",
			body: "version = 1\n[modules.board]\nenabled = true\nfile_timeout = \"soon\"\n",
			want: "modules.board.file_timeout",
		},
		{
			name: "tenant uuid",
			body: "version = 1\n[server]\ntenant = \"not-a-uuid\"\n",
			want: "server.tenant",
		},
		{
			name: "auth required needs tenant",
			body: "version = 1\n[server]\nauth = \"required\"\n",
			want: "tenant is required for auth=required",
		},
		{
			name: "auth off needs insecure",
			body: "version = 1\n[server]\nauth = \"off\"\n",
			want: "server.insecure",
		},
		{
			name: "addr must be host port",
			body: "version = 1\n[server]\nauth = \"local-only\"\naddr = \"not-an-address\"\n",
			want: "server.addr",
		},
		{
			name: "duplicate plugin",
			body: "version = 1\n[[plugins]]\nid = \"same\"\n[[plugins]]\nid = \"same\"\n",
			want: "appears twice",
		},
		{
			name: "empty root entry",
			body: "version = 1\n[project]\nroots = [\"a\", \"\"]\n",
			want: "roots[1]",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			globalDir := t.TempDir()
			root := t.TempDir()
			global := globalFor(t, globalDir, "version = 1\n")
			writeConfig(t, filepath.Join(root, ProjectFileName), test.body)
			_, err := projectConfig(t, global, root, map[string]string{"KEEL_TEST_DSN": "postgres://example"})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

// TestSuperagentRidesTheDefaultOnBoard pins the issue #146 upgrade path: an
// existing superagent deployment that never declared [modules.board] keeps
// working because the board it requires is now on by default.
func TestSuperagentRidesTheDefaultOnBoard(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[modules.superagent]
enabled = true
source = "fixture"
orchestrator_bot = "o"
worker_bot = "w"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if !project.Config.Modules.Board.Enabled || !project.Config.Modules.Superagent.Enabled {
		t.Fatalf("modules = %+v, want board (default) and superagent enabled", project.Config.Modules)
	}
}

func TestLocalOverlayWithoutVersion(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[server]
auth = "local-only"
`)
	// A minimal local overlay: no version, only the keys it changes.
	writeConfig(t, filepath.Join(root, LocalFileName), `
[server]
tenant = "11111111-2222-3333-4444-555555555555"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject with minimal local overlay: %v", err)
	}
	if project.Config.Server.Auth != AuthLocalOnly {
		t.Fatalf("auth = %q, want the project value", project.Config.Server.Auth)
	}
	if project.Config.Server.Tenant != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("tenant = %q, want the local override", project.Config.Server.Tenant)
	}
	if source, _ := project.Evidence.Source("server.tenant"); source.Layer != LayerLocal {
		t.Fatalf("server.tenant source = %+v, want local", source)
	}
}

func TestSQLiteStorageAndBoardValidation(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"
busy_timeout = "5s"

[modules.board]
enabled = true
file_timeout = "1500ms"
file_hosts = ["files.example.com"]
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	storage := project.Config.Storage
	if storage.CoreMount != "local" || len(storage.Mounts) != 1 {
		t.Fatalf("storage = %+v, want one local mount", storage)
	}
	mount := storage.Mounts[0]
	if mount.Engine != "sqlite" || mount.SQLite == nil {
		t.Fatalf("mount = %+v, want a sqlite mount", mount)
	}
	if mount.SQLite.Path != filepath.Join(root, "data", "control.db") ||
		mount.SQLite.Tenants != filepath.Join(root, "data", "tenants") {
		t.Fatalf("mount paths = %q / %q", mount.SQLite.Path, mount.SQLite.Tenants)
	}
	if mount.SQLite.BusyTimeout != 5*time.Second {
		t.Fatalf("busy_timeout = %s", mount.SQLite.BusyTimeout)
	}
	board := project.Config.Modules.Board
	if !board.Enabled {
		t.Fatalf("board = %+v, want enabled", board)
	}
	// Module config keeps behaviour only; storage is the binding's job.
	if board.FileTimeout != 1500*time.Millisecond {
		t.Fatalf("board file_timeout = %s", board.FileTimeout)
	}
	if len(board.FileHosts) != 1 || board.FileHosts[0] != "files.example.com" {
		t.Fatalf("board file_hosts = %+v", board.FileHosts)
	}
}

func TestFullSchemaRoundTrip(t *testing.T) {
	tenant := uuid.NewString()
	boardSession := uuid.NewString()
	env := map[string]string{
		"FULL_DSN":       "postgres://keel:secret@core/keel",
		"FULL_BOARD_DSN": "postgres://keel:secret@board/keel",
		"FULL_SA_TOKEN":  "sa-token-secret",
		"FULL_MCP_TOKEN": "mcp-token-secret",
	}
	t.Run("postgres external mount", func(t *testing.T) {
		globalDir := t.TempDir()
		root := t.TempDir()
		parent := filepath.Dir(root)
		global := globalFor(t, globalDir, `
version = 1

[daemon]
log_dir = "./logs"
restart = "always"
`)
		writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[[projects]]
root = "."
isolate = true

[project]
name = "full"
roots = [".", "../shared"]

[server]
addr = "127.0.0.1:19999"
auth = "local-only"
insecure = true
tenant = "`+tenant+`"

[assembly]
file = "./assembly.toml"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/local.db"

[[storage.mounts]]
name = "core-pg"
engine = "postgres"
profile = "cluster"
dsn_env = "FULL_DSN"
schema = "keel_core"
disable_rls = true

[modules]
identity = true
placement = true

[modules.board]
enabled = true
file_hosts = ["files.example.com"]
provider_hosts = ["api.example.com"]
max_file_bytes = 1024
max_files = 2
max_links = 3
max_webhook_bytes = 4096
file_timeout = "5s"

[modules.superagent]
enabled = true
source = "github"
repo = "acme/repo"
token_env = "FULL_SA_TOKEN"
initial_cursor = "cursor-1"
orchestrator_bot = "orch"
worker_bot = "worker"
allowed_actors = ["alice", "bob"]
interval = "30s"
slots = 2
human_slots = 1
orchestrator_session = "`+boardSession+`"

[mcp]
config = "./mcp.json"
project = "./mcp.project.json"

[[plugins]]
id = "keel.board"
runtime = "process"
version = "1.0.0"
executable = "/opt/keel/keel-board"
capabilities = ["board"]
enabled = true

[[plugins]]
id = "keel.superagent"
runtime = "inproc"
enabled = false
`)
		project, err := projectConfig(t, global, root, env)
		if err != nil {
			t.Fatalf("LoadProject: %v", err)
		}
		config := project.Config
		if config.Version != 1 || config.Daemon.Restart != RestartAlways ||
			config.Daemon.LogDir != filepath.Join(globalDir, "logs") {
			t.Fatalf("daemon = %+v", config.Daemon)
		}
		if len(config.Projects) != 1 || config.Projects[0].Root != root || !config.Projects[0].Isolate {
			t.Fatalf("projects = %+v", config.Projects)
		}
		if config.Project.Name != "full" || len(config.Project.Roots) != 2 ||
			config.Project.Roots[0] != root || config.Project.Roots[1] != filepath.Join(parent, "shared") {
			t.Fatalf("project = %+v", config.Project)
		}
		if config.Server.Addr != "127.0.0.1:19999" || config.Server.Auth != AuthLocalOnly ||
			!config.Server.Insecure || config.Server.Tenant != tenant {
			t.Fatalf("server = %+v", config.Server)
		}
		if config.Assembly.File != filepath.Join(root, "assembly.toml") {
			t.Fatalf("assembly = %+v", config.Assembly)
		}
		storage := config.Storage
		if storage.CoreMount != "local" || len(storage.Mounts) != 2 {
			t.Fatalf("storage = %+v", storage)
		}
		localMount := storage.Mounts[0]
		if localMount.Name != "local" || localMount.Engine != "sqlite" || localMount.SQLite == nil ||
			localMount.SQLite.Path != filepath.Join(root, "data", "local.db") {
			t.Fatalf("local mount = %+v", localMount)
		}
		pgMount := storage.Mounts[1]
		if pgMount.Name != "core-pg" || pgMount.Engine != "postgres" ||
			pgMount.Postgres == nil || pgMount.Postgres.DSNEnv != "FULL_DSN" ||
			pgMount.Postgres.Schema != "keel_core" || pgMount.Postgres.Profile != "cluster" ||
			!pgMount.Postgres.DisableRLS {
			t.Fatalf("postgres mount = %+v", pgMount)
		}
		if !config.Modules.Identity || !config.Modules.Placement {
			t.Fatalf("modules identity/placement = %+v", config.Modules)
		}
		board := config.Modules.Board
		if !board.Enabled ||
			len(board.FileHosts) != 1 || board.FileHosts[0] != "files.example.com" ||
			len(board.ProviderHosts) != 1 || board.ProviderHosts[0] != "api.example.com" ||
			board.MaxFileBytes != 1024 || board.MaxFiles != 2 || board.MaxLinks != 3 ||
			board.MaxWebhookBytes != 4096 || board.FileTimeout != 5*time.Second {
			t.Fatalf("board = %+v", board)
		}
		agent := config.Modules.Superagent
		if !agent.Enabled || agent.Source != "github" || agent.Repo != "acme/repo" ||
			agent.TokenEnv != "FULL_SA_TOKEN" || agent.InitialCursor != "cursor-1" ||
			agent.OrchestratorBot != "orch" || agent.WorkerBot != "worker" ||
			len(agent.AllowedActors) != 2 || agent.Interval != 30*time.Second ||
			agent.Slots != 2 || agent.HumanSlots != 1 ||
			agent.OrchestratorSession != boardSession {
			t.Fatalf("superagent = %+v", agent)
		}
		if config.MCP.Config != filepath.Join(root, "mcp.json") ||
			config.MCP.Project != filepath.Join(root, "mcp.project.json") {
			t.Fatalf("mcp = %+v", config.MCP)
		}
		if len(config.Plugins) != 2 || config.Plugins[0].ID != "keel.board" ||
			config.Plugins[0].Runtime != PluginProcess || !config.Plugins[0].Enabled ||
			config.Plugins[1].Runtime != PluginInProc || config.Plugins[1].Enabled {
			t.Fatalf("plugins = %+v", config.Plugins)
		}
		if dsn, ok := project.Secrets.DSNFor("core-pg"); !ok || dsn != env["FULL_DSN"] {
			t.Fatalf("postgres mount secret = %+v", project.Secrets.MountDSNs)
		}
		// The core is SQLite, so the legacy single-DSN mirror stays empty: the
		// external postgres mount is not a core database.
		if project.Secrets.DSN != "" || project.Secrets.SuperagentToken != env["FULL_SA_TOKEN"] {
			t.Fatalf("secrets = %+v", project.Secrets)
		}
		rendered := fmt.Sprintf("%+v", config)
		for _, secret := range []string{"secret@core", "secret@board", "sa-token-secret"} {
			if strings.Contains(rendered, secret) {
				t.Fatalf("effective config contains secret %q: %s", secret, rendered)
			}
		}
	})

	t.Run("sqlite", func(t *testing.T) {
		globalDir := t.TempDir()
		root := t.TempDir()
		global := globalFor(t, globalDir, "version = 1\n")
		writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"
busy_timeout = "5s"

[modules.board]
enabled = true
file_timeout = "1s"

[modules.superagent]
enabled = true
source = "fixture"
orchestrator_bot = "o"
worker_bot = "w"
`)
		project, err := projectConfig(t, global, root, nil)
		if err != nil {
			t.Fatalf("LoadProject: %v", err)
		}
		mount := project.Config.Storage.Mounts[0]
		if mount.SQLite.BusyTimeout != 5*time.Second ||
			project.Config.Modules.Board.FileTimeout != time.Second {
			t.Fatalf("sqlite round-trip = mount %+v board %+v", mount, project.Config.Modules.Board)
		}
	})
}

func TestModuleSecretsFailClosed(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[modules.board]
enabled = true

[modules.superagent]
enabled = true
source = "fixture"
token_env = "FULL_SA_TOKEN"
orchestrator_bot = "o"
worker_bot = "w"
`)
	// Board storage is a mount binding now, so only the super-agent token is a
	// module-level secret reference.
	_, err := projectConfig(t, global, root, nil)
	var secretErr *SecretError
	if !errors.As(err, &secretErr) || secretErr.Key != "modules.superagent.token_env" || secretErr.Env != "FULL_SA_TOKEN" {
		t.Fatalf("missing superagent token error = %v", err)
	}
	if strings.Contains(err.Error(), "board-hidden") {
		t.Fatalf("error leaks a module secret: %v", err)
	}
	project, err := projectConfig(t, global, root, map[string]string{
		"FULL_SA_TOKEN": "agent-hidden",
	})
	if err != nil {
		t.Fatalf("LoadProject with module secrets: %v", err)
	}
	if project.Secrets.SuperagentToken != "agent-hidden" {
		t.Fatalf("module secret not resolved: %+v", project.Secrets)
	}
	// A disabled module's unused secret reference is not resolved.
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[modules.board]
enabled = false

[modules.superagent]
enabled = false
token_env = "FULL_SA_TOKEN"
`)
	if _, err := projectConfig(t, global, root, nil); err != nil {
		t.Fatalf("disabled modules must not require secrets: %v", err)
	}
}

func TestNoMountsNeverDefaultsToPostgres(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[server]
auth = "local-only"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Config.Storage.CoreMount != "" || len(project.Config.Storage.Mounts) != 0 {
		t.Fatalf("storage = %+v, want no mount and no core (no implicit default)", project.Config.Storage)
	}
}

func TestErrorsDoNotEchoSecretValues(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	secret := "super-secret-value"

	// A literal secret in an unknown field must not be repeated by the strict
	// decoder (nor its source line).
	writeConfig(t, filepath.Join(root, ProjectFileName), "version = 1\n[storage]\nbackend = \"postgres\"\ndsn = \"postgres://user:"+secret+"@db/keel\"\n")
	_, err := projectConfig(t, global, root, nil)
	if err == nil {
		t.Fatal("literal secret field was accepted")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "postgres://") {
		t.Fatalf("strict decode error echoes a secret: %v", err)
	}

	// An invalid environment reference is a grammar error and must not echo
	// the would-be value either.
	writeConfig(t, filepath.Join(root, ProjectFileName), "version = 1\n[storage]\ncore_mount = \"local\"\n[[storage.mounts]]\nname = \"local\"\nengine = \"sqlite\"\npath = \"./local.db\"\n[[storage.mounts]]\nname = \"pg\"\nengine = \"postgres\"\ndsn_env = \"postgres://user:"+secret+"@db/keel\"\n")
	_, err = projectConfig(t, global, root, nil)
	if err == nil {
		t.Fatal("invalid dsn_env was accepted")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "postgres://") {
		t.Fatalf("env-ref error echoes a secret: %v", err)
	}
	if !strings.Contains(err.Error(), "environment variable name") {
		t.Fatalf("invalid env-ref error = %v", err)
	}
	// The error must point at the mount entry, not only the mount list.
	var configErr *Error
	if !errors.As(err, &configErr) || configErr.Key != "storage.mounts[1]" {
		t.Fatalf("env-ref error key = %+v, want storage.mounts[1]", configErr)
	}
}

func TestGlobalDaemonRestartEnum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	writeConfig(t, path, "version = 1\n[daemon]\nrestart = \"sometimes\"\n")
	_, err := LoadGlobal(path)
	if err == nil || !strings.Contains(err.Error(), "daemon.restart") || !strings.Contains(err.Error(), "sometimes") {
		t.Fatalf("global restart enum error = %v", err)
	}
}

func TestGlobalMissingIsEmptyOptionalLayer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent", "config.toml")
	global, err := LoadGlobal(path)
	if err != nil {
		t.Fatalf("LoadGlobal(missing) = %v", err)
	}
	if global.Exists {
		t.Fatal("missing global file reported as existing")
	}
	if global.Config.Version != FormatVersion || global.Config.Daemon.Restart != RestartOnFailure || global.Config.Server.Auth != AuthRequired {
		t.Fatalf("defaults not applied: %+v", global.Config)
	}
	if _, ok := global.Evidence.Source("server.addr"); ok {
		t.Fatal("missing file produced evidence")
	}
}

func TestGlobalProjectsResolveAgainstGlobalFile(t *testing.T) {
	globalDir := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[daemon]
log_dir = "./logs"
restart = "never"

[[projects]]
root = "./billing"

[[projects]]
root = "analytics"
isolate = true
`)
	if got, want := global.Config.Daemon.LogDir, filepath.Join(globalDir, "logs"); got != want {
		t.Fatalf("log_dir = %q, want %q", got, want)
	}
	if global.Config.Daemon.Restart != RestartNever {
		t.Fatalf("restart = %q", global.Config.Daemon.Restart)
	}
	if got, want := global.Config.Projects[0].Root, filepath.Join(globalDir, "billing"); got != want {
		t.Fatalf("projects[0].root = %q, want %q", got, want)
	}
	if got, want := global.Config.Projects[1].Root, filepath.Join(globalDir, "analytics"); got != want || !global.Config.Projects[1].Isolate {
		t.Fatalf("projects[1] = %+v, want %q isolate", global.Config.Projects[1], want)
	}
	if source, _ := global.Evidence.Source("projects"); source.Layer != LayerGlobal || source.Dir != globalDir {
		t.Fatalf("projects source = %+v", source)
	}
}

func TestLocalOverlayProjectsListReplacesProjectList(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[[projects]]
root = "./from-project"
`)
	writeConfig(t, filepath.Join(root, LocalFileName), `
[[projects]]
root = "./from-local"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	want := filepath.Join(root, "from-local")
	if len(project.Config.Projects) != 1 || project.Config.Projects[0].Root != want {
		t.Fatalf("projects = %+v, want exactly [%s]", project.Config.Projects, want)
	}
}

func TestEvidenceReportsOverridingLayer(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[server]
addr = "127.0.0.1:1111"
auth = "required"
tenant = "11111111-2222-3333-4444-555555555555"
`)
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[server]
auth = "local-only"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if source, _ := project.Evidence.Source("server.addr"); source.Layer != LayerGlobal {
		t.Fatalf("server.addr source = %+v, want global", source)
	}
	if source, _ := project.Evidence.Source("server.auth"); source.Layer != LayerProject {
		t.Fatalf("server.auth source = %+v, want project", source)
	}
}

func TestGlobalReuseDoesNotLeakProjectOverrides(t *testing.T) {
	globalDir := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[server]
addr = "127.0.0.1:1111"
auth = "local-only"
`)
	overridden := t.TempDir()
	writeConfig(t, filepath.Join(overridden, ProjectFileName), `
version = 1

[server]
addr = "127.0.0.1:2222"
auth = "local-only"
`)
	inherited := t.TempDir()

	first, err := projectConfig(t, global, overridden, nil)
	if err != nil {
		t.Fatalf("LoadProject(overridden): %v", err)
	}
	if first.Config.Server.Addr != "127.0.0.1:2222" {
		t.Fatalf("overridden addr = %q", first.Config.Server.Addr)
	}
	second, err := projectConfig(t, global, inherited, nil)
	if err != nil {
		t.Fatalf("LoadProject(inherited): %v", err)
	}
	if second.Config.Server.Addr != "127.0.0.1:1111" {
		t.Fatalf("a previous project leaked into the global layer: %q", second.Config.Server.Addr)
	}
	if global.Config.Server.Addr != "127.0.0.1:1111" || global.Exists == false {
		t.Fatalf("global document mutated: %+v", global.Config.Server)
	}
}

func TestProjectProductAndProductRootResolveAgainstDeclaringFile(t *testing.T) {
	root := t.TempDir()
	global := globalFor(t, t.TempDir(), "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
product = "lens"
product_root = "../shared-product"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.Config.Project.Product != "lens" {
		t.Fatalf("product = %q", project.Config.Project.Product)
	}
	want := filepath.Join(filepath.Dir(root), "shared-product")
	if project.Config.Project.ProductRoot != want {
		t.Fatalf("product_root = %q, want %q", project.Config.Project.ProductRoot, want)
	}

	writeConfig(t, filepath.Join(root, LocalFileName), `
version = 1

[project]
product_root = "./local-product"
`)
	project, err = projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject local overlay: %v", err)
	}
	if want := filepath.Join(root, "local-product"); project.Config.Project.ProductRoot != want {
		t.Fatalf("local product_root = %q, want %q", project.Config.Project.ProductRoot, want)
	}
	if got, ok := project.Evidence.Source("project.product_root"); !ok || got.Layer != LayerLocal {
		t.Fatalf("product_root source = %+v ok=%v", got, ok)
	}
}

func TestProjectProductValidation(t *testing.T) {
	root := t.TempDir()
	global := globalFor(t, t.TempDir(), "version = 1\n")
	for name, body := range map[string]string{
		"invalid product":      "[project]\nproduct = \"Lens\"\n",
		"path traversal":       "[project]\nproduct = \"../lens\"\n",
		"root without product": "[project]\nproduct_root = \"../shared\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, filepath.Join(root, ProjectFileName), "version = 1\n"+body)
			if _, err := projectConfig(t, global, root, nil); err == nil {
				t.Fatal("invalid product config was accepted")
			}
		})
	}
}

func TestProcessPluginConfigRoundTrip(t *testing.T) {
	global := globalFor(t, t.TempDir(), "version = 1\n")
	root := t.TempDir()
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[[plugins]]
id = "com.example.search"
version = "1.4.0"
executable = "./bin/keel-search"
capabilities = ["search.query", "search.index"]
args = ["--mode", "serve"]
data_namespace = "com.example.search"
env = { LOG_LEVEL = "info", REGION = "eu" }
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if len(project.Config.Plugins) != 1 {
		t.Fatalf("plugins = %+v", project.Config.Plugins)
	}
	plugin := project.Config.Plugins[0]
	if plugin.ID != "com.example.search" || plugin.Version != "1.4.0" || !plugin.Enabled {
		t.Fatalf("plugin = %+v", plugin)
	}
	// Runtime may be omitted for a process plugin; the assembly infers it from
	// the executable. The path is resolved against the declaring file.
	if plugin.Runtime != "" {
		t.Fatalf("runtime = %q, want omitted", plugin.Runtime)
	}
	if plugin.Executable != filepath.Join(root, "bin", "keel-search") {
		t.Fatalf("executable = %q, want the absolute path beside keel.toml", plugin.Executable)
	}
	if len(plugin.Capabilities) != 2 || plugin.Capabilities[1] != "search.index" {
		t.Fatalf("capabilities = %+v", plugin.Capabilities)
	}
	if len(plugin.Args) != 2 || plugin.Args[0] != "--mode" {
		t.Fatalf("args = %+v", plugin.Args)
	}
	if plugin.DataNamespace != "com.example.search" || plugin.Env["LOG_LEVEL"] != "info" {
		t.Fatalf("namespace/env = %q %+v", plugin.DataNamespace, plugin.Env)
	}
}

func TestProcessPluginConfigRefusals(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "process without executable",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nruntime = \"process\"\nversion = \"1.0.0\"\ncapabilities = [\"c\"]\n",
			want: "executable",
		},
		{
			name: "inproc with executable",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nruntime = \"inproc\"\nexecutable = \"/bin/p\"\n",
			want: "inproc",
		},
		{
			name: "process without version",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nexecutable = \"/bin/p\"\ncapabilities = [\"c\"]\n",
			want: "version",
		},
		{
			name: "process without capabilities",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nexecutable = \"/bin/p\"\nversion = \"1.0.0\"\n",
			want: "capabilities",
		},
		{
			name: "args without executable",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nargs = [\"--x\"]\n",
			want: "args",
		},
		{
			name: "reserved supervisor env",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nexecutable = \"/bin/p\"\nversion = \"1.0.0\"\ncapabilities = [\"c\"]\nenv = { KEEL_PLUGIN_TOKEN = \"spoof\" }\n",
			want: "reserved",
		},
		{
			name: "bad env name",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nexecutable = \"/bin/p\"\nversion = \"1.0.0\"\ncapabilities = [\"c\"]\nenv = { \"BAD-NAME\" = \"x\" }\n",
			want: "environment name",
		},
		{
			name: "unknown plugin key",
			body: "version = 1\n[[plugins]]\nid = \"p\"\nexecutable = \"/bin/p\"\nversion = \"1.0.0\"\ncapabilities = [\"c\"]\nloader = \"so\"\n",
			want: "unknown",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			global := globalFor(t, t.TempDir(), "version = 1\n")
			root := t.TempDir()
			writeConfig(t, filepath.Join(root, ProjectFileName), test.body)
			_, err := projectConfig(t, global, root, nil)
			if err == nil {
				t.Fatal("invalid plugin config was accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to mention %q", err, test.want)
			}
		})
	}
}

// TestProjectGlobalOnlyMarksTheDeploymentDocument covers the flag the storage
// anchor keys off: a global layer that is also the loader root and has no
// project/local overlay is the deployment document ($KEEL_HOME/config.toml); a
// keel.toml or keel.local.toml in the root, or a global file elsewhere, is a
// project.
func TestProjectGlobalOnlyMarksTheDeploymentDocument(t *testing.T) {
	document := `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"

[server]
auth = "local-only"
`
	t.Run("global config in the root, nothing else", func(t *testing.T) {
		home := t.TempDir()
		writeConfig(t, filepath.Join(home, "config.toml"), document)
		project, err := LoadProject(home,
			WithGlobalPath(filepath.Join(home, "config.toml")), WithEnv(envLookup(nil)))
		if err != nil {
			t.Fatalf("LoadProject: %v", err)
		}
		if !project.GlobalOnly {
			t.Fatalf("GlobalOnly = false for the deployment document (%+v)", project)
		}
		if project.Root != home || project.Home != home {
			t.Fatalf("root/home = %q/%q, want %q", project.Root, project.Home, home)
		}
	})

	t.Run("keel.toml makes it a project", func(t *testing.T) {
		home := t.TempDir()
		writeConfig(t, filepath.Join(home, "config.toml"), document)
		writeConfig(t, filepath.Join(home, ProjectFileName), "version = 1\n")
		project, err := LoadProject(home,
			WithGlobalPath(filepath.Join(home, "config.toml")), WithEnv(envLookup(nil)))
		if err != nil {
			t.Fatalf("LoadProject: %v", err)
		}
		if project.GlobalOnly {
			t.Fatal("GlobalOnly = true with a keel.toml overlay")
		}
	})

	t.Run("keel.local.toml makes it a project", func(t *testing.T) {
		home := t.TempDir()
		writeConfig(t, filepath.Join(home, "config.toml"), document)
		writeConfig(t, filepath.Join(home, LocalFileName), "version = 1\n")
		project, err := LoadProject(home,
			WithGlobalPath(filepath.Join(home, "config.toml")), WithEnv(envLookup(nil)))
		if err != nil {
			t.Fatalf("LoadProject: %v", err)
		}
		if project.GlobalOnly {
			t.Fatal("GlobalOnly = true with a keel.local.toml overlay")
		}
	})

	t.Run("global file outside the root", func(t *testing.T) {
		home := t.TempDir()
		parent := t.TempDir()
		writeConfig(t, filepath.Join(parent, "config.toml"), document)
		project, err := LoadProject(home,
			WithGlobalPath(filepath.Join(parent, "config.toml")), WithEnv(envLookup(nil)))
		if err != nil {
			t.Fatalf("LoadProject: %v", err)
		}
		if project.GlobalOnly {
			t.Fatal("GlobalOnly = true for a global file that is not in the root")
		}
	})
}

// TestProjectGlobalOnlyAcrossASymlinkedHome pins the path-comparison detail:
// $KEEL_HOME is commonly a symlink (/tmp -> /private/tmp on macOS), and a
// lexical comparison would call the deployment document "outside the root" and
// send the caller back to a second anchor.
func TestProjectGlobalOnlyAcrossASymlinkedHome(t *testing.T) {
	real := t.TempDir()
	linkRoot := t.TempDir()
	link := filepath.Join(linkRoot, "home")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	document := "version = 1\n\n[server]\nauth = \"local-only\"\n"
	writeConfig(t, filepath.Join(real, "config.toml"), document)

	// Load through the symlinked root while the global path is the real one:
	// the two spellings name the same directory.
	project, err := LoadProject(link,
		WithGlobalPath(filepath.Join(real, "config.toml")), WithEnv(envLookup(nil)))
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if !project.GlobalOnly {
		t.Fatalf("GlobalOnly = false across a symlinked home (%q vs %q)", project.Root, real)
	}
	// And the reverse: a real root with a symlinked global path.
	project, err = LoadProject(real,
		WithGlobalPath(filepath.Join(link, "config.toml")), WithEnv(envLookup(nil)))
	if err != nil {
		t.Fatalf("LoadProject via symlinked global path: %v", err)
	}
	if !project.GlobalOnly {
		t.Fatal("GlobalOnly = false for a symlinked global path")
	}
}
