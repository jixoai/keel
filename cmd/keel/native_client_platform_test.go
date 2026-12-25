package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// zipEntry is one file in a windows-native-client fixture. An empty body with
// mode set to os.ModeSymlink creates a link entry, which the extractor must
// refuse.
type zipEntry struct {
	name string
	body string
	mode os.FileMode
}

func zipFixture(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		hdr := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.mode != 0 {
			hdr.SetMode(entry.mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func windowsClientFixture(t *testing.T, runner string) []byte {
	t.Helper()
	return zipFixture(t, []zipEntry{
		{name: runner, body: "MZ native runner", mode: 0o755},
		{name: "bundle/index.html", body: "<html>keel</html>", mode: 0o644},
		{name: "bundle/assets/app.js", body: "console.log('keel')", mode: 0o644},
	})
}

func TestNativeClientTargetFor(t *testing.T) {
	d, ok := nativeClientTargetFor("darwin")
	if !ok || d.archive != embeddedClientArchive || d.runner != "Keel" || d.bundle != "Keel.app" {
		t.Fatalf("darwin target = %+v, %v", d, ok)
	}
	w, ok := nativeClientTargetFor("windows")
	if !ok || w.archive != embeddedWindowsClientArchive || w.runner != "Keel.exe" || w.bundle != "" {
		t.Fatalf("windows target = %+v, %v", w, ok)
	}
	if _, ok := nativeClientTargetFor("linux"); ok {
		t.Fatal("linux resolved a native client target")
	}
}

func TestWindowsNativeClientSignatureRejectsPlaceholder(t *testing.T) {
	swapBundledAssets(t, map[string][]byte{
		embeddedWindowsClientArchive: []byte("placeholder, not a zip archive\n"),
	})
	if sig := nativeClientSignatureFor("windows"); sig != "" {
		t.Fatalf("placeholder signature = %q; want empty", sig)
	}
}

func TestWindowsEnsureNativeClientExtractsAndReuses(t *testing.T) {
	payload := windowsClientFixture(t, "Keel.exe")
	swapBundledAssets(t, map[string][]byte{embeddedWindowsClientArchive: payload})

	root := t.TempDir()
	var stderr strings.Builder
	if err := ensureNativeClientFor("windows", root, &stderr); err != nil {
		t.Fatal(err)
	}
	client := nativeClientPayloadDir(root)
	exe := filepath.Join(client, "Keel.exe")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "MZ native runner" {
		t.Fatalf("runner content = %q", data)
	}
	if info, err := os.Stat(exe); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("runner mode = %v; want executable", info.Mode())
	}
	if body, err := os.ReadFile(filepath.Join(client, "bundle", "index.html")); err != nil || string(body) != "<html>keel</html>" {
		t.Fatalf("bundle/index.html = %q err=%v", body, err)
	}
	want := nativeClientSignatureFor("windows")
	if want == "" {
		t.Fatal("windows signature is empty for a zip payload")
	}
	got, err := os.ReadFile(filepath.Join(root, clientMarker))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != want {
		t.Fatalf("marker = %q; want %q", got, want)
	}

	// A missing runner is a structural failure even with a matching marker:
	// re-extract instead of launching a tree that cannot start.
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if err := ensureNativeClientFor("windows", root, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("missing runner did not re-extract: %v", err)
	}

	// A stale marker forces one re-extract.
	if err := os.WriteFile(filepath.Join(root, clientMarker), []byte("stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureNativeClientFor("windows", root, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("stale marker did not re-extract: %v", err)
	}
	if !strings.Contains(stderr.String(), "native client extracted") {
		t.Fatalf("stderr = %q; want an extraction line", stderr.String())
	}
}

func TestWindowsEnsureNativeClientFindsRenamedRunner(t *testing.T) {
	payload := windowsClientFixture(t, "KeelRunner.exe")
	swapBundledAssets(t, map[string][]byte{embeddedWindowsClientArchive: payload})
	root := t.TempDir()
	if err := ensureNativeClientFor("windows", root, nil); err != nil {
		t.Fatal(err)
	}
	exe := nativeClientExecutableFor("windows", nativeClientPayloadDir(root))
	if filepath.Base(exe) != "KeelRunner.exe" {
		t.Fatalf("executable = %q; want the renamed runner", exe)
	}
}

func TestWindowsEnsureNativeClientRejectsUnsafeZip(t *testing.T) {
	cases := []struct {
		name   string
		entry  zipEntry
		reason string
	}{
		{"dotdot", zipEntry{name: "../escape", body: "x"}, "unsafe path"},
		{"backslash", zipEntry{name: `..\escape`, body: "x"}, "unsafe path"},
		{"absolute", zipEntry{name: "/tmp/escape", body: "x"}, "unsafe path"},
		{"drive", zipEntry{name: `C:/escape`, body: "x"}, "unsafe path"},
		{"symlink", zipEntry{name: "link", body: "../escape", mode: os.ModeSymlink | 0o777}, "symlink"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			swapBundledAssets(t, map[string][]byte{
				embeddedWindowsClientArchive: zipFixture(t, []zipEntry{
					{name: "Keel.exe", body: "MZ", mode: 0o755},
					tc.entry,
				}),
			})
			root := t.TempDir()
			err := ensureNativeClientFor("windows", root, nil)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("error = %v; want %q", err, tc.reason)
			}
			if _, statErr := os.Stat(filepath.Join(root, "client")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("unsafe archive left a client tree: %v", statErr)
			}
			leftovers, _ := filepath.Glob(root + ".client.tmp-*")
			if len(leftovers) != 0 {
				t.Fatalf("unsafe archive left staging directories: %v", leftovers)
			}
		})
	}
}

func TestWindowsEnsureNativeClientMissingArchiveIsNoop(t *testing.T) {
	swapBundledAssets(t, map[string][]byte{embeddedReadme: []byte("source build\n")})
	root := t.TempDir()
	if err := ensureNativeClientFor("windows", root, nil); err != nil {
		t.Fatalf("missing archive = %v; want nil", err)
	}
	if _, err := os.Stat(filepath.Join(root, "client")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing archive created a client: %v", err)
	}
}

func TestWindowsNativeClientLaunchArgsAndEnv(t *testing.T) {
	root := t.TempDir()
	writeTreeFile(t, filepath.Join(root, "client", "Keel.exe"), "MZ runner")

	origin := "http://127.0.0.1:14011"
	client, ok := nativeClientLaunchForOS("windows", root, origin)
	if !ok {
		t.Fatal("windows did not resolve the extracted native client")
	}
	wantPath := filepath.Join(root, "client", "Keel.exe")
	if client.Path != wantPath {
		t.Fatalf("path = %q; want %q", client.Path, wantPath)
	}
	if len(client.Args) != 1 || client.Args[0] != "--api-base="+origin {
		t.Fatalf("args = %v; want --api-base=%s", client.Args, origin)
	}
	if len(client.Env) != 1 || client.Env[0] != "KEEL_AGENT_URL="+origin {
		t.Fatalf("env = %v; want KEEL_AGENT_URL=%s", client.Env, origin)
	}

	// The same tree must not resolve on an OS without a native target.
	if got, ok := nativeClientLaunchForOS("linux", root, origin); ok {
		t.Fatalf("linux resolved a native client: %+v", got)
	}
}

func TestWindowsDesktopLaunchPrefersNativeOverBrowser(t *testing.T) {
	addr := "127.0.0.1:14012"
	if got := desktopLaunchForOS("windows", t.TempDir(), addr); got != nil {
		t.Fatalf("empty runtime selected a native client: %+v", got)
	}
	root := t.TempDir()
	exe := filepath.Join(root, "client", "Keel.exe")
	writeTreeFile(t, exe, "MZ runner")
	got := desktopLaunchForOS("windows", root, addr)
	if got == nil {
		t.Fatal("native client was not selected; the browser fallback would run")
	}
	if got.Path != exe {
		t.Fatalf("path = %q; want %q", got.Path, exe)
	}
	if len(got.Args) != 1 || got.Args[0] != "--api-base=http://"+addr {
		t.Fatalf("args = %v; want --api-base=http://%s", got.Args, addr)
	}
}

func TestNativeClientCommandSetsWorkingDir(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "client", "Keel.exe")
	cmd := nativeClientCommand(nativeClientLaunch{
		Path: exe,
		Args: []string{"--api-base=http://127.0.0.1:14013"},
		Env:  []string{"KEEL_AGENT_URL=http://127.0.0.1:14013"},
	})
	if cmd.Dir != filepath.Dir(exe) {
		t.Fatalf("cmd.Dir = %q; want %q", cmd.Dir, filepath.Dir(exe))
	}
}
