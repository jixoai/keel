//go:build linux || darwin

package hotrestart

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const (
	listenerFDSupported = true
	platformStrategy    = "unix-fd"
	// maxRightsDescriptors is the OOB capacity we parse; exactly one is
	// accepted, extra descriptors are rejected and closed.
	maxRightsDescriptors = 8
)

var oobBufferSize = unix.CmsgSpace(4 * maxRightsDescriptors)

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

// recvStatusAndRights reads one status byte, its SCM_RIGHTS control message and
// the recvmsg flags (for MSG_CTRUNC/MSG_TRUNC detection).
func recvStatusAndRights(conn net.Conn, p, oob []byte) (n, oobn, flags int, err error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, 0, 0, errors.New("hotrestart: control connection is not a Unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, 0, 0, err
	}
	var opErr error
	if err := raw.Read(func(fd uintptr) bool {
		for {
			n, oobn, flags, _, opErr = unix.Recvmsg(int(fd), p, oob, 0)
			if opErr == unix.EINTR {
				continue
			}
			break
		}
		return opErr != unix.EAGAIN
	}); err != nil {
		return 0, 0, 0, err
	}
	if opErr != nil {
		return 0, 0, 0, opErr
	}
	return n, oobn, flags, nil
}

func truncatedFlags(flags int) bool {
	return flags&(unix.MSG_CTRUNC|unix.MSG_TRUNC) != 0
}

func sendmsgWithFD(uc *net.UnixConn, payload []byte, fd int) error {
	raw, err := uc.SyscallConn()
	if err != nil {
		return err
	}
	oob := unix.UnixRights(fd)
	var opErr error
	if err := raw.Write(func(sockfd uintptr) bool {
		for {
			opErr = unix.Sendmsg(int(sockfd), payload, oob, nil, 0)
			if opErr == unix.EINTR {
				continue
			}
			break
		}
		return opErr != unix.EAGAIN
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
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return nil, fmt.Errorf("%w: parse control message: %v", ErrProtocol, err)
	}
	var fds []int
	for i := range msgs {
		got, err := unix.ParseUnixRights(&msgs[i])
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
			_ = unix.Close(fd)
		}
	}
}

// listenerFromFD takes ownership of fd (exactly one owner) and reconstructs a
// validated TCP listener from it. The descriptor is always closed before this
// function returns; the returned listener holds an independent duplicate.
func listenerFromFD(fd int, expectedAddr string) (net.Listener, error) {
	f := os.NewFile(uintptr(fd), "hotrestart-listener")
	if f == nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("%w: descriptor %d", ErrNotListener, fd)
	}
	defer func() { _ = f.Close() }()

	preloaded, err := validateListenerFD(fd, expectedAddr)
	if err != nil {
		if preloaded != nil {
			_ = preloaded.Close()
		}
		return nil, err
	}
	ln, err := net.FileListener(f)
	if err != nil {
		if preloaded != nil {
			_ = preloaded.Close()
		}
		return nil, fmt.Errorf("%w: %v", ErrNotListener, err)
	}
	if preloaded != nil {
		return &preloadedListener{Listener: ln, conn: preloaded}, nil
	}
	return ln, nil
}

// validateListenerFD rejects non-TCP, non-stream, wrong-address and
// non-listening descriptors. The listening-state check uses a non-blocking
// accept probe because getsockopt(SO_ACCEPTCONN) is unavailable on macOS: a
// listening socket yields EAGAIN (or an already pending connection), while a
// bound-not-listening or connected socket yields EINVAL. A pending connection
// is preserved as preloaded rather than dropped.
func validateListenerFD(fd int, expectedAddr string) (net.Conn, error) {
	sa, err := unix.Getsockname(fd)
	if err != nil {
		return nil, fmt.Errorf("%w: getsockname: %v", ErrNotListener, err)
	}
	local, ok := sockaddrAddrPort(sa)
	if !ok {
		return nil, fmt.Errorf("%w: descriptor is not an IP socket", ErrNotListener)
	}
	sotype, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TYPE)
	if err != nil {
		return nil, fmt.Errorf("%w: SO_TYPE: %v", ErrNotListener, err)
	}
	if sotype != unix.SOCK_STREAM {
		return nil, fmt.Errorf("%w: socket type %d is not stream", ErrNotListener, sotype)
	}
	if expectedAddr != "" {
		want, err := netip.ParseAddrPort(expectedAddr)
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %v", ErrWrongListenerAddress, expectedAddr, err)
		}
		if normalizeAddrPort(local) != normalizeAddrPort(want) {
			return nil, fmt.Errorf("%w: listener is %s, expected %s", ErrWrongListenerAddress, local, want)
		}
	}
	return probeListening(fd)
}

func sockaddrAddrPort(sa unix.Sockaddr) (netip.AddrPort, bool) {
	switch s := sa.(type) {
	case *unix.SockaddrInet4:
		return netip.AddrPortFrom(netip.AddrFrom4(s.Addr), uint16(s.Port)), true
	case *unix.SockaddrInet6:
		addr := netip.AddrFrom16(s.Addr)
		if s.ZoneId != 0 {
			addr = addr.WithZone(zoneName(s.ZoneId))
		}
		return netip.AddrPortFrom(addr, uint16(s.Port)), true
	default:
		return netip.AddrPort{}, false
	}
}

func zoneName(id uint32) string {
	if ifi, err := net.InterfaceByIndex(int(id)); err == nil {
		return ifi.Name
	}
	return fmt.Sprintf("%d", id)
}

func normalizeAddrPort(ap netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(ap.Addr().WithZone(""), ap.Port())
}

func probeListening(fd int) (net.Conn, error) {
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: fcntl: %v", ErrNotListener, err)
	}
	restore := flags&unix.O_NONBLOCK == 0
	if restore {
		if err := unix.SetNonblock(fd, true); err != nil {
			return nil, fmt.Errorf("%w: set nonblocking: %v", ErrNotListener, err)
		}
		defer func() { _ = unix.SetNonblock(fd, false) }()
	}
	nfd, _, acceptErr := unix.Accept(fd)
	if acceptErr != nil {
		if errors.Is(acceptErr, unix.EAGAIN) || errors.Is(acceptErr, unix.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: accept probe: %v", ErrNotListener, acceptErr)
	}
	cf := os.NewFile(uintptr(nfd), "hotrestart-pending")
	if cf == nil {
		_ = unix.Close(nfd)
		return nil, fmt.Errorf("%w: pending connection", ErrNotListener)
	}
	defer func() { _ = cf.Close() }()
	conn, err := net.FileConn(cf)
	if err != nil {
		return nil, fmt.Errorf("%w: pending connection: %v", ErrNotListener, err)
	}
	return conn, nil
}

// preloadedListener returns a connection consumed by the listening-state probe
// before delegating to the reconstructed listener.
type preloadedListener struct {
	net.Listener
	mu   sync.Mutex
	conn net.Conn
}

func (l *preloadedListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.conn != nil {
		c := l.conn
		l.conn = nil
		l.mu.Unlock()
		return c, nil
	}
	l.mu.Unlock()
	return l.Listener.Accept()
}

func (l *preloadedListener) Close() error {
	l.mu.Lock()
	c := l.conn
	l.conn = nil
	l.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
	return l.Listener.Close()
}

// TCPListener exposes the underlying TCP descriptor so an adopted Owner can
// hand it onward.
func (l *preloadedListener) TCPListener() *net.TCPListener {
	tcp, _ := l.Listener.(*net.TCPListener)
	return tcp
}

// SetDeadline lets Gate.Detach wake the accept loop through the wrapper.
func (l *preloadedListener) SetDeadline(t time.Time) error {
	if dl, ok := l.Listener.(interface{ SetDeadline(time.Time) error }); ok {
		return dl.SetDeadline(t)
	}
	return ErrDetachUnsupported
}
