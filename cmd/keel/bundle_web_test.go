package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func tarGzFixture(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractWebPayload(t *testing.T) {
	payload := tarGzFixture(t, map[string]string{
		"./index.html":    "<html>keel</html>",
		"./assets/app.js": "console.log('keel')",
		"./theme.json":    "{}",
	})
	dst := t.TempDir()
	if err := extractWebPayload(bytes.NewReader(payload), dst); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"index.html":    "<html>keel</html>",
		"assets/app.js": "console.log('keel')",
		"theme.json":    "{}",
	} {
		got, err := os.ReadFile(filepath.Join(dst, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q; want %q", name, got, want)
		}
	}
}

func TestExtractWebPayloadRejectsTraversal(t *testing.T) {
	payload := tarGzFixture(t, map[string]string{"../escape": "x"})
	err := extractWebPayload(bytes.NewReader(payload), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("extractWebPayload error = %v; want an unsafe-path refusal", err)
	}
}

func TestEnsureRuntimeExtractsEmbeddedWeb(t *testing.T) {
	payload := tarGzFixture(t, map[string]string{
		"index.html":    "<html>keel</html>",
		"assets/app.js": "console.log('keel')",
	})
	oldAssets := bundledAssets
	bundledAssets = fstest.MapFS{
		embeddedWebArchive: &fstest.MapFile{Data: payload, Mode: 0o644},
	}
	t.Cleanup(func() { bundledAssets = oldAssets })

	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	var stderr bytes.Buffer
	root, err := ensureWebRuntime(&stderr)
	if err != nil {
		t.Fatal(err)
	}
	wantRoot := filepath.Join(home, "runtime", version)
	if root != wantRoot {
		t.Fatalf("root=%q want %q", root, wantRoot)
	}
	index := filepath.Join(root, "web", "index.html")
	if data, err := os.ReadFile(index); err != nil || string(data) != "<html>keel</html>" {
		t.Fatalf("index.html=%q err=%v", data, err)
	}
	marker, err := os.ReadFile(filepath.Join(root, runtimeMarker))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(marker)) != webSignature() {
		t.Fatalf("marker=%q want %q", marker, webSignature())
	}

	// A matching marker means startup does not re-extract a running install.
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureWebRuntime(&stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(index); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second ensure re-extracted the web client: err=%v", err)
	}
}

// TestEnsureRuntimeSourceCheckoutIsNoop pins the source-checkout path: no
// embedded assets means no runtime directory and no error, so `keel start` can
// fall back to web/dist and the local SQLite mount.
func TestEnsureRuntimeSourceCheckoutIsNoop(t *testing.T) {
	swapBundledAssets(t, map[string][]byte{
		embeddedReadme: []byte("source build\n"),
	})
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	root, err := ensureRuntime(nil)
	if err != nil {
		t.Fatalf("ensureRuntime on a source checkout: %v", err)
	}
	if root != "" {
		t.Fatalf("root = %q; want no bundled runtime", root)
	}
	if _, err := os.Stat(filepath.Join(home, "runtime")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source checkout created a runtime directory: %v", err)
	}
}

// TestEnsureRuntimeWebOnlyExtractsWebAndMarker pins the single-binary runtime:
// the embedded web client is the only required asset, and no PostgreSQL marker
// or pg/ tree is created.
func TestEnsureRuntimeWebOnlyExtractsWebAndMarker(t *testing.T) {
	payload := tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"})
	swapBundledAssets(t, map[string][]byte{embeddedWebArchive: payload})
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	root, err := ensureRuntime(nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "runtime", version); root != want {
		t.Fatalf("root=%q want %q", root, want)
	}
	if _, err := os.Stat(filepath.Join(root, "web", "index.html")); err != nil {
		t.Fatalf("web client missing: %v", err)
	}
	for _, name := range []string{".pg-ready", "pg"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("runtime created PostgreSQL artifact %q: %v", name, err)
		}
	}
}

// TestEnsureRuntimeStagesMacIcon pins the outer macOS bundle icon: the embedded
// icon.png (Vitro Default master) and icon.icns (macOS CFBundleIconFile) are
// extracted beside the web runtime so `keel install` can stage both into
// Keel.app/Contents/Resources. A build without them (source checkout) still
// starts: the copy is optional per file.
func TestEnsureRuntimeStagesMacIcon(t *testing.T) {
	payload := tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"})
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive: payload,
		embeddedIcon:       {0x89, 'P', 'N', 'G'},
		embeddedICNS:       {'i', 'c', 'n', 's'},
	})
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	root, err := ensureRuntime(nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"icon.png":  "\x89PNG",
		"icon.icns": "icns",
	} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q err=%v; want %q", name, got, err, want)
		}
	}
}

// TestRuntimeRootAndWebSignatureUseFullVersion pins the alpha identity
// (issue #763): runtimeRoot and webSignature key on the binary's full version,
// so an alpha build gets its own runtime dir and a different web payload
// re-extracts instead of serving stale bytes.
func TestRuntimeRootAndWebSignatureUseFullVersion(t *testing.T) {
	old := version
	version = "0.40.0-alpha.2"
	t.Cleanup(func() { version = old })
	payload := tarGzFixture(t, map[string]string{"index.html": "<html>alpha</html>"})
	swapBundledAssets(t, map[string][]byte{embeddedWebArchive: payload})
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	if got, want := runtimeRoot(), filepath.Join(home, "runtime", "0.40.0-alpha.2"); got != want {
		t.Fatalf("runtimeRoot=%q want %q", got, want)
	}
	sig := webSignature()
	if !strings.Contains(sig, "0.40.0-alpha.2") {
		t.Fatalf("webSignature=%q does not carry the full alpha version", sig)
	}
}
