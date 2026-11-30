//go:build !windows

package pluginhost

import (
	"fmt"
	"os"
	"syscall"
)

func checkDirOwner(info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("%w: owned by uid %d, want %d", ErrUnsafeStateDir, stat.Uid, os.Geteuid())
	}
	return nil
}
