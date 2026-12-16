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

func TestRuntimeCloseBoundsBlockedEffectStop(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseEffect := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseEffect()

	runtime := NewRuntime(RuntimeOptions{Logger: testLogger()})
	if err := runtime.ApplyPlugins(context.Background(), []*Plugin{{
		ID: "stuck-effect",
		Effects: []Effect{{
			Name: "blocked",
			Stop: func(context.Context) error {
				close(started)
				<-release // deliberately ignores the cancelled context
				return nil
			},
		}},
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
		releaseEffect()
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
	if got := runtime.AbandonedEffectStops(); got != 1 {
		t.Fatalf("abandoned effect stops = %d, want 1", got)
	}
	if got := runtime.AbandonedStops(); got != 0 {
		t.Fatalf("abandoned plugin stops = %d, want 0", got)
	}
	select {
	case <-started:
	default:
		t.Fatal("effect stop was never invoked")
	}
	releaseEffect()
}

func TestRuntimeCloseHonorsEffectContextBudget(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseEffect := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseEffect()

	runtime := NewRuntime(RuntimeOptions{Logger: testLogger()})
	if err := runtime.ApplyPlugins(context.Background(), []*Plugin{{
		ID: "ctx-effect",
		Effects: []Effect{{
			Name: "ctx-aware",
			Stop: func(ctx context.Context) error {
				close(started)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-release:
					return nil
				}
			},
		}},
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
		releaseEffect()
		<-closed
		t.Fatal("Runtime.Close did not use the caller budget")
	}
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("close took %s for a ctx-aware effect, want the 100ms caller budget", elapsed)
	}
	if got := runtime.AbandonedEffectStops(); got != 0 {
		t.Fatalf("abandoned effect stops = %d, want 0 for a ctx-aware effect", got)
	}
	select {
	case <-started:
	default:
		t.Fatal("effect stop was never invoked")
	}
	releaseEffect()
}

func TestRuntimeSecondCloseJoinsFirst(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseEffect := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseEffect()

	runtime := NewRuntime(RuntimeOptions{Logger: testLogger()})
	if err := runtime.ApplyPlugins(context.Background(), []*Plugin{{
		ID: "join-effect",
		Effects: []Effect{{
			Name: "blocked",
			Stop: func(context.Context) error {
				<-release
				return nil
			},
		}},
	}}); err != nil {
		t.Fatal(err)
	}

	firstDone := make(chan struct{})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		runtime.Close(ctx)
		close(firstDone)
	}()
	time.Sleep(20 * time.Millisecond)

	secondCtx, secondCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer secondCancel()
	start := time.Now()
	runtime.Close(secondCtx)
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("second close returned after %s, want it to join the first unload", elapsed)
	}
	select {
	case <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("first close did not finish")
	}
	releaseEffect()
}
