package pluginhost

import (
	"errors"
	"fmt"
	"os"
	"runtime"
)

// ensureSecureDir creates path if needed and refuses a symlink, non-directory
// or group/world-accessible state directory. On Unix it also requires the
// current user to own the directory; Windows ACLs are left to the installer
// and the token (see the package limitations).
func ensureSecureDir(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if mkdirErr := os.MkdirAll(path, 0o700); mkdirErr != nil {
			return fmt.Errorf("pluginhost: create state dir %s: %w", path, mkdirErr)
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return fmt.Errorf("pluginhost: inspect state dir %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s is a symlink", ErrUnsafeStateDir, path)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrUnsafeStateDir, path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: %s has mode %04o, want 0700 or stricter", ErrUnsafeStateDir, path, info.Mode().Perm())
	}
	return checkDirOwner(info)
}
