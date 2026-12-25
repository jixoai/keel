package hotrestart

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestAcquireByRebind(t *testing.T) {
	first, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := first.Addr().String()
	if err := first.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ln, err := AcquireByRebind(ctx, addr, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("rebind: %v", err)
	}
	defer ln.Close()
	client, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()
	server := acceptTimeout(t, ln, time.Second)
	_ = server.Close()
}

func TestAcquireByRebindTimeout(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer held.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = AcquireByRebind(ctx, held.Addr().String(), 5*time.Millisecond)
	if !errors.Is(err, ErrRebindTimeout) {
		t.Fatalf("err = %v, want %v", err, ErrRebindTimeout)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("bounded rebind took %s", elapsed)
	}
	if _, err := AcquireByRebind(context.Background(), "", 0); !errors.Is(err, ErrRebindAddress) {
		t.Fatalf("missing address err = %v", err)
	}
}

func TestPlatformStrategy(t *testing.T) {
	if ListenerFDSupported() {
		if got := Strategy(); got != "unix-fd" {
			t.Fatalf("strategy = %q with descriptor support", got)
		}
	} else if got := Strategy(); got != "bounded-rebind" {
		t.Fatalf("strategy = %q without descriptor support", got)
	}
}

// TestBoundedRebindWindow records the fallback handoff window. On Unix this is
// the immediate-rebind path used after a daemon closes its listener; on Windows
// it is the actual bounded handoff.
func TestBoundedRebindWindow(t *testing.T) {
	first, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := first.Addr().String()
	_ = first.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	ln, err := AcquireByRebind(ctx, addr, time.Millisecond)
	if err != nil {
		t.Fatalf("rebind: %v", err)
	}
	elapsed := time.Since(start)
	_ = ln.Close()
	t.Logf("strategy=%s bounded rebind window=%s", Strategy(), elapsed)
}
