package harnessext

// Platform-independent half of the network-bridge loader tests (change
// keel-plugin-network-bridge): the environment projection touches no process,
// so it is pinned on every OS. The fixture-based tests (allocate before spawn,
// release by seq, spawn failure) re-execute this test binary as a sidecar and
// stay in plugin_network_bridge_test.go behind `//go:build !windows`, exactly
// like the other sidecar-loader fixtures.

import (
	"testing"

	"github.com/jixoai/keel/internal/netbridge"
	"github.com/jixoai/keel/internal/pluginpkg"
)

func TestSidecarLoaderInjectsNetworkBridgeEnvForDeclaredNames(t *testing.T) {
	loader := NewSidecarLoader(SidecarOptions{
		BaseEnv: []string{
			netbridge.EnvPort + "=9999", // a deployment value must never win
			netbridge.EnvPublic + "=https://evil.test",
		},
	})
	pkg := pluginpkg.Package{Dir: t.TempDir()}
	bridge := &netbridge.Surface{
		PluginID: "demo.bridge",
		Port:     40775,
		Public:   "https://omni2.fde2e.com/plugin/demo.bridge",
		RunID:    "abc123",
	}
	manifest := &pluginpkg.Manifest{
		ID:      "demo.bridge",
		Version: "1.0.0",
		Entry: pluginpkg.Entry{Env: []string{
			netbridge.EnvPort, netbridge.EnvLoopback, netbridge.EnvPublic, netbridge.EnvRunID,
		}},
	}
	env := loader.environment(pkg, manifest, nil, bridge)
	for _, want := range []string{
		netbridge.EnvPort + "=40775",
		netbridge.EnvLoopback + "=http://127.0.0.1:40775",
		netbridge.EnvPublic + "=https://omni2.fde2e.com/plugin/demo.bridge",
		netbridge.EnvRunID + "=abc123",
	} {
		if !contains(env, want) {
			t.Fatalf("environment is missing %q: %v", want, env)
		}
	}
	if contains(env, netbridge.EnvPort+"=9999") || contains(env, netbridge.EnvPublic+"=https://evil.test") {
		t.Fatalf("the deployment environment shadowed a host-generated bridge value: %v", env)
	}
	// An undeclared name never travels even when a surface exists.
	undeclared := &pluginpkg.Manifest{
		ID:      "demo.bridge",
		Version: "1.0.0",
		Entry:   pluginpkg.Entry{Env: []string{"HOME"}},
	}
	if env := loader.environment(pkg, undeclared, nil, bridge); contains(env, netbridge.EnvPort) {
		t.Fatalf("an undeclared bridge variable reached the sidecar: %v", env)
	}
	// No surface, no bridge variables at all.
	if env := loader.environment(pkg, manifest, nil, nil); contains(env, netbridge.EnvPort) {
		t.Fatalf("bridge variables arrived without a surface: %v", env)
	}
}
