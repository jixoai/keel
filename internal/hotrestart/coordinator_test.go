package hotrestart

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestCoordinatorIdleHandoff(t *testing.T) {
	owner, coord := newHTTPCoordinator(t, 2*time.Second)
	ctx := context.Background()

	if err := coord.Start(ctx, newEchoRuntime("a", nil)); err != nil {
		t.Fatalf("start: %v", err)
	}
	if status, body, err := rawGET(owner.AddrString(), "/", 2*time.Second); err != nil || status != 200 || body != "a" {
		t.Fatalf("initial request: status=%d body=%q err=%v", status, body, err)
	}

	result, err := coord.Restart(ctx, newEchoRuntime("b", nil))
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if result.TimedOut {
		t.Fatalf("idle handoff timed out: %+v", result)
	}
	if elapsed := result.FinishedAt.Sub(result.StartedAt); elapsed > time.Second {
		t.Fatalf("idle handoff took %s, want <=1s", elapsed)
	}
	if status, body, err := rawGET(owner.AddrString(), "/", 2*time.Second); err != nil || status != 200 || body != "b" {
		t.Fatalf("post-handoff request: status=%d body=%q err=%v", status, body, err)
	}
	if second, err := net.Listen("tcp", owner.AddrString()); err == nil {
		_ = second.Close()
		t.Fatal("address became bindable during a live handoff")
	}
	if got := coord.Restarts(); got != 1 {
		t.Fatalf("restarts = %d, want 1", got)
	}

	if err := coord.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	rebound, err := net.Listen("tcp", owner.AddrString())
	if err != nil {
		t.Fatalf("rebind after stop: %v", err)
	}
	_ = rebound.Close()
}

func TestCoordinatorNoDropNoDuplicate(t *testing.T) {
	owner, coord := newHTTPCoordinator(t, 2*time.Second)
	ctx := context.Background()
	rec := newRecorder()
	a := newEchoRuntime("a", rec)
	b := newEchoRuntime("b", rec)
	if err := coord.Start(ctx, a); err != nil {
		t.Fatalf("start: %v", err)
	}
	addr := owner.AddrString()

	const prefix = 20
	const total = 140
	for i := 0; i < prefix; i++ {
		status, body, err := rawGET(addr, "/?id="+strconv.Itoa(i), 3*time.Second)
		if err != nil || status != 200 || body != "a" {
			t.Fatalf("prefix request %d: status=%d body=%q err=%v", i, status, body, err)
		}
	}

	failures := make(chan string, total)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := prefix; i < total; i++ {
			status, _, err := rawGET(addr, "/?id="+strconv.Itoa(i), 3*time.Second)
			if err != nil {
				failures <- fmt.Sprintf("request %d: %v", i, err)
				continue
			}
			if status != 200 {
				failures <- fmt.Sprintf("request %d: status %d", i, status)
			}
			time.Sleep(300 * time.Microsecond)
		}
	}()

	waitFor(t, 2*time.Second, "requests spanning the restart", func() bool {
		return rec.total() >= prefix+5
	})
	if _, err := coord.Restart(ctx, b); err != nil {
		t.Fatalf("restart: %v", err)
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}

	if got := rec.total(); got != total {
		t.Fatalf("recorded %d requests, want %d", got, total)
	}
	for i := 0; i < total; i++ {
		if got := rec.count(strconv.Itoa(i)); got != 1 {
			t.Fatalf("request %d recorded %d times", i, got)
		}
	}
	if rec.servedBy("a") == 0 || rec.servedBy("b") == 0 {
		t.Fatalf("restart did not span runtimes: a=%d b=%d", rec.servedBy("a"), rec.servedBy("b"))
	}
}

func TestCoordinatorDrainsInFlightWhileNewRuntimeServes(t *testing.T) {
	owner, coord := newHTTPCoordinator(t, 3*time.Second)
	ctx := context.Background()

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	a := newHTTPRuntime("a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			once.Do(func() { close(entered) })
			<-release
			_, _ = io.WriteString(w, "a-done")
			return
		}
		_, _ = io.WriteString(w, "a")
	}))
	if err := coord.Start(ctx, a); err != nil {
		t.Fatalf("start: %v", err)
	}
	addr := owner.AddrString()

	slowErr := make(chan error, 1)
	slowBody := make(chan string, 1)
	go func() {
		_, body, err := rawGET(addr, "/slow", 5*time.Second)
		slowErr <- err
		slowBody <- body
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow request never reached the old runtime")
	}

	type restartResult struct {
		result *HandoffResult
		err    error
	}
	restartCh := make(chan restartResult, 1)
	go func() {
		result, err := coord.Restart(ctx, newEchoRuntime("b", nil))
		restartCh <- restartResult{result: result, err: err}
	}()

	// The new runtime must serve new connections while the old handler is
	// still blocked.
	waitFor(t, 3*time.Second, "new runtime serving during old drain", func() bool {
		status, body, err := rawGET(addr, "/", time.Second)
		return err == nil && status == 200 && body == "b"
	})
	select {
	case r := <-restartCh:
		t.Fatalf("restart returned before the in-flight request drained: %+v", r)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	if err := <-slowErr; err != nil {
		t.Fatalf("slow request: %v", err)
	}
	if body := <-slowBody; body != "a-done" {
		t.Fatalf("slow response = %q", body)
	}
	select {
	case r := <-restartCh:
		if r.err != nil {
			t.Fatalf("restart: %v", r.err)
		}
		if r.result.TimedOut {
			t.Fatalf("in-flight drain timed out: %+v", r.result)
		}
		if r.result.InFlight != 0 || r.result.ActiveConns != 0 {
			t.Fatalf("result after clean drain = %+v", r.result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("restart did not finish after the handler released")
	}
}

func TestCoordinatorHandoffTimeout(t *testing.T) {
	_, coord := newHTTPCoordinator(t, 120*time.Millisecond)
	ctx := context.Background()

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	a := newHTTPRuntime("a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(entered) })
		<-release
	}))
	if err := coord.Start(ctx, a); err != nil {
		t.Fatalf("start: %v", err)
	}
	addr := coord.gate.Current().Addr().String()

	slowErr := make(chan error, 1)
	go func() {
		_, _, err := rawGET(addr, "/stuck", 5*time.Second)
		slowErr <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("stuck request never reached the old runtime")
	}

	start := time.Now()
	result, err := coord.Restart(ctx, newEchoRuntime("b", nil))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if !result.TimedOut {
		t.Fatalf("handoff did not report a drain timeout: %+v", result)
	}
	if elapsed < 100*time.Millisecond {
		t.Fatalf("handoff returned in %s, before the drain deadline", elapsed)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("handoff overran its deadline: %s", elapsed)
	}
	if status, body, err := rawGET(addr, "/", 2*time.Second); err != nil || status != 200 || body != "b" {
		t.Fatalf("new runtime after timeout: status=%d body=%q err=%v", status, body, err)
	}
	select {
	case err := <-slowErr:
		if err == nil {
			t.Fatal("stuck client was not disconnected at the drain deadline")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stuck client still blocked after the drain deadline")
	}
	close(release)
}

func TestCoordinatorLifecycle(t *testing.T) {
	_, coord := newHTTPCoordinator(t, time.Second)
	ctx := context.Background()

	if _, err := coord.Restart(ctx, newEchoRuntime("x", nil)); err == nil {
		t.Fatal("restart before start succeeded")
	}
	if err := coord.Start(ctx, newEchoRuntime("a", nil)); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := coord.Start(ctx, newEchoRuntime("b", nil)); err == nil {
		t.Fatal("second start succeeded")
	}
	if err := coord.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := coord.Stop(ctx); err != nil {
		t.Fatalf("second stop: %v", err)
	}
	if _, err := coord.Restart(ctx, newEchoRuntime("c", nil)); err == nil {
		t.Fatal("restart after stop succeeded")
	}
}

// TestCoordinatorServesAcceptedHeldConn is the deterministic regression for the
// Shutdown drop: the connection is accepted (tracked by the old session) but
// its request bytes are written only after the restart begins. The old runtime
// must serve it, not return it unserved.
func TestCoordinatorServesAcceptedHeldConn(t *testing.T) {
	for i := 0; i < 20; i++ {
		i := i
		t.Run(fmt.Sprintf("iter-%02d", i), func(t *testing.T) {
			owner, coord := newHTTPCoordinator(t, 2*time.Second)
			ctx := context.Background()
			if err := coord.Start(ctx, newEchoRuntime("a", nil)); err != nil {
				t.Fatalf("start: %v", err)
			}
			old := coord.gate.Current()
			conn, err := net.Dial("tcp", owner.AddrString())
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			waitFor(t, 2*time.Second, "old session accepted the held conn", func() bool {
				return old.ActiveConns() == 1
			})

			type outcome struct {
				result *HandoffResult
				err    error
			}
			restartCh := make(chan outcome, 1)
			go func() {
				result, err := coord.Restart(ctx, newEchoRuntime("b", nil))
				restartCh <- outcome{result: result, err: err}
			}()
			time.Sleep(time.Duration(i%4) * time.Millisecond)

			req, err := http.NewRequest(http.MethodGet, "http://"+owner.AddrString()+"/", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Close = true
			if err := req.Write(conn); err != nil {
				t.Fatalf("write held request: %v", err)
			}
			resp, err := http.ReadResponse(bufio.NewReader(conn), req)
			if err != nil {
				t.Fatalf("held connection was dropped before its handler: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			_ = conn.Close()
			if string(body) != "a" {
				t.Fatalf("held request body = %q, want a", body)
			}
			select {
			case out := <-restartCh:
				if out.err != nil {
					t.Fatalf("restart: %v", out.err)
				}
				if out.result.TimedOut {
					t.Fatalf("restart timed out: %+v", out.result)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("restart did not finish after the held request")
			}
		})
	}
}

func TestCoordinatorConcurrentInFlightDrain(t *testing.T) {
	owner, coord := newHTTPCoordinator(t, 3*time.Second)
	ctx := context.Background()
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	a := newHTTPRuntime("a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			entered <- struct{}{}
			<-release
			_, _ = io.WriteString(w, "a-slow")
			return
		}
		_, _ = io.WriteString(w, "a")
	}))
	if err := coord.Start(ctx, a); err != nil {
		t.Fatalf("start: %v", err)
	}
	addr := owner.AddrString()
	const n = 5
	type result struct {
		body string
		err  error
	}
	results := make(chan result, n)
	for i := 0; i < n; i++ {
		go func() {
			_, body, err := rawGET(addr, "/slow", 5*time.Second)
			results <- result{body: body, err: err}
		}()
	}
	for i := 0; i < n; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("slow request never reached the old runtime")
		}
	}
	type outcome struct {
		result *HandoffResult
		err    error
	}
	restartCh := make(chan outcome, 1)
	go func() {
		result, err := coord.Restart(ctx, newEchoRuntime("b", nil))
		restartCh <- outcome{result: result, err: err}
	}()
	waitFor(t, 3*time.Second, "new runtime serving during drain", func() bool {
		status, body, err := rawGET(addr, "/", time.Second)
		return err == nil && status == 200 && body == "b"
	})
	close(release)
	for i := 0; i < n; i++ {
		r := <-results
		if r.err != nil {
			t.Fatalf("slow request %d: %v", i, r.err)
		}
		if r.body != "a-slow" {
			t.Fatalf("slow request %d body = %q", i, r.body)
		}
	}
	select {
	case out := <-restartCh:
		if out.err != nil {
			t.Fatalf("restart: %v", out.err)
		}
		if out.result.TimedOut {
			t.Fatalf("restart timed out: %+v", out.result)
		}
		if out.result.InFlight != 0 || out.result.ActiveConns != 0 {
			t.Fatalf("result after clean drain = %+v", out.result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("restart did not finish")
	}
}

func TestCoordinatorRepeatedRestartsUnderLoad(t *testing.T) {
	owner, coord := newHTTPCoordinator(t, 2*time.Second)
	ctx := context.Background()
	rec := newRecorder()
	if err := coord.Start(ctx, newEchoRuntime("r0", rec)); err != nil {
		t.Fatalf("start: %v", err)
	}
	addr := owner.AddrString()
	const total = 300
	failures := make(chan string, total)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			status, _, err := rawGET(addr, "/?id="+strconv.Itoa(i), 3*time.Second)
			if err != nil {
				failures <- fmt.Sprintf("request %d: %v", i, err)
				continue
			}
			if status != 200 {
				failures <- fmt.Sprintf("request %d: status %d", i, status)
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	for r := 1; r <= 5; r++ {
		waitFor(t, 2*time.Second, "requests before restart", func() bool {
			return rec.total() >= r*3
		})
		result, err := coord.Restart(ctx, newEchoRuntime(fmt.Sprintf("r%d", r), rec))
		if err != nil {
			t.Fatalf("restart %d: %v", r, err)
		}
		if result.TimedOut {
			t.Fatalf("restart %d timed out: %+v", r, result)
		}
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
	if got := rec.total(); got != total {
		t.Fatalf("recorded %d requests, want %d", got, total)
	}
	for i := 0; i < total; i++ {
		if got := rec.count(strconv.Itoa(i)); got != 1 {
			t.Fatalf("request %d recorded %d times", i, got)
		}
	}
}

func TestCoordinatorSecondRestartWaitsForDrain(t *testing.T) {
	owner, coord := newHTTPCoordinator(t, 2*time.Second)
	ctx := context.Background()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	a := newHTTPRuntime("a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			once.Do(func() { close(entered) })
			<-release
			_, _ = io.WriteString(w, "a-slow")
			return
		}
		_, _ = io.WriteString(w, "a")
	}))
	if err := coord.Start(ctx, a); err != nil {
		t.Fatalf("start: %v", err)
	}
	addr := owner.AddrString()
	slowDone := make(chan error, 1)
	go func() {
		_, _, err := rawGET(addr, "/slow", 5*time.Second)
		slowDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow request never reached the old runtime")
	}
	type outcome struct {
		result *HandoffResult
		err    error
	}
	first := make(chan outcome, 1)
	go func() {
		result, err := coord.Restart(ctx, newEchoRuntime("b", nil))
		first <- outcome{result: result, err: err}
	}()
	waitFor(t, 3*time.Second, "first restart serving", func() bool {
		status, body, err := rawGET(addr, "/", time.Second)
		return err == nil && status == 200 && body == "b"
	})
	second := make(chan outcome, 1)
	go func() {
		result, err := coord.Restart(ctx, newEchoRuntime("c", nil))
		second <- outcome{result: result, err: err}
	}()
	select {
	case out := <-second:
		t.Fatalf("second restart completed while the first was draining: %+v", out)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-slowDone; err != nil {
		t.Fatalf("slow request: %v", err)
	}
	for name, ch := range map[string]chan outcome{"first": first, "second": second} {
		select {
		case out := <-ch:
			if out.err != nil {
				t.Fatalf("%s restart: %v", name, out.err)
			}
			if out.result.TimedOut {
				t.Fatalf("%s restart timed out: %+v", name, out.result)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s restart did not finish", name)
		}
	}
	if status, body, err := rawGET(addr, "/", 2*time.Second); err != nil || status != 200 || body != "c" {
		t.Fatalf("final runtime: status=%d body=%q err=%v", status, body, err)
	}
}
