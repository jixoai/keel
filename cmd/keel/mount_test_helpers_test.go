//go:build sqlite

package main

import (
	"io"
	"log/slog"
	"net"
	"testing"
)

// slogDiscard is a quiet logger for tests that assert behavior, not narration.
func slogDiscard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// bindLoopback pre-binds a loopback listener so a serve test learns the port
// without a bind-close-rebind race.
func bindLoopback(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}
