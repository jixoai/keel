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
