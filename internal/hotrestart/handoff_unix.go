//go:build linux || darwin

package hotrestart

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
)

const (
	listenerFDSupported = true
	platformStrategy    = "unix-fd"
	// maxRightsDescriptors is the OOB capacity we parse; exactly one is
	// accepted, extra descriptors are rejected and closed.
	maxRightsDescriptors = 8
)

var oobBufferSize = syscall.CmsgSpace(4 * maxRightsDescriptors)

// sendListener writes the success status and the listening descriptor in one
// sendmsg, so the successor receives them atomically.
func sendListener(conn net.Conn, owner *Owner) error {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return writeStatus(conn, statusInternal, "control connection is not a Unix socket")
	}
	ln := owner.tcpListener()
	if ln == nil {
		return writeStatus(conn, statusUnavailable, "listener is closed")
	}
	raw, err := ln.SyscallConn()
	if err != nil {
		return writeStatus(conn, statusInternal, err.Error())
	}
	var controlErr, sendErr error
	controlErr = raw.Control(func(fd uintptr) {
		sendErr = sendmsgWithFD(uc, []byte{statusOK}, int(fd))
	})
	if controlErr != nil {
		return writeStatus(conn, statusInternal, controlErr.Error())
	}
	if sendErr != nil {
		return writeStatus(conn, statusInternal, sendErr.Error())
	}
	owner.recordHandoff()
	return nil
}

// recvStatusAndRights reads one status byte and its SCM_RIGHTS control message.
func recvStatusAndRights(conn net.Conn, p, oob []byte) (n, oobn int, err error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, 0, errors.New("hotrestart: control connection is not a Unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, 0, err
	}
	var opErr error
	if err := raw.Read(func(fd uintptr) bool {
		for {
			n, oobn, _, _, opErr = syscall.Recvmsg(int(fd), p, oob, 0)
			if opErr == syscall.EINTR {
				continue
			}
			break
		}
		return opErr != syscall.EAGAIN
	}); err != nil {
		return 0, 0, err
	}
	if opErr != nil {
		return 0, 0, opErr
	}
	return n, oobn, nil
}

func sendmsgWithFD(uc *net.UnixConn, payload []byte, fd int) error {
	raw, err := uc.SyscallConn()
	if err != nil {
		return err
	}
	oob := syscall.UnixRights(fd)
	var opErr error
	if err := raw.Write(func(sockfd uintptr) bool {
		for {
			opErr = syscall.Sendmsg(int(sockfd), payload, oob, nil, 0)
			if opErr == syscall.EINTR {
				continue
			}
			break
		}
		return opErr != syscall.EAGAIN
	}); err != nil {
		return err
	}
	return opErr
}

// parseFDs extracts every descriptor from the OOB data.
func parseFDs(oob []byte) ([]int, error) {
	if len(oob) == 0 {
		return nil, nil
	}
	msgs, err := syscall.ParseSocketControlMessage(oob)
	if err != nil {
		return nil, fmt.Errorf("%w: parse control message: %v", ErrProtocol, err)
	}
	var fds []int
	for i := range msgs {
		got, err := syscall.ParseUnixRights(&msgs[i])
		if err != nil {
			closeFDs(fds)
			return nil, fmt.Errorf("%w: parse descriptor rights: %v", ErrProtocol, err)
		}
		fds = append(fds, got...)
	}
	return fds, nil
}

func closeFDs(fds []int) {
	for _, fd := range fds {
		if fd >= 0 {
			_ = syscall.Close(fd)
		}
	}
}

// listenerFromFD reconstructs a net.Listener from a received descriptor. The
// descriptor is validated as a listening socket: connected sockets and
// non-sockets are rejected instead of surfacing an obscure Accept error.
func listenerFromFD(fd int) (net.Listener, error) {
	if fd < 0 {
		return nil, fmt.Errorf("%w: invalid descriptor %d", ErrNotListener, fd)
	}
	// getsockopt(SO_ACCEPTCONN) is not portable (macOS returns ENOPROTOOPT),
	// but getpeername distinguishes a listener (ENOTCONN) from a connected
	// socket (success) and a non-socket (ENOTSOCK) everywhere we build.
	if _, err := syscall.Getpeername(fd); err == nil {
		return nil, fmt.Errorf("%w: descriptor is connected", ErrNotListener)
	} else if !errors.Is(err, syscall.ENOTCONN) {
		return nil, fmt.Errorf("%w: %v", ErrNotListener, err)
	}
	f := os.NewFile(uintptr(fd), "hotrestart-listener")
	if f == nil {
		return nil, fmt.Errorf("%w: descriptor %d", ErrNotListener, fd)
	}
	defer func() { _ = f.Close() }()
	ln, err := net.FileListener(f)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotListener, err)
	}
	return ln, nil
}
