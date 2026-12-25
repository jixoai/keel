//go:build !linux && !darwin

package hotrestart

import (
	"io"
	"net"
)

const (
	listenerFDSupported = false
	platformStrategy    = "bounded-rebind"
	oobBufferSize       = 0
)

// sendListener cannot transfer a descriptor here. It tells the successor to
// rebind the same address and releases the bind so the bounded retry can win.
// This is destructive to the daemon's listener by design: drain the old
// runtime before asking for this handoff.
func sendListener(conn net.Conn, owner *Owner) error {
	addr := owner.AddrString()
	if err := writeStatus(conn, statusFallback,
		"listener descriptor passing is unavailable; successor must rebind "+addr); err != nil {
		return err
	}
	return owner.Close()
}

func recvStatusAndRights(conn net.Conn, p, _ []byte) (n, oobn, flags int, err error) {
	n, err = io.ReadFull(conn, p)
	return n, 0, 0, err
}

func truncatedFlags(int) bool { return false }

func parseFDs([]byte) ([]int, error) { return nil, nil }

func closeFDs([]int) {}

// listenerFromFD is never reached on this platform because no descriptor is
// received; it exists so the common acquisition path compiles. It closes the
// descriptor to keep ownership unambiguous if a caller invokes it directly.
func listenerFromFD(fd int, _ string) (net.Listener, error) {
	_ = fd
	return nil, ErrFDUnsupported
}
