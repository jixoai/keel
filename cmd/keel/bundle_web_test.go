package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ulikunitz/xz"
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

func xzTarFixture(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	xw, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(xw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := xw.Close(); err != nil {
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

func TestDownloadPGRuntimeFromVerifiesAndExtracts(t *testing.T) {
	payload := xzTarFixture(t, map[string]string{
		"bin/initdb":         "#!/bin/sh\necho PostgreSQL 18\n",
		"lib/libpq.so":       "library",
		"share/postgres.bki": "catalog",
	})
	sum := sha256.Sum256(payload)
	asset := "keel-pg-18.7.0-test.txz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + asset:
			_, _ = w.Write(payload)
		case "/SHA256SUMS.txt":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), asset)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	if err := downloadPGRuntimeFrom(root, asset, srv.URL+"/"+asset, srv.URL+"/SHA256SUMS.txt"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "pg", "bin", "initdb"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "PostgreSQL 18") {
		t.Fatalf("initdb=%q", data)
	}
}

func TestDownloadPGRuntimeFromRejectsChecksum(t *testing.T) {
	payload := xzTarFixture(t, map[string]string{"bin/initdb": "x"})
	asset := "keel-pg-18.7.0-test.txz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + asset:
			_, _ = w.Write(payload)
		case "/SHA256SUMS.txt":
			fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), asset)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	err := downloadPGRuntimeFrom(root, asset, srv.URL+"/"+asset, srv.URL+"/SHA256SUMS.txt")
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("error = %v; want a checksum mismatch", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "pg")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("checksum failure installed a PostgreSQL tree: %v", statErr)
	}
}

func TestPGRuntimeAssetName(t *testing.T) {
	name, err := pgRuntimeAssetName()
	if err != nil {
		t.Skipf("unsupported platform: %v", err)
	}
	want := "keel-pg-" + pgRuntimeVersion + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".txz"
	if name != want {
		t.Fatalf("asset=%q want %q", name, want)
	}
}
