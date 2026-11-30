package hotrestart

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func newTestGate(t *testing.T) (*Owner, *Gate) {
	t.Helper()
	owner := mustBind(t, "gate-"+t.Name())
	gate, err := NewGate(owner.Listener(), GateOptions{Logger: discardLogger()})
	if err != nil {
		t.Fatalf("gate: %v", err)
	}
	t.Cleanup(func() { _ = gate.Stop() })
	return owner, gate
}

func TestGateActivateAndDeliver(t *testing.T) {
	owner, gate := newTestGate(t)
	sess, err := gate.Activate()
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	client, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	server := acceptTimeout(t, sess, 2*time.Second)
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

func TestGateRejectsSecondActivate(t *testing.T) {
	_, gate := newTestGate(t)
	if _, err := gate.Activate(); err != nil {
		t.Fatalf("first activate: %v", err)
	}
	if _, err := gate.Activate(); !errors.Is(err, ErrSessionActive) {
		t.Fatalf("second activate err = %v, want %v", err, ErrSessionActive)
	}
}

func TestGateCarriesQueuedConnectionsAcrossSwap(t *testing.T) {
	owner, gate := newTestGate(t)
	old, err := gate.Activate()
	if err != nil {
		t.Fatalf("activate: %v", err)
	}

	const n = 3
	clients := make([]net.Conn, 0, n)
	for i := 0; i < n; i++ {
		c, err := net.Dial("tcp", owner.AddrString())
		if err != nil {
			t.Fatalf("dial %d: %v", i, err)
		}
		clients = append(clients, c)
	}
	defer func() {
		for _, c := range clients {
			_ = c.Close()
		}
	}()
	waitFor(t, 2*time.Second, "old session queue", func() bool {
		return old.Snapshot().Queued == n
	})

	next, err := gate.Swap()
	if err != nil {
		t.Fatalf("swap: %v", err)
	}
	if gate.Current() != next {
		t.Fatal("swap did not publish the new session")
	}
	if _, err := old.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("old Accept err = %v, want net.ErrClosed", err)
	}
	got := make([]net.Conn, 0, n)
	for i := 0; i < n; i++ {
		conn := acceptTimeout(t, next, 2*time.Second)
		got = append(got, conn)
		_ = conn.Close()
	}
	if len(got) != n {
		t.Fatalf("new session accepted %d connections, want %d", len(got), n)
	}
}

func TestGateRevokeThenActivateCarriesQueued(t *testing.T) {
	owner, gate := newTestGate(t)
	old, err := gate.Activate()
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	client, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	waitFor(t, 2*time.Second, "old session queue", func() bool {
		return old.Snapshot().Queued == 1
	})

	gate.Revoke(old)
	next, err := gate.Activate()
	if err != nil {
		t.Fatalf("activate after revoke: %v", err)
	}
	conn := acceptTimeout(t, next, 2*time.Second)
	_ = conn.Close()
}

func TestSessionDrainWaitsForRequestsAndConnections(t *testing.T) {
	owner, gate := newTestGate(t)
	sess, err := gate.Activate()
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	client, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	server := acceptTimeout(t, sess, 2*time.Second)

	done := sess.Begin()
	gate.Revoke(sess)

	waitCh := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		waitCh <- sess.WaitIdle(ctx)
	}()

	select {
	case err := <-waitCh:
		t.Fatalf("WaitIdle returned while a request and connection were live: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if got := sess.InFlight(); got != 1 {
		t.Fatalf("in-flight = %d, want 1", got)
	}

	done()
	select {
	case err := <-waitCh:
		t.Fatalf("WaitIdle returned while the connection was still open: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	if err := server.Close(); err != nil {
		t.Fatalf("close server conn: %v", err)
	}
	select {
	case err := <-waitCh:
		if err != nil {
			t.Fatalf("WaitIdle: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitIdle did not return after the connection closed")
	}
}

func TestSessionDrainTimeoutAndForceClose(t *testing.T) {
	owner, gate := newTestGate(t)
	sess, err := gate.Activate()
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	client, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	server := acceptTimeout(t, sess, 2*time.Second)
	done := sess.Begin()
	gate.Revoke(sess)

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = sess.WaitIdle(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitIdle err = %v, want deadline exceeded", err)
	}
	if elapsed := time.Since(start); elapsed < 90*time.Millisecond {
		t.Fatalf("WaitIdle returned too early: %s", elapsed)
	}

	sess.ForceClose()
	done()
	_ = server.Close()
	idleCtx, idleCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer idleCancel()
	if err := sess.WaitIdle(idleCtx); err != nil {
		t.Fatalf("WaitIdle after ForceClose: %v", err)
	}
}

func TestSessionConnections(t *testing.T) {
	owner, gate := newTestGate(t)
	sess, err := gate.Activate()
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	first, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer first.Close()
	second, err := net.Dial("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer second.Close()
	c1 := acceptTimeout(t, sess, 2*time.Second)
	c2 := acceptTimeout(t, sess, 2*time.Second)

	addrs := sess.Connections()
	if len(addrs) != 2 {
		t.Fatalf("Connections() = %v, want 2 entries", addrs)
	}
	if addrs[0] > addrs[1] {
		t.Fatalf("Connections() not sorted: %v", addrs)
	}
	if err := c1.Close(); err != nil {
		t.Fatalf("close c1: %v", err)
	}
	waitFor(t, time.Second, "one tracked connection", func() bool {
		return len(sess.Connections()) == 1
	})
	if sess.ActiveConns() != 1 || sess.InFlight() != 0 {
		t.Fatalf("snapshot = %+v", sess.Snapshot())
	}
	_ = c2.Close()
	waitFor(t, time.Second, "no tracked connections", func() bool {
		return sess.ActiveConns() == 0
	})
}

func TestGateStopIsIdempotent(t *testing.T) {
	owner, gate := newTestGate(t)
	if _, err := gate.Activate(); err != nil {
		t.Fatalf("activate: %v", err)
	}
	if err := gate.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := gate.Stop(); err != nil {
		t.Fatalf("second stop: %v", err)
	}
	if _, err := gate.Activate(); !errors.Is(err, ErrGateStopped) {
		t.Fatalf("activate after stop err = %v", err)
	}
	// The gate owns the socket; the port must be free.
	ln, err := net.Listen("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("rebind after gate stop: %v", err)
	}
	_ = ln.Close()
}
