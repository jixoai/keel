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
	"context"
	"encoding/base64"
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

	"github.com/jixoai/keel/internal/layerfs"
)

// taskJobServer is the recording task-job provider fixture.
type taskJobServer struct {
	mu       sync.Mutex
	server   *httptest.Server
	submits  int
	polls    int
	download int
	bodies   []map[string]any
	auth     []string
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
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			fixture.bodies = append(fixture.bodies, body)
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

	batch, err := provider.GenerateImage(context.Background(), ImageRequest{
		Prompt: "a red paper lantern on a windowsill",
		Size:   "1024x1024",
		N:      1,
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
	if bodies[0]["size"] != "1024x1024" || bodies[0]["n"] != float64(1) {
		t.Fatalf("size/n = %#v/%#v", bodies[0]["size"], bodies[0]["n"])
	}
	for _, value := range fixture.authHeaders() {
		if value != "Bearer task-key" {
			t.Fatalf("auth header = %q", value)
		}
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
	result, err := adapter.Generate(context.Background(), "session-task-image", ImageRequest{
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
	_, err := provider.GenerateImage(context.Background(), ImageRequest{Prompt: "blocked"})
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
	_, err := provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
	provider, err := NewTaskJobImageProvider(TaskJobImageConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "task-key",
		Model:        "muse-image-ext",
		PollInterval: time.Millisecond,
		JobTimeout:   60 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
	if polls < 2 {
		t.Fatalf("polls = %d, want the loop reached the deadline", polls)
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
			_, err := provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
	batch, err := provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
	_, err := provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
	_, err := provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
	batch, err := provider.GenerateImage(context.Background(), ImageRequest{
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
	_, err := provider.GenerateImage(context.Background(), ImageRequest{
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
	// No journal (no store, no explicit journal): fail closed before a submit.
	if _, err := provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "x"}); err == nil {
		t.Fatal("a video task without a journal must fail closed")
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

func TestTaskJobCompletedWithoutResultIsAnUpstreamFailure(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_fake_1","status":"completed","result":{"images":[]}}}`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	_, err := provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
			taskID, err := parseTaskJobSubmit([]byte(test.body), FamilyImage)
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
			doc, err := parseTaskJobStatus([]byte(test.body), test.family)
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
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateImage(context.Background(), ImageRequest{Prompt: "x"})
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
