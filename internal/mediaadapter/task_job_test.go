package mediaadapter

// Fake-provider contract tests for the asynchronous task-job wire
// (jixoai/keel#133 follow-up). The fixture answers the documented submit
// envelope, the shared /tasks/{id} status documents and a result-host
// download, and counts every request so "submitted once" is proven by the
// counter rather than by an error string.
//
// The tests cover the lifecycle the adapter promises: submit -> poll ->
// completed, processing keeps polling, terminal failed/cancelled, timeout
// retaining the task id with no resubmit, a poll 404/401 reported as an
// upstream failure, result URL download, and image_urls reference support
// (inclusive the fail-closed case when no store can stream a sha256 reference).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/layerfs"
)

// taskJobServer is the recording task-job provider fixture.
type taskJobServer struct {
	mu        sync.Mutex
	server    *httptest.Server
	submits   int
	polls     int
	download  int
	bodies    []map[string]any
	bodyBytes []int64
	auth      []string
	// submit, poll and asset let a test shape one response. poll receives the
	// zero-based poll index.
	submit func(w http.ResponseWriter, r *http.Request)
	poll   func(w http.ResponseWriter, r *http.Request, index int)
	asset  func(w http.ResponseWriter, r *http.Request)
	// assetBytes is the body served by the default asset handler.
	assetBytes []byte
	assetMime  string
}

func newTaskJobServer(t *testing.T) *taskJobServer {
	t.Helper()
	fixture := &taskJobServer{assetBytes: []byte("real-image-bytes"), assetMime: "image/png"}
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.mu.Lock()
		fixture.auth = append(fixture.auth, r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/generations"):
			fixture.submits++
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			fixture.bodies = append(fixture.bodies, body)
			fixture.bodyBytes = append(fixture.bodyBytes, int64(len(raw)))
			submit := fixture.submit
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if submit != nil {
				submit(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"data":[{"status":"submitted","task_id":"task_fake_1"}]}`)
			return
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/"):
			fixture.polls++
			index := fixture.polls - 1
			poll := fixture.poll
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if poll != nil {
				poll(w, r, index)
				return
			}
			if index == 0 {
				_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"processing","progress":50}}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed","progress":100,`+
				`"result":{"images":[{"url":["`+fixture.server.URL+`/result.png"]}]}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/result.png":
			fixture.download++
			asset := fixture.asset
			bytes, mime := fixture.assetBytes, fixture.assetMime
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", mime)
			if asset != nil {
				asset(w, r)
				return
			}
			_, _ = w.Write(bytes)
		case r.Method == http.MethodGet && r.URL.Path == "/result.mp4":
			fixture.download++
			asset := fixture.asset
			bytes, mime := fixture.assetBytes, fixture.assetMime
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", mime)
			if asset != nil {
				asset(w, r)
				return
			}
			_, _ = w.Write(bytes)
		default:
			fixture.mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (s *taskJobServer) snapshot() (int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.submits, s.polls, s.download
}

func (s *taskJobServer) submitBodies() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.bodies...)
}

func (s *taskJobServer) submitBodyBytes() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.bodyBytes...)
}

func (s *taskJobServer) setSubmit(fn func(w http.ResponseWriter, r *http.Request)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.submit = fn
}

func (s *taskJobServer) authHeaders() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.auth...)
}

// newTaskImageProvider builds an image provider against the fixture with a
// short poll cadence so the tests do not sleep for the production interval.
func newTaskImageProvider(t *testing.T, serverURL string, store *layerfs.Store) *TaskJobImageProvider {
	t.Helper()
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      serverURL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   3 * time.Second,
		Store:        store,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func newTaskVideoProvider(t *testing.T, serverURL string, store *layerfs.Store) *TaskJobVideoProvider {
	t.Helper()
	provider, err := NewTaskJobVideoProvider(TaskJobVideoConfig{
		BaseURL:      serverURL,
		APIKey:       "task-key",
		Model:        "kling-v2-6",
		PollInterval: time.Millisecond,
		JobTimeout:   3 * time.Second,
		Store:        store,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func taskJobContext(t *testing.T, session, callID string) context.Context {
	t.Helper()
	return WithToolCallID(WithArtifactSession(context.Background(), session), callID)
}

func waitForTaskSignal(t *testing.T, ch <-chan struct{}, name string) {
	t.Helper()
	// This is a hang guard, not a latency SLA: the signal is produced by an
	// in-process seam, so a loaded Windows runner must not turn scheduling into
	// a false failure. A real deadlock still fails here.
	select {
	case <-ch:
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func decodeTaskFailure(t *testing.T, err error) *Error {
	t.Helper()
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	return typed
}

func TestTaskJobImageSubmitsPollsAndDownloadsResultURL(t *testing.T) {
	fixture := newTaskJobServer(t)
	provider := newTaskImageProvider(t, fixture.server.URL, nil)

	batch, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{
		Prompt:      "a red paper lantern on a windowsill",
		AspectRatio: "landscape",
		N:           1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Model != "muse-image-ext" || len(batch.Assets) != 1 {
		t.Fatalf("batch = %+v", batch)
	}
	// The provider hands a URL to the adapter and never the bytes: the
	// adapter's SSRF-safe fetcher owns the download.
	if strings.TrimSpace(batch.Assets[0].URL) == "" || len(batch.Assets[0].Data) != 0 {
		t.Fatalf("asset must be a URL only: %+v", batch.Assets[0])
	}
	submits, polls, downloads := fixture.snapshot()
	if submits != 1 || polls != 2 || downloads != 0 {
		t.Fatalf("requests = submit %d poll %d download %d, want 1/2/0", submits, polls, downloads)
	}
	bodies := fixture.submitBodies()
	if len(bodies) != 1 {
		t.Fatalf("submit bodies = %+v", bodies)
	}
	if bodies[0]["model"] != "muse-image-ext" || bodies[0]["prompt"] != "a red paper lantern on a windowsill" {
		t.Fatalf("submit body = %+v", bodies[0])
	}
	if bodies[0]["aspect_ratio"] != "16:9" || bodies[0]["n"] != float64(1) {
		t.Fatalf("aspect_ratio/n = %#v/%#v", bodies[0]["aspect_ratio"], bodies[0]["n"])
	}
	// Issue #294: Muse rejects pixel sizes; the task-job image wire must never
	// send one.
	if _, ok := bodies[0]["size"]; ok {
		t.Fatalf("submit body must not carry size: %+v", bodies[0])
	}
	for _, value := range fixture.authHeaders() {
		if value != "Bearer task-key" {
			t.Fatalf("auth header = %q", value)
		}
	}
}

// TestTaskJobImageAspectRatioTokensShareOneBody: "landscape" is an alias for the
// "16:9" ratio token, so both inputs must produce the same submit body.
func TestTaskJobImageAspectRatioTokensShareOneBody(t *testing.T) {
	fixture := newTaskJobServer(t)
	for index, input := range []string{"landscape", "16:9"} {
		provider := newTaskImageProvider(t, fixture.server.URL, nil)
		ctx := taskJobContext(t, "session-alias-"+strconv.Itoa(index), "call-alias-"+strconv.Itoa(index))
		if _, err := provider.GenerateImage(ctx, ImageRequest{
			Prompt:      "a red paper lantern on a windowsill",
			AspectRatio: input,
		}); err != nil {
			t.Fatalf("%s: %v", input, err)
		}
	}
	bodies := fixture.submitBodies()
	if len(bodies) != 2 {
		t.Fatalf("submit bodies = %+v", bodies)
	}
	if !reflect.DeepEqual(bodies[0], bodies[1]) {
		t.Fatalf("landscape body = %+v, 16:9 body = %+v", bodies[0], bodies[1])
	}
	if bodies[0]["aspect_ratio"] != "16:9" {
		t.Fatalf("aspect_ratio = %#v", bodies[0]["aspect_ratio"])
	}
	if _, ok := bodies[0]["size"]; ok {
		t.Fatalf("submit body must not carry size: %+v", bodies[0])
	}
}

// TestTaskJobImageRejectsExplicitPixelSize: the task-job image wire sends ratio
// tokens only. An explicit pixel size is refused before the billable submit (and
// before a journal record) with a wire-specific explanation.
func TestTaskJobImageRejectsExplicitPixelSize(t *testing.T) {
	fixture := newTaskJobServer(t)
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	adapter := &ImageAdapter{Provider: provider, Store: &recordingStore{}}
	_, err := adapter.Generate(taskJobContext(t, "session-explicit-size", "call-explicit-size"), "session-explicit-size", ImageRequest{
		Prompt:      "a red paper lantern",
		AspectRatio: "landscape",
		Size:        "1536x1024",
	})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindRequest {
		t.Fatalf("kind = %q, want %q", typed.Kind, KindRequest)
	}
	if len(typed.Fields) == 0 || typed.Fields[0].Field != "size" {
		t.Fatalf("fields = %+v, want size", typed.Fields)
	}
	if !strings.Contains(typed.Message, "task-job") || !strings.Contains(typed.Message, "aspect_ratio") {
		t.Fatalf("message %q must name the task-job wire and aspect_ratio", typed.Message)
	}
	if submits, polls, downloads := fixture.snapshot(); submits != 0 || polls != 0 || downloads != 0 {
		t.Fatalf("requests = submit %d poll %d download %d, want none", submits, polls, downloads)
	}
	journal := provider.journal.(*LayerFSVideoJobJournal)
	entries, readErr := os.ReadDir(journal.Dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("journal entries = %d, want 0 (validation must precede reserve)", len(entries))
	}
}

func TestTaskJobImageDownloadsAndPersistsThroughTheAdapter(t *testing.T) {
	fixture := newTaskJobServer(t)
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	store := &recordingStore{}
	adapter := &ImageAdapter{
		Provider: provider,
		Store:    store,
		// The fixture is on loopback; the production fetcher refuses it.
		Fetcher: newTestFetcher(0),
	}
	result, err := adapter.Generate(taskJobContext(t, "session-task-image", "call-task-image"), "session-task-image", ImageRequest{
		Prompt: "a paper boat",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Images) != 1 || result.Images[0].BlobID == "" {
		t.Fatalf("result = %+v", result)
	}
	if got := string(store.call(0).Data); got != "real-image-bytes" {
		t.Fatalf("persisted bytes = %q, want the fixture body", got)
	}
	if result.Usage.Images != 1 || result.Usage.Bytes != int64(len("real-image-bytes")) {
		t.Fatalf("usage = %+v", result.Usage)
	}
	// The adapter's fetcher downloaded; the fixture's own /result.png handler
	// also counted the request, so exactly one download happened.
	if _, _, downloads := fixture.snapshot(); downloads != 1 {
		t.Fatalf("downloads = %d, want 1", downloads)
	}
}

func TestTaskJobImageReportsTerminalFailureWithProviderMessage(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"failed","error":{"code":"content_policy","message":"the prompt was blocked"}}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	_, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "blocked"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindUpstream || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable upstream failure", typed)
	}
	if !strings.Contains(typed.Message, "the prompt was blocked") {
		t.Fatalf("message = %q, want the provider's own error.message", typed.Message)
	}
	if typed.TaskID != "task_fake_1" {
		t.Fatalf("task id = %q, want the submitted task", typed.TaskID)
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want exactly one", submits)
	}
}

func TestTaskJobImageReportsCancelledAsTerminal(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"cancelled","error":{"message":"owner cancelled the task"}}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	_, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindCancelled || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable cancelled failure", typed)
	}
	if !strings.Contains(typed.Message, "owner cancelled the task") {
		t.Fatalf("message = %q", typed.Message)
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want exactly one", submits)
	}
}

func TestTaskJobTimeoutRetainsTheTaskIDAndDoesNotResubmit(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"processing","progress":99}}`)
	}
	// The old shape bet a 60ms job budget and 1ms cadence on Windows
	// scheduling: submit plus the first poll could consume the whole budget
	// before the loop started, so "polls >= 2" failed with polls=0 (#280).
	// The job budget is now generous and "the deadline was reached" is an
	// explicit clock fact: the sleep seam advances the clock past the context
	// deadline from inside the poll loop, so the gate fires deterministically
	// on every platform.
	base := time.Now()
	var fakeNanos atomic.Int64
	fakeNanos.Store(base.UnixNano())
	clockAdvanced := make(chan struct{})
	var advanceOnce sync.Once
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   time.Minute,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	provider.job.now = func() time.Time { return time.Unix(0, fakeNanos.Load()) }
	provider.job.sleep = func(context.Context, time.Duration) error {
		advanceOnce.Do(func() {
			// Two hours is past any real deadline this test can install (one
			// minute), so the next loop pass sees the deadline as reached.
			fakeNanos.Store(base.Add(2 * time.Hour).UnixNano())
			close(clockAdvanced)
		})
		return nil
	}
	_, err = provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindTimeout || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable timeout", typed)
	}
	if typed.TaskID != "task_fake_1" {
		t.Fatalf("task id = %q, want the submitted task retained on timeout", typed.TaskID)
	}
	if !strings.Contains(typed.Message, "not resubmitted") {
		t.Fatalf("message = %q, want the no-resubmit statement", typed.Message)
	}
	submits, polls, downloads := fixture.snapshot()
	if submits != 1 || downloads != 0 {
		t.Fatalf("requests = submit %d download %d, want 1/0", submits, downloads)
	}
	select {
	case <-clockAdvanced:
	default:
		t.Fatal("the poll loop never reached the clock seam")
	}
	// Exactly one GET happens: the clock crosses the deadline during the first
	// wait, the poll answers non-terminal, and the next pass stops at the
	// deadline gate. This replaces the old "polls >= 2" scheduling bet.
	if polls != 1 {
		t.Fatalf("polls = %d, want exactly one poll before the clock deadline gate fired", polls)
	}
}

// TestTaskJobTimeoutRequiresTheClockToReachTheDeadline is the negative control
// for TestTaskJobTimeoutRetainsTheTaskIDAndDoesNotResubmit: a frozen clock
// never crosses the deadline, so with a generous real budget the poll loop must
// keep polling (no early timeout) until the caller cancels. The pair proves the
// timeout is decided by the clock seam, not by elapsed wall time.
func TestTaskJobTimeoutRequiresTheClockToReachTheDeadline(t *testing.T) {
	fixture := newTaskJobServer(t)
	polled := make(chan struct{}, 8)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		select {
		case polled <- struct{}{}:
		default:
		}
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"processing","progress":99}}`)
	}
	base := time.Now()
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   time.Minute,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Frozen below the context deadline: the poll loop must never conclude
	// the deadline was reached on its own.
	provider.job.now = func() time.Time { return base }
	ctx, cancel := context.WithCancel(taskJobContext(t, "session-task-timeout-negative", "call-task-timeout-negative"))
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
		done <- err
	}()
	waitForTaskSignal(t, polled, "first poll")
	waitForTaskSignal(t, polled, "second poll")
	cancel()
	typed := decodeTaskFailure(t, <-done)
	if typed.Kind != KindCancelled || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable cancellation, not an early timeout", typed)
	}
	if typed.TaskID != "task_fake_1" {
		t.Fatalf("task id = %q", typed.TaskID)
	}
	if submits, _, downloads := fixture.snapshot(); submits != 1 || downloads != 0 {
		t.Fatalf("requests = submit %d download %d, want 1/0", submits, downloads)
	}
}

func TestTaskJobPollUpstreamErrorsAreReportedNotRetried(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fixture := newTaskJobServer(t)
			fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"message":"task route is not available on this gateway"}}`)
			}
			provider := newTaskImageProvider(t, fixture.server.URL, nil)
			_, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
			typed := decodeTaskFailure(t, err)
			if typed.Kind != KindUpstream || typed.Retryable {
				t.Fatalf("error = %+v, want a non-retryable upstream failure", typed)
			}
			if typed.Status != status {
				t.Fatalf("status = %d, want %d", typed.Status, status)
			}
			if !strings.Contains(typed.Message, "task route is not available") {
				t.Fatalf("message = %q, want the upstream reason", typed.Message)
			}
			if typed.TaskID != "task_fake_1" {
				t.Fatalf("task id = %q", typed.TaskID)
			}
			if submits, polls, _ := fixture.snapshot(); submits != 1 || polls != 1 {
				t.Fatalf("requests = submit %d poll %d, want 1/1 (no retry of a non-transient GET)", submits, polls)
			}
		})
	}
}

func TestTaskJobPollTransientFailuresAreRetriedWithoutResubmitting(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, index int) {
		if index == 0 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"message":"upstream blip"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed",`+
			`"result":{"images":[{"url":["`+fixture.server.URL+`/result.png"]}]}}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	batch, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Assets) != 1 || batch.Assets[0].URL == "" {
		t.Fatalf("batch = %+v", batch)
	}
	if submits, polls, _ := fixture.snapshot(); submits != 1 || polls != 2 {
		t.Fatalf("requests = submit %d poll %d, want 1/2", submits, polls)
	}
}

func TestTaskJobSubmitIsNeverRetried(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.submit = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"submit exploded"}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	_, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Retryable {
		t.Fatalf("error = %+v, want non-retryable", typed)
	}
	if typed.TaskID != "" {
		t.Fatalf("task id = %q, want empty (the outcome is unknown)", typed.TaskID)
	}
	if submits, polls, _ := fixture.snapshot(); submits != 1 || polls != 0 {
		t.Fatalf("requests = submit %d poll %d, want 1/0", submits, polls)
	}
}

func TestTaskJobRespectsResultExpiry(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed",`+
			`"result":{"images":[{"url":["`+fixture.server.URL+`/result.png"],"expires_at":1000}]}}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	// The fixture expiry is in 1970; the wall clock is long past it, so the
	// adapter must refuse the URL instead of downloading a stale object.
	_, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.TaskID != "task_fake_1" {
		t.Fatalf("task id = %q", typed.TaskID)
	}
	if !strings.Contains(typed.Message, "expired") {
		t.Fatalf("message = %q, want the expired-URL refusal", typed.Message)
	}
}

func TestTaskJobImageStreamsReferenceInputsAsImageURLs(t *testing.T) {
	fixture := newTaskJobServer(t)
	store, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hash, _, err := store.PutBytes([]byte("reference-image-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, store)
	batch, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{
		Prompt: "keep the cup and change the table",
		ImageInput: MediaInput{Blob: &BlobReference{
			Hash: hash, Mime: "image/png", Size: int64(len("reference-image-bytes")),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Assets) != 1 {
		t.Fatalf("batch = %+v", batch)
	}
	bodies := fixture.submitBodies()
	if len(bodies) != 1 {
		t.Fatalf("submit bodies = %+v", bodies)
	}
	inputs, _ := bodies[0]["image_urls"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("image_urls = %#v, want one streamed reference", bodies[0]["image_urls"])
	}
	encoded, _ := inputs[0].(string)
	if !strings.HasPrefix(encoded, "data:image/png;base64,") {
		t.Fatalf("image_urls[0] = %q, want a data URL (the wire needs a URL-shaped input)", encoded)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != "reference-image-bytes" {
		t.Fatalf("streamed reference bytes = %q", decoded)
	}
}

func TestTaskJobImageReferenceWithoutStoreFailsClosed(t *testing.T) {
	fixture := newTaskJobServer(t)
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	var hash layerfs.Hash
	_, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{
		Prompt:     "x",
		ImageInput: MediaInput{Blob: &BlobReference{Hash: hash, Mime: "image/png", Size: 3}},
	})
	if err == nil {
		t.Fatalf("a layerfs reference without a store must fail closed")
	}
	if submits, polls, _ := fixture.snapshot(); submits != 0 || polls != 0 {
		t.Fatalf("requests = submit %d poll %d, want none", submits, polls)
	}
}

func TestTaskJobVideoSubmitsPollsAndDownloadsResultURL(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.assetBytes = []byte("real-mp4-bytes")
	fixture.assetMime = "video/mp4"
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, index int) {
		if index == 0 {
			_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_video_1","status":"processing","progress":62}}`)
			return
		}
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_video_1","status":"completed","progress":100,`+
			`"result":{"videos":[{"url":["`+fixture.server.URL+`/result.mp4"]}]}}}`)
	}
	provider := newTaskVideoProvider(t, fixture.server.URL, nil)
	batch, err := provider.GenerateVideo(taskJobContext(t, "session-task-video", "call-task-video"), VideoRequest{
		Prompt:          "a paper boat drifting on a calm pond",
		DurationSeconds: 5,
		AspectRatio:     "16:9",
	})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Model != "kling-v2-6" || len(batch.Assets) != 1 {
		t.Fatalf("batch = %+v", batch)
	}
	if strings.TrimSpace(batch.Assets[0].URL) == "" || len(batch.Assets[0].Data) != 0 {
		t.Fatalf("asset must be a URL only: %+v", batch.Assets[0])
	}
	bodies := fixture.submitBodies()
	if len(bodies) != 1 {
		t.Fatalf("submit bodies = %+v", bodies)
	}
	if bodies[0]["model"] != "kling-v2-6" || bodies[0]["duration"] != float64(5) || bodies[0]["aspect_ratio"] != "16:9" {
		t.Fatalf("video submit body = %+v", bodies[0])
	}
	if submits, polls, _ := fixture.snapshot(); submits != 1 || polls != 2 {
		t.Fatalf("requests = submit %d poll %d, want 1/2", submits, polls)
	}
}

func TestTaskJobVideoReplayResumesWithoutResubmitting(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_video_1","status":"completed",`+
			`"result":{"videos":[{"url":["`+fixture.server.URL+`/result.mp4"]}]}}}`)
	}
	journal := &LayerFSVideoJobJournal{Dir: t.TempDir()}
	provider, err := NewTaskJobVideoProvider(TaskJobVideoConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "kling-v2-6",
		PollInterval: time.Millisecond,
		JobTimeout:   3 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-replay", "call-replay")
	if _, err := provider.GenerateVideo(ctx, VideoRequest{Prompt: "x"}); err != nil {
		t.Fatal(err)
	}
	// A runner replay of the same durable tool call must resume the journaled
	// task and never POST again.
	if _, err := provider.GenerateVideo(ctx, VideoRequest{Prompt: "x"}); err != nil {
		t.Fatal(err)
	}
	if submits, polls, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want 1 (replay must not submit again); polls = %d", submits, polls)
	}
}

func TestTaskJobImageReplayResumesWithoutResubmitting(t *testing.T) {
	fixture := newTaskJobServer(t)
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   3 * time.Second,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-image-replay", "call-image-replay")
	for attempt := 0; attempt < 2; attempt++ {
		batch, err := provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if len(batch.Assets) != 1 || strings.TrimSpace(batch.Assets[0].URL) == "" {
			t.Fatalf("attempt %d batch = %+v", attempt, batch)
		}
	}
	// The runner replay must resume the journaled task, not buy another one.
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want exactly one across replay", submits)
	}
}

// journalWithPutSignal wraps the production journal so a concurrent replay
// test can wake waiters when the winner commits the task id. Reserve observes
// that commit only through its sleep seam; a no-op sleep turns ReservePoll
// into a busy loop that re-reads the journal thousands of times.
type journalWithPutSignal struct {
	*LayerFSVideoJobJournal
	afterPut func()
}

func (j *journalWithPutSignal) Put(ctx context.Context, key string, record VideoJobRecord) error {
	err := j.LayerFSVideoJobJournal.Put(ctx, key, record)
	if err == nil && j.afterPut != nil {
		j.afterPut()
	}
	return err
}

func TestTaskJobImageConcurrentReplaySubmitsOnce(t *testing.T) {
	fixture := newTaskJobServer(t)
	var putOnce sync.Once
	putCommitted := make(chan struct{})
	journal := &journalWithPutSignal{
		LayerFSVideoJobJournal: &LayerFSVideoJobJournal{
			Dir:         t.TempDir(),
			ReservePoll: 5 * time.Millisecond,
		},
		afterPut: func() { putOnce.Do(func() { close(putCommitted) }) },
	}
	var blockingWaits atomic.Int64
	// The test asserts that exactly one submit happens, not how long a waiter
	// slept. Block on the winner's Put instead of returning from sleep
	// immediately: the old no-op seam made every waiter spin through the
	// journal's open/read/lease probes until the winner's fsync landed, which
	// is cheap on macOS but burned the whole 30s budget on Windows CI.
	journal.sleep = func(ctx context.Context, _ time.Duration) error {
		select {
		case <-putCommitted:
			return nil
		default:
		}
		blockingWaits.Add(1)
		select {
		case <-putCommitted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   30 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-image-concurrent", "call-image-concurrent")
	const callers = 6
	start := make(chan struct{})
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for index := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[index] = provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
		}()
	}
	close(start)
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", index, err)
		}
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want exactly one across concurrent replays", submits)
	}
	// A waiter should block for the winner's Put, not spin on the journal.
	// The old no-op sleep performed hundreds to thousands of filesystem poll
	// iterations here; keep a generous bound so a transient Windows sharing
	// violation cannot flake, while a return to busy-polling still fails on
	// any platform.
	if waits := blockingWaits.Load(); waits > 100 {
		t.Fatalf("journal waiters polled %d times, want a blocking wait for the winner's Put", waits)
	}
}

func TestTaskJobImageConcurrentReplaySlowSubmitResumes(t *testing.T) {
	fixture := newTaskJobServer(t)
	submitStarted := make(chan struct{})
	releaseSubmit := make(chan struct{})
	var submitOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSubmit) }) }
	t.Cleanup(release)
	fixture.submit = func(w http.ResponseWriter, _ *http.Request) {
		submitOnce.Do(func() { close(submitStarted) })
		<-releaseSubmit
		_, _ = io.WriteString(w, `{"code":200,"data":[{"status":"submitted","task_id":"task_fake_1"}]}`)
	}
	// The assertion is "a replay whose own ReserveWait (50ms) is shorter than the
	// blocked submit keeps waiting while the winner's lease is live, and then
	// resumes with the same task id". Neither half may be expressed in elapsed
	// time: on Windows a sleep only guarantees "at least" the requested duration,
	// and the waiter's own deadlines are read from the journal clock, so the old
	// time.Sleep(150ms) "three times longer" bet was decided by scheduling and
	// file I/O. Two seams replace it:
	//
	//   - the journal clock is advanced past the waiter's 50ms budget explicitly,
	//     so the post-deadline lease branch is reached deterministically;
	//   - once past its budget the waiter parks until the winner's journal.Put has
	//     committed, so it holds no handle on the record file while Put renames
	//     over it. On Windows a reader of the rename destination makes
	//     MoveFileEx fail with a sharing violation, which is exactly the
	//     "journal could not be written" failure this test used to produce under
	//     load (#270).
	const reserveWait = 50 * time.Millisecond
	base := time.Now()
	var fakeNanos atomic.Int64
	fakeNanos.Store(base.UnixNano())
	journal := &journalWithPutSignal{
		LayerFSVideoJobJournal: &LayerFSVideoJobJournal{
			Dir:         t.TempDir(),
			ReserveWait: reserveWait,
			ReservePoll: time.Millisecond,
		},
	}
	var putOnce sync.Once
	putCommitted := make(chan struct{})
	journal.afterPut = func() { putOnce.Do(func() { close(putCommitted) }) }
	journal.now = func() time.Time { return time.Unix(0, fakeNanos.Load()) }
	clockAdvanced := make(chan struct{})
	parked := make(chan struct{})
	var advanceOnce, parkedOnce sync.Once
	var postDeadlineSleeps atomic.Int64
	journal.sleep = func(ctx context.Context, poll time.Duration) error {
		advanced := false
		advanceOnce.Do(func() {
			advanced = true
			// Cross the waiter's deadline; the winner's lease (published at
			// reserve time for the whole submit budget) stays live.
			fakeNanos.Add(int64(reserveWait + time.Millisecond))
			close(clockAdvanced)
		})
		if advanced {
			// The pre-deadline poll of the first iteration. Return so the loop
			// re-evaluates now >= deadline on its next pass, where only a live
			// lease can keep it waiting. Every later sleep is that branch: a
			// removed lease makes Reserve fail closed instead of reaching it.
			return nil
		}
		// Post-deadline poll with a live winner lease: this wait must block on
		// the winner's Put rather than spin on the journal files.
		postDeadlineSleeps.Add(1)
		parkedOnce.Do(func() { close(parked) })
		select {
		case <-putCommitted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   30 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-image-slow-submit", "call-image-slow-submit")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[0] = provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
	}()
	waitForTaskSignal(t, submitStarted, "winner submit")
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[1] = provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
	}()
	// The waiter has now read the journal, crossed its own 50ms budget and
	// entered the lease-covered wait; it is off the journal files.
	waitForTaskSignal(t, clockAdvanced, "replay waiter past its reserve budget")
	waitForTaskSignal(t, parked, "replay waiter parked on the winner Put")
	release()
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", index, err)
		}
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want exactly one", submits)
	}
	// A waiter past its budget must block for the winner's Put rather than poll
	// the journal: exactly one entry into the post-deadline wait, and it ended
	// because the winner committed the task id (which is also how the waiter
	// resumed). More than one entry means the seam returned without waiting and
	// the waiter read the record while the winner renamed over it — the Windows
	// sharing violation in #270, and on macOS a busy-poll instead of a block.
	// "blocked" is a fact about the wait, not about how long the platform's
	// sleeps last.
	if waits := postDeadlineSleeps.Load(); waits != 1 {
		t.Fatalf("journal waiter entered the lease-covered wait %d times, want exactly one blocking wait for the winner's Put", waits)
	}
}

func TestTaskJobImageConcurrentReplayUsesProductionDefaultWait(t *testing.T) {
	fixture := newTaskJobServer(t)
	// ReserveWait stays zero: this is the production default (the caller's job
	// deadline), not the old fixed 5s. The winner is held between Reserve and
	// Submit, i.e. after the reservation published a live lease; the waiter must
	// stay waiting instead of failing closed, and must hold no handle on the
	// record file while the winner's Put renames over it (the Windows sharing
	// violation in #339/#342).
	//
	// The old test held the submit with time.Sleep(5500ms) to cross the old 5s
	// default. That bet on wall-clock scheduling and left the waiter polling the
	// record file during Put. Two deterministic seams replace it: the journal
	// clock crosses the old default explicitly, and the waiter parks until Put
	// committed.
	const oldDefault = 5 * time.Second
	base := time.Now()
	var fakeNanos atomic.Int64
	fakeNanos.Store(base.UnixNano())
	reserveReturned := make(chan struct{})
	releaseSubmit := make(chan struct{})
	var reserveOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSubmit) }) }
	t.Cleanup(release)
	journal := &journalWithReserveGate{
		LayerFSVideoJobJournal: &LayerFSVideoJobJournal{
			Dir:         t.TempDir(),
			ReservePoll: time.Millisecond,
		},
		afterReserve: func() {
			reserveOnce.Do(func() { close(reserveReturned) })
			<-releaseSubmit
		},
	}
	journal.now = func() time.Time { return time.Unix(0, fakeNanos.Load()) }
	journal.pollDuringPut = make(chan struct{}, 1)
	journal.beforePut = func() {
		select {
		case <-journal.pollDuringPut:
		case <-time.After(100 * time.Millisecond):
		}
	}
	putCommitted := make(chan struct{})
	var putOnce sync.Once
	journal.afterPut = func() { putOnce.Do(func() { close(putCommitted) }) }
	pastOldDefault := make(chan struct{})
	parked := make(chan struct{})
	var advanceOnce, parkedOnce sync.Once
	var blockingWaits atomic.Int64
	journal.sleep = func(ctx context.Context, poll time.Duration) error {
		if journal.putInFlight.Load() {
			journal.pollWaitsDuringPut.Add(1)
			select {
			case journal.pollDuringPut <- struct{}{}:
			default:
			}
		}
		advanced := false
		advanceOnce.Do(func() {
			advanced = true
			// Cross the old fixed 5s default on the journal clock; the job
			// context deadline (the production default) stays far away and the
			// winner's reserve-time lease stays live for the whole submit budget.
			fakeNanos.Add(int64(oldDefault + 500*time.Millisecond))
			close(pastOldDefault)
		})
		if advanced {
			// The pre-deadline poll of the first iteration. Return so the loop
			// re-reads the record, then parks off the file for the winner's Put.
			return nil
		}
		blockingWaits.Add(1)
		parkedOnce.Do(func() { close(parked) })
		select {
		case <-putCommitted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   30 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-image-default-wait", "call-image-default-wait")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[0] = provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
	}()
	waitForTaskSignal(t, reserveReturned, "winner reservation")
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[1] = provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
	}()
	// The waiter has read the reservation, crossed the old 5s default on the
	// journal clock and parked in the wait that ends on the winner's Put.
	waitForTaskSignal(t, pastOldDefault, "replay waiter past the old 5s default")
	waitForTaskSignal(t, parked, "replay waiter parked on the winner Put")
	if elapsed := time.Unix(0, fakeNanos.Load()).Sub(base); elapsed <= oldDefault {
		t.Fatalf("journal clock advanced %s, want past the old %s default", elapsed, oldDefault)
	}
	release()
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", index, err)
		}
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want exactly one", submits)
	}
	// One blocking wait, ended by the winner's commit. More than one entry means
	// the seam returned without the commit and the waiter re-read the record
	// while Put renamed over it: the Windows sharing violation in #339 (and a
	// busy-poll on macOS).
	if waits := blockingWaits.Load(); waits != 1 {
		t.Fatalf("journal waiter waited %d times, want exactly one blocking wait for the winner's Put", waits)
	}
	if reads := journal.pollWaitsDuringPut.Load(); reads != 0 {
		t.Fatalf("journal waiter polled %d times inside the Put window, want it parked off the record file", reads)
	}
}

func TestTaskJobImageReplayBudgetWithoutLeaseFailsClosed(t *testing.T) {
	fixture := newTaskJobServer(t)
	journal := &LayerFSVideoJobJournal{
		Dir:         t.TempDir(),
		ReserveWait: 20 * time.Millisecond,
		ReservePoll: time.Millisecond,
	}
	key, err := videoJobJournalKey("session-no-lease", "call-no-lease")
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := taskJobFingerprint(fixture.server.URL, "muse-image-ext", defaultTaskJobSubmitPath)
	if _, claimed, err := journal.Reserve(context.Background(), key, fingerprint); err != nil || !claimed {
		t.Fatalf("seed reservation: claimed=%v err=%v", claimed, err)
	}
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   5 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	_, err = provider.GenerateImage(taskJobContext(t, "session-no-lease", "call-no-lease"), ImageRequest{Prompt: "x"})
	elapsed := time.Since(started)
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindConfig || !strings.Contains(typed.Message, "unknown outcome") {
		t.Fatalf("error = %+v, want the short-budget unknown-outcome refusal", typed)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("short budget was not honored: waited %s", elapsed)
	}
	if submits, _, _ := fixture.snapshot(); submits != 0 {
		t.Fatalf("submits = %d, want 0 (a waiter must never create a second task)", submits)
	}
}

func TestTaskJobJournalDefaultWaitFollowsContextDeadline(t *testing.T) {
	base := time.Now()
	var fakeNanos atomic.Int64
	fakeNanos.Store(base.UnixNano())
	journal := &LayerFSVideoJobJournal{Dir: t.TempDir(), ReservePoll: time.Millisecond}
	journal.now = func() time.Time { return time.Unix(0, fakeNanos.Load()) }
	journal.sleep = func(context.Context, time.Duration) error {
		fakeNanos.Add(int64(time.Second))
		return nil
	}
	key, err := videoJobJournalKey("session-default-budget", "call-default-budget")
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := taskJobFingerprint("https://provider.example/v1", "model", defaultTaskJobSubmitPath)
	if _, claimed, err := journal.Reserve(context.Background(), key, fingerprint); err != nil || !claimed {
		t.Fatalf("seed reservation: claimed=%v err=%v", claimed, err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), base.Add(10*time.Second))
	defer cancel()
	_, claimed, err := journal.Reserve(ctx, key, fingerprint)
	if err == nil || claimed {
		t.Fatalf("claimed=%v err=%v, want a budget expiry", claimed, err)
	}
	elapsed := time.Unix(0, fakeNanos.Load()).Sub(base)
	if elapsed < 10*time.Second {
		t.Fatalf("default wait ended after %s, want the 10s context deadline rather than the old 5s default", elapsed)
	}
	if elapsed > 15*time.Second {
		t.Fatalf("default wait ended after %s, want the context deadline", elapsed)
	}
}

// journalWithReserveGate wraps the production journal and pauses the winner
// after Reserve returns, i.e. after the reservation is durable but before
// BeginSubmit is called. This is the Windows CI window: slow file.Sync and
// directory fsync can delay the lease beyond a waiter's budget.
type journalWithReserveGate struct {
	*LayerFSVideoJobJournal
	afterReserve func()
	// afterPut, when set, runs after the winner commits the task id, so a
	// concurrent replay test can hold its waiter off the record file until the
	// rename is durable (the Windows sharing-violation window).
	afterPut func()
	// beforePut, when set, runs after the Put window opens and before the record
	// rename: a deliberate slow-fsync window that widens the exact interval in
	// which a busy-polling waiter would read the destination while the winner
	// replaces it. pollWaitsDuringPut counts waiter polls that returned inside
	// that window; a parked waiter must leave it at zero.
	beforePut          func()
	putInFlight        atomic.Bool
	pollWaitsDuringPut atomic.Int64
	// pollDuringPut, when set, receives one signal for every waiter poll that
	// returns inside the Put window, so a slow-rename simulation can end as soon
	// as the violation is proven instead of always paying its full bound.
	pollDuringPut chan struct{}
}

func (j *journalWithReserveGate) Reserve(ctx context.Context, key, fingerprint string) (VideoJobRecord, bool, error) {
	record, claimed, err := j.LayerFSVideoJobJournal.Reserve(ctx, key, fingerprint)
	if claimed && err == nil && j.afterReserve != nil {
		j.afterReserve()
	}
	return record, claimed, err
}

func (j *journalWithReserveGate) Put(ctx context.Context, key string, record VideoJobRecord) error {
	j.putInFlight.Store(true)
	if j.beforePut != nil {
		j.beforePut()
	}
	err := j.LayerFSVideoJobJournal.Put(ctx, key, record)
	j.putInFlight.Store(false)
	if err == nil && j.afterPut != nil {
		j.afterPut()
	}
	return err
}

func TestTaskJobImageReplayWaitsWhenReservationPrecedesSubmit(t *testing.T) {
	fixture := newTaskJobServer(t)
	reserveReturned := make(chan struct{})
	releaseSubmit := make(chan struct{})
	var reserveOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSubmit) }) }
	t.Cleanup(release)

	// The winner is paused between Reserve and BeginSubmit; the reservation
	// itself already published a lease. The old time.Sleep(150ms) tried to keep
	// the waiter inside Reserve until then, but on a slow Windows runner the
	// waiter could still be polling the record file when the winner's Put
	// renamed over it, making MoveFileEx fail with a sharing violation
	// ("journal could not be written", #339). Two deterministic seams replace
	// the sleep:
	//
	//   - the journal clock is advanced past the waiter's 50ms budget
	//     explicitly, so the post-deadline lease branch is reached without
	//     betting on wall-clock scheduling;
	//   - the waiter parks until the winner's journal.Put has committed, so it
	//     holds no handle on the record file while Put renames over it.
	const reserveWait = 50 * time.Millisecond
	base := time.Now()
	var fakeNanos atomic.Int64
	fakeNanos.Store(base.UnixNano())
	journal := &journalWithReserveGate{
		LayerFSVideoJobJournal: &LayerFSVideoJobJournal{
			Dir:         t.TempDir(),
			ReserveWait: reserveWait,
			ReservePoll: time.Millisecond,
		},
		afterReserve: func() {
			reserveOnce.Do(func() { close(reserveReturned) })
			<-releaseSubmit
		},
	}
	journal.now = func() time.Time { return time.Unix(0, fakeNanos.Load()) }
	journal.pollDuringPut = make(chan struct{}, 1)
	journal.beforePut = func() {
		select {
		case <-journal.pollDuringPut:
		case <-time.After(100 * time.Millisecond):
		}
	}
	putCommitted := make(chan struct{})
	var putOnce sync.Once
	journal.afterPut = func() { putOnce.Do(func() { close(putCommitted) }) }
	clockAdvanced := make(chan struct{})
	parked := make(chan struct{})
	var advanceOnce, parkedOnce sync.Once
	var postDeadlineSleeps atomic.Int64
	journal.sleep = func(ctx context.Context, poll time.Duration) error {
		if journal.putInFlight.Load() {
			journal.pollWaitsDuringPut.Add(1)
			select {
			case journal.pollDuringPut <- struct{}{}:
			default:
			}
		}
		advanced := false
		advanceOnce.Do(func() {
			advanced = true
			// Cross the waiter's deadline; the winner's lease (published at
			// reserve time for the whole submit budget) stays live.
			fakeNanos.Add(int64(reserveWait + time.Millisecond))
			close(clockAdvanced)
		})
		if advanced {
			// The pre-deadline poll of the first iteration. Return so the loop
			// re-evaluates now >= deadline on its next pass, where only a live
			// lease can keep it waiting.
			return nil
		}
		// Post-deadline poll with a live winner lease: this wait must block on
		// the winner's Put rather than re-read (and race the rename of) the
		// record file.
		postDeadlineSleeps.Add(1)
		parkedOnce.Do(func() { close(parked) })
		select {
		case <-putCommitted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   30 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-reserve-gate", "call-reserve-gate")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[0] = provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
	}()
	waitForTaskSignal(t, reserveReturned, "winner reservation")
	// The winner is between Reserve and BeginSubmit. The reservation itself
	// already published the lease, so this waiter must not fail closed.
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[1] = provider.GenerateImage(ctx, ImageRequest{Prompt: "x"})
	}()
	// The waiter has read the reservation, crossed its own 50ms budget and
	// parked in the lease-covered wait; it is off the journal files.
	waitForTaskSignal(t, clockAdvanced, "replay waiter past its reserve budget")
	waitForTaskSignal(t, parked, "replay waiter parked on the winner Put")
	release()
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", index, err)
		}
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits = %d, want exactly one", submits)
	}
	// A waiter past its budget must block for the winner's Put exactly once.
	// More than one entry means the seam returned without the commit and the
	// waiter re-read the record while Put renamed over it: the Windows sharing
	// violation in #339 (and a busy-poll on macOS).
	if waits := postDeadlineSleeps.Load(); waits != 1 {
		t.Fatalf("journal waiter entered the lease-covered wait %d times, want exactly one blocking wait for the winner's Put", waits)
	}
}

func TestTaskJobJournalUnreadableLeaseKeepsWaiting(t *testing.T) {
	journal := &LayerFSVideoJobJournal{Dir: t.TempDir(), ReservePoll: time.Millisecond}
	key, err := videoJobJournalKey("session-unreadable-lease", "call-unreadable-lease")
	if err != nil {
		t.Fatal(err)
	}
	// A lease path that exists but cannot be read (a directory, or a Windows
	// sharing violation during the atomic rename) is not proof that the winner
	// is gone; the state must stay "active" so a waiter keeps waiting.
	leasePath, err := journal.submitPath(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(leasePath, 0o700); err != nil {
		t.Fatal(err)
	}
	if state := journal.readSubmitLease(key); state != leaseActive {
		t.Fatalf("state = %v, want leaseActive for an unreadable lease", state)
	}
	// Only a definitively absent file is "missing".
	if err := os.Remove(leasePath); err != nil {
		t.Fatal(err)
	}
	if state := journal.readSubmitLease(key); state != leaseMissing {
		t.Fatalf("state = %v, want leaseMissing after removal", state)
	}
}

func TestTaskJobImageRequiresJournalAndCallIdentity(t *testing.T) {
	fixture := newTaskJobServer(t)
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateImage(taskJobContext(t, "session-image-no-journal", "call-image-no-journal"), ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindConfig || !strings.Contains(typed.Message, "journal") {
		t.Fatalf("error = %+v, want a journal config failure", typed)
	}

	provider = newTaskImageProvider(t, fixture.server.URL, nil)
	_, err = provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
	typed = decodeTaskFailure(t, err)
	if typed.Kind != KindConfig || !strings.Contains(typed.Message, "tool call id") {
		t.Fatalf("error = %+v, want a call-id config failure", typed)
	}
	_, err = provider.GenerateImage(WithToolCallID(context.Background(), "call-only"), ImageRequest{Prompt: "x"})
	typed = decodeTaskFailure(t, err)
	if typed.Kind != KindConfig || !strings.Contains(typed.Message, "session") {
		t.Fatalf("error = %+v, want a session config failure", typed)
	}
	if submits, _, _ := fixture.snapshot(); submits != 0 {
		t.Fatalf("submits = %d, want 0", submits)
	}
}

func TestTaskJobFailureSecretsAreSanitized(t *testing.T) {
	const secret = "sk-task-super-secret"
	for _, status := range []string{"failed", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			fixture := newTaskJobServer(t)
			fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
				_, _ = fmt.Fprintf(w, `{"code":200,"data":{"id":"task_fake_1","status":%q,"error":{"code":%q,"message":%q}}}`,
					status, secret+"-code", "provider echoed "+secret)
			}
			provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
				BaseURL:      fixture.server.URL,
				APIKey:       secret,
				Model:        "muse-image-ext",
				PollInterval: time.Millisecond,
				JobTimeout:   3 * time.Second,
				Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = provider.GenerateImage(taskJobContext(t, "session-secret-"+status, "call-secret-"+status), ImageRequest{Prompt: "x"})
			typed := decodeTaskFailure(t, err)
			wantKind := KindUpstream
			if status == "cancelled" {
				wantKind = KindCancelled
			}
			if typed.Kind != wantKind || typed.Retryable {
				t.Fatalf("error = %+v, want kind %s and non-retryable", typed, wantKind)
			}
			if strings.Contains(typed.Message, secret) || strings.Contains(typed.Error(), secret) {
				t.Fatalf("provider credential leaked in %q", typed.Message)
			}
			if !strings.Contains(typed.Message, "[redacted]") || !strings.Contains(typed.Message, "provider echoed") {
				t.Fatalf("message = %q, want a redacted code and the provider detail", typed.Message)
			}
		})
	}
}

func TestTaskJobSubmitEnvelopeSecretsAreSanitized(t *testing.T) {
	const secret = "sk-submit-super-secret"
	cases := []struct {
		name string
		body string
	}{
		{
			name: "top-level error",
			body: fmt.Sprintf(`{"code":401,"error":{"code":%q,"message":%q}}`, secret+"-code", "submit rejected "+secret),
		},
		{
			name: "nested data.error",
			body: fmt.Sprintf(`{"code":401,"data":{"error":{"code":%q,"message":%q}}}`, secret+"-code", "submit rejected "+secret),
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fixture := newTaskJobServer(t)
			fixture.submit = func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, test.body)
			}
			provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
				BaseURL:      fixture.server.URL,
				APIKey:       secret,
				Model:        "muse-image-ext",
				PollInterval: time.Millisecond,
				JobTimeout:   3 * time.Second,
				Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = provider.GenerateImage(taskJobContext(t, "session-submit-secret", "call-submit-secret"), ImageRequest{Prompt: "x"})
			typed := decodeTaskFailure(t, err)
			if strings.Contains(typed.Message, secret) || strings.Contains(typed.Error(), secret) {
				t.Fatalf("provider credential leaked in %q", typed.Message)
			}
			if !strings.Contains(typed.Message, "[redacted]") || !strings.Contains(typed.Message, "submit rejected") {
				t.Fatalf("message = %q, want the redacted submit envelope", typed.Message)
			}
			if submits, _, _ := fixture.snapshot(); submits != 1 {
				t.Fatalf("submits = %d, want exactly one", submits)
			}
		})
	}
}

func TestTaskJobVideoValidationDoesNotReserveJournal(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed",`+
			`"result":{"videos":[{"url":["`+fixture.server.URL+`/result.mp4"]}]}}}`)
	}
	journalDir := filepath.Join(t.TempDir(), "video-jobs")
	provider, err := NewTaskJobVideoProvider(TaskJobVideoConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "kling-v2-6",
		PollInterval: time.Millisecond,
		JobTimeout:   3 * time.Second,
		Journal:      &LayerFSVideoJobJournal{Dir: journalDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-validation-order", "call-validation-order")
	tooMany := make([]string, 0, MaxReferenceImages+1)
	for index := 0; index <= MaxReferenceImages; index++ {
		tooMany = append(tooMany, fmt.Sprintf("https://assets.example/ref-%d.png", index))
	}
	_, err = provider.GenerateVideo(ctx, VideoRequest{Prompt: "x", ReferenceImageURLs: tooMany})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindRequest {
		t.Fatalf("error = %+v, want an input validation failure", typed)
	}
	entries, readErr := os.ReadDir(journalDir)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid input left %d journal records; validation must precede reserve", len(entries))
	}
	if submits, _, _ := fixture.snapshot(); submits != 0 {
		t.Fatalf("submits = %d, want 0", submits)
	}

	// The same durable identity must remain usable after the corrected call.
	if _, err := provider.GenerateVideo(ctx, VideoRequest{Prompt: "x"}); err != nil {
		t.Fatalf("corrected input was poisoned by the rejected one: %v", err)
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits after corrected input = %d, want 1", submits)
	}
}

func TestTaskJobImageValidationDoesNotReserveJournal(t *testing.T) {
	fixture := newTaskJobServer(t)
	journalDir := filepath.Join(t.TempDir(), "image-jobs")
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   3 * time.Second,
		Journal:      &LayerFSVideoJobJournal{Dir: journalDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := taskJobContext(t, "session-image-validation", "call-image-validation")
	tooMany := make([]string, 0, MaxReferenceImages+1)
	for index := 0; index <= MaxReferenceImages; index++ {
		tooMany = append(tooMany, fmt.Sprintf("https://assets.example/ref-%d.png", index))
	}
	_, err = provider.GenerateImage(ctx, ImageRequest{Prompt: "x", ReferenceImageURLs: tooMany})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindRequest {
		t.Fatalf("error = %+v, want an input validation failure", typed)
	}
	entries, readErr := os.ReadDir(journalDir)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid input left %d journal records; validation must precede reserve", len(entries))
	}
	if submits, _, _ := fixture.snapshot(); submits != 0 {
		t.Fatalf("submits = %d, want 0", submits)
	}
	if _, err := provider.GenerateImage(ctx, ImageRequest{Prompt: "x"}); err != nil {
		t.Fatalf("corrected input was poisoned by the rejected one: %v", err)
	}
	if submits, _, _ := fixture.snapshot(); submits != 1 {
		t.Fatalf("submits after corrected input = %d, want 1", submits)
	}
}

func TestTaskJobResultStreamsToLayerFSWithoutWholeFileBuffer(t *testing.T) {
	const size = 32 << 20
	payload := bytes.Repeat([]byte("abcdefgh"), size/len("abcdefgh"))
	fixture := newTaskJobServer(t)
	fixture.assetBytes = payload
	fixture.assetMime = "video/mp4"
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed",`+
			`"result":{"videos":[{"url":["`+fixture.server.URL+`/result.mp4"]}]}}}`)
	}
	provider := newTaskVideoProvider(t, fixture.server.URL, nil)
	store := openTestLayerFS(t)
	adapter := &VideoAdapter{
		Provider:      provider,
		Store:         &LayerFSStore{Store: store},
		Fetcher:       NewHTTPFetcherWithOptions(HTTPFetcherOptions{MaxBytes: DefaultAssetBytes, AllowPrivateHosts: true}),
		MaxAssetBytes: DefaultAssetBytes,
	}
	ctx := taskJobContext(t, "session-stream-video", "call-stream-video")
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	result, err := adapter.Generate(ctx, "session-stream-video", VideoRequest{Prompt: "x"})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Videos) != 1 || result.Videos[0].Size != int64(size) {
		t.Fatalf("videos = %+v, want one %d-byte artifact", result.Videos, size)
	}
	if result.Videos[0].Mime != "video/mp4" {
		t.Fatalf("mime = %q, want the response content type", result.Videos[0].Mime)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	// A whole-file ReadAll (and the old []byte-to-PutBytes copy) allocates at
	// least one full extra copy. The streaming path must stay far below that.
	if allocated > uint64(size)/2 {
		t.Fatalf("streaming download allocated %d bytes for a %d-byte asset (whole-file buffering regression)", allocated, size)
	}
}

func TestTaskJobImageEmptyResultIsRejected(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.assetBytes = nil
	fixture.assetMime = "image/png"
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	store := openTestLayerFS(t)
	adapter := &ImageAdapter{
		Provider:      provider,
		Store:         &LayerFSStore{Store: store},
		Fetcher:       NewHTTPFetcherWithOptions(HTTPFetcherOptions{MaxBytes: DefaultAssetBytes, AllowPrivateHosts: true}),
		MaxAssetBytes: DefaultAssetBytes,
	}
	_, err := adapter.Generate(taskJobContext(t, "session-empty-image", "call-empty-image"), "session-empty-image", ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindRequest || !strings.Contains(typed.Message, "artifact bytes are empty") {
		t.Fatalf("error = %+v, want the empty-bytes refusal", typed)
	}
	if _, _, downloads := fixture.snapshot(); downloads != 1 {
		t.Fatalf("downloads = %d, want the result URL fetched once", downloads)
	}
}

func TestTaskJobReferenceEncodingDoesNotBufferWholeBlob(t *testing.T) {
	store := openTestLayerFS(t)
	const size = 4 << 20
	blob := bytes.Repeat([]byte{0x5a}, size)
	hash, _, err := store.PutBytes(blob)
	if err != nil {
		t.Fatal(err)
	}
	input := MediaInput{Blob: &BlobReference{Hash: hash, Mime: "image/png", Size: size}}
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(io.Discard, reader)
		done <- copyErr
	}()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	writeErr := writeTaskJobImageRequest(writer,
		taskJobImageRequest{Model: "muse-image-ext", Prompt: "reference"}, []MediaInput{input}, store)
	_ = writer.Close()
	copyErr := <-done
	runtime.ReadMemStats(&after)
	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	// The old shape (io.ReadAll + base64.StdEncoding.EncodeToString) keeps the
	// blob and a ~5.6MiB base64 string alive at once. The streaming writer must
	// stay below one blob copy.
	if allocated > 6<<20 {
		t.Fatalf("reference encoding allocated %d bytes for a %d-byte blob (whole-buffer regression)", allocated, size)
	}
}

func TestTaskJobVideoRequiresJournalAndCallIdentity(t *testing.T) {
	fixture := newTaskJobServer(t)
	provider, err := NewTaskJobVideoProvider(TaskJobVideoConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "kling-v2-6",
		PollInterval: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	// No journal (no store, no explicit journal): with a valid identity this
	// must fail on the journal, before any submit.
	_, err = provider.GenerateVideo(taskJobContext(t, "session-no-journal", "call-no-journal"), VideoRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindConfig || !strings.Contains(typed.Message, "journal") {
		t.Fatalf("error = %+v, want a journal config failure", typed)
	}

	provider = newTaskVideoProvider(t, fixture.server.URL, nil)
	// The journal exists, so a missing tool call id is now the failing guard.
	_, err = provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "x"})
	typed = decodeTaskFailure(t, err)
	if typed.Kind != KindConfig || !strings.Contains(typed.Message, "tool call id") {
		t.Fatalf("error = %+v, want a call-id config failure", typed)
	}
	// A call id without a run-scope session is also refused.
	_, err = provider.GenerateVideo(WithToolCallID(context.Background(), "call-only"), VideoRequest{Prompt: "x"})
	typed = decodeTaskFailure(t, err)
	if typed.Kind != KindConfig || !strings.Contains(typed.Message, "session") {
		t.Fatalf("error = %+v, want a session config failure", typed)
	}
	if submits, _, _ := fixture.snapshot(); submits != 0 {
		t.Fatalf("submits = %d, want 0", submits)
	}
}

func TestTaskJobVideoFailureIsTerminalAndKeepsTheTaskID(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_video_1","status":"failed","error":{"code":"moderation","message":"the clip was rejected"}}}`)
	}
	provider := newTaskVideoProvider(t, fixture.server.URL, nil)
	_, err := provider.GenerateVideo(taskJobContext(t, "session-video-failed", "call-video-failed"), VideoRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindUpstream || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable upstream failure", typed)
	}
	if !strings.Contains(typed.Message, "the clip was rejected") {
		t.Fatalf("message = %q", typed.Message)
	}
	// The submit-confirmed task id is the authoritative handle; the status
	// document's own id is informational.
	if typed.TaskID != "task_fake_1" {
		t.Fatalf("task id = %q, want the submitted task id", typed.TaskID)
	}
}

// A completed task whose single result item carries an empty url array is the
// other half of "completed without a result": the result list is non-empty, so
// the len(items)==0 branch does not fire, and only the per-item URL check keeps
// the call from handing back an empty URL. The keel-message-cards review of
// #232 noted this guard had no direct test.
func TestTaskJobCompletedWithEmptyURLArrayIsAnUpstreamFailure(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed","result":{"images":[{"url":[]}]}}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	_, err := provider.GenerateImage(taskJobContext(t, "session-empty-url", "call-empty-url"), ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindUpstream || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable upstream failure", typed)
	}
	if !strings.Contains(typed.Message, "carried no URL") {
		t.Fatalf("message = %q, want the per-item URL guard", typed.Message)
	}
	if typed.TaskID != "task_fake_1" {
		t.Fatalf("task id = %q", typed.TaskID)
	}
}

func TestTaskJobCompletedWithoutResultIsAnUpstreamFailure(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed","result":{"images":[]}}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	_, err := provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
	typed := decodeTaskFailure(t, err)
	if typed.Kind != KindUpstream || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable upstream failure", typed)
	}
	if !strings.Contains(typed.Message, "without any image result") {
		t.Fatalf("message = %q", typed.Message)
	}
	if typed.TaskID != "task_fake_1" {
		t.Fatalf("task id = %q", typed.TaskID)
	}
}

func TestTaskJobSubmitEnvelopeVariants(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
		err  string
	}{
		{name: "openai-images envelope", body: `{"code":200,"data":[{"status":"submitted","task_id":"task_a"}]}`, want: "task_a"},
		{name: "flat video envelope", body: `{"status":"submitted","task_id":"task_b"}`, want: "task_b"},
		{name: "data object", body: `{"code":200,"data":{"task_id":"task_c"}}`, want: "task_c"},
		{name: "missing task id", body: `{"code":200,"data":[{"status":"submitted"}]}`, err: "without a task id"},
		{name: "upstream error", body: `{"error":{"message":"invalid API key"}}`, err: "invalid API key"},
		{name: "empty", body: ``, err: "empty submit response"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			taskID, err := parseTaskJobSubmit([]byte(test.body), FamilyImage, "task-key")
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) {
					t.Fatalf("error = %v, want %q", err, test.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if taskID != test.want {
				t.Fatalf("task id = %q, want %q", taskID, test.want)
			}
		})
	}
}

func TestTaskJobStatusDocVariants(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		family     string
		wantStatus string
		wantURL    string
		wantErr    string
	}{
		{
			name:       "image completed",
			body:       `{"code":200,"data":{"id":"task_1","status":"completed","progress":100,"result":{"images":[{"url":["https://cdn.example/a.png"]}]}}}`,
			family:     FamilyImage,
			wantStatus: "completed",
			wantURL:    "https://cdn.example/a.png",
		},
		{
			name:       "video completed",
			body:       `{"code":200,"data":{"id":"task_1","status":"completed","result":{"videos":[{"url":["https://cdn.example/a.mp4"]}]}}}`,
			family:     FamilyVideo,
			wantStatus: "completed",
			wantURL:    "https://cdn.example/a.mp4",
		},
		{
			name:       "processing",
			body:       `{"code":200,"data":{"id":"task_1","status":"processing","progress":50}}`,
			family:     FamilyImage,
			wantStatus: "processing",
		},
		{
			name:       "pending",
			body:       `{"code":200,"data":{"status":"pending"}}`,
			family:     FamilyImage,
			wantStatus: "pending",
		},
		{
			name:    "flat upstream error",
			body:    `{"error":{"message":"invalid API key (request id: x)"}}`,
			family:  FamilyImage,
			wantErr: "invalid API key",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			doc, err := parseTaskJobStatus([]byte(test.body), test.family, "task-key")
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if doc.normalizedStatus() != test.wantStatus {
				t.Fatalf("status = %q, want %q", doc.normalizedStatus(), test.wantStatus)
			}
			if test.wantURL != "" {
				assetURL, _, err := doc.resultURL(test.family)
				if err != nil || assetURL != test.wantURL {
					t.Fatalf("url = %q err = %v, want %q", assetURL, err, test.wantURL)
				}
			}
		})
	}
}

// TestTaskJobStatusBodyIsBounded pins the memory contract: a status document
// larger than the wired response limit is refused rather than buffered.
func TestTaskJobStatusBodyIsBounded(t *testing.T) {
	var oversized atomic.Bool
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		oversized.Store(true)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		// Write more than the adapter's status limit in small chunks; the wire
		// client must stop reading at its bound.
		chunk := strings.Repeat("x", 32<<10)
		for written := 0; written < 2<<20; written += len(chunk) {
			_, _ = io.WriteString(w, chunk)
		}
	}
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:          fixture.server.URL,
		APIKey:           "task-key",
		Model:            "muse-image-ext",
		PollInterval:     time.Millisecond,
		JobTimeout:       time.Second,
		MaxResponseBytes: 64 << 10,
		Journal:          &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateImage(taskJobContext(t, "session-task-image", "call-task-image"), ImageRequest{Prompt: "x"})
	if err == nil {
		t.Fatal("an oversized status document must be refused")
	}
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindUpstream {
		t.Fatalf("error = %v, want a typed upstream refusal", err)
	}
	if !strings.Contains(typed.Message, "exceeds") {
		t.Fatalf("message = %q, want the response-limit refusal", typed.Message)
	}
	if !oversized.Load() {
		t.Fatal("fixture never sent the oversized body")
	}
}
