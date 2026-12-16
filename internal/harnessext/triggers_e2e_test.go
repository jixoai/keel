package harnessext_test

// W10 trigger delivery E2E: a real PostgreSQL store, the real kernel (edge
// commit + event log), the real task log and the real HarnessAPI over HTTP. The
// chain proven here is webhook signature -> fire -> committed user.message ->
// initial task card, plus the fail-closed refusals, the replay window, the
// per-trigger concurrency refusal and the durable catch-up cursor.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/tasklog"
)

const e2eWebhookSecret = "e2e-secret-0123456789abcdef"

func e2eSign(secret string, tenantID uuid.UUID, triggerID, timestamp, key string, body []byte) string {
	canonical := "v1\n" + tenantID.String() + "\n" + triggerID + "\n" + timestamp + "\n" + key + "\n"
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func newSignedRequest(url string, tenant uuid.UUID, body []byte, timestamp, signature string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Keel-Webhook", "1")
	req.Header.Set("X-Keel-Timestamp", timestamp)
	req.Header.Set("X-Keel-Signature", signature)
	return req, nil
}

// doSignedPost sends the exact body and returns its status (and optionally
// decodes the JSON answer).
func doSignedPost(t *testing.T, client *http.Client, url string, tenant uuid.UUID,
	body []byte, timestamp, signature string, out any) (int, http.Header) {
	t.Helper()
	req, err := newSignedRequest(url, tenant, body, timestamp, signature)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("decode signed POST (%d): %v body=%s", res.StatusCode, err, raw)
		}
	}
	return res.StatusCode, res.Header
}

func e2eGetTriggers(t *testing.T, client *http.Client, url string, tenant uuid.UUID) ([]harnessext.TriggerStatus, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url+"/v1/triggers", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/triggers: %d %s", res.StatusCode, raw)
	}
	var body struct {
		Triggers []harnessext.TriggerStatus `json:"triggers"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode triggers: %v body=%s", err, raw)
	}
	return body.Triggers, string(raw)
}

func waitForCondition(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", message)
}

func findTriggerStatus(t *testing.T, statuses []harnessext.TriggerStatus, id string) harnessext.TriggerStatus {
	t.Helper()
	for _, status := range statuses {
		if status.ID == id {
			return status
		}
	}
	t.Fatalf("trigger %q not in %+v", id, statuses)
	return harnessext.TriggerStatus{}
}

// gatedStarter blocks only the named trigger, so the concurrency test can hold
// one real fire in flight while the second HTTP request arrives.
type gatedStarter struct {
	inner interface {
		StartTurn(context.Context, harnessext.StartTurnRequest) (harnessext.StartTurnResult, error)
	}
	triggerID string
	entered   chan struct{}
	release   chan struct{}
}

func (s *gatedStarter) StartTurn(ctx context.Context, req harnessext.StartTurnRequest) (harnessext.StartTurnResult, error) {
	if mark, ok := req.Extras["trigger"].(map[string]any); ok && mark["id"] == s.triggerID {
		select {
		case <-s.entered:
		default:
			close(s.entered)
		}
		select {
		case <-s.release:
		case <-ctx.Done():
			return harnessext.StartTurnResult{}, ctx.Err()
		}
	}
	return s.inner.StartTurn(ctx, req)
}

func TestTriggerWebhookHMACAndInitialCardE2E(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	log := testLogger()

	klog, err := kernel.NewPG(ctx, st.ControlDB())
	if err != nil {
		t.Fatal(err)
	}
	kern := kernel.New(klog, kernel.Options{})
	tenantID := uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "w10-triggers"); err != nil {
		t.Fatal(err)
	}
	// Every trigger fires as one Bot (A4.2b3a follow-up): the fixture owns a
	// real Bot so registration validates and the fired session is attributable.
	bot, _ := createE2EBot(t, st, ctx, tenantID, "w10-trigger-bot")
	owner := storeTriggerOwner{store: st}
	hooks := harnessext.NewHookBus(harnessext.HookBusOptions{Logger: log})
	defer hooks.Close()
	starter := harnessext.NewTurnStarter(storeSessions{Store: st}, kern, hooks, log)
	tasks := tasklog.New(tasklog.Options{
		Committer:  kern,
		Reader:     kern,
		Projection: tasklog.NewPGProjection(st),
	})
	const prompt = "hmac ping from the webhook"
	engine := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter:   starter,
		Hooks:     hooks,
		Logger:    log,
		State:     st,
		Tasks:     tasks,
		Bots:      owner,
		Ownership: owner,
	})
	defer engine.Close()
	// The webhooks are tenant-bound: GET /v1/triggers is a tenant slice, and a
	// tenantless trigger is intentionally not listable to any tenant.
	if _, err := engine.Register(harnessext.TriggerSpec{
		ID: "web.test.hmac", Kind: harnessext.TriggerWebhook, BotID: bot.ID,
		TenantID: tenantID.String(), Prompt: prompt, Enabled: true,
		WebhookSecret: e2eWebhookSecret, MaxConcurrent: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Register(harnessext.TriggerSpec{
		ID: "web.test.unconfigured", Kind: harnessext.TriggerWebhook, BotID: bot.ID,
		TenantID: tenantID.String(), Prompt: "p", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	api := harnessapi.New(harnessapi.Config{Triggers: engine, Logger: log})
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	fireURL := server.URL + "/v1/triggers/web.test.hmac/fire"
	body := []byte(`{"idempotencyKey":"e2e-k1"}`)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := e2eSign(e2eWebhookSecret, tenantID, "web.test.hmac", timestamp, "e2e-k1", body)

	var fired struct {
		Result harnessext.FireResult `json:"result"`
	}
	if code, _ := doSignedPost(t, client, fireURL, tenantID, body, timestamp, signature, &fired); code != http.StatusOK {
		t.Fatalf("signed fire: %d %+v", code, fired)
	}
	if fired.Result.Status != "fired" || fired.Result.Deduped || fired.Result.TaskCardID == "" {
		t.Fatalf("signed result = %+v", fired.Result)
	}
	sessionID := uuid.MustParse(fired.Result.SessionID)
	taskID := uuid.MustParse(fired.Result.TaskCardID)
	if want := tasklog.InitialTaskID(tenantID, sessionID); taskID != want {
		t.Fatalf("task card id = %s, want the session initial card %s", taskID, want)
	}
	card, err := st.GetTaskCardRow(ctx, tenantID, sessionID, taskID)
	if err != nil {
		t.Fatalf("initial card row: %v", err)
	}
	if card.Status != tasklog.StatusOpen || card.Origin != tasklog.OriginSession || card.Title != prompt {
		t.Fatalf("initial card = %+v", card)
	}

	// Exactly one user.message exists for the fire.
	events, err := kern.LoadEvents(ctx, kernel.Scope{TenantID: tenantID, SessionID: sessionID}, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	userMessages := 0
	for _, event := range events {
		if event.Kind == kernel.KindUserMessage {
			userMessages++
			if !bytes.Contains(event.Payload, []byte(`"trigger"`)) {
				t.Fatalf("user.message lacks trigger provenance: %s", event.Payload)
			}
		}
	}
	if userMessages != 1 {
		t.Fatalf("user.message count = %d, want 1", userMessages)
	}

	// The wire status proves a secret is configured without exposing it.
	statuses, rawStatus := e2eGetTriggers(t, client, server.URL, tenantID)
	if strings.Contains(rawStatus, e2eWebhookSecret) {
		t.Fatalf("GET /v1/triggers leaked the secret: %s", rawStatus)
	}
	hmacStatus := findTriggerStatus(t, statuses, "web.test.hmac")
	if !hmacStatus.WebhookConfigured || hmacStatus.Fires != 1 {
		t.Fatalf("hmac status = %+v", hmacStatus)
	}
	if unconfigured := findTriggerStatus(t, statuses, "web.test.unconfigured"); unconfigured.WebhookConfigured {
		t.Fatalf("unconfigured trigger reports a secret: %+v", unconfigured)
	}

	// A repeated delivery inside the window is deduped, not committed twice.
	var duplicate struct {
		Result harnessext.FireResult `json:"result"`
	}
	if code, _ := doSignedPost(t, client, fireURL, tenantID, body, timestamp, signature, &duplicate); code != http.StatusOK {
		t.Fatalf("duplicate delivery: %d", code)
	}
	if !duplicate.Result.Deduped || duplicate.Result.SessionID != fired.Result.SessionID {
		t.Fatalf("duplicate result = %+v", duplicate.Result)
	}
	events, err = kern.LoadEvents(ctx, kernel.Scope{TenantID: tenantID, SessionID: sessionID}, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	userMessages = 0
	for _, event := range events {
		if event.Kind == kernel.KindUserMessage {
			userMessages++
		}
	}
	if userMessages != 1 {
		t.Fatalf("duplicate delivery committed a second user.message")
	}

	// Bad signature, stale timestamp and an unconfigured trigger all fail
	// closed, and every refusal is in the audit.
	badBody := []byte(`{"idempotencyKey":"e2e-bad"}`)
	badTimestamp := strconv.FormatInt(time.Now().Unix(), 10)
	badSignature := "sha256=" + strings.Repeat("0", 64)
	if code, _ := doSignedPost(t, client, fireURL, tenantID, badBody, badTimestamp, badSignature, nil); code != http.StatusUnauthorized {
		t.Fatalf("bad signature: %d, want 401", code)
	}
	staleTimestamp := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	staleSignature := e2eSign(e2eWebhookSecret, tenantID, "web.test.hmac", staleTimestamp, "e2e-stale", badBody)
	if code, _ := doSignedPost(t, client, fireURL, tenantID, badBody, staleTimestamp, staleSignature, nil); code != http.StatusUnauthorized {
		t.Fatalf("stale timestamp: %d, want 401", code)
	}
	openBody := []byte(`{"idempotencyKey":"e2e-open"}`)
	openTimestamp := strconv.FormatInt(time.Now().Unix(), 10)
	openSignature := e2eSign(e2eWebhookSecret, tenantID, "web.test.unconfigured", openTimestamp, "e2e-open", openBody)
	if code, _ := doSignedPost(t, client,
		server.URL+"/v1/triggers/web.test.unconfigured/fire", tenantID,
		openBody, openTimestamp, openSignature, nil); code != http.StatusForbidden {
		t.Fatalf("unconfigured trigger: %d, want 403", code)
	}
	statuses, _ = e2eGetTriggers(t, client, server.URL, tenantID)
	hmacStatus = findTriggerStatus(t, statuses, "web.test.hmac")
	if hmacStatus.Rejected < 2 || hmacStatus.Dedupes != 1 {
		t.Fatalf("audit counters after refusals: %+v", hmacStatus)
	}
	unconfigured := findTriggerStatus(t, statuses, "web.test.unconfigured")
	if unconfigured.Rejected != 1 {
		t.Fatalf("unconfigured refusal not audited: %+v", unconfigured)
	}

	// Manual fire stays an authenticated operator action (no signature).
	if code := doJSON(t, client, http.MethodPost, fireURL, tenantID,
		map[string]any{"idempotencyKey": "e2e-manual"}, nil); code != http.StatusOK {
		t.Fatalf("manual fire: %d", code)
	}
}

func TestTriggerConcurrencyLimitOverHTTP(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	log := testLogger()
	klog, err := kernel.NewPG(ctx, st.ControlDB())
	if err != nil {
		t.Fatal(err)
	}
	kern := kernel.New(klog, kernel.Options{})
	tenantID := uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "w10-concurrency"); err != nil {
		t.Fatal(err)
	}
	bot, _ := createE2EBot(t, st, ctx, tenantID, "w10-concurrency-bot")
	owner := storeTriggerOwner{store: st}
	starter := harnessext.NewTurnStarter(storeSessions{Store: st}, kern, nil, log)
	gated := &gatedStarter{
		inner:     starter,
		triggerID: "web.test.busy",
		entered:   make(chan struct{}),
		release:   make(chan struct{}),
	}
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(gated.release) }) })
	engine := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: gated, Logger: log, State: st, Bots: owner, Ownership: owner,
	})
	defer engine.Close()
	if _, err := engine.Register(harnessext.TriggerSpec{
		ID: "web.test.busy", Kind: harnessext.TriggerWebhook, BotID: bot.ID,
		TenantID: tenantID.String(), Prompt: "busy", Enabled: true,
		WebhookSecret: e2eWebhookSecret, MaxConcurrent: 1,
	}); err != nil {
		t.Fatal(err)
	}
	api := harnessapi.New(harnessapi.Config{Triggers: engine, Logger: log})
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	fireURL := server.URL + "/v1/triggers/web.test.busy/fire"

	firstBody := []byte(`{"idempotencyKey":"busy-1"}`)
	firstTimestamp := strconv.FormatInt(time.Now().Unix(), 10)
	firstSignature := e2eSign(e2eWebhookSecret, tenantID, "web.test.busy", firstTimestamp, "busy-1", firstBody)
	firstStatus := make(chan int, 1)
	go func() {
		// No t.Fatal in a goroutine: report a sentinel status and let the test
		// goroutine fail with context.
		req, err := newSignedRequest(fireURL, tenantID, firstBody, firstTimestamp, firstSignature)
		if err != nil {
			firstStatus <- -1
			return
		}
		res, err := client.Do(req)
		if err != nil {
			firstStatus <- -1
			return
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		firstStatus <- res.StatusCode
	}()
	select {
	case <-gated.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first fire never reached the starter")
	}

	secondBody := []byte(`{"idempotencyKey":"busy-2"}`)
	secondTimestamp := strconv.FormatInt(time.Now().Unix(), 10)
	secondSignature := e2eSign(e2eWebhookSecret, tenantID, "web.test.busy", secondTimestamp, "busy-2", secondBody)
	code, headers := doSignedPost(t, client, fireURL, tenantID, secondBody, secondTimestamp, secondSignature, nil)
	if code != http.StatusTooManyRequests {
		t.Fatalf("second in-flight delivery: %d, want 429", code)
	}
	if headers.Get("Retry-After") == "" {
		t.Fatal("429 response has no Retry-After")
	}
	releaseOnce.Do(func() { close(gated.release) })
	select {
	case code := <-firstStatus:
		if code != http.StatusOK {
			t.Fatalf("first delivery: %d, want 200", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first delivery did not finish")
	}
	statuses, _ := e2eGetTriggers(t, client, server.URL, tenantID)
	status := findTriggerStatus(t, statuses, "web.test.busy")
	if status.Throttled != 1 || status.Fires != 1 {
		t.Fatalf("concurrency audit: %+v", status)
	}
}

// recordingStarter counts fires and records their reasons for the catch-up
// test; it does not need a kernel.
type recordingStarter struct {
	mu     sync.Mutex
	starts []harnessext.StartTurnRequest
}

func (s *recordingStarter) StartTurn(_ context.Context, req harnessext.StartTurnRequest) (harnessext.StartTurnResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starts = append(s.starts, req)
	return harnessext.StartTurnResult{
		TenantID: req.TenantID, SessionID: req.SessionID, Seq: int64(len(s.starts)), RequestID: req.RequestID,
	}, nil
}

func (s *recordingStarter) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.starts)
}

func (s *recordingStarter) requests() []harnessext.StartTurnRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]harnessext.StartTurnRequest(nil), s.starts...)
}

// triggerLogSink captures the engine's log output under a lock. The trigger
// engine writes from its scheduler goroutines, so a bare bytes.Buffer would
// race the test's read (the same test-only defect as issue #92). Capturing the
// engine's own warnings is what makes a swallowed cursor-persist failure
// observable: without it the engine's only evidence of a failed
// SaveTriggerState is a log line the test could not see (#168).
type triggerLogSink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *triggerLogSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *triggerLogSink) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

// waitForConditionOrWarning is waitForCondition with the engine's own
// persistence evidence folded in: the condition is polled with a bounded
// timeout, and a captured "trigger cursor persist failed" line fails the test
// with that line instead of a bare timeout. saveCursor's warn is the only
// signal a failed SaveTriggerState produces (#168), so the test translates it
// rather than absorbing it.
//
// No post-condition grace: a failed save never advances the durable row, so the
// warning and the condition cannot both become true for the same window. A
// warning seen while the condition is still false is therefore already a real
// failure, and a later one would arrive after the assertion, where
// Close()/Cleanup stops the writer.
func waitForConditionOrWarning(t *testing.T, timeout time.Duration, logs *triggerLogSink,
	condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		captured := logs.String()
		if strings.Contains(captured, cursorWarning) {
			t.Fatalf("engine swallowed a cursor persist failure: %s", captured)
		}
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s (engine log:\n%s)", message, logs.String())
}

// cursorWarning is the exact message triggers.go logs when SaveTriggerState
// fails. A test that asserts a durable cursor must fail on it rather than
// silently accept an in-memory-only advancement.
const cursorWarning = "trigger cursor persist failed"

// gatedCursorStore wraps the real store and holds SaveTriggerState briefly
// while checking the context it was handed. It models a cursor write that is
// already in flight when shutdown begins: under the correct Close order the
// engine context is still alive after the delay, so the row commits; under the
// old cancel-before-wait order the context is cancelled immediately and the
// write returns an error without touching the durable row (#168).
type gatedCursorStore struct {
	store   *store.Store
	entered chan struct{}
	once    sync.Once
	delay   time.Duration
}

func (s *gatedCursorStore) LoadTriggerState(ctx context.Context, tenantID uuid.UUID, triggerID string) (store.TriggerState, bool, error) {
	return s.store.LoadTriggerState(ctx, tenantID, triggerID)
}

func (s *gatedCursorStore) SaveTriggerState(ctx context.Context, state store.TriggerState) error {
	s.once.Do(func() { close(s.entered) })
	timer := time.NewTimer(s.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.store.SaveTriggerState(ctx, state)
}

// TestTriggerCloseDrainsInFlightCursorPersistE2E is the issue #168 red-green
// test for the product-side shutdown order. Close must stop accepting new
// fires, let an in-flight scheduled fire and its saveCursor finish inside the
// teardown budget, and only then cancel the engine context. The gated cursor
// store makes the race deterministic: the context it observes is the engine's
// context, so cancelling before the join aborts the write and leaves the seed
// cursor; waiting for the join persists the window and the restart replays
// nothing.
func TestTriggerCloseDrainsInFlightCursorPersistE2E(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	tenantID := uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "w10-cursor-drain"); err != nil {
		t.Fatal(err)
	}
	bot, _ := createE2EBot(t, st, ctx, tenantID, "w10-cursor-drain-bot")
	owner := storeTriggerOwner{store: st}
	// The frozen clock one hour ahead makes the missed window and the next
	// scheduled window exact 1s-grid values, and keeps the next timer an hour
	// away so no normal scheduled fire can enter the assertion.
	base := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	clock := func() time.Time { return base }
	seed := base.Add(-1500 * time.Millisecond)
	missedWindow := base.Add(-500 * time.Millisecond)
	nextWindow := base.Add(time.Second)
	if err := st.SaveTriggerState(ctx, store.TriggerState{
		TenantID:        tenantID,
		TriggerID:       "e2e.drain",
		LastScheduledAt: seed,
		LastFiredAt:     seed,
		LastStatus:      "fired",
	}); err != nil {
		t.Fatal(err)
	}
	logs := &triggerLogSink{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	starter := &recordingStarter{}
	gated := &gatedCursorStore{
		store:   st,
		entered: make(chan struct{}),
		delay:   200 * time.Millisecond,
	}
	engine := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: starter, Logger: log, Now: clock, State: gated, CatchUpLimit: 2,
		Bots: owner, Ownership: owner,
	})
	defer engine.Close()
	if _, err := engine.Register(harnessext.TriggerSpec{
		ID: "e2e.drain", Kind: harnessext.TriggerInterval, Schedule: "1s",
		BotID: bot.ID, Prompt: "tick", TenantID: tenantID.String(), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	// Wait until the catch-up fire's saveCursor is inside SaveTriggerState,
	// then shut the engine down while the cursor write is in flight.
	select {
	case <-gated.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("saveCursor never entered SaveTriggerState")
	}
	engine.Close()
	if got := engine.AbandonedJoins(); got != 0 {
		t.Fatalf("AbandonedJoins() = %d, want 0 for a fire finished within the budget", got)
	}
	if logged := logs.String(); strings.Contains(logged, cursorWarning) {
		t.Fatalf("Close cancelled the in-flight cursor write: %s", logged)
	}
	cursor, ok, err := st.LoadTriggerState(ctx, tenantID, "e2e.drain")
	if err != nil || !ok {
		t.Fatalf("load persisted cursor: ok=%v err=%v", ok, err)
	}
	if !cursor.LastScheduledAt.Equal(missedWindow) {
		t.Fatalf("persisted cursor = %v, want the missed window %v (in-flight write lost on shutdown)",
			cursor.LastScheduledAt, missedWindow)
	}

	// Restart over the same database: the persisted window must not replay.
	beforeRequests := starter.requests()
	seen := make(map[string]bool, len(beforeRequests))
	for _, req := range beforeRequests {
		seen[req.RequestID] = true
	}
	restarted := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: starter, Logger: log, Now: clock, State: st, CatchUpLimit: 2,
		Bots: owner, Ownership: owner,
	})
	defer restarted.Close()
	if _, err := restarted.Register(harnessext.TriggerSpec{
		ID: "e2e.drain", Kind: harnessext.TriggerInterval, Schedule: "1s",
		BotID: bot.ID, Prompt: "tick", TenantID: tenantID.String(), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 5*time.Second, func() bool {
		status, _ := restarted.Get("e2e.drain")
		return status.NextFireAt != nil && status.NextFireAt.Equal(nextWindow)
	}, "restarted scheduler published its next window")
	status, _ := restarted.Get("e2e.drain")
	if status.Skipped != 0 || status.Fires != 0 {
		t.Fatalf("restart replayed the drained window: %+v", status)
	}
	for _, req := range starter.requests()[len(beforeRequests):] {
		if seen[req.RequestID] {
			t.Fatalf("restart replayed an already processed window: %q", req.RequestID)
		}
	}
}

// TestTriggerCatchUpUsesDurableCursorE2E pins the restart contract: a restart
// must not replay a window its persisted cursor already covers.
//
// Determinism (issue #168): the test injects the engine's Now seam and freezes
// it one hour ahead of the wall clock, so
//
//   - every catch-up window and the next scheduled window are exact values on
//     the trigger's 1s grid, independent of how slow the runner is;
//   - the scheduler's next window is a one-hour real-time wait, so no normal
//     scheduled fire can slip in and turn the post-restart assertion into a
//     timing bet (the original flake: a newer window fires while the sample
//     window is open, or a cursor commit loses the Close race, and the restart
//     replays a window the sample never saw).
//
// The old `time.Sleep(300ms)` sampled one instant and could not distinguish
// "did not replay" from "has not replayed yet". The restarted engine now waits
// for a fact instead: NextFireAt is published by the scheduler only after
// resume() (the whole catch-up pass) has returned, so when it is visible the
// replay decision is final.
//
// Shutdown contract (#168): CloseContext stops accepting new fires, drains
// in-flight scheduled fires (including their saveCursor) inside the teardown
// budget, and only then cancels the engine context; a fire that finished
// inside the budget gets its cursor persisted. This test still waits for the
// durable cursor BEFORE Close as an independent assertion and fails on any
// captured "trigger cursor persist failed" line; the Close race itself is
// pinned by TestTriggerCloseDrainsInFlightCursorPersistE2E.
func TestTriggerCatchUpUsesDurableCursorE2E(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	tenantID := uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "w10-catchup"); err != nil {
		t.Fatal(err)
	}
	bot, _ := createE2EBot(t, st, ctx, tenantID, "w10-catchup-bot")
	owner := storeTriggerOwner{store: st}
	// The frozen clock sits an hour ahead of the wall clock: the grid math is
	// exact, and the scheduler's timer is far enough out that it cannot fire
	// during this test no matter how slow the runner is.
	base := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	clock := func() time.Time { return base }
	seed := base.Add(-3500 * time.Millisecond)
	// The two replayed windows and the window the restarted scheduler must
	// publish, all exact on the 1s grid.
	firstWindow, secondWindow := base.Add(-1500*time.Millisecond), base.Add(-500*time.Millisecond)
	nextWindow := base.Add(time.Second)
	if err := st.SaveTriggerState(ctx, store.TriggerState{
		TenantID:        tenantID,
		TriggerID:       "e2e.tick",
		LastScheduledAt: seed,
		LastFiredAt:     seed,
		LastStatus:      "fired",
	}); err != nil {
		t.Fatal(err)
	}
	logs := &triggerLogSink{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	starter := &recordingStarter{}
	engine := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: starter, Logger: log, Now: clock, State: st, CatchUpLimit: 2,
		Bots: owner, Ownership: owner,
	})
	defer engine.Close()
	if _, err := engine.Register(harnessext.TriggerSpec{
		ID: "e2e.tick", Kind: harnessext.TriggerInterval, Schedule: "1s",
		BotID: bot.ID, Prompt: "tick", TenantID: tenantID.String(), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 5*time.Second, func() bool { return starter.count() >= 2 }, "durable catch-up fires")
	waitForCondition(t, 5*time.Second, func() bool {
		status, _ := engine.Get("e2e.tick")
		return status.Skipped >= 1
	}, "durable catch-up skip audit")
	status, _ := engine.Get("e2e.tick")
	if status.LastScheduledAt == nil || !status.LastScheduledAt.Equal(secondWindow) {
		t.Fatalf("status cursor = %v, want the newest replayed window %v", status.LastScheduledAt, secondWindow)
	}
	scheduledFor := make([]string, 0, 2)
	for _, req := range starter.requests() {
		if mark, ok := req.Extras["trigger"].(map[string]any); ok && mark["reason"] == "catchup" {
			key, _ := mark["idempotencyKey"].(string)
			scheduledFor = append(scheduledFor, key)
		}
	}
	// The idempotency key is the window (sched:<id>:<unix>), so the two replays
	// are pinned to the exact missed windows rather than to "some fire".
	if len(scheduledFor) != 2 ||
		scheduledFor[0] != fmt.Sprintf("sched:e2e.tick:%d", firstWindow.Unix()) ||
		scheduledFor[1] != fmt.Sprintf("sched:e2e.tick:%d", secondWindow.Unix()) {
		t.Fatalf("catch-up windows = %v, want [%d %d]", scheduledFor, firstWindow.Unix(), secondWindow.Unix())
	}
	// Observe the durable cursor BEFORE Close as an independent assertion of
	// the fire path itself. The close race is covered separately by
	// TestTriggerCloseDrainsInFlightCursorPersistE2E; the engine's warning line
	// remains the only evidence of a failed SaveTriggerState, so a missing
	// cursor and a captured warning share one failure path.
	waitForConditionOrWarning(t, 5*time.Second, logs, func() bool {
		cursor, ok, err := st.LoadTriggerState(ctx, tenantID, "e2e.tick")
		return err == nil && ok && cursor.LastScheduledAt.Equal(secondWindow)
	}, "durable cursor committed")
	cursor, ok, err := st.LoadTriggerState(ctx, tenantID, "e2e.tick")
	if err != nil || !ok {
		t.Fatalf("load persisted cursor: ok=%v err=%v", ok, err)
	}
	engine.Close()

	// Restart over the same database: registering again must not replay a
	// window that was already processed. With the clock frozen at base, the
	// persisted cursor (base-500ms) means no window has elapsed, so resume()
	// has nothing to replay and the next window is base+1s either way.
	beforeRequests := starter.requests()
	seen := make(map[string]bool, len(beforeRequests))
	for _, req := range beforeRequests {
		seen[req.RequestID] = true
	}
	restarted := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: starter, Logger: log, Now: clock, State: st, CatchUpLimit: 2,
		Bots: owner, Ownership: owner,
	})
	defer restarted.Close()
	if _, err := restarted.Register(harnessext.TriggerSpec{
		ID: "e2e.tick", Kind: harnessext.TriggerInterval, Schedule: "1s",
		BotID: bot.ID, Prompt: "tick", TenantID: tenantID.String(), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	// NextFireAt is set by schedule() after resume() returned, so observing it
	// means the catch-up decision is final (no sleep-sampling window).
	waitForCondition(t, 5*time.Second, func() bool {
		status, _ := restarted.Get("e2e.tick")
		return status.NextFireAt != nil && status.NextFireAt.Equal(nextWindow)
	}, "restarted scheduler published its next window")
	status, _ = restarted.Get("e2e.tick")
	if status.Skipped != 0 || status.Fires != 0 {
		t.Fatalf("restart repeated catch-up work: %+v", status)
	}
	if status.NextFireAt == nil || !status.NextFireAt.After(cursor.LastScheduledAt) {
		t.Fatalf("restart scheduled %v, not after the persisted cursor %v", status.NextFireAt, cursor.LastScheduledAt)
	}
	for _, req := range starter.requests()[len(beforeRequests):] {
		if seen[req.RequestID] {
			t.Fatalf("restart replayed an already processed window: %q", req.RequestID)
		}
	}
	// Guard the whole captured log one last time: a "trigger cursor persist
	// failed" line appearing late is a durability loss the test must not report
	// as a pass. CloseContext keeps the engine context alive through an in-flight
	// cursor write inside the teardown budget, so a normal shutdown cannot
	// produce this warning.
	logged := logs.String()
	if strings.Contains(logged, cursorWarning) {
		t.Fatalf("engine swallowed a cursor persist failure: %s", logged)
	}
}
