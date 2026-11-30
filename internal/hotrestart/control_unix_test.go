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
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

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

func syscallSendmsg(fd int, payload []byte, descriptors []int) error {
	return syscall.Sendmsg(fd, payload, syscall.UnixRights(descriptors...), nil, 0)
}

func TestHandoffInProcess(t *testing.T) {
	owner := mustBind(t, "inproc")
	ctl, _ := startControl(t, owner, "s3cret")
	ctx := context.Background()

	child, err := Acquire(ctx, AcquireConfig{
		ControlAddress: ctl.Address(),
		Token:          "s3cret",
		ListenerID:     owner.ID(),
		Timeout:        2 * time.Second,
	})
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

	// Closing the successor's copy must not affect the owner: another
	// acquisition still works.
	child2, err := Acquire(ctx, AcquireConfig{
		ControlAddress: ctl.Address(),
		Token:          "s3cret",
		ListenerID:     owner.ID(),
		Timeout:        2 * time.Second,
	})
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
	ctl, _ := startControl(t, owner, "right-token")

	valid, err := encodeRequest(tokenDigest("right-token"), owner.ID())
	if err != nil {
		t.Fatal(err)
	}
	badMagic := append([]byte(nil), valid...)
	badMagic[0] = 'X'
	wrongToken, err := encodeRequest(tokenDigest("wrong-token"), owner.ID())
	if err != nil {
		t.Fatal(err)
	}
	wrongID, err := encodeRequest(tokenDigest("right-token"), "other-listener")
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
	child, err := Acquire(context.Background(), AcquireConfig{
		ControlAddress: ctl.Address(),
		Token:          "right-token",
		ListenerID:     owner.ID(),
		Timeout:        2 * time.Second,
	})
	if err != nil {
		t.Fatalf("acquire after rejections: %v", err)
	}
	_ = child.Close()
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
		Token:          "t",
		ListenerID:     "id",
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
			_ = syscallSendmsg(int(fd), []byte{statusOK}, []int{pipeA, pipeB})
		})
	}()

	_, err = Acquire(context.Background(), AcquireConfig{
		ControlAddress: path,
		Token:          "t",
		ListenerID:     "id",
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
			_ = syscall.Sendmsg(int(fd), []byte{statusOK}, syscall.UnixRights(notAListener), nil, 0)
		})
	}()

	_, err = Acquire(context.Background(), AcquireConfig{
		ControlAddress: path,
		Token:          "t",
		ListenerID:     "id",
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrNotListener) {
		t.Fatalf("acquire err = %v, want %v", err, ErrNotListener)
	}
}

func TestListenerFromFDRejectsNonListeners(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	if _, err := listenerFromFD(int(reader.Fd())); !errors.Is(err, ErrNotListener) {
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
	if _, err := listenerFromFD(int(file.Fd())); !errors.Is(err, ErrNotListener) {
		t.Fatalf("connected descriptor err = %v, want %v", err, ErrNotListener)
	}

	listenerFile, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer listenerFile.Close()
	got, err := listenerFromFD(int(listenerFile.Fd()))
	if err != nil {
		t.Fatalf("listener descriptor: %v", err)
	}
	_ = got.Close()
}

func TestControlServerRejectsClosedOwner(t *testing.T) {
	owner := mustBind(t, "closed")
	ctl, _ := startControl(t, owner, "tok")
	if err := owner.Close(); err != nil {
		t.Fatalf("close owner: %v", err)
	}
	_, err := Acquire(context.Background(), AcquireConfig{
		ControlAddress: ctl.Address(),
		Token:          "tok",
		ListenerID:     owner.ID(),
		Timeout:        time.Second,
	})
	if !errors.Is(err, ErrListenerUnavailable) {
		t.Fatalf("acquire err = %v, want %v", err, ErrListenerUnavailable)
	}
}

func TestControlServerHandshakeTimeout(t *testing.T) {
	owner := mustBind(t, "timeout")
	ctl, err := NewControlServer(owner, ControlConfig{
		SocketPath:       shortSocketPath(t),
		Token:            "tok",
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
	if _, err := NewControlServer(owner, ControlConfig{SocketPath: path, Token: "t"}); err == nil {
		t.Fatal("control server accepted an overlong socket path")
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
		Token:          "t",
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
	ctl, _ := startControl(t, owner, "child-token")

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
