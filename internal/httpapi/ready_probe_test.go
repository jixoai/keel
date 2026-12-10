package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/store"
)

// scriptedChecker is a ReadyChecker whose answers and call count the test
// controls. It also implements ProbeReady, so the handler exercises the
// state/duration path.
type scriptedChecker struct {
	calls atomic.Int64
	mu    sync.Mutex
	next  store.ReadyReport
	// gate, when non-nil, blocks each probe until the test releases it.
	gate chan struct{}
}

func (c *scriptedChecker) CheckReady(context.Context) error {
	c.calls.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.next.Err
}

func (c *scriptedChecker) ProbeReady(context.Context) store.ReadyReport {
	c.calls.Add(1)
	if c.gate != nil {
		<-c.gate
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.next
}

func (c *scriptedChecker) set(report store.ReadyReport) {
	c.mu.Lock()
	c.next = report
	c.mu.Unlock()
}

func okReport() store.ReadyReport {
	return store.ReadyReport{State: store.ReadyOK}
}

func failedReport(state store.ReadyState, detail string) store.ReadyReport {
	return store.ReadyReport{State: state, Err: fmt.Errorf("%s", detail)}
}

// fakeClock is a manually advanced clock.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Unix(1700000000, 0)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// countingMetrics records probe and cache reports.
type countingMetrics struct {
	mu     sync.Mutex
	probes map[string]int
	cache  map[string]int
}

func newCountingMetrics() *countingMetrics {
	return &countingMetrics{probes: map[string]int{}, cache: map[string]int{}}
}

func (m *countingMetrics) Probe(probe string, _ time.Duration) {
	m.mu.Lock()
	m.probes[probe]++
	m.mu.Unlock()
}

func (m *countingMetrics) Cached(result string) {
	m.mu.Lock()
	m.cache[result]++
	m.mu.Unlock()
}

func (m *countingMetrics) probeCount(probe string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.probes[probe]
}

func (m *countingMetrics) cacheCount(result string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cache[result]
}

func getReady(t *testing.T, hs *httptest.Server, path string) (int, map[string]any, string) {
	t.Helper()
	res, err := http.Get(hs.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	return res.StatusCode, parsed, string(body)
}

// TestLiveNeverTouchesTheStore pins the split: liveness answers 200 while the
// store checker fails (or is absent), readiness answers 503 for the same store.
func TestLiveNeverTouchesTheStore(t *testing.T) {
	checker := &scriptedChecker{next: failedReport(store.ReadyPing, "store: ready: ping: connection refused")}
	hs := httptest.NewServer(New(Config{Ready: checker, Logger: discardLogger()}))
	defer hs.Close()

	status, body, raw := getReady(t, hs, "/v1/live")
	if status != http.StatusOK {
		t.Fatalf("live with failing store = %d (%s)", status, raw)
	}
	if body["live"] != true {
		t.Fatalf("live body = %v", body)
	}
	if checker.calls.Load() != 0 {
		t.Fatalf("liveness called the store checker %d times", checker.calls.Load())
	}

	status, body, raw = getReady(t, hs, "/v1/ready")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("ready with failing store = %d (%s)", status, raw)
	}
	if body["ready"] != false || body["ready_state"] != "ping" {
		t.Fatalf("ready body = %v", body)
	}
}

// TestReadyWithNilChecker is the pre-existing behavior: an unwired process is
// ready as soon as it listens, and it now reports the state.
func TestReadyWithNilChecker(t *testing.T) {
	hs := httptest.NewServer(New(Config{Logger: discardLogger()}))
	defer hs.Close()
	status, body, raw := getReady(t, hs, "/v1/ready")
	if status != http.StatusOK {
		t.Fatalf("ready = %d (%s)", status, raw)
	}
	if body["ready"] != true || body["ready_state"] != "ok" {
		t.Fatalf("ready body = %v", body)
	}
}

// TestReadyReportsStateAndDurationsWithoutLeaking proves the response shape: the
// state and per-probe durations are serialized, while the internal error detail
// (table names, hosts) stays in the log.
func TestReadyReportsStateAndDurationsWithoutLeaking(t *testing.T) {
	checker := &scriptedChecker{next: store.ReadyReport{
		State: store.ReadyMigration,
		Durations: store.ReadyDurations{
			Ping: 2 * time.Millisecond, Schema: 5 * time.Millisecond,
			Migration: 5 * time.Millisecond, Total: 9 * time.Millisecond,
		},
		Err: fmt.Errorf("store: ready: schema is older than this binary (missing columns: internal_secret_table.x)"),
	}}
	var logs strings.Builder
	hs := httptest.NewServer(New(Config{Ready: checker, Logger: testBufferedLogger(&logs)}))
	defer hs.Close()

	status, body, raw := getReady(t, hs, "/v1/ready")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("ready = %d (%s)", status, raw)
	}
	if body["ready_state"] != "migration" {
		t.Fatalf("ready_state = %v", body["ready_state"])
	}
	durations, ok := body["durations_ms"].(map[string]any)
	if !ok {
		t.Fatalf("durations_ms = %v", body["durations_ms"])
	}
	for _, key := range []string{"ping", "schema", "migration", "total"} {
		if _, ok := durations[key]; !ok {
			t.Fatalf("durations_ms missing %q: %v", key, durations)
		}
	}
	if strings.Contains(raw, "internal_secret_table") {
		t.Fatalf("internal detail leaked into the response: %s", raw)
	}
	if !strings.Contains(logs.String(), "internal_secret_table") {
		t.Fatalf("internal detail is missing from the log: %s", logs.String())
	}
}

// TestReadySuccessCacheTTL pins the 1.5s success window with a fake clock: inside
// the TTL the checker is not called again; after it, one more probe runs.
func TestReadySuccessCacheTTL(t *testing.T) {
	checker := &scriptedChecker{next: okReport()}
	clock := newFakeClock()
	metrics := newCountingMetrics()
	probe := newReadyProbe(checker, metrics, clock.Now)

	if result := probe.probe(context.Background()); !result.Ready() {
		t.Fatalf("first probe = %+v", result)
	}
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("calls after first probe = %d", got)
	}
	clock.Advance(readySuccessTTL - time.Millisecond)
	if result := probe.probe(context.Background()); !result.Ready() {
		t.Fatalf("cached probe = %+v", result)
	}
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("cached success called the checker: %d", got)
	}
	if metrics.cacheCount("hit") != 1 {
		t.Fatalf("cache hits = %d, want 1", metrics.cacheCount("hit"))
	}
	clock.Advance(2 * time.Millisecond)
	if result := probe.probe(context.Background()); !result.Ready() {
		t.Fatalf("probe after TTL = %+v", result)
	}
	if got := checker.calls.Load(); got != 2 {
		t.Fatalf("probe after TTL did not call the checker: %d", got)
	}
	if metrics.probeCount("total") != 2 {
		t.Fatalf("total-probe observations = %d, want 2", metrics.probeCount("total"))
	}
}

// TestReadySuccessCacheTTLWallClock proves the same window with the real clock,
// so a fake-clock bug cannot hide a broken TTL comparison.
func TestReadySuccessCacheTTLWallClock(t *testing.T) {
	if raceEnabled {
		t.Skip("wall-clock TTL test is slow under -race")
	}
	checker := &scriptedChecker{next: okReport()}
	probe := newReadyProbe(checker, nil, nil)
	if result := probe.probe(context.Background()); !result.Ready() {
		t.Fatalf("first probe = %+v", result)
	}
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("calls = %d", got)
	}
	time.Sleep(readySuccessTTL + 50*time.Millisecond)
	if result := probe.probe(context.Background()); !result.Ready() {
		t.Fatalf("probe after TTL = %+v", result)
	}
	if got := checker.calls.Load(); got != 2 {
		t.Fatalf("probe after the wall-clock TTL did not call the checker: %d", got)
	}
}

// TestReadyFailureCacheWindow pins the failure contract: a failure is cached
// only for the short window, so a real outage is reported on the next probe
// while a consecutive burst still collapses.
func TestReadyFailureCacheWindow(t *testing.T) {
	checker := &scriptedChecker{next: failedReport(store.ReadyPing, "store: ready: ping: connection refused")}
	clock := newFakeClock()
	metrics := newCountingMetrics()
	probe := newReadyProbe(checker, metrics, clock.Now)

	result := probe.probe(context.Background())
	if result.Ready() || result.State != store.ReadyPing {
		t.Fatalf("first probe = %+v", result)
	}
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("calls after first probe = %d", got)
	}
	clock.Advance(readyFailureTTL - time.Millisecond)
	if result := probe.probe(context.Background()); result.Ready() || result.State != store.ReadyPing {
		t.Fatalf("cached failure = %+v", result)
	}
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("cached failure called the checker: %d", got)
	}
	clock.Advance(2 * time.Millisecond)
	// The next probe must be real: a recovered store is reported ready without
	// waiting out a success TTL.
	checker.set(okReport())
	result = probe.probe(context.Background())
	if !result.Ready() {
		t.Fatalf("probe after the failure window = %+v", result)
	}
	if got := checker.calls.Load(); got != 2 {
		t.Fatalf("probe after the failure window did not call the checker: %d", got)
	}
	if metrics.cacheCount("miss") != 2 {
		t.Fatalf("cache misses = %d, want 2", metrics.cacheCount("miss"))
	}
}

// TestReadySingleflight pins the concurrency contract: N concurrent requests
// collapse onto exactly one checker call.
func TestReadySingleflight(t *testing.T) {
	checker := &scriptedChecker{next: okReport(), gate: make(chan struct{})}
	probe := newReadyProbe(checker, nil, nil)
	const requests = 16
	var wg sync.WaitGroup
	results := make([]store.ReadyReport, requests)
	wg.Add(requests)
	for i := 0; i < requests; i++ {
		go func(i int) {
			defer wg.Done()
			results[i] = probe.probe(context.Background())
		}(i)
	}
	// Give every goroutine a chance to join the in-flight probe, then release it.
	deadline := time.Now().Add(2 * time.Second)
	for checker.calls.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("checker calls while gated = %d, want 1", got)
	}
	close(checker.gate)
	wg.Wait()
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("checker calls after release = %d, want exactly 1", got)
	}
	for i, result := range results {
		if !result.Ready() {
			t.Fatalf("request %d result = %+v", i, result)
		}
	}
}

// TestReadySingleflightFailure is the failure half: concurrent failing requests
// also collapse onto one probe (a burst never amplifies an outage into N probes).
func TestReadySingleflightFailure(t *testing.T) {
	checker := &scriptedChecker{next: failedReport(store.ReadySchema, "store: ready: missing tables: x"), gate: make(chan struct{})}
	probe := newReadyProbe(checker, nil, nil)
	const requests = 8
	var wg sync.WaitGroup
	wg.Add(requests)
	for i := 0; i < requests; i++ {
		go func() {
			defer wg.Done()
			probe.probe(context.Background())
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for checker.calls.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(checker.gate)
	wg.Wait()
	if got := checker.calls.Load(); got != 1 {
		t.Fatalf("checker calls = %d, want exactly 1", got)
	}
}

// TestReadyProbeOutlivesTheRequest proves the shared probe is not cancelled by
// the first caller disconnecting: everyone else still gets its result.
func TestReadyProbeOutlivesTheRequest(t *testing.T) {
	checker := &scriptedChecker{next: okReport(), gate: make(chan struct{})}
	probe := newReadyProbe(checker, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())

	firstDone := make(chan store.ReadyReport, 1)
	go func() { firstDone <- probe.probe(ctx) }()
	deadline := time.Now().Add(2 * time.Second)
	for checker.calls.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	secondDone := make(chan store.ReadyReport, 1)
	go func() { secondDone <- probe.probe(context.Background()) }()
	close(checker.gate)

	select {
	case result := <-secondDone:
		if !result.Ready() {
			t.Fatalf("second caller result = %+v (the shared probe was cancelled with the first request)", result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second caller never received the shared probe result")
	}
}
