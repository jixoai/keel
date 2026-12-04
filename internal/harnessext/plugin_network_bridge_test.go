package harnessext

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jixoai/keel/internal/netbridge"
	"github.com/jixoai/keel/internal/pluginpkg"
)

// fakeBridgeRegistry records allocations and releases without binding a real
// port. It is the seam test: the loader's contract is "allocate before spawn,
// release the exact allocation on stop".
type fakeBridgeRegistry struct {
	mu        sync.Mutex
	allocated []string
	released  []uint64
	seq       uint64
	public    string
}

func (f *fakeBridgeRegistry) Allocate(pluginID string, decl *pluginpkg.NetworkBridgeDecl, publicBaseURL string) (netbridge.Surface, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	f.allocated = append(f.allocated, pluginID)
	// The surface's public base is what DeclFromManifest resolves; the fake only
	// needs a stable seq for the release assertion.
	resolved, _ := netbridge.DeclFromManifest(decl, pluginID, publicBaseURL)
	return netbridge.Surface{PluginID: pluginID, Port: 41000 + int(f.seq), Seq: f.seq, RunID: "run", Public: resolved.PublicBase, Decl: resolved}, nil
}

func (f *fakeBridgeRegistry) Release(pluginID string, seq uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.released = append(f.released, seq)
}

func (f *fakeBridgeRegistry) allocationCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.allocated)
}

func (f *fakeBridgeRegistry) releaseCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.released)
}

// parseBridgeManifest builds the manifest by taking the fixture text and
// injecting the block after the provides. requires/provides are YAML mappings.
func parseBridgeManifest(t *testing.T, text string) string {
	t.Helper()
	// Insert network_bridge under the existing provides: block by replacing the
	// tools list terminator with the block plus the terminator.
	anchor := "permissions:\n"
	block := `  network_bridge:
    prefixes: ["/link"]
    methods: [GET]
    auth: token
`
	if !strings.Contains(text, anchor) {
		t.Fatalf("fixture manifest lacks %q", anchor)
	}
	return strings.Replace(text, anchor, block+anchor, 1)
}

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

func TestSidecarLoaderAllocatesBridgeBeforeSpawnAndReleasesOnStop(t *testing.T) {
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	registry := &fakeBridgeRegistry{}
	loader := newTestSidecarLoader(t, SidecarOptions{NetworkBridge: registry, PublicBaseURL: "https://omni2.fde2e.com"})
	dir := t.TempDir()
	manifestText := parseBridgeManifest(t, sidecarManifest(t, "demo.bridge", "1.0.0", []string{"greet"}, []string{"greet"}))
	pkg := sidecarPackage(t, filepath.Join(dir, "demo.bridge"), manifestText)
	if pkg.Manifest.Provides.NetworkBridge == nil {
		t.Fatalf("fixture manifest did not parse a network_bridge block: %s", manifestText)
	}

	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if registry.allocationCount() != 1 {
		t.Fatalf("allocations = %d, want 1", registry.allocationCount())
	}
	if _, err := callTool(t, plugin, "demo_bridge_greet", `{}`); err != nil {
		t.Fatalf("greet: %v", err)
	}
	if err := plugin.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if registry.releaseCount() != 1 {
		t.Fatalf("releases = %d, want 1", registry.releaseCount())
	}
	registry.mu.Lock()
	releasedSeq := registry.released[0]
	registry.mu.Unlock()
	if releasedSeq != 1 {
		t.Fatalf("released seq = %d, want the allocation's seq 1", releasedSeq)
	}
}

func TestSidecarLoaderRefusesBridgeWithoutPlatform(t *testing.T) {
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	loader := newTestSidecarLoader(t, SidecarOptions{})
	dir := t.TempDir()
	manifestText := parseBridgeManifest(t, sidecarManifest(t, "demo.bridge", "1.0.0", []string{"greet"}, []string{"greet"}))
	pkg := sidecarPackage(t, filepath.Join(dir, "demo.bridge"), manifestText)
	_, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err == nil {
		t.Fatal("a plugin declaring network_bridge activated on a deployment without the platform capability")
	}
	if !strings.Contains(err.Error(), "network_bridge") {
		t.Fatalf("refusal does not name the capability: %v", err)
	}
}

func TestSidecarLoaderReleasesBridgeWhenSpawnFails(t *testing.T) {
	registry := &fakeBridgeRegistry{}
	loader := newTestSidecarLoader(t, SidecarOptions{NetworkBridge: registry})
	dir := t.TempDir()
	manifestText := parseBridgeManifest(t, sidecarManifest(t, "demo.bridge", "1.0.0", []string{"greet"}, []string{"greet"}))
	// The entry command must pass the loader's stat check but fail the real spawn:
	// a regular file without the executable bit does exactly that. The bridge is
	// allocated before SpawnStdio, so a spawn failure must release it itself (no
	// process exists for the later teardown to release).
	pkgDir := filepath.Join(dir, "demo.bridge")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	notExecutable := filepath.Join(pkgDir, "not-executable")
	if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifestText = strings.Replace(manifestText, "entry:\n  command: [",
		"entry:\n  command: ["+notExecutable+", ", 1)
	pkg := sidecarPackage(t, pkgDir, manifestText)
	if _, err := loader.Load(context.Background(), pkg, pkg.Manifest); err == nil {
		t.Fatal("a non-executable entry command spawned a sidecar")
	}
	if registry.allocationCount() != 1 {
		t.Fatalf("allocations = %d, want 1 (allocation happens before spawn)", registry.allocationCount())
	}
	if registry.releaseCount() != 1 {
		t.Fatalf("releases = %d, want 1 (a spawn failure must not leak the registration)", registry.releaseCount())
	}
}
