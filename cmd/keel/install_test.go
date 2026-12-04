package main

import (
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
