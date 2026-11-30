//go:build linux || darwin

package hotrestart

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// unixControlPathMax keeps the control socket under the kernel's sun_path
// limit (104 bytes on macOS, 108 on Linux). Leave room for the NUL byte.
const unixControlPathMax = 100

// listenControl creates the Unix domain control socket in a private directory.
// An existing live socket is never replaced; a stale socket file is removed
// after a liveness probe and an inode re-check.
func listenControl(socketPath string, mode os.FileMode) (net.Listener, string, error) {
	if socketPath == "" {
		return nil, "", errors.New("hotrestart: control socket path is required on this platform")
	}
	if len(socketPath) > unixControlPathMax {
		return nil, "", fmt.Errorf("hotrestart: control socket path is %d bytes, limit is %d", len(socketPath), unixControlPathMax)
	}
	if err := ensurePrivateDir(filepath.Dir(socketPath)); err != nil {
		return nil, "", err
	}
	if fi, err := os.Lstat(socketPath); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, "", fmt.Errorf("hotrestart: %s exists and is not a socket", socketPath)
		}
		alive, err := controlSocketAlive(socketPath)
		if err != nil {
			return nil, "", err
		}
		if alive {
			return nil, "", fmt.Errorf("%w: %s", ErrControlInUse, socketPath)
		}
		current, err := os.Lstat(socketPath)
		if err != nil {
			return nil, "", fmt.Errorf("hotrestart: re-check stale control socket: %w", err)
		}
		if !os.SameFile(fi, current) {
			return nil, "", fmt.Errorf("hotrestart: control socket %s changed during staleness check", socketPath)
		}
		if err := os.Remove(socketPath); err != nil {
			return nil, "", fmt.Errorf("hotrestart: remove stale control socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("hotrestart: inspect control socket: %w", err)
	}
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, "", fmt.Errorf("hotrestart: listen control socket: %w", err)
	}
	if ul, ok := ln.(*net.UnixListener); ok {
		// The cleanup wrapper removes the path itself, after checking the
		// inode, so a replacement file is never unlinked by net.
		ul.SetUnlinkOnClose(false)
	}
	if err := os.Chmod(socketPath, mode); err != nil {
		_ = ln.Close()
		_ = os.Remove(socketPath)
		return nil, "", fmt.Errorf("hotrestart: chmod control socket: %w", err)
	}
	ident, err := os.Stat(socketPath)
	if err != nil {
		_ = ln.Close()
		_ = os.Remove(socketPath)
		return nil, "", fmt.Errorf("hotrestart: stat control socket: %w", err)
	}
	return &cleanupUnixListener{Listener: ln, path: socketPath, ident: ident}, socketPath, nil
}

func ensurePrivateDir(dir string) error {
	fi, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("hotrestart: create control socket directory: %w", err)
		}
		fi, err = os.Stat(dir)
	}
	if err != nil {
		return fmt.Errorf("hotrestart: stat control socket directory: %w", err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("hotrestart: control socket parent %s is not a directory", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: %s has mode %04o", ErrControlDirInsecure, dir, fi.Mode().Perm())
	}
	return nil
}

// controlSocketAlive reports whether a live process accepts on the path.
func controlSocketAlive(path string) (bool, error) {
	conn, err := net.DialTimeout("unix", path, 200*time.Millisecond)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
			return false, nil
		}
		return false, fmt.Errorf("hotrestart: probe control socket: %w", err)
	}
	_ = conn.Close()
	return true, nil
}

func dialControl(ctx context.Context, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", address)
}

// cleanupUnixListener removes the socket file when closed, but only while the
// path still refers to the inode it created.
type cleanupUnixListener struct {
	net.Listener
	path  string
	ident os.FileInfo
	once  sync.Once
}

func (l *cleanupUnixListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() {
		if fi, statErr := os.Lstat(l.path); statErr == nil &&
			fi.Mode()&os.ModeSocket != 0 && os.SameFile(fi, l.ident) {
			_ = os.Remove(l.path)
		}
	})
	return err
}
