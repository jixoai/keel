package netbridge

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The plugin-side helper is a separate implementation in another language
// (docs/examples/plugin-network-bridge/network-bridge.mjs). Nothing structurally
// stops the two from drifting, so this test runs the helper with the same
// environment the host injects and compares every resolved URL against
// Resolve(). It skips when Node is unavailable (a Go-only build must not fail
// on a missing toolchain), and it names the file it compares so a future edit
// cannot quietly diverge.
const helperScript = "../../docs/examples/plugin-network-bridge/network-bridge.mjs"

func TestPluginHelperMatchesHostResolution(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the plugin helper contract is unverified here")
	}
	cases := []struct {
		name   string
		public string
		path   string
	}{
		{"loopback no public", "", "link/x"},
		{"loopback leading slash", "", "/link/x"},
		{"public base", "https://omni2.fde2e.com/plugin/demo.plugin", "link/x"},
		{"public base leading slash", "https://omni2.fde2e.com/plugin/demo.plugin", "/link/x"},
		{"public base trailing slash", "https://omni2.fde2e.com/plugin/demo.plugin/", "api/executor/redeem"},
		{"empty path", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want, err := Resolve(c.public, 40775, c.path)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			env := map[string]string{
				EnvPort:     "40775",
				EnvLoopback: "http://127.0.0.1:40775",
				EnvPublic:   c.public,
				EnvRunID:    "run-1",
			}
			envPairs := []string{
				EnvPort + "=" + env[EnvPort],
				EnvLoopback + "=" + env[EnvLoopback],
				EnvPublic + "=" + env[EnvPublic],
				EnvRunID + "=" + env[EnvRunID],
			}
			command := exec.Command(node, helperScript, c.path)
			command.Env = append(os.Environ(), envPairs...)
			output, err := command.Output()
			if err != nil {
				t.Fatalf("node helper: %v (output %q)", err, string(output))
			}
			var helper struct {
				Resolved string `json:"resolved"`
			}
			if err := json.Unmarshal(output, &helper); err != nil {
				t.Fatalf("helper output is not JSON: %s", string(output))
			}
			if helper.Resolved != want {
				t.Fatalf("helper resolved %q, host resolved %q (public=%q path=%q)",
					helper.Resolved, want, c.public, c.path)
			}
		})
	}
}

func TestPluginHelperRefusesTraversal(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH")
	}
	for _, bad := range []string{"../etc/passwd", "link/../admin", "link/x?y=1"} {
		if _, err := Resolve("", 40775, bad); err == nil {
			t.Fatalf("the host accepted %q", bad)
		}
		command := exec.Command(node, helperScript, bad)
		command.Env = append(os.Environ(), EnvPort+"=40775", EnvPublic+"=")
		// The bare-mode branch prints an error and exits 1; run() reports it.
		if _, err := command.CombinedOutput(); err == nil {
			t.Fatalf("the helper accepted %q", bad)
		}
	}
}

func TestEnvNamesAreTheContract(t *testing.T) {
	// A rename on one side only would break every deployed plugin silently, so
	// the names are asserted here against the helper's text.
	raw, err := os.ReadFile(helperScript)
	if err != nil {
		t.Fatalf("read helper: %v", err)
	}
	for _, name := range []string{EnvPort, EnvLoopback, EnvPublic, EnvRunID} {
		if !strings.Contains(string(raw), name) {
			t.Fatalf("the helper does not mention %s", name)
		}
	}
}
