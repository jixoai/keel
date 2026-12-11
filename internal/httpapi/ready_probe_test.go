package httpapi

import (
	"context"
	"encoding/json"
	"errors"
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

// panickingChecker is the defect the panic guard exists for: a checker that
// panics instead of returning. panicGate delays the panic so waiters can join
// the in-flight probe first.
type panickingChecker struct {
	calls     atomic.Int64
	panicGate chan struct{}
}

func (c *panickingChecker) CheckReady(context.Context) error { return nil }

func (c *panickingChecker) ProbeReady(context.Context) store.ReadyReport {
	c.calls.Add(1)
	if c.panicGate != nil {
		<-c.panicGate
	}
	panic("checker exploded")
}

// measuredOK is a healthy report that names the steps it timed, so the metric
// path is exercised rather than silently skipped.
func measuredOK() store.ReadyReport {
	return store.ReadyReport{
		State: store.ReadyOK,
		Durations: store.ReadyDurations{
			Ping: 2 * time.Millisecond, Schema: 5 * time.Millisecond, Total: 7 * time.Millisecond,
		},
		Measured: []store.ReadyStep{store.ReadyStepPing, store.ReadyStepSchema, store.ReadyStepTotal},
	}
}

func okReport() store.ReadyReport { return measuredOK() }

func failedReport(state store.ReadyState, detail string) store.ReadyReport {
	report := measuredOK()
	report.State = state
	report.Err = fmt.Errorf("%s", detail)
	return report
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
// ready as soon as it listens, and it reports the state. The durations shape is
// asserted separately in TestReadyWithNilCheckerReportsDurations.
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
	checker := &scriptedChecker{next: failedReport(store.ReadyMigration,
		"store: ready: schema is older than this binary (missing columns: internal_secret_table.x)")}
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

// TestReadyBodyOmitsUnmeasuredSteps pins the honesty rule: PostgreSQL's merged
// catalog probe has no separate migration timing, so the response reports null
// for it rather than duplicating the schema duration. SQLite (which times the
// version PRAGMA separately) reports the value.
func TestReadyBodyOmitsUnmeasuredSteps(t *testing.T) {
	report := store.ReadyReport{
		State: store.ReadyOK,
		Durations: store.ReadyDurations{
			Ping: time.Millisecond, Schema: 6 * time.Millisecond, Total: 7 * time.Millisecond,
		},
		Measured: []store.ReadyStep{store.ReadyStepPing, store.ReadyStepSchema, store.ReadyStepTotal},
	}
	body := readyBody(report)
	durations := body["durations_ms"].(map[string]any)
	if durations["migration"] != nil {
		t.Fatalf("unmeasured migration duration = %v, want null", durations["migration"])
	}
	if durations["total"] != int64(7) || durations["ping"] != int64(1) || durations["schema"] != int64(6) {
		t.Fatalf("measured durations = %v", durations)
	}

	report.Measured = append(report.Measured, store.ReadyStepMigration)
	report.Durations.Migration = 4 * time.Millisecond
	durations = readyBody(report)["durations_ms"].(map[string]any)
	if durations["migration"] != int64(4) {
		t.Fatalf("measured migration duration = %v, want 4", durations["migration"])
	}
}

// TestReadyDrainingReportsStateAndZeroDurations pins the draining response:
// it carries the same shape as every other answer (ready_state + durations_ms)
// and names the drain instead of blaming a store step that never ran.
func TestReadyDrainingReportsStateAndZeroDurations(t *testing.T) {
	drain := NewDrainer(1000, 100)
	drain.Begin()
	hs := httptest.NewServer(New(Config{
		Drain:  drain,
		Ready:  &scriptedChecker{next: okReport()},
		Logger: discardLogger(),
	}))
	defer hs.Close()

	status, body, raw := getReady(t, hs, "/v1/ready")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("draining ready = %d (%s)", status, raw)
	}
	if body["ready"] != false || body["draining"] != true {
		t.Fatalf("draining ready body = %v", body)
	}
	if body["ready_state"] != "draining" {
		t.Fatalf("ready_state = %v, want draining", body["ready_state"])
	}
	durations, ok := body["durations_ms"].(map[string]any)
	if !ok {
		t.Fatalf("durations_ms = %v", body["durations_ms"])
	}
	for _, key := range []string{"ping", "schema", "migration", "total"} {
		value, exists := durations[key]
		if !exists {
			t.Fatalf("draining durations_ms missing %q: %v", key, durations)
		}
		if value != float64(0) {
			t.Fatalf("draining durations_ms[%q] = %v, want 0", key, value)
		}
	}
}

// TestReadyWithNilCheckerReportsDurations pins the unwired branch's shape: a
// process with no store is ready, and it still serializes durations_ms.
func TestReadyWithNilCheckerReportsDurations(t *testing.T) {
	hs := httptest.NewServer(New(Config{Logger: discardLogger()}))
	defer hs.Close()
	status, body, raw := getReady(t, hs, "/v1/ready")
	if status != http.StatusOK {
		t.Fatalf("ready = %d (%s)", status, raw)
	}
	if body["ready_state"] != "ok" {
		t.Fatalf("ready_state = %v", body["ready_state"])
	}
	durations, ok := body["durations_ms"].(map[string]any)
	if !ok {
		t.Fatalf("durations_ms = %v", body["durations_ms"])
	}
	for _, key := range []string{"ping", "schema", "migration", "total"} {
		value, exists := durations[key]
		if !exists {
			t.Fatalf("durations_ms missing %q: %v", key, durations)
		}
		if value != float64(0) {
			t.Fatalf("durations_ms[%q] = %v, want 0", key, value)
		}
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
	if metrics.cacheCount("hit") != 1 {
		t.Fatalf("cached-failure hits = %d, want 1", metrics.cacheCount("hit"))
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

// TestReadyColdStartWaiterNamesStarting pins the cold-start answer: a caller
// whose context expires while the first-ever probe is still running gets the
// retryable `starting` state, not `ping` (no ping ever ran).
func TestReadyColdStartWaiterNamesStarting(t *testing.T) {
	checker := &scriptedChecker{next: okReport(), gate: make(chan struct{})}
	probe := newReadyProbe(checker, newCountingMetrics(), nil)

	// The leader holds the only in-flight probe open; it is not under test.
	leaderDone := make(chan struct{})
	go func() {
		defer close(leaderDone)
		probe.probe(context.Background())
	}()
	deadline := time.Now().Add(2 * time.Second)
	for checker.calls.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	waitForInflight := time.Now().Add(2 * time.Second)
	for {
		probe.mu.Lock()
		inflight := probe.inflight
		probe.mu.Unlock()
		if inflight != nil || time.Now().After(waitForInflight) {
			break
		}
		time.Sleep(time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	waiterDone := make(chan store.ReadyReport, 1)
	go func() { waiterDone <- probe.probe(ctx) }()
	var result store.ReadyReport
	select {
	case result = <-waiterDone:
	case <-time.After(3 * time.Second):
		t.Fatal("cold-start waiter blocked past its own deadline")
	}
	if result.State != store.ReadyStarting {
		t.Fatalf("cold-start state = %q, want %q (err %v)", result.State, store.ReadyStarting, result.Err)
	}
	if result.Ready() {
		t.Fatalf("cold-start answer reported ready: %+v", result)
	}
	close(checker.gate)
	<-leaderDone
}

// TestReadyMetricsOnlyPublishMeasuredSteps pins the metric honesty rule: a
// report that did not time migration publishes no migration observation, so
// `probe="migration"` cannot duplicate `probe="schema"` on PostgreSQL.
func TestReadyMetricsOnlyPublishMeasuredSteps(t *testing.T) {
	checker := &scriptedChecker{next: measuredOK()}
	metrics := newCountingMetrics()
	probe := newReadyProbe(checker, metrics, nil)
	if result := probe.probe(context.Background()); !result.Ready() {
		t.Fatalf("probe = %+v", result)
	}
	if got := metrics.probeCount("migration"); got != 0 {
		t.Fatalf("migration observations = %d, want 0 (step was not timed)", got)
	}
	for _, step := range []string{"ping", "schema", "total"} {
		if got := metrics.probeCount(step); got != 1 {
			t.Fatalf("%s observations = %d, want 1", step, got)
		}
	}
}

// TestReadyCacheAccountingDistinguishesShared pins the corrected cache
// vocabulary: a burst is exactly one miss (the request that started the probe);
// the other requests either joined it (shared) or arrived after it published
// (hit).
//
// The split between shared and hit is NOT deterministic: the leader can finish
// and publish while a late goroutine is still between the cache check and the
// in-flight check, so that goroutine legitimately takes the hit path (observed
// 3/100 under -race). The real invariant is that every request is accounted for
// exactly once and the probe ran once.
func TestReadyCacheAccountingDistinguishesShared(t *testing.T) {
	checker := &scriptedChecker{next: okReport(), gate: make(chan struct{})}
	metrics := newCountingMetrics()
	probe := newReadyProbe(checker, metrics, nil)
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
	if got := metrics.cacheCount("miss"); got != 1 {
		t.Fatalf("misses = %d, want exactly 1 (the probe's starter)", got)
	}
	if hit, shared := metrics.cacheCount("hit"), metrics.cacheCount("shared"); hit+shared != requests-1 {
		t.Fatalf("hit+shared = %d+%d = %d, want %d", hit, shared, hit+shared, requests-1)
	}
	if total := metrics.probeCount("total"); total != 1 {
		t.Fatalf("total probe observations = %d, want 1", total)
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

// TestReadyPanicReleasesTheSingleflightSlot is the P1 regression: a checker that
// panics must not leave the in-flight slot set. Before the fix the slot stayed
// occupied and every later request blocked on inflight.done forever.
func TestReadyPanicReleasesTheSingleflightSlot(t *testing.T) {
	checker := &panickingChecker{}
	probe := newReadyProbe(checker, nil, nil)

	result := probe.probe(context.Background())
	if result.State != store.ReadyInternal {
		t.Fatalf("panic state = %q, want internal (err %v)", result.State, result.Err)
	}
	if result.Err == nil || !errors.Is(result.Err, errProbePanicked) {
		t.Fatalf("panic err = %v, want the typed panic error", result.Err)
	}
	if probe.inflight != nil {
		t.Fatal("inflight slot never cleared after a panic")
	}

	// The next request must answer instead of blocking on a dead slot. Swap in a
	// healthy checker so the answer proves recovery, not just a cached failure.
	// (The cached internal failure is served inside the 200ms window, so wait it
	// out first, exactly as an operator's next probe would.)
	time.Sleep(readyFailureTTL + 50*time.Millisecond)
	checker2 := &scriptedChecker{next: okReport()}
	probe.checker = checker2
	done := make(chan store.ReadyReport, 1)
	go func() { done <- probe.probe(context.Background()) }()
	select {
	case next := <-done:
		if !next.Ready() {
			t.Fatalf("probe after a panic = %+v", next)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("probe after a panic blocked: the singleflight slot was not released")
	}
}

// TestReadyPanicWakesWaiters is the waiter half of the P1: concurrent requests
// that joined the dying probe must receive the internal failure, not hang.
func TestReadyPanicWakesWaiters(t *testing.T) {
	checker := &panickingChecker{panicGate: make(chan struct{})}
	probe := newReadyProbe(checker, nil, nil)
	const requests = 8
	results := make([]store.ReadyReport, requests)
	var wg sync.WaitGroup
	wg.Add(requests)
	for i := 0; i < requests; i++ {
		go func(i int) {
			defer wg.Done()
			results[i] = probe.probe(context.Background())
		}(i)
	}
	deadline := time.Now().Add(2 * time.Second)
	for checker.calls.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(checker.panicGate)
	waited := make(chan struct{})
	go func() { wg.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(3 * time.Second):
		t.Fatal("waiters stayed blocked after the checker panicked")
	}
	for i, result := range results {
		if result.State != store.ReadyInternal {
			t.Fatalf("request %d state = %q, want internal", i, result.State)
		}
	}
	if probe.inflight != nil {
		t.Fatal("inflight slot never cleared after a panic")
	}
}

// TestReadyPanicThenRecoveryThroughTheServer is the reproduction the reviewer
// described, end to end: request 1 panics, request 2 against a healthy store
// must still answer. Before the fix, request 2 hit a context deadline because
// the singleflight slot never cleared.
func TestReadyPanicThenRecoveryThroughTheServer(t *testing.T) {
	checker := &phasedChecker{}
	hs := httptest.NewServer(New(Config{Ready: checker, Logger: discardLogger(), ReadyMetrics: newCountingMetrics()}))
	defer hs.Close()

	status, body, raw := getReady(t, hs, "/v1/ready")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("panicking probe = %d (%s)", status, raw)
	}
	if body["ready_state"] != "internal" {
		t.Fatalf("ready_state = %v, want internal", body["ready_state"])
	}

	// Inside the failure window the same answer is cached; after it, the healthy
	// second probe must answer 200 without blocking.
	time.Sleep(readyFailureTTL + 50*time.Millisecond)
	status, body, raw = getReady(t, hs, "/v1/ready")
	if status != http.StatusOK {
		t.Fatalf("ready after the panic = %d (%s)", status, raw)
	}
	if body["ready"] != true || body["ready_state"] != "ok" {
		t.Fatalf("ready after the panic body = %v", body)
	}
}

// phasedChecker panics once, then reports ready.
type phasedChecker struct {
	calls atomic.Int64
}

func (c *phasedChecker) CheckReady(context.Context) error { return nil }

func (c *phasedChecker) ProbeReady(context.Context) store.ReadyReport {
	if c.calls.Add(1) == 1 {
		panic("sqliteBackend.probeReady: nil control handle")
	}
	return measuredOK()
}
