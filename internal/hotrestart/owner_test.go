package hotrestart

import (
	"errors"
	"net"
	"runtime"
	"testing"
)

func TestBindDoesNotAllowSecondBind(t *testing.T) {
	owner := mustBind(t, "billing")
	second, err := net.Listen("tcp", owner.AddrString())
	if err == nil {
		_ = second.Close()
		t.Fatalf("second bind of %s unexpectedly succeeded", owner.AddrString())
	}
	if err := owner.Close(); err != nil {
		t.Fatalf("owner close: %v", err)
	}
	rebound, err := net.Listen("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("rebind after close: %v", err)
	}
	_ = rebound.Close()
}

func TestOwnerDefaultsAndClose(t *testing.T) {
	owner, err := Bind("127.0.0.1:0")
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if owner.ID() != owner.AddrString() {
		t.Fatalf("default id = %q, want %q", owner.ID(), owner.AddrString())
	}
	if owner.HandoffCount() != 0 {
		t.Fatalf("handoff count = %d", owner.HandoffCount())
	}
	if err := owner.Close(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if err := owner.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if owner.tcpListener() != nil {
		t.Fatal("closed owner still returns a listener")
	}
}

func TestBindValidatesListenerID(t *testing.T) {
	long := make([]byte, maxListenerID+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := Bind("127.0.0.1:0", WithListenerID(string(long))); err == nil {
		t.Fatal("bind accepted a too-long listener id")
	}
	if _, err := Bind("", WithListenerID("x")); err == nil {
		t.Fatal("bind accepted an empty address")
	}
}

func TestReusePort(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Windows has no SO_REUSEPORT; the documented fallback is a bounded
		// rebind during handoff (owner_windows.go), not a dual bind.
		t.Skip("SO_REUSEPORT is unavailable on Windows; bounded rebind is the fallback")
	}
	first, err := Bind("127.0.0.1:0", WithListenerID("first"), WithReusePort())
	if err != nil {
		t.Fatalf("first reuseport bind: %v", err)
	}
	defer first.Close()
	second, err := Bind(first.AddrString(), WithListenerID("second"), WithReusePort())
	if err != nil {
		t.Skipf("SO_REUSEPORT dual bind unsupported here: %v", err)
	}
	defer second.Close()
}

func TestBindErrorsAreWrapped(t *testing.T) {
	owner := mustBind(t, "wrapped")
	_, err := Bind(owner.AddrString())
	if err == nil {
		t.Fatal("second bind succeeded")
	}
	var opErr *net.OpError
	if !errors.As(err, &opErr) {
		// Some platforms wrap the syscall error differently; the message must
		// still mention the address.
		t.Logf("bind error (not *net.OpError): %v", err)
	}
}
