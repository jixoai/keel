package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestLocalProductModules pins keel start's core module graph: the bundled
// product must assemble identity and placement even without a project document.
func TestLocalProductModules(t *testing.T) {
	modules := localProductModules()
	if !modules.Identity || !modules.Placement {
		t.Fatalf("local product modules = %+v, want identity and placement", modules)
	}
	if modules.Board.Enabled || modules.Superagent.Enabled {
		t.Fatalf("local product enabled an opt-in module: %+v", modules)
	}
}

// readinessServer serves /v1/ready with 503 until readyAfter has elapsed. The
// returned address is what waitForReady expects (host:port, no scheme).
func readinessServer(t *testing.T, readyAfter time.Duration) string {
	t.Helper()
	started := time.Now()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ready" {
			http.NotFound(w, r)
			return
		}
		if time.Since(started) < readyAfter {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

// TestWaitForReadyOutlastsOldBound is a scaled-down first run: production used
// to give up at 20s while the new total budget is 120s, so the old cutoff is
// one sixth of the window. At a 3s test budget that cutoff lands at 500ms; the
// probe stays 503 for 600ms (past it) and then answers 200, which the old
// 20s-equivalent behavior would have abandoned.
func TestWaitForReadyOutlastsOldBound(t *testing.T) {
	const budget = 3 * time.Second
	const oldCutoff = budget / 6 // 20s of 120s
	addr := readinessServer(t, oldCutoff+100*time.Millisecond)

	started := time.Now()
	if !waitForReady(addr, budget) {
		t.Fatal("waitForReady = false, want true once the slow server became ready")
	}
	if elapsed := time.Since(started); elapsed < oldCutoff {
		t.Fatalf("waitForReady returned after %s, before the old-cutoff equivalent %s", elapsed, oldCutoff)
	}
}

// TestWaitForReadyTimeout pins the bounded failure path: a server that never
// turns ready must return false instead of polling forever.
func TestWaitForReadyTimeout(t *testing.T) {
	addr := readinessServer(t, time.Hour)

	started := time.Now()
	if waitForReady(addr, 400*time.Millisecond) {
		t.Fatal("waitForReady = true, want false for a server that never becomes ready")
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("waitForReady overran its timeout: %s", elapsed)
	}
}

// TestWaitForReadyRetryKeepsSlowStart proves the post-timeout policy: when the
// primary window elapses while the server is still starting, the bounded retry
// keeps the client pending and it launches once readiness flips.
func TestWaitForReadyRetryKeepsSlowStart(t *testing.T) {
	addr := readinessServer(t, 900*time.Millisecond)
	var stderr bytes.Buffer

	if !waitForReadyWithRetry(addr, 200*time.Millisecond, 3*time.Second, &stderr, "launch test-client manually") {
		t.Fatalf("waitForReadyWithRetry = false, want true; log:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "still starting") {
		t.Fatalf("retry notice missing; log:\n%s", stderr.String())
	}
	if strings.Contains(stderr.String(), "still not ready") {
		t.Fatalf("reported a final failure although the server became ready; log:\n%s", stderr.String())
	}
}

// TestWaitForReadyRetryActionableFailure proves the final message names the
// probe URL and the manual command after both windows are exhausted.
func TestWaitForReadyRetryActionableFailure(t *testing.T) {
	addr := readinessServer(t, time.Hour)
	var stderr bytes.Buffer

	if waitForReadyWithRetry(addr, 150*time.Millisecond, 150*time.Millisecond, &stderr, "launch /tmp/Keel manually") {
		t.Fatal("waitForReadyWithRetry = true, want false for a server that never becomes ready")
	}
	log := stderr.String()
	for _, want := range []string{"still not ready", "/v1/ready", "launch /tmp/Keel manually"} {
		if !strings.Contains(log, want) {
			t.Fatalf("failure message missing %q; log:\n%s", want, log)
		}
	}
}
