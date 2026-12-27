//go:build !windows

package bashbridge

import (
	"context"
	"io"
	"os"
	"testing"
	"time"

	gbfs "github.com/ewhauser/gbash/fs"
)

// swapFIFOFS simulates the Stat->Open TOCTOU deterministically: Stat reports
// the regular stub, but Open returns a named-pipe handle that lies about its
// own mode (Stat reports regular) so the probe's post-open validation cannot
// catch the swap; only the bounded probe timeout prevents a blocked read.
type swapFIFOFS struct {
	gbfs.FileSystem
	stubInfo os.FileInfo
}

// lyingStatFile wraps a FIFO handle and reports the regular stub's mode from
// Stat while Read delegates to the FIFO and blocks until a writer or timeout.
type lyingStatFile struct {
	gbfs.File
	stat os.FileInfo
}

func (f lyingStatFile) Stat() (os.FileInfo, error) { return f.stat, nil }

func (f *swapFIFOFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	return f.stubInfo, nil
}

func (f *swapFIFOFS) Open(ctx context.Context, name string) (gbfs.File, error) {
	file, err := f.FileSystem.Open(ctx, "/tmp/f")
	if err != nil {
		return nil, err
	}
	return lyingStatFile{File: file, stat: f.stubInfo}, nil
}

// TestVirtualCommandStubProbeSwapIsBounded pins A delta-8 P1: even if a
// concurrent rename swaps the path from a regular stub to a named pipe between
// the probe's Stat and Open and the opened handle's Stat (which re-stats the
// path) still reports a regular file, the probe is bounded and returns false
// promptly instead of blocking resolution on the FIFO read.
func TestVirtualCommandStubProbeSwapIsBounded(t *testing.T) {
	ctx := context.Background()
	mem := gbfs.NewMemory()
	if err := mem.MkdirAll(ctx, "/tmp", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	stubFile, err := mem.OpenFile(ctx, "/tmp/t", os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatalf("create stub: %v", err)
	}
	if _, err := io.WriteString(stubFile, "# gbash virtual command stub: t\n"); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	if err := stubFile.Close(); err != nil {
		t.Fatalf("close stub: %v", err)
	}
	stubInfo, err := mem.Stat(ctx, "/tmp/t")
	if err != nil {
		t.Fatalf("stat stub: %v", err)
	}
	if err := mem.Mkfifo(ctx, "/tmp/f", 0o755); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	// Positive control: the real regular stub is recognized as a stub.
	if !isVirtualCommandStubFile(ctx, mem, "/tmp/t") {
		t.Fatal("regular stub was not recognized")
	}
	// The swapped FIFO path must not block the probe.
	wrapped := &swapFIFOFS{FileSystem: mem, stubInfo: stubInfo}
	start := time.Now()
	got := isVirtualCommandStubFile(ctx, wrapped, "/tmp/t")
	elapsed := time.Since(start)
	if got {
		t.Fatal("swapped FIFO handle was reported as a stub")
	}
	if elapsed < stubProbeTimeout {
		t.Fatalf("probe returned in %v, want it bounded by the probe timeout (%v); the blocking read should have been cut off", elapsed, stubProbeTimeout)
	}
	if elapsed > 3*stubProbeTimeout {
		t.Fatalf("probe took %v on FIFO swap, want bounded by ~%v", elapsed, stubProbeTimeout)
	}
}
