package deploymentconfig

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestBoardHostValidation stays at the config layer: the board's storage keys
// are gone (the binding owns storage), but the host allowlists are still module
// behaviour and are refused before anything opens.
func TestBoardHostValidation(t *testing.T) {
	cases := []struct {
		name    string
		doc     string
		wantKey string
	}{
		{
			name: "file host must be a bare host",
			doc: `
version = 1
[modules.board]
enabled = true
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
			_, err := projectConfig(t, global, root, nil)
			if err == nil || !strings.Contains(err.Error(), test.wantKey) {
				t.Fatalf("error = %v, want key %s", err, test.wantKey)
			}
		})
	}
}

// TestSuperagentValidationPinsZeroAndToken covers the review P2s: github// TestSuperagentValidationPinsZeroAndToken covers the review P2s: github
// polling requires token_env, an explicit zero interval is refused instead of
// silently becoming the 30s default, and slots/human_slots preserve zero.
func TestSuperagentValidationPinsZeroAndToken(t *testing.T) {
	base := `
version = 1
[modules.board]
enabled = true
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
		{name: "superagent storage key refused", module: "source = \"fixture\"\nschema = \"agent\"\n", wantKey: "modules.superagent.schema"},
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
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("explicit zero limits: %v", err)
	}
	agent := project.Config.Modules.Superagent
	if agent.Slots != 0 || agent.HumanSlots != 0 || agent.Interval != time.Second {
		t.Fatalf("agent limits = %+v, want explicit 0/0 and 1s", agent)
	}
}
