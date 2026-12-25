//go:build !windows

package pluginhost

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// readFileNoSymlink opens with O_NOFOLLOW so a token/rendezvous symlink cannot
// redirect a kernel or supervisor to another file.
func readFileNoSymlink(path string) ([]byte, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = unix.Close(fd)
		return nil, os.ErrInvalid
	}
	defer file.Close()
	return io.ReadAll(file)
}
