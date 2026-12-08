package main

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

type fakeStoreCloser struct {
	closed bool
	err    error
}

func (f *fakeStoreCloser) Close()            { f.closed = true }
func (f *fakeStoreCloser) CloseError() error { return f.err }

// TestCloseStoreAndLog pins the shutdown wiring: the store is closed and a
// checkpoint/close failure is logged, since the metrics endpoint is already
// stopped when the deferred closers run.
func TestCloseStoreAndLog(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	store := &fakeStoreCloser{err: errors.New("wal_checkpoint(TRUNCATE): busy")}
	closeStoreAndLog(store, log)
	if !store.closed {
		t.Fatal("store was not closed")
	}
	if !strings.Contains(buf.String(), "close sqlite store") ||
		!strings.Contains(buf.String(), "wal_checkpoint(TRUNCATE): busy") {
		t.Fatalf("log = %q, want the close failure", buf.String())
	}

	buf.Reset()
	clean := &fakeStoreCloser{}
	closeStoreAndLog(clean, log)
	if !clean.closed {
		t.Fatal("clean store was not closed")
	}
	// The success line is the proof the desktop exit test reads: a normal stop
	// must reach store.Close (and its WAL checkpoint), not just avoid an error.
	if !strings.Contains(buf.String(), "store closed") {
		t.Fatalf("clean close log = %q, want the store-closed line", buf.String())
	}
}
