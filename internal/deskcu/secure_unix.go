//go:build !windows

package deskcu

import (
	"fmt"
	"os"
)

// securePrivatePath enforces user-only access on a token directory/file. It
// refuses a symlink, tightens the mode when a pre-existing path was wider, and
// verifies the result instead of assuming chmod succeeded.
func securePrivatePath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("deskcu: inspect token path: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("deskcu: refusing a symlinked token path")
	}
	mode := os.FileMode(0o600)
	if directory {
		mode = 0o700
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("deskcu: secure token path: %w", err)
	}
	info, err = os.Lstat(path)
	if err != nil {
		return fmt.Errorf("deskcu: inspect token path: %w", err)
	}
	if permission := info.Mode().Perm(); permission&0o077 != 0 {
		return fmt.Errorf("deskcu: token path %s has mode %04o, want user-only access", path, permission)
	}
	return nil
}
