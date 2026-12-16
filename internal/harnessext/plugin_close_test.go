package harnessext

// Runtime.Close plugin cleanup test (issue #108 item 8): the plugin Stop
// callback used context.WithoutCancel and was called synchronously, so a plugin
// that ignored its context could hold the teardown open without bound.

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestRuntimeCloseBoundsBlockedPluginStop(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releasePlugin := func() { releaseOnce.Do(func() { close(release) }) }
	defer releasePlugin()

	runtime := NewRuntime(RuntimeOptions{Logger: testLogger()})
	if err := runtime.ApplyPlugins(context.Background(), []*Plugin{{
		ID: "stuck-stop",
		Stop: func(context.Context) error {
			close(started)
			<-release // deliberately ignores the cancelled context
			return nil
		},
	}}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	closed := make(chan struct{})
	go func() {
		runtime.Close(ctx)
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		releasePlugin()
		<-closed
		t.Fatal("Runtime.Close did not return within its budget")
	}
	elapsed := time.Since(start)
	if elapsed < 80*time.Millisecond {
		t.Fatalf("close returned after %s, want it to spend the 100ms budget", elapsed)
	}
	if elapsed > time.Second {
		t.Fatalf("close took %s, want a bounded wait", elapsed)
	}
	if got := runtime.AbandonedStops(); got != 1 {
		t.Fatalf("abandoned stops = %d, want 1", got)
	}
	select {
	case <-started:
	default:
		t.Fatal("plugin stop was never invoked")
	}
	releasePlugin()
	if got := runtime.AbandonedStops(); got != 1 {
		t.Fatalf("abandoned stops after release = %d, want 1", got)
	}
}
