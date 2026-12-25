//go:build !windows

package harnessext

// Wire-level identity tests: they drive the real sidecar loader, the real stdio
// transport and the test helper sidecar process. The helper echoes its received
// arguments, so the assertions are about what actually crossed the wire — not
// just what the pure injection function returns.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/deskcu"
)

func TestSidecarCUIdentityReachesTheWire(t *testing.T) {
	t.Setenv(deskcu.EnvTaskID, "task-wire/app")
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "computer_use")
	dir := t.TempDir()
	pkg := sidecarPackage(t, filepath.Join(dir, "keel.computer-use"),
		sidecarManifest(t, "keel.computer-use", "1.0.0", []string{"computer_use"}, []string{"computer_use"}))
	loader := newTestSidecarLoader(t, SidecarOptions{InjectCUIdentity: true})
	plugin, err := loader.Load(t.Context(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer stopPlugin(t, plugin)

	text, err := callTool(t, plugin, "keel_computer-use_computer_use",
		`{"command":{"name":"act.vision.click","x":1,"y":2},"timeoutMs":15000}`)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !strings.Contains(text, `"task_id":"task-wire/app"`) {
		t.Fatalf("task_id did not reach the sidecar: %s", text)
	}
	if !strings.Contains(text, `"idempotency_key":`) {
		t.Fatalf("idempotency_key did not reach the sidecar: %s", text)
	}

	// The legacy path strips the same fields before the wire.
	legacy := newTestSidecarLoader(t, SidecarOptions{InjectCUIdentity: false})
	legacyPlugin, err := legacy.Load(t.Context(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("legacy Load: %v", err)
	}
	defer stopPlugin(t, legacyPlugin)
	legacyText, err := callTool(t, legacyPlugin, "keel_computer-use_computer_use",
		`{"command":{"name":"act.vision.click","x":1,"y":2,"task_id":"model/app","idempotency_key":"caller-key-123"},"timeoutMs":15000}`)
	if err != nil {
		t.Fatalf("legacy call: %v", err)
	}
	if strings.Contains(legacyText, "task_id") || strings.Contains(legacyText, "idempotency_key") {
		t.Fatalf("legacy core received extension fields: %s", legacyText)
	}
}
