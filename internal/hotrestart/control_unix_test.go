//go:build linux || darwin

package hotrestart

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const testToken = "0123456789abcdef" // 16 bytes: the minimum accepted token

func acquireFromCtl(ctx context.Context, ctl *ControlServer, owner *Owner, token string) (net.Listener, error) {
	return Acquire(ctx, AcquireConfig{
		ControlAddress: ctl.Address(),
		Token:          token,
		ListenerID:     owner.ID(),
		BindAddress:    owner.AddrString(),
		Timeout:        2 * time.Second,
	})
}

func makePipePair(t *testing.T) (readFD, writeFD int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	t.Cleanup(func() {
		_ = r.Close()
		_ = w.Close()
	})
	return int(r.Fd()), int(w.Fd())
}

func sendMsgWithFDs(fd int, payload []byte, descriptors []int) error {
	return unix.Sendmsg(fd, payload, unix.UnixRights(descriptors...), nil, 0)
}

func TestHandoffInProcess(t *testing.T) {
	owner := mustBind(t, "inproc")
	ctl, _ := startControl(t, owner, testToken)
	ctx := context.Background()

	firstToken := ctl.Token()
	child, err := acquireFromCtl(ctx, ctl, owner, firstToken)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if got := owner.HandoffCount(); got != 1 {
		t.Fatalf("handoff count = %d, want 1", got)
	}
	client, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	server := acceptTimeout(t, child, 2*time.Second)
	if _, err := client.Write([]byte("ping")); err != nil {
		t.Fatalf("client write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(server, buf); err != nil {
		t.Fatalf("server read: %v", err)
	}
	if string(buf) != "ping" {
		t.Fatalf("server read %q", buf)
	}
	_ = server.Close()
	_ = client.Close()
	_ = child.Close()

	// Replaying the token immediately after its handoff is rejected and does
	// not move the listener again.
	_, err = acquireFromCtl(ctx, ctl, owner, firstToken)
	if !errors.Is(err, ErrTokenConsumed) {
		t.Fatalf("replayed token err = %v, want %v", err, ErrTokenConsumed)
	}
	if got := owner.HandoffCount(); got != 1 {
		t.Fatalf("replayed token moved the listener: handoffs = %d", got)
	}

	// Closing the successor's copy must not affect the owner: another
	// acquisition with the rotated token still works.
	child2, err := acquireFromCtl(ctx, ctl, owner, ctl.Token())
	if err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	defer child2.Close()
	client2, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("second dial: %v", err)
	}
	defer client2.Close()
	server2 := acceptTimeout(t, child2, 2*time.Second)
	_ = server2.Close()
	if got := owner.HandoffCount(); got != 2 {
		t.Fatalf("handoff count = %d, want 2", got)
	}
}

func TestHandshakeRejections(t *testing.T) {
	owner := mustBind(t, "rejections")
	ctl, _ := startControl(t, owner, testToken)

	valid, err := encodeRequest(tokenDigest(ctl.Token()), owner.ID())
	if err != nil {
		t.Fatal(err)
	}
	badMagic := append([]byte(nil), valid...)
	badMagic[0] = 'X'
	wrongToken, err := encodeRequest(tokenDigest("fedcba9876543210"), owner.ID())
	if err != nil {
		t.Fatal(err)
	}
	wrongID, err := encodeRequest(tokenDigest(ctl.Token()), "other-listener")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		frame      []byte
		wantStatus byte
	}{
		{name: "bad magic", frame: badMagic, wantStatus: statusBadMagic},
		{name: "bad token", frame: wrongToken, wantStatus: statusBadToken},
		{name: "unknown listener", frame: wrongID, wantStatus: statusUnknownListener},
		{name: "garbage", frame: make([]byte, requestFrameSize), wantStatus: statusBadMagic},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conn, err := net.Dial("unix", ctl.Address())
			if err != nil {
				t.Fatalf("dial control: %v", err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := conn.Write(tc.frame); err != nil {
				t.Fatalf("write frame: %v", err)
			}
			status, fds, message, err := readReply(conn)
			if err != nil {
				t.Fatalf("read reply: %v", err)
			}
			if status != tc.wantStatus {
				t.Fatalf("status = %d, want %d (message %q)", status, tc.wantStatus, message)
			}
			if len(fds) != 0 {
				closeFDs(fds)
				t.Fatalf("rejection carried %d descriptors", len(fds))
			}
			if message == "" {
				t.Fatal("rejection had no diagnostic message")
			}
		})
	}
	if got := owner.HandoffCount(); got != 0 {
		t.Fatalf("rejections transferred the listener %d times", got)
	}

	// A valid handshake still works after all rejections.
	child, err := acquireFromCtl(context.Background(), ctl, owner, ctl.Token())
	if err != nil {
		t.Fatalf("acquire after rejections: %v", err)
	}
	_ = child.Close()
}

func TestAcquireRejectsShortToken(t *testing.T) {
	_, err := Acquire(context.Background(), AcquireConfig{
		ControlAddress: "/tmp/does-not-matter.sock",
		Token:          "short",
		ListenerID:     "id",
		BindAddress:    "127.0.0.1:1",
	})
	if !errors.Is(err, ErrTokenTooShort) {
		t.Fatalf("err = %v, want %v", err, ErrTokenTooShort)
	}
}

func TestAcquireRequiresBindAddress(t *testing.T) {
	_, err := Acquire(context.Background(), AcquireConfig{
		ControlAddress: "/tmp/does-not-matter.sock",
		Token:          testToken,
		ListenerID:     "id",
	})
	if !errors.Is(err, ErrBindAddressRequired) {
		t.Fatalf("err = %v, want %v", err, ErrBindAddressRequired)
	}
}

func TestAcquireRejectsMissingDescriptor(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		frame := make([]byte, requestFrameSize)
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		_, _ = conn.Write([]byte{statusOK}) // success status, no SCM_RIGHTS
	}()

	_, err = Acquire(context.Background(), AcquireConfig{
		ControlAddress: path,
		Token:          testToken,
		ListenerID:     "id",
		BindAddress:    "127.0.0.1:1",
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrFDCount) {
		t.Fatalf("acquire err = %v, want %v", err, ErrFDCount)
	}
}

func TestAcquireRejectsMultipleDescriptors(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	pipeA, pipeB := makePipePair(t)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		frame := make([]byte, requestFrameSize)
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		uc := conn.(*net.UnixConn)
		raw, err := uc.SyscallConn()
		if err != nil {
			return
		}
		_ = raw.Control(func(fd uintptr) {
			_ = sendMsgWithFDs(int(fd), []byte{statusOK}, []int{pipeA, pipeB})
		})
	}()

	_, err = Acquire(context.Background(), AcquireConfig{
		ControlAddress: path,
		Token:          testToken,
		ListenerID:     "id",
		BindAddress:    "127.0.0.1:1",
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrFDCount) {
		t.Fatalf("acquire err = %v, want %v", err, ErrFDCount)
	}
}

func TestAcquireRejectsNonListenerDescriptor(t *testing.T) {
	path := shortSocketPath(t)
	control, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("control listen: %v", err)
	}
	defer control.Close()

	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpLn.Close()
	client, err := net.Dial("tcp", tcpLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	accepted, err := tcpLn.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	file, err := accepted.(*net.TCPConn).File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	notAListener := int(file.Fd())
	localAddr := accepted.LocalAddr().String()

	go func() {
		conn, err := control.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		frame := make([]byte, requestFrameSize)
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		uc := conn.(*net.UnixConn)
		raw, err := uc.SyscallConn()
		if err != nil {
			return
		}
		_ = raw.Control(func(fd uintptr) {
			_ = sendMsgWithFDs(int(fd), []byte{statusOK}, []int{notAListener})
		})
	}()

	_, err = Acquire(context.Background(), AcquireConfig{
		ControlAddress: path,
		Token:          testToken,
		ListenerID:     "id",
		BindAddress:    localAddr,
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrNotListener) {
		t.Fatalf("acquire err = %v, want %v", err, ErrNotListener)
	}
}

func TestAcquireRejectsUnixListener(t *testing.T) {
	controlPath := shortSocketPath(t)
	control, err := net.Listen("unix", controlPath)
	if err != nil {
		t.Fatalf("control listen: %v", err)
	}
	defer control.Close()

	unixPath := shortSocketPath(t)
	ul, err := net.Listen("unix", unixPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ul.Close()
	file, err := ul.(*net.UnixListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fd := int(file.Fd())

	go func() {
		conn, err := control.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		frame := make([]byte, requestFrameSize)
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		raw, err := conn.(*net.UnixConn).SyscallConn()
		if err != nil {
			return
		}
		_ = raw.Control(func(sockfd uintptr) {
			_ = sendMsgWithFDs(int(sockfd), []byte{statusOK}, []int{fd})
		})
	}()

	_, err = Acquire(context.Background(), AcquireConfig{
		ControlAddress: controlPath,
		Token:          testToken,
		ListenerID:     "id",
		BindAddress:    "127.0.0.1:1",
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrNotListener) {
		t.Fatalf("acquire err = %v, want %v", err, ErrNotListener)
	}
}

func TestAcquireRejectsBoundNotListening(t *testing.T) {
	controlPath := shortSocketPath(t)
	control, err := net.Listen("unix", controlPath)
	if err != nil {
		t.Fatalf("control listen: %v", err)
	}
	defer control.Close()

	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		t.Fatal(err)
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}
	sa, err := unix.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	local := fmt.Sprintf("127.0.0.1:%d", sa.(*unix.SockaddrInet4).Port)

	go func() {
		conn, err := control.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		frame := make([]byte, requestFrameSize)
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		raw, err := conn.(*net.UnixConn).SyscallConn()
		if err != nil {
			return
		}
		_ = raw.Control(func(sockfd uintptr) {
			_ = sendMsgWithFDs(int(sockfd), []byte{statusOK}, []int{fd})
		})
	}()

	_, err = Acquire(context.Background(), AcquireConfig{
		ControlAddress: controlPath,
		Token:          testToken,
		ListenerID:     "id",
		BindAddress:    local,
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrNotListener) {
		t.Fatalf("acquire err = %v, want %v", err, ErrNotListener)
	}
}

func TestAcquireRejectsWrongAddress(t *testing.T) {
	owner := mustBind(t, "wrong-address")
	ctl, _ := startControl(t, owner, testToken)

	_, err := Acquire(context.Background(), AcquireConfig{
		ControlAddress: ctl.Address(),
		Token:          ctl.Token(),
		ListenerID:     owner.ID(),
		BindAddress:    "127.0.0.1:1",
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrWrongListenerAddress) {
		t.Fatalf("acquire err = %v, want %v", err, ErrWrongListenerAddress)
	}
}

func TestListenerFromFDClosesDescriptor(t *testing.T) {
	owner := mustBind(t, "ownership")
	tcp := owner.Listener().(*net.TCPListener)
	file, err := tcp.File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	dup, err := unix.Dup(int(file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := listenerFromFD(dup, owner.AddrString())
	if err != nil {
		t.Fatalf("listenerFromFD: %v", err)
	}
	// listenerFromFD took ownership of dup and closed it exactly once.
	if _, err := unix.FcntlInt(uintptr(dup), unix.F_GETFD, 0); !errors.Is(err, unix.EBADF) {
		t.Fatalf("descriptor %d still open or closed twice: err=%v", dup, err)
	}
	if ln.Addr().String() != owner.AddrString() {
		t.Fatalf("listener addr = %s, want %s", ln.Addr(), owner.AddrString())
	}
	_ = ln.Close()
}

func TestListenerFromFDRejectsNonListeners(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	pipeDup, err := unix.Dup(int(reader.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listenerFromFD(pipeDup, ""); !errors.Is(err, ErrNotListener) {
		t.Fatalf("pipe descriptor err = %v, want %v", err, ErrNotListener)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	accepted, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	file, err := accepted.(*net.TCPConn).File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	connDup, err := unix.Dup(int(file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listenerFromFD(connDup, accepted.LocalAddr().String()); !errors.Is(err, ErrNotListener) {
		t.Fatalf("connected descriptor err = %v, want %v", err, ErrNotListener)
	}
}

func TestControlServerRejectsClosedOwner(t *testing.T) {
	owner := mustBind(t, "closed")
	ctl, _ := startControl(t, owner, testToken)
	if err := owner.Close(); err != nil {
		t.Fatalf("close owner: %v", err)
	}
	_, err := acquireFromCtl(context.Background(), ctl, owner, ctl.Token())
	if !errors.Is(err, ErrListenerUnavailable) {
		t.Fatalf("acquire err = %v, want %v", err, ErrListenerUnavailable)
	}
}

func TestControlServerHandshakeTimeout(t *testing.T) {
	owner := mustBind(t, "timeout")
	ctl, err := NewControlServer(owner, ControlConfig{
		SocketPath:       shortSocketPath(t),
		Token:            testToken,
		HandshakeTimeout: 50 * time.Millisecond,
		Logger:           discardLogger(),
	})
	if err != nil {
		t.Fatalf("control: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- ctl.Serve(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	}()

	conn, err := net.Dial("unix", ctl.Address())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	start := time.Now()
	_, err = conn.Read(make([]byte, 1))
	if err == nil {
		t.Fatal("expected the server to close the idle handshake")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("handshake timeout took %s", elapsed)
	}
}

func TestControlSocketPathTooLong(t *testing.T) {
	owner := mustBind(t, "longpath")
	path := "/tmp/" + strings.Repeat("x", unixControlPathMax)
	if _, err := NewControlServer(owner, ControlConfig{SocketPath: path, Token: testToken}); err == nil {
		t.Fatal("control server accepted an overlong socket path")
	}
}

func TestControlSocketRequiresPrivateDirectory(t *testing.T) {
	owner := mustBind(t, "insecure-dir")
	dir, err := os.MkdirTemp("/tmp", "keel-hs-open-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = NewControlServer(owner, ControlConfig{
		SocketPath: filepath.Join(dir, "listener.sock"),
		Token:      testToken,
	})
	if !errors.Is(err, ErrControlDirInsecure) {
		t.Fatalf("err = %v, want %v", err, ErrControlDirInsecure)
	}
}

func TestControlSocketRejectsLiveSocket(t *testing.T) {
	owner := mustBind(t, "live-1")
	path := shortSocketPath(t)
	ctl, _ := startControlAt(t, owner, testToken, path)

	owner2 := mustBind(t, "live-2")
	_, err := NewControlServer(owner2, ControlConfig{SocketPath: path, Token: testToken})
	if !errors.Is(err, ErrControlInUse) {
		t.Fatalf("err = %v, want %v", err, ErrControlInUse)
	}
	_ = ctl
}

func TestControlSocketReplacesStaleSocket(t *testing.T) {
	owner := mustBind(t, "stale")
	path := shortSocketPath(t)
	addr, err := net.ResolveUnixAddr("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("stale socket file missing: %v", err)
	}
	ctl, err := NewControlServer(owner, ControlConfig{SocketPath: path, Token: testToken})
	if err != nil {
		t.Fatalf("replace stale socket: %v", err)
	}
	_ = ctl.Close()
}

func TestControlSocketCleanupChecksInode(t *testing.T) {
	owner := mustBind(t, "inode")
	ctl, err := NewControlServer(owner, ControlConfig{
		SocketPath: shortSocketPath(t),
		Token:      testToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := ctl.Address()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ctl.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cleanup removed a replacement file: %v", err)
	}
}

func TestFallbackStatusTriggersBoundedRebind(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := target.Addr().String()
	_ = target.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		frame := make([]byte, requestFrameSize)
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		_ = writeStatus(conn, statusFallback, "rebind at "+addr)
	}()

	got, err := Acquire(context.Background(), AcquireConfig{
		ControlAddress: path,
		Token:          testToken,
		ListenerID:     "id",
		BindAddress:    addr,
		Timeout:        time.Second,
	})
	if err != nil {
		t.Fatalf("acquire fallback: %v", err)
	}
	defer got.Close()
	client, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial rebound listener: %v", err)
	}
	defer client.Close()
	server := acceptTimeout(t, got, time.Second)
	_ = server.Close()
}

func TestAcquireFromEnvUnsetsVariables(t *testing.T) {
	owner := mustBind(t, "env")
	ctl, _ := startControl(t, owner, testToken)
	for k, v := range map[string]string{
		EnvControlAddress: ctl.Address(),
		EnvToken:          ctl.Token(),
		EnvListenerID:     owner.ID(),
		EnvBindAddress:    owner.AddrString(),
	} {
		t.Setenv(k, v)
	}
	ln, err := AcquireFromEnv(context.Background())
	if err != nil {
		t.Fatalf("acquire from env: %v", err)
	}
	_ = ln.Close()
	for _, k := range []string{EnvControlAddress, EnvToken, EnvListenerID, EnvBindAddress} {
		if v, ok := os.LookupEnv(k); ok {
			t.Fatalf("%s still set to %q after AcquireFromEnv", k, v)
		}
	}
	if _, err := AcquireFromEnv(context.Background()); !errors.Is(err, ErrControlAddress) {
		t.Fatalf("second AcquireFromEnv err = %v, want %v", err, ErrControlAddress)
	}
}

func TestOwnerAdopt(t *testing.T) {
	owner := mustBind(t, "adopt-source")
	ctl, _ := startControl(t, owner, testToken)
	ln, err := acquireFromCtl(context.Background(), ctl, owner, ctl.Token())
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := Adopt(ln, owner.ID())
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if adopted.ID() != owner.ID() {
		t.Fatalf("adopted id = %q", adopted.ID())
	}
	if adopted.AddrString() != owner.AddrString() {
		t.Fatalf("adopted addr = %q", adopted.AddrString())
	}
	if err := adopted.Close(); err != nil {
		t.Fatalf("adopted close: %v", err)
	}
	// The source owner still holds the socket.
	if second, err := net.Listen("tcp", owner.AddrString()); err == nil {
		_ = second.Close()
		t.Fatal("address became bindable after closing the adopted copy")
	}
}

func TestAcquireDoesNotLeakDescriptors(t *testing.T) {
	owner := mustBind(t, "fd-leak")
	ctl, _ := startControl(t, owner, testToken)
	ctx := context.Background()
	// Warm up one handoff and close it.
	ln, err := acquireFromCtl(ctx, ctl, owner, ctl.Token())
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	time.Sleep(20 * time.Millisecond)
	before := openFDCount(t)
	for i := 0; i < 30; i++ {
		ln, err := acquireFromCtl(ctx, ctl, owner, ctl.Token())
		if err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
		_ = ln.Close()
	}
	waitFor(t, 2*time.Second, "descriptor count to settle", func() bool {
		return openFDCount(t) <= before+2
	})
}

func openFDCount(t *testing.T) int {
	t.Helper()
	dir := "/dev/fd"
	if _, err := os.Stat(dir); err != nil {
		dir = "/proc/self/fd"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("cannot count descriptors: %v", err)
	}
	return len(entries)
}

// TestAcquireHelperProcess is the real child process used by
// TestChildProcessHandoff. It is skipped during a normal test run.
func TestAcquireHelperProcess(t *testing.T) {
	if os.Getenv("HOTRESTART_TEST_HELPER") != "1" {
		t.Skip("helper process for TestChildProcessHandoff")
	}
	ln, err := AcquireFromEnv(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "acquire: %v\n", err)
		os.Exit(2)
	}
	fmt.Println("READY")
	conn, err := ln.Accept()
	if err != nil {
		fmt.Fprintf(os.Stderr, "accept: %v\n", err)
		os.Exit(3)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		fmt.Fprintf(os.Stderr, "read: %v\n", err)
		os.Exit(4)
	}
	if _, err := conn.Write(buf); err != nil {
		fmt.Fprintf(os.Stderr, "write: %v\n", err)
		os.Exit(5)
	}
	_ = conn.Close()
	_ = ln.Close()
	os.Exit(0)
}

func TestChildProcessHandoff(t *testing.T) {
	owner := mustBind(t, "child")
	ctl, _ := startControl(t, owner, testToken)

	cmd := exec.Command(os.Args[0], "-test.run=^TestAcquireHelperProcess$")
	cmd.Env = append(os.Environ(), "HOTRESTART_TEST_HELPER=1")
	cmd.Env = append(cmd.Env, ctl.ChildEnv()...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})

	reader := bufio.NewReader(stdout)
	lineCh := make(chan string, 1)
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		line, _ := reader.ReadString('\n')
		lineCh <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, reader)
	}()
	select {
	case line := <-lineCh:
		if line != "READY" {
			t.Fatalf("child did not become ready: %q (stderr: %s)", line, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("child did not become ready (stderr: %s)", stderr.String())
	}

	conn, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial handed-over listener: %v", err)
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write ping: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read pong: %v", err)
	}
	if string(buf) != "ping" {
		t.Fatalf("child echoed %q", buf)
	}
	_ = conn.Close()

	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("child process did not exit")
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("child: %v (stderr: %s)", err, stderr.String())
	}
	if got := owner.HandoffCount(); got != 1 {
		t.Fatalf("handoff count = %d, want 1", got)
	}
	if second, err := net.Listen("tcp", owner.AddrString()); err == nil {
		_ = second.Close()
		t.Fatal("address became bindable while the owner still holds it")
	}
}

type helperProc struct {
	cmd     *exec.Cmd
	stderr  *bytes.Buffer
	lineCh  chan string
	drained chan struct{}
}

func startHelperProc(t *testing.T, ctl *ControlServer) *helperProc {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAcquireHelperProcess$")
	cmd.Env = append(os.Environ(), "HOTRESTART_TEST_HELPER=1")
	cmd.Env = append(cmd.Env, ctl.ChildEnv()...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderr := new(bytes.Buffer)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	h := &helperProc{
		cmd:     cmd,
		stderr:  stderr,
		lineCh:  make(chan string, 1),
		drained: make(chan struct{}),
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	reader := bufio.NewReader(stdout)
	go func() {
		defer close(h.drained)
		line, _ := reader.ReadString('\n')
		h.lineCh <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, reader)
	}()
	return h
}

func (h *helperProc) ready(t *testing.T) {
	t.Helper()
	select {
	case line := <-h.lineCh:
		if line != "READY" {
			t.Fatalf("child did not become ready: %q (stderr: %s)", line, h.stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("child did not become ready (stderr: %s)", h.stderr.String())
	}
}

func (h *helperProc) finish(t *testing.T) {
	t.Helper()
	select {
	case <-h.drained:
	case <-time.After(5 * time.Second):
		t.Fatal("child process did not exit")
	}
	if err := h.cmd.Wait(); err != nil {
		t.Fatalf("child: %v (stderr: %s)", err, h.stderr.String())
	}
}

func TestDetachThenChildProcessHandoff(t *testing.T) {
	owner := mustBind(t, "detach-child")
	gate, err := NewGate(owner.Listener(), GateOptions{Logger: discardLogger()})
	if err != nil {
		t.Fatalf("gate: %v", err)
	}
	coord, err := NewCoordinator(CoordinatorConfig{
		Gate:         gate,
		DrainTimeout: 3 * time.Second,
		Logger:       discardLogger(),
	})
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = coord.Stop(stopCtx)
		_ = owner.Close()
	})
	ctx := context.Background()

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	old := newHTTPRuntime("old", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			once.Do(func() { close(entered) })
			<-release
			_, _ = io.WriteString(w, "old-slow")
			return
		}
		_, _ = io.WriteString(w, "old")
	}))
	if err := coord.Start(ctx, old); err != nil {
		t.Fatalf("start: %v", err)
	}
	addr := owner.AddrString()

	slowErr := make(chan error, 1)
	slowBody := make(chan string, 1)
	go func() {
		_, body, err := rawGET(addr, "/slow", 5*time.Second)
		slowErr <- err
		slowBody <- body
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow request never reached the old runtime")
	}

	detachCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	if err := gate.Detach(detachCtx); err != nil {
		cancel()
		t.Fatalf("detach: %v", err)
	}
	cancel()
	if !gate.Detached() {
		t.Fatal("gate is not marked detached")
	}
	if err := gate.Detach(context.Background()); !errors.Is(err, ErrGateDetached) {
		t.Fatalf("second detach err = %v, want %v", err, ErrGateDetached)
	}

	ctl, _ := startControl(t, owner, testToken)
	child := startHelperProc(t, ctl)
	child.ready(t)

	// New connections are served by the successor process.
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial successor: %v", err)
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write ping: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read pong: %v", err)
	}
	if string(buf) != "ping" {
		t.Fatalf("successor echoed %q", buf)
	}
	_ = conn.Close()

	// The connection accepted before Detach still drains in the old runtime.
	close(release)
	if err := <-slowErr; err != nil {
		t.Fatalf("old in-flight request: %v", err)
	}
	if body := <-slowBody; body != "old-slow" {
		t.Fatalf("old in-flight body = %q", body)
	}
	child.finish(t)
	if got := owner.HandoffCount(); got != 1 {
		t.Fatalf("handoff count = %d, want 1", got)
	}
}

func TestIsTransientAcceptErrorAndTruncation(t *testing.T) {
	if !isTransientAcceptError(unix.EMFILE) {
		t.Fatal("EMFILE should be transient")
	}
	if !isTransientAcceptError(unix.ECONNABORTED) {
		t.Fatal("ECONNABORTED should be transient")
	}
	if isTransientAcceptError(errors.New("permanent")) {
		t.Fatal("generic error should not be transient")
	}
	if !truncatedFlags(unix.MSG_CTRUNC) || !truncatedFlags(unix.MSG_TRUNC) {
		t.Fatal("truncation flags not detected")
	}
	if truncatedFlags(0) {
		t.Fatal("zero flags reported as truncated")
	}
}

func TestAcquireConcurrentFDReuse(t *testing.T) {
	owner := mustBind(t, "fd-reuse")
	ctl, _ := startControl(t, owner, testToken)
	ctx := context.Background()
	stop := make(chan struct{})
	errs := make(chan error, 16)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				f, err := os.Open("/dev/null")
				if err != nil {
					errs <- err
					return
				}
				_ = f.Close()
			}
		}()
	}
	for i := 0; i < 50; i++ {
		ln, err := acquireFromCtl(ctx, ctl, owner, ctl.Token())
		if err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
		_ = ln.Close()
	}
	close(stop)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent fd use: %v", err)
	}
}

func TestAcquirePreloadsPendingConnection(t *testing.T) {
	owner := mustBind(t, "preloaded")
	ctl, _ := startControl(t, owner, testToken)

	// The connection completes its handshake in the listen backlog before any
	// accept. The successor's listening-state probe consumes it and must
	// deliver it through the reconstructed listener instead of dropping it.
	client, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	ln, err := acquireFromCtl(context.Background(), ctl, owner, ctl.Token())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	adopted, err := Adopt(ln, owner.ID())
	if err != nil {
		t.Fatalf("adopt preloaded listener: %v", err)
	}
	defer adopted.Close()
	server := acceptTimeout(t, adopted.Listener(), 2*time.Second)
	defer server.Close()

	if _, err := client.Write([]byte("ping")); err != nil {
		t.Fatalf("client write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(server, buf); err != nil {
		t.Fatalf("server read: %v", err)
	}
	if string(buf) != "ping" {
		t.Fatalf("server read %q", buf)
	}
}
