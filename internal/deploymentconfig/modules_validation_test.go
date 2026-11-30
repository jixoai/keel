package deploymentconfig

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestBoardCrossFieldValidationMovesToLoad pins the P2 review fix: schema and
// host safety are project-document rules, so LoadProject refuses them before
// the board adapter opens or migrates anything.
func TestBoardCrossFieldValidationMovesToLoad(t *testing.T) {
	cases := []struct {
		name    string
		doc     string
		wantKey string
	}{
		{
			name: "postgres board needs a schema",
			doc: `
version = 1
[modules.board]
enabled = true
backend = "postgres"
dsn_env = "BOARD_DSN"
`,
			wantKey: "modules.board.schema",
		},
		{
			name: "postgres board rejects reserved public",
			doc: `
version = 1
[modules.board]
enabled = true
backend = "postgres"
dsn_env = "BOARD_DSN"
schema = "PUBLIC"
`,
			wantKey: "modules.board.schema",
		},
		{
			name: "postgres board rejects a 64-byte schema",
			doc: `
version = 1
[modules.board]
enabled = true
backend = "postgres"
dsn_env = "BOARD_DSN"
schema = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
`,
			wantKey: "modules.board.schema",
		},
		{
			name: "postgres board schema must be an identifier",
			doc: `
version = 1
[modules.board]
enabled = true
backend = "postgres"
dsn_env = "BOARD_DSN"
schema = "board;drop"
`,
			wantKey: "modules.board.schema",
		},
		{
			name: "sqlite board refuses a schema",
			doc: `
version = 1
[modules.board]
enabled = true
backend = "sqlite"
profile = "single"
sqlite_path = "./board.db"
schema = "board"
`,
			wantKey: "modules.board.schema",
		},
		{
			name: "file host must be a bare host",
			doc: `
version = 1
[modules.board]
enabled = true
backend = "sqlite"
profile = "single"
sqlite_path = "./board.db"
file_hosts = ["https://files.example.com/path"]
`,
			wantKey: "modules.board.file_hosts",
		},
		{
			name: "provider host must not carry credentials",
			doc: `
version = 1
[modules.board]
enabled = true
backend = "sqlite"
profile = "single"
sqlite_path = "./board.db"
provider_hosts = ["user@api.example.com"]
`,
			wantKey: "modules.board.provider_hosts",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			global := globalFor(t, t.TempDir(), "version = 1\n")
			writeConfig(t, filepath.Join(root, ProjectFileName), test.doc)
			_, err := projectConfig(t, global, root, map[string]string{"BOARD_DSN": "postgres://board"})
			if err == nil || !strings.Contains(err.Error(), test.wantKey) {
				t.Fatalf("error = %v, want key %s", err, test.wantKey)
			}
		})
	}
}

// TestSuperagentValidationPinsZeroAndToken covers the review P2s: github
// polling requires token_env, an explicit zero interval is refused instead of
// silently becoming the 30s default, and slots/human_slots preserve zero.
func TestSuperagentValidationPinsZeroAndToken(t *testing.T) {
	base := `
version = 1
[modules.board]
enabled = true
backend = "sqlite"
profile = "single"
sqlite_path = "./board.db"
[modules.superagent]
enabled = true
orchestrator_bot = "o"
worker_bot = "w"
`
	for _, test := range []struct {
		name    string
		module  string
		wantKey string
	}{
		{name: "github needs token_env", module: "source = \"github\"\nrepo = \"acme/repo\"\n", wantKey: "modules.superagent.token_env"},
		{name: "superagent rejects reserved schema", module: "source = \"fixture\"\nschema = \"pg_catalog\"\n", wantKey: "modules.superagent.schema"},
		{name: "superagent schema requires postgres", module: "source = \"fixture\"\nschema = \"agent\"\n", wantKey: "modules.superagent.schema"},
		{name: "zero interval refused", module: "source = \"fixture\"\ninterval = \"0s\"\n", wantKey: "modules.superagent.interval"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			global := globalFor(t, t.TempDir(), "version = 1\n")
			writeConfig(t, filepath.Join(root, ProjectFileName), base+test.module)
			_, err := projectConfig(t, global, root, nil)
			if err == nil || !strings.Contains(err.Error(), test.wantKey) {
				t.Fatalf("error = %v, want key %s", err, test.wantKey)
			}
		})
	}

	root := t.TempDir()
	global := globalFor(t, t.TempDir(), "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), base+`
source = "fixture"
interval = "1s"
slots = 0
human_slots = 0
sqlite_path = "./data/superagent.db"
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("explicit zero limits: %v", err)
	}
	agent := project.Config.Modules.Superagent
	if agent.Slots != 0 || agent.HumanSlots != 0 || agent.Interval != time.Second {
		t.Fatalf("agent limits = %+v, want explicit 0/0 and 1s", agent)
	}
	if want := filepath.Join(root, "data", "superagent.db"); agent.SQLitePath != want {
		t.Fatalf("superagent sqlite_path = %q, want %q", agent.SQLitePath, want)
	}
}
