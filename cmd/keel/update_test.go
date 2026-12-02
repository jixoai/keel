package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type cliReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type cliReleaseDoc struct {
	TagName string            `json:"tag_name"`
	Assets  []cliReleaseAsset `json:"assets"`
}

func cliAssetName(ver string) string {
	name := updateAssetStem + "-" + ver + "-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		return name + ".zip"
	}
	return name + ".tar.gz"
}

func TestRunUpdateCheckNewer(t *testing.T) {
	t.Setenv("KEEL_HOME", t.TempDir())
	asset := cliAssetName("9.9.9")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		doc := cliReleaseDoc{TagName: "v9.9.9", Assets: []cliReleaseAsset{
			{Name: asset, BrowserDownloadURL: "http://example.invalid/" + asset},
			{Name: "SHA256SUMS.txt", BrowserDownloadURL: "http://example.invalid/SHA256SUMS.txt"},
		}}
		_ = json.NewEncoder(w).Encode(doc)
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runUpdateCmd([]string{"--check", "--manifest", srv.URL}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "available") || !strings.Contains(out.String(), "9.9.9") {
		t.Fatalf("output=%q", out.String())
	}
}

func TestRunUpdateUpToDate(t *testing.T) {
	t.Setenv("KEEL_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(cliReleaseDoc{TagName: "v" + version})
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runUpdateCmd([]string{"--manifest", srv.URL}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "up to date") {
		t.Fatalf("output=%q", out.String())
	}
}

func TestRunUpdateRefusesDowngrade(t *testing.T) {
	t.Setenv("KEEL_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(cliReleaseDoc{TagName: "v0.0.1"})
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runUpdateCmd([]string{"--force", "--manifest", srv.URL}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "newer than") {
		t.Fatalf("output=%q", out.String())
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/plain/path":      "'/plain/path'",
		"/with space/keel": "'/with space/keel'",
		"/it's/keel":       `'/it'\''s/keel'`,
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q)=%q want %q", in, got, want)
		}
	}
}

func TestInstallCLIShim(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var out, errOut bytes.Buffer
	app := filepath.Join(home, "Applications", "Keel.app")
	installCLIShim(app, &out, &errOut)
	path := filepath.Join(home, ".local", "bin", "keel")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	if !strings.Contains(script, cliShimMarker) || !strings.Contains(script, filepath.Join("Contents", "MacOS", "keel")) {
		t.Fatalf("unexpected shim:\n%s", script)
	}
	// A foreign file at the same path must survive a reinstall.
	if err := os.WriteFile(path, []byte("#!/bin/sh\\necho user\\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	installCLIShim(app, &out, &errOut)
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != "#!/bin/sh\\necho user\\n" {
		t.Fatalf("foreign cli was overwritten: %q", after)
	}
	// A generated shim is removed on uninstall; the foreign one is not.
	removeCLIShim(&out)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("foreign cli should not be removed")
	}
}

func TestPathHasDir(t *testing.T) {
	t.Setenv("PATH", strings.Join([]string{"/a", "/b c"}, string(os.PathListSeparator)))
	if !pathHasDir("/a") || !pathHasDir("/b c") {
		t.Fatal("existing PATH entries not found")
	}
	if pathHasDir("/a/b") {
		t.Fatal("substring matched a different PATH entry")
	}
}

func TestInstallCLIShimSkipsSymlink(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "marker-file")
	if err := os.WriteFile(target, []byte(cliShimMarker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(bin, "keel")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	installCLIShim(filepath.Join(home, "Keel.app"), &out, &errOut)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != cliShimMarker+"\n" {
		t.Fatalf("symlink target was overwritten: %q", data)
	}
}
