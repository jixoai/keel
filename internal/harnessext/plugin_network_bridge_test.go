//go:build !windows

package harnessext

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/gateway"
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
	// A declared surface must name the host-injected port in entry.env, or the
	// manifest is invalid (review P2-6) — the fixture has to be a legal package.
	text = strings.Replace(text, anchor, block+anchor, 1)
	return strings.Replace(text, "  env:\n", "  env:\n    - KEEL_NETWORK_BRIDGE_PORT\n", 1)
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

func TestSidecarLoaderReleasesBridgeWhenTheProcessDiesUnexpectedly(t *testing.T) {
	// Review P2-8: a killed sidecar must not keep its public surface registered
	// until some later teardown; the watch goroutine releases it by sequence.
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	registry := &fakeBridgeRegistry{}
	loader := newTestSidecarLoader(t, SidecarOptions{NetworkBridge: registry})
	dir := t.TempDir()
	manifestText := parseBridgeManifest(t, sidecarManifest(t, "demo.bridge", "1.0.0", []string{"greet"}, []string{"greet"}))
	pkg := sidecarPackage(t, filepath.Join(dir, "demo.bridge"), manifestText)
	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if registry.releaseCount() != 0 {
		t.Fatalf("released before the process died: %d", registry.releaseCount())
	}
	// Kill the child the way an OOM/crash would: no stop(), no close frame.
	instance := loader.instances[plugin.ID]
	if instance == nil {
		t.Fatal("no instance registered")
	}
	// SIGKILL the process group: the watch goroutine sees conn.Done() with no
	// polite close notification, exactly like an OOM kill.
	if err := gateway.KillTree(instance.pid); err != nil {
		t.Fatalf("kill: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for registry.releaseCount() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("an unexpected exit did not release the bridge registration")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if registry.releaseCount() != 1 {
		t.Fatalf("releases = %d, want 1", registry.releaseCount())
	}
}
