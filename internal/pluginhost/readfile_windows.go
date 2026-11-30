//go:build windows

package pluginhost

import (
	"fmt"
	"os"
)

// readFileNoSymlink checks for a symlink before reading; Windows has no
// O_NOFOLLOW equivalent here, so ACLs and the token remain the boundary.
func readFileNoSymlink(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s is a symlink", ErrUnsafeStateDir, path)
	}
	return os.ReadFile(path)
}
