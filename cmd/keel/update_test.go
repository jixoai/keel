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

func TestRunUpdateAlphaChannelCheck(t *testing.T) {
	t.Setenv("KEEL_HOME", t.TempDir())
	// Alpha publishes darwin/arm64 and windows/amd64 only (issue #763); pin
	// the updater platform so this test exercises the alpha lane on any host,
	// including the Linux CI runners.
	previousPlatform := updatePlatform
	updatePlatform = func() (string, string) { return "darwin", "arm64" }
	t.Cleanup(func() { updatePlatform = previousPlatform })
	// Derive the alpha fixture's base from the binary's own version constant so
	// a later version bump does not make the fixture's alpha serial look older
	// than latest (alpha serials of the current base are upgrades over the
	// stable base).
	base := version
	latestAlpha := base + "-alpha.2"
	asset := "keel-" + latestAlpha + "-darwin-arm64.tar.gz"
	feed := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<feed xmlns="http://www.w3.org/2005/Atom">` +
		`<entry><link rel="alternate" href="https://github.com/jixoai/keel/releases/tag/v` + base + `-alpha.1"/></entry>` +
		`<entry><link rel="alternate" href="https://github.com/jixoai/keel/releases/tag/v` + latestAlpha + `"/></entry>` +
		`</feed>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases.atom":
			_, _ = w.Write([]byte(feed))
		case "/jixoai/keel/releases/download/v" + latestAlpha + "/SHA256SUMS.txt":
			_, _ = w.Write([]byte(strings.Repeat("a", 64) + "  " + asset + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	manifest := srv.URL + "/jixoai/keel/releases/latest"

	// --channel alpha reports the channel and that the release is a prerelease.
	var out, errOut bytes.Buffer
	code := runUpdateCmd([]string{"--check", "--channel", "alpha", "--manifest", manifest}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errOut.String())
	}
	got := out.String()
	for _, want := range []string{"alpha channel", "prerelease", latestAlpha, "available"} {
		if !strings.Contains(got, want) {
			t.Fatalf("output=%q missing %q", got, want)
		}
	}

	// --json carries channel and prerelease as fields.
	out.Reset()
	code = runUpdateCmd([]string{"--check", "--json", "--channel", "alpha", "--manifest", manifest}, &out, &errOut)
	if code != 0 {
		t.Fatalf("json exit=%d stderr=%s", code, errOut.String())
	}
	var result struct {
		Channel    string `json:"channel"`
		Prerelease bool   `json:"prerelease"`
		Latest     string `json:"latest"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("json=%q: %v", out.String(), err)
	}
	if result.Channel != "alpha" || !result.Prerelease || result.Latest != latestAlpha {
		t.Fatalf("result=%+v", result)
	}

	// KEEL_UPDATE_CHANNEL selects the same lane without a flag.
	t.Setenv("KEEL_UPDATE_CHANNEL", "alpha")
	out.Reset()
	code = runUpdateCmd([]string{"--check", "--manifest", manifest}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "alpha channel") {
		t.Fatalf("env channel exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// An invalid channel is a usage error (exit 2), not a silent stable check.
	out.Reset()
	code = runUpdateCmd([]string{"--check", "--channel", "nightly", "--manifest", manifest}, &out, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "invalid update channel") {
		t.Fatalf("invalid channel exit=%d stderr=%q", code, errOut.String())
	}

	// A platform the alpha lane does not publish for (linux/amd64) sees the
	// candidate but no installable asset, and refuses instead of fabricating one.
	updatePlatform = func() (string, string) { return "linux", "amd64" }
	out.Reset()
	errOut.Reset()
	code = runUpdateCmd([]string{"--check", "--channel", "alpha", "--manifest", manifest}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "no installable asset for linux/amd64") {
		t.Fatalf("unsupported platform exit=%d stderr=%q", code, errOut.String())
	}
}

func TestRunUpdateStableChannelOutput(t *testing.T) {
	t.Setenv("KEEL_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(cliReleaseDoc{TagName: "v" + version})
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runUpdateCmd([]string{"--check", "--manifest", srv.URL}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "stable channel") {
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
