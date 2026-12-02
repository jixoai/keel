package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

// swapBundledAssets replaces the embedded asset tree for one test. Production
// reads embeddedAssets; these tests use fstest.MapFS.
func swapBundledAssets(t *testing.T, files map[string][]byte) {
	t.Helper()
	old := bundledAssets
	tree := fstest.MapFS{}
	for name, data := range files {
		tree[name] = &fstest.MapFile{Data: data, Mode: 0o644}
	}
	bundledAssets = tree
	t.Cleanup(func() { bundledAssets = old })
}

func nativeClientFixture(t *testing.T, runner string) []byte {
	t.Helper()
	return tarGzFixture(t, map[string]string{
		"Keel.app/Contents/MacOS/" + runner: "#!/bin/sh\necho native\n",
		"Keel.app/Contents/Info.plist":      "<plist/>",
	})
}

func writeTreeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNativeClientSignatureRejectsPlaceholder(t *testing.T) {
	swapBundledAssets(t, map[string][]byte{
		embeddedClientArchive: []byte("placeholder, not a gzip archive\n"),
	})
	if sig := nativeClientSignature(); sig != "" {
		t.Fatalf("placeholder signature = %q; want empty", sig)
	}
	if hasEmbeddedNativeClient() {
		t.Fatal("placeholder reported an embedded native client")
	}
}

func TestEnsureNativeClientExtractsAndReuses(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native client extraction is darwin-only")
	}
	payload := nativeClientFixture(t, "Keel")
	swapBundledAssets(t, map[string][]byte{embeddedClientArchive: payload})

	root := t.TempDir()
	var stderr strings.Builder
	if err := ensureNativeClient(root, &stderr); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "client", "Keel.app", "Contents", "MacOS", "Keel")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "native") {
		t.Fatalf("runner content = %q", data)
	}
	if info, err := os.Stat(exe); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("runner mode = %v; want executable", info.Mode())
	}
	marker := filepath.Join(root, clientMarker)
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != nativeClientSignature() {
		t.Fatalf("marker = %q; want %q", got, nativeClientSignature())
	}

	// A matching marker and layout are a read: deleting the runner must not
	// trigger a re-extract.
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if err := ensureNativeClient(root, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("matching marker re-extracted the client: %v", err)
	}

	// A stale marker forces one re-extract.
	if err := os.WriteFile(marker, []byte("stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureNativeClient(root, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("stale marker did not re-extract: %v", err)
	}
}

func TestEnsureNativeClientRejectsUnsafeArchive(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native client extraction is darwin-only")
	}
	swapBundledAssets(t, map[string][]byte{
		embeddedClientArchive: tarGzFixture(t, map[string]string{"../escape": "x"}),
	})
	root := t.TempDir()
	err := ensureNativeClient(root, nil)
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("error = %v; want an unsafe-path refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "client")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("unsafe archive left a client tree: %v", statErr)
	}
	leftovers, _ := filepath.Glob(root + ".client.tmp-*")
	if len(leftovers) != 0 {
		t.Fatalf("unsafe archive left staging directories: %v", leftovers)
	}
}

func TestEnsureNativeClientMissingArchiveIsNoop(t *testing.T) {
	swapBundledAssets(t, map[string][]byte{
		embeddedReadme: []byte("source build\n"),
	})
	root := t.TempDir()
	if err := ensureNativeClient(root, nil); err != nil {
		t.Fatalf("missing archive = %v; want nil", err)
	}
	if _, err := os.Stat(filepath.Join(root, "client")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing archive created a client: %v", err)
	}
}

func TestEnsureRuntimeExtractsNativeClient(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native client extraction is darwin-only")
	}
	swapBundledAssets(t, map[string][]byte{
		embeddedWebArchive:    tarGzFixture(t, map[string]string{"index.html": "<html>keel</html>"}),
		embeddedClientArchive: nativeClientFixture(t, "Keel"),
	})
	t.Setenv("KEEL_HOME", t.TempDir())
	root, err := ensureRuntime(nil)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "client", "Keel.app", "Contents", "MacOS", "Keel")
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("ensureRuntime did not extract the native client: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, clientMarker)); err != nil {
		t.Fatalf("ensureRuntime did not write the client marker: %v", err)
	}
}

func TestNativeClientLaunchArgsAndEnv(t *testing.T) {
	root := t.TempDir()
	writeTreeFile(t, filepath.Join(root, "client", "Keel.app", "Contents", "MacOS", "Keel"), "runner")

	origin := "http://127.0.0.1:14001"
	client, ok := nativeClientLaunchFor(root, origin)
	if runtime.GOOS != "darwin" {
		if ok {
			t.Fatalf("non-darwin resolved a native client: %+v", client)
		}
		return
	}
	if !ok {
		t.Fatal("darwin did not resolve the extracted native client")
	}
	if client.Path != filepath.Join(root, "client", "Keel.app", "Contents", "MacOS", "Keel") {
		t.Fatalf("path = %q", client.Path)
	}
	if len(client.Args) != 1 || client.Args[0] != "--api-base="+origin {
		t.Fatalf("args = %v; want --api-base=%s", client.Args, origin)
	}
	if len(client.Env) != 1 || client.Env[0] != "KEEL_AGENT_URL="+origin {
		t.Fatalf("env = %v; want KEEL_AGENT_URL=%s", client.Env, origin)
	}
}

func TestNativeClientLaunchUsesRunnerName(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native client launch is darwin-only")
	}
	root := t.TempDir()
	runner := filepath.Join(root, "client", "Keel.app", "Contents", "MacOS", "KeelRunner")
	writeTreeFile(t, runner, "runner")
	client, ok := nativeClientLaunchFor(root, "http://127.0.0.1:14002")
	if !ok {
		t.Fatal("renamed runner was not resolved")
	}
	if client.Path != runner {
		t.Fatalf("path = %q; want %q", client.Path, runner)
	}
}

func TestNativeClientCommandAppliesOriginEnv(t *testing.T) {
	t.Setenv("KEEL_AGENT_URL", "http://127.0.0.1:1")
	t.Setenv("KEEL_SECRET_KEY", "must-not-leak")
	origin := "http://127.0.0.1:14003"
	cmd := nativeClientCommand(nativeClientLaunch{
		Path: "/tmp/Keel",
		Args: []string{"--api-base=" + origin},
		Env:  []string{"KEEL_AGENT_URL=" + origin},
	})
	if len(cmd.Args) != 2 || cmd.Args[0] != "/tmp/Keel" || cmd.Args[1] != "--api-base="+origin {
		t.Fatalf("cmd.Args = %v", cmd.Args)
	}
	count := 0
	last := ""
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "KEEL_AGENT_URL=") {
			count++
			last = entry
		}
	}
	if count < 2 {
		t.Fatalf("KEEL_AGENT_URL count = %d; want the parent value plus one override", count)
	}
	if last != "KEEL_AGENT_URL="+origin {
		t.Fatalf("last KEEL_AGENT_URL = %q; want %q (os/exec uses the last duplicate)", last, origin)
	}
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "KEEL_SECRET_KEY=") {
			t.Fatalf("native client env leaked %q", entry)
		}
	}
}

func TestDesktopLaunchPrefersNativeOverBrowser(t *testing.T) {
	addr := "127.0.0.1:13750"
	if got := desktopLaunchFor(t.TempDir(), addr); got != nil {
		t.Fatalf("empty runtime selected a native client: %+v", got)
	}
	if runtime.GOOS != "darwin" {
		if got := desktopLaunchFor(t.TempDir(), addr); got != nil {
			t.Fatalf("non-darwin selected a native client: %+v", got)
		}
		return
	}
	root := t.TempDir()
	writeTreeFile(t, filepath.Join(root, "client", "Keel.app", "Contents", "MacOS", "Keel"), "runner")
	got := desktopLaunchFor(root, addr)
	if got == nil {
		t.Fatal("native client was not selected; the browser fallback would run")
	}
	if !strings.HasSuffix(got.Path, filepath.Join("Contents", "MacOS", "Keel")) {
		t.Fatalf("path = %q", got.Path)
	}
}

func TestInstallMacAppStagesLayout(t *testing.T) {
	runtimeDir := t.TempDir()
	writeTreeFile(t, filepath.Join(runtimeDir, "pg", "bin", "initdb"), "pg")
	writeTreeFile(t, filepath.Join(runtimeDir, "web", "index.html"), "<html>keel</html>")
	writeTreeFile(t, filepath.Join(runtimeDir, "client", "Keel.app", "Contents", "MacOS", "Keel"), "runner")
	writeTreeFile(t, filepath.Join(runtimeDir, "icon.icns"), "icns")
	writeTreeFile(t, filepath.Join(runtimeDir, "icon.png"), "png")
	writeTreeFile(t, filepath.Join(runtimeDir, "README.md"), "readme")

	exe := filepath.Join(t.TempDir(), "keel")
	if err := os.WriteFile(exe, []byte("kernel"), 0o755); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(t.TempDir(), "Keel.app.new-4242")
	if err := stageMacApp(staging, runtimeDir, exe); err != nil {
		t.Fatal(err)
	}

	kernel := filepath.Join(staging, "Contents", "MacOS", "keel")
	if data, err := os.ReadFile(kernel); err != nil || string(data) != "kernel" {
		t.Fatalf("MacOS/keel = %q err=%v", data, err)
	}
	if info, err := os.Stat(kernel); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("MacOS/keel mode = %v; want executable", info.Mode())
	}
	for _, rel := range []string{
		filepath.Join("Contents", "Resources", "pg", "bin", "initdb"),
		filepath.Join("Contents", "Resources", "web", "index.html"),
		filepath.Join("Contents", "Resources", "client", "Keel.app", "Contents", "MacOS", "Keel"),
		filepath.Join("Contents", "Resources", "icon.icns"),
		filepath.Join("Contents", "Resources", "icon.png"),
		filepath.Join("Contents", "Resources", "README.md"),
	} {
		if _, err := os.Stat(filepath.Join(staging, rel)); err != nil {
			t.Fatalf("staged bundle is missing %s: %v", rel, err)
		}
	}
	plist, err := os.ReadFile(filepath.Join(staging, "Contents", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<key>CFBundleExecutable</key><string>keel</string>",
		"<key>CFBundleIdentifier</key><string>com.fde2e.keel</string>",
		"<key>CFBundleName</key><string>Keel</string>",
		"<key>CFBundleDisplayName</key><string>Keel</string>",
		"<key>CFBundlePackageType</key><string>APPL</string>",
		"<key>LSMinimumSystemVersion</key><string>14.0</string>",
		"<key>NSHighResolutionCapable</key><true/>",
	} {
		if !strings.Contains(string(plist), want) {
			t.Fatalf("Info.plist is missing %q", want)
		}
	}
	if !strings.Contains(string(plist), "<string>"+version+"</string>") {
		t.Fatalf("Info.plist is missing the version %q", version)
	}
}

func TestInstalledResourcesPointAtContentsResources(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS bundle layout")
	}
	signature := runtimeSignature()
	if signature == "" {
		t.Skip("this test build embeds no runtime assets")
	}
	app := filepath.Join(t.TempDir(), "Keel.app")
	exe := filepath.Join(app, "Contents", "MacOS", "keel")
	writeTreeFile(t, exe, "kernel")
	writeTreeFile(t, filepath.Join(app, "Contents", "Resources", "pg", "bin", "initdb"), "pg")
	writeTreeFile(t, filepath.Join(app, "Contents", "Resources", "web", "index.html"), "web")
	marker := filepath.Join(app, "Contents", "Resources", ".keel-runtime")
	if err := os.WriteFile(marker, []byte(signature+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, ok := installedResourcesAt(exe)
	if want := filepath.Join(app, "Contents", "Resources"); !ok || got != want {
		t.Fatalf("installedResourcesAt = %q, %v; want %q, true", got, ok, want)
	}
	// A binary replaced by the updater must not serve the previous bundle's
	// snapshot: a stale marker changes the result to false.
	if err := os.WriteFile(marker, []byte("stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := installedResourcesAt(exe); ok {
		t.Fatal("stale .keel-runtime marker was accepted")
	}
}

func TestInstallInfoPlistDeclaresNativeExecutable(t *testing.T) {
	plist := infoPlist()
	if !strings.Contains(plist, "<key>CFBundleExecutable</key><string>keel</string>") {
		t.Fatal("CFBundleExecutable must name the Go kernel as keel")
	}
	if strings.Contains(plist, "<key>CFBundleExecutable</key><string>Keel</string>") {
		t.Fatal("CFBundleExecutable still names the old shell launcher")
	}
}
