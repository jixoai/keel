package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Start Menu entry must carry the same icon as the executable it launches.
// Windows derives a shortcut's icon from IconLocation, and without one the
// shell falls back to a generic console icon even when the PE has a resource.
func TestWindowsShortcutScriptPinsExeIcon(t *testing.T) {
	shortcut := `C:\Users\Ann O'Neil\AppData\Roaming\Microsoft\Windows\Start Menu\Programs\Keel.lnk`
	target := `C:\Users\Ann O'Neil\AppData\Local\Keel\keel.exe`
	script := windowsShortcutScript(shortcut, target)

	for _, want := range []string{
		`$s.TargetPath='C:\Users\Ann O''Neil\AppData\Local\Keel\keel.exe'`,
		`$s.Arguments='start'`,
		`$s.IconLocation='C:\Users\Ann O''Neil\AppData\Local\Keel\keel.exe,0'`,
		`$s.Save()`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("shortcut script does not contain %q:\n%s", want, script)
		}
	}
}

func TestNeedsMacInstall(t *testing.T) {
	app := "/Users/ann/Applications/Keel.app"
	installed := app + "/Contents/MacOS/keel"
	downloaded := "/Users/ann/Downloads/keel"
	if needsMacInstall(installed, app) {
		t.Fatalf("the installed app launcher must not reinstall")
	}
	if !needsMacInstall(downloaded, app) {
		t.Fatalf("a downloaded binary must install")
	}
	if needsMacInstall("/USERS/ANN/APPLICATIONS/KEEL.APP/CONTENTS/MACOS/KEEL", app) {
		t.Fatalf("the installed path comparison must be case-insensitive")
	}
	if needsMacInstall("/Applications/Keel.app/Contents/MacOS/keel", app) {
		t.Fatalf("any .app launcher is already installed, not a downloaded binary")
	}
}

// TestLegacyInstallNotices pins the migration hint for a pre-mount install: the
// old variant binaries and local PostgreSQL trees are reported (never deleted),
// while a clean tree produces no noise.
func TestLegacyInstallNotices(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"keel-full", "keel-lite.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "dev-pg"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "runtime", "0.9.0", "pg"), 0o700); err != nil {
		t.Fatal(err)
	}
	notices := strings.Join(legacyInstallNotices(dir, home), "\n")
	for _, want := range []string{"keel-full", "keel-lite.exe", filepath.Join(home, "dev-pg"), filepath.Join(home, "runtime", "0.9.0", "pg")} {
		if !strings.Contains(notices, want) {
			t.Errorf("legacy notices do not mention %q:\n%s", want, notices)
		}
	}
	if got := legacyInstallNotices(t.TempDir(), t.TempDir()); len(got) != 0 {
		t.Fatalf("clean install produced notices: %v", got)
	}
}
