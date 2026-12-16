//go:build !windows

package bashbridge_test

import (
	"context"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/kernel"
)

// blockingCommitter models a capture stuck inside a commit that only the
// context can stop. The old settle stripped cancellation with WithoutCancel, so
// CloseContext could never leave this commit; the new settle honors the close
// context.
type blockingCommitter struct {
	kernel.Committer
	entered chan struct{}
}

func (b blockingCommitter) Commit(ctx context.Context, req kernel.CommitRequest) (kernel.Receipt, error) {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return kernel.Receipt{}, ctx.Err()
}

// TestSessionCloseContextBoundsCapture pins the P1 fix: a harness shutdown
// closes the session with its teardown context, so a capture blocked in a
// store/upload call returns by that deadline instead of after the 30s
// capture timeout. The job queue's CloseContext relies on this to join its
// goroutines inside the host budget.
func TestSessionCloseContextBoundsCapture(t *testing.T) {
	entered := make(chan struct{}, 1)
	harness := newSeamHarnessWithCommitter(t, func(base kernel.Committer) kernel.Committer {
		return blockingCommitter{Committer: base, entered: entered}
	})
	session, err := harness.bridge.NewSession(harness.bashCtx("call-close-bounded"))
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	if _, err := session.Run(harness.ctx, bashbridge.RunSpec{Command: "true"}); err != nil {
		t.Fatalf("run: %v", err)
	}

	closeDeadline := 100 * time.Millisecond
	closeSlack := 300 * time.Millisecond
	closeCtx, cancel := context.WithTimeout(context.Background(), closeDeadline)
	defer cancel()
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- session.CloseContext(closeCtx) }()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("capture never reached the commit gate")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("CloseContext reported success for an aborted capture")
		}
		if elapsed := time.Since(start); elapsed > closeDeadline+closeSlack {
			t.Fatalf("CloseContext returned after %s, want within %s of the %s deadline", elapsed, closeSlack, closeDeadline)
		}
	case <-time.After(closeDeadline + closeSlack):
		t.Fatal("CloseContext blocked past its deadline in a blocked capture")
	}
}

// gatedCommitter holds the commit until the test releases it. It proves the
// opposite half of the contract: Session.Close settles on a context detached
// from the run, so a canceled run still commits the writes it produced.
type gatedCommitter struct {
	kernel.Committer
	entered chan struct{}
	release chan struct{}
}

func (g gatedCommitter) Commit(ctx context.Context, req kernel.CommitRequest) (kernel.Receipt, error) {
	select {
	case g.entered <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
		return g.Committer.Commit(ctx, req)
	case <-ctx.Done():
		return kernel.Receipt{}, ctx.Err()
	}
}

// TestSessionCloseDetachesRunCancellation pins the legacy settlement contract:
// a run canceled after it wrote files must still reach its capture when the
// caller uses Close (the tool-call path). Only CloseContext opts into the
// teardown bound.
func TestSessionCloseDetachesRunCancellation(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	harness := newSeamHarnessWithCommitter(t, func(base kernel.Committer) kernel.Committer {
		return gatedCommitter{Committer: base, entered: entered, release: release}
	})
	runCtx, cancelRun := context.WithCancel(harness.bashCtx("call-close-detached"))
	session, err := harness.bridge.NewSession(runCtx)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	if _, err := session.Run(runCtx, bashbridge.RunSpec{Command: "true"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	// The run context is gone; the files it wrote still need settling.
	cancelRun()

	done := make(chan error, 1)
	go func() { done <- session.Close() }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("Close never attempted the capture after a canceled run")
	}
	select {
	case err := <-done:
		t.Fatalf("Close returned before the capture settled: %v", err)
	default:
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close after a canceled run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not settle after the capture was released")
	}
}
