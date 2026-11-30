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

func recvStatusAndRights(conn net.Conn, p, _ []byte) (n, oobn int, err error) {
	n, err = io.ReadFull(conn, p)
	return n, 0, err
}

func parseFDs([]byte) ([]int, error) { return nil, nil }

func closeFDs([]int) {}

func listenerFromFD(int) (net.Listener, error) { return nil, ErrFDUnsupported }
