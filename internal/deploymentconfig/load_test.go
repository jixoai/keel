package deploymentconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
`)
	writeConfig(t, filepath.Join(root, "keel.toml"), `
version = 1

[server]
addr = "127.0.0.1:2222"
`)
	writeConfig(t, filepath.Join(root, "keel.local.toml"), `
version = 1

[server]
addr = "127.0.0.1:3333"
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
backend = "sqlite"
sqlite_control = "./data/control.db"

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
	wantControl := filepath.Join(globalDir, "data", "control.db")
	if project.Config.Storage.SQLiteControl != wantControl {
		t.Fatalf("sqlite_control = %q, want %q (global file origin)", project.Config.Storage.SQLiteControl, wantControl)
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

[server]
auth = "local-only"
`)
	writeConfig(t, filepath.Join(root, LocalFileName), `
version = 1

[modules.board]
sqlite_path = "./board.db"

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
	wantPath := filepath.Join(root, "board.db")
	if project.Config.Modules.Board.SQLitePath != wantPath {
		t.Fatalf("board.sqlite_path = %q, want %q", project.Config.Modules.Board.SQLitePath, wantPath)
	}
	if project.Config.Server.Auth != AuthLocalOnly {
		t.Fatalf("server.auth = %q, want the project value", project.Config.Server.Auth)
	}
	if project.Config.Server.Tenant != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("server.tenant = %q", project.Config.Server.Tenant)
	}
	if source, _ := project.Evidence.Source("modules.board.sqlite_path"); source.Layer != LayerLocal {
		t.Fatalf("board path source = %+v, want local", source)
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
	if project.Config.Plugins[0].Runtime != PluginInProc || !project.Config.Plugins[0].Enabled {
		t.Fatalf("plugin defaults = %+v, want inproc enabled", project.Config.Plugins[0])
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
backend = "sqlite"
sqlite_control = "./data/global.db"

[assembly]
file = "./global-assembly.toml"
`)
	if global.Config.Storage.SQLiteControl != filepath.Join(globalDir, "data", "global.db") {
		t.Fatalf("global sqlite_control = %q", global.Config.Storage.SQLiteControl)
	}

	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
sqlite_control = "./data/project.db"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if got, want := project.Config.Storage.SQLiteControl, filepath.Join(root, "data", "project.db"); got != want {
		t.Fatalf("project sqlite_control = %q, want %q", got, want)
	}
	// Inherited paths keep the global origin.
	if got, want := project.Config.Assembly.File, filepath.Join(globalDir, "global-assembly.toml"); got != want {
		t.Fatalf("assembly.file = %q, want %q", got, want)
	}

	// The local overlay resolves against the local file's directory too.
	writeConfig(t, filepath.Join(root, LocalFileName), `
version = 1

[storage]
sqlite_control = "./local.db"
`)
	project, err = projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject with local: %v", err)
	}
	if got, want := project.Config.Storage.SQLiteControl, filepath.Join(root, "local.db"); got != want {
		t.Fatalf("local sqlite_control = %q, want %q", got, want)
	}
	if source, _ := project.Evidence.Source("storage.sqlite_control"); source.Layer != LayerLocal {
		t.Fatalf("sqlite_control source = %+v, want local", source)
	}
}

func TestPathEscapesAreRejected(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[project]
roots = ["../shared-skills"]
`)
	_, err := projectConfig(t, global, root, nil)
	var pathErr *PathError
	if !errors.As(err, &pathErr) {
		t.Fatalf("roots escape error = %v, want *PathError", err)
	}
	if !errors.Is(err, ErrPathEscape) {
		t.Fatalf("roots escape does not match ErrPathEscape: %v", err)
	}
	if pathErr.Key != "project.roots" || pathErr.Value != "../shared-skills" {
		t.Fatalf("PathError = %+v", pathErr)
	}

	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
backend = "sqlite"
sqlite_control = "../outside.db"
`)
	_, err = projectConfig(t, global, root, nil)
	if !errors.As(err, &pathErr) || !errors.Is(err, ErrPathEscape) {
		t.Fatalf("storage escape error = %v, want *PathError/ErrPathEscape", err)
	}

	// Absolute paths are allowed even outside the declaring directory.
	absolute := filepath.Join(t.TempDir(), "absolute.db")
	writeConfig(t, filepath.Join(root, ProjectFileName), fmt.Sprintf(`
version = 1

[storage]
backend = "sqlite"
sqlite_control = %q
`, absolute))
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("absolute path rejected: %v", err)
	}
	if project.Config.Storage.SQLiteControl != absolute {
		t.Fatalf("sqlite_control = %q, want %q", project.Config.Storage.SQLiteControl, absolute)
	}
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
			name: "bad storage enum",
			file: LocalFileName,
			body: "version = 1\n[storage]\nbackend = \"mysql\"\n",
			want: []string{"storage.backend", "mysql"},
		},
		{
			name: "bad restart enum",
			file: LocalFileName,
			body: "version = 1\n[daemon]\nrestart = \"sometimes\"\n",
			want: []string{"daemon.restart", "sometimes"},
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
backend = "postgres"
dsn_env = "KEEL_TEST_DSN"

[mcp]
token_env = "KEEL_TEST_MCP_TOKEN"
`)
	_, err := projectConfig(t, global, root, nil)
	var secretErr *SecretError
	if !errors.As(err, &secretErr) {
		t.Fatalf("missing secret error = %v, want *SecretError", err)
	}
	if secretErr.Env != "KEEL_TEST_DSN" || secretErr.Key != "storage.dsn_env" {
		t.Fatalf("SecretError = %+v", secretErr)
	}
	if strings.Contains(err.Error(), "postgres://") {
		t.Fatalf("error leaks a secret value: %v", err)
	}

	project, err := projectConfig(t, global, root, map[string]string{
		"KEEL_TEST_DSN":       "postgres://keel:super-secret@db/keel",
		"KEEL_TEST_MCP_TOKEN": "mcp-secret",
	})
	if err != nil {
		t.Fatalf("LoadProject with secrets: %v", err)
	}
	if project.Secrets.DSN != "postgres://keel:super-secret@db/keel" || project.Secrets.MCPToken != "mcp-secret" {
		t.Fatalf("secrets not resolved: %+v", project.Secrets)
	}
	rendered := fmt.Sprintf("%+v", project.Config)
	if strings.Contains(rendered, "super-secret") || strings.Contains(rendered, "mcp-secret") {
		t.Fatalf("effective config contains a secret value: %s", rendered)
	}
	if project.Config.Storage.DSNEnv != "KEEL_TEST_DSN" {
		t.Fatalf("config should keep the env reference, got %q", project.Config.Storage.DSNEnv)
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
			name: "backend required",
			body: "version = 1\n[storage]\ndsn_env = \"KEEL_TEST_DSN\"\n",
			want: "storage.backend",
		},
		{
			name: "postgres dsn required",
			body: "version = 1\n[storage]\nbackend = \"postgres\"\n",
			want: "storage.dsn_env",
		},
		{
			name: "sqlite control required",
			body: "version = 1\n[storage]\nbackend = \"sqlite\"\n",
			want: "storage.sqlite_control",
		},
		{
			name: "tenant uuid",
			body: "version = 1\n[server]\ntenant = \"not-a-uuid\"\n",
			want: "server.tenant",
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

func TestEvidenceReportsOverridingLayer(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, `
version = 1

[server]
addr = "127.0.0.1:1111"
auth = "required"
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
`)
	overridden := t.TempDir()
	writeConfig(t, filepath.Join(overridden, ProjectFileName), `
version = 1

[server]
addr = "127.0.0.1:2222"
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
