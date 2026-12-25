package mediaadapter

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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/layerfs"
)

type videoJobServer struct {
	mu       sync.Mutex
	server   *httptest.Server
	creates  int
	polls    int
	contents int
	bodies   []map[string]any
	statuses []string
	create   func(w http.ResponseWriter, r *http.Request)
	poll     func(w http.ResponseWriter, r *http.Request, index int)
	content  func(w http.ResponseWriter, r *http.Request)
}

func newVideoJobServer(t *testing.T) *videoJobServer {
	t.Helper()
	fixture := &videoJobServer{}
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.mu.Lock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			fixture.creates++
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode create body: %v", err)
			}
			fixture.bodies = append(fixture.bodies, body)
			create := fixture.create
			fixture.mu.Unlock()
			if create != nil {
				create(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_123","object":"video","status":"queued","model":"vid-1"}`)
			return
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/videos/") && !strings.HasSuffix(r.URL.Path, "/content"):
			fixture.polls++
			index := fixture.polls - 1
			poll := fixture.poll
			fixture.mu.Unlock()
			if poll != nil {
				poll(w, r, index)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if index == 0 {
				_, _ = io.WriteString(w, `{"id":"video_123","status":"in_progress","progress":40}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"video_123","status":"completed","model":"vid-1","seconds":"5","size":"1280x720"}`)
			return
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/content"):
			fixture.contents++
			content := fixture.content
			fixture.mu.Unlock()
			if content != nil {
				content(w, r)
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("mp4-bytes"))
			return
		default:
			fixture.mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (s *videoJobServer) snapshot() (int, int, int, []map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bodies := append([]map[string]any(nil), s.bodies...)
	return s.creates, s.polls, s.contents, bodies
}

func newJobProvider(t *testing.T, serverURL string) *OpenAIVideoProvider {
	t.Helper()
	return newJobProviderWithStore(t, serverURL, nil)
}

func newJobProviderWithStore(t *testing.T, serverURL string, store *layerfs.Store) *OpenAIVideoProvider {
	t.Helper()
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL:      serverURL,
		APIKey:       "video-key",
		Model:        "vid-model",
		PollInterval: time.Millisecond,
		JobTimeout:   2 * time.Second,
		Store:        store,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func jobCallContext(t *testing.T, session, callID string) context.Context {
	t.Helper()
	return WithToolCallID(WithArtifactSession(context.Background(), session), callID)
}

func TestOpenAIVideoJobCreatesPollsAndDownloadsContent(t *testing.T) {
	fixture := newVideoJobServer(t)
	provider := newJobProvider(t, fixture.server.URL)

	batch, err := provider.GenerateVideo(jobCallContext(t, "session-create", "call-create"), VideoRequest{
		Prompt:          "a paper boat on a river",
		DurationSeconds: 5,
		Resolution:      "768p",
		ImageURL:        "data:image/png;base64,AAAA",
	})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Model != "vid-1" || len(batch.Assets) != 1 {
		t.Fatalf("batch = %+v", batch)
	}
	asset := batch.Assets[0]
	if string(asset.Data) != "mp4-bytes" || asset.Mime != "video/mp4" {
		t.Fatalf("asset = %+v", asset)
	}
	if asset.Width != 1280 || asset.Height != 720 || asset.DurationMillis != 5000 {
		t.Fatalf("asset facts = %+v", asset)
	}
	if batch.Usage.InputTokens != 0 {
		t.Fatalf("usage = %+v", batch.Usage)
	}

	creates, polls, contents, bodies := fixture.snapshot()
	if creates != 1 || polls != 2 || contents != 1 {
		t.Fatalf("requests = create %d poll %d content %d", creates, polls, contents)
	}
	if len(bodies) != 1 {
		t.Fatalf("create bodies = %+v", bodies)
	}
	body := bodies[0]
	if body["model"] != "vid-model" || body["prompt"] != "a paper boat on a river" {
		t.Fatalf("create body = %+v", body)
	}
	if body["seconds"] != "5" {
		t.Fatalf("seconds = %#v, want the string \"5\"", body["seconds"])
	}
	if body["resolution"] != "768p" {
		t.Fatalf("resolution = %#v", body["resolution"])
	}
	if _, exists := body["size"]; exists {
		t.Fatalf("create body sent size, which A6API rejects: %+v", body)
	}
	reference, _ := body["input_reference"].(map[string]any)
	if reference["image_url"] != "data:image/png;base64,AAAA" {
		t.Fatalf("input_reference = %+v", reference)
	}
}

func TestOpenAIVideoJobFailedStatusIsStableAndNotRetried(t *testing.T) {
	fixture := newVideoJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"video_123","status":"failed","error":{"code":"content_policy","message":"the prompt was blocked"}}`)
	}
	provider := newJobProvider(t, fixture.server.URL)

	_, err := provider.GenerateVideo(jobCallContext(t, "session-failed", "call-failed"), VideoRequest{Prompt: "blocked"})
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if typed.Kind != KindUpstream || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable upstream failure", typed)
	}
	if !strings.Contains(typed.Message, "content_policy") || !strings.Contains(typed.Message, "the prompt was blocked") {
		t.Fatalf("message = %q", typed.Message)
	}
	creates, polls, contents, _ := fixture.snapshot()
	if creates != 1 || polls != 1 || contents != 0 {
		t.Fatalf("requests = create %d poll %d content %d, want no retry and no content", creates, polls, contents)
	}
}

func TestOpenAIVideoJobCancelledStatusIsStable(t *testing.T) {
	fixture := newVideoJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"video_123","status":"cancelled"}`)
	}
	provider := newJobProvider(t, fixture.server.URL)

	_, err := provider.GenerateVideo(jobCallContext(t, "session-cancelled", "call-cancelled"), VideoRequest{Prompt: "cancel me"})
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if typed.Kind != KindCancelled || typed.Retryable || !strings.Contains(typed.Message, "cancelled") {
		t.Fatalf("error = %+v", typed)
	}
	creates, polls, contents, _ := fixture.snapshot()
	if creates != 1 || polls != 1 || contents != 0 {
		t.Fatalf("requests = create %d poll %d content %d", creates, polls, contents)
	}
}

func TestOpenAIVideoJobTimeoutDoesNotRetry(t *testing.T) {
	fixture := newVideoJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"video_123","status":"in_progress","progress":99}`)
	}
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL:      fixture.server.URL,
		APIKey:       "video-key",
		Model:        "vid-model",
		PollInterval: 25 * time.Millisecond,
		JobTimeout:   time.Second,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = provider.GenerateVideo(jobCallContext(t, "session-timeout", "call-timeout"), VideoRequest{Prompt: "slow"})
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if typed.Kind != KindTimeout || typed.Retryable {
		t.Fatalf("error = %+v, want a non-retryable timeout", typed)
	}
	if !strings.Contains(typed.Message, "not retried") {
		t.Fatalf("message = %q", typed.Message)
	}
	creates, polls, contents, _ := fixture.snapshot()
	if creates != 1 {
		t.Fatalf("create calls = %d, want exactly one (batch creation is not retried)", creates)
	}
	if polls < 2 {
		t.Fatalf("polls = %d, want the loop to have polled more than once", polls)
	}
	if contents != 0 {
		t.Fatalf("content calls = %d, want none", contents)
	}
}

func TestOpenAIVideoJobCreateNotFoundFallsBackToSyncWire(t *testing.T) {
	var syncCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/videos":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"no videos endpoint"}}`)
		case "/videos/generations":
			syncCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"model":"vid-legacy","data":[{"url":"`+serverURL(r)+`/asset.mp4","mime_type":"video/mp4"}],"usage":{"prompt_tokens":3}}`)
		case "/asset.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("legacy-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		Fetcher: newTestFetcher(0),
		Journal: &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(jobCallContext(t, "session-fallback", "call-fallback"), VideoRequest{Prompt: "fallback"})
	if err != nil {
		t.Fatal(err)
	}
	if syncCalls != 1 {
		t.Fatalf("sync calls = %d, want 1", syncCalls)
	}
	if batch.Model != "vid-legacy" || len(batch.Assets) != 1 {
		t.Fatalf("batch = %+v", batch)
	}
	if !strings.HasSuffix(batch.Assets[0].URL, "/asset.mp4") || batch.Assets[0].Mime != "video/mp4" {
		t.Fatalf("asset = %+v", batch.Assets[0])
	}
}

func TestOpenAIVideoJobCreateFailureIsNotRetriedOrFellBack(t *testing.T) {
	var mu sync.Mutex
	creates := 0
	var syncCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/videos":
			mu.Lock()
			creates++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"message":"upstream exploded"}}`)
		case "/videos/generations":
			syncCalls++
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{BaseURL: server.URL, APIKey: "video-key", Model: "vid-model", Journal: &LayerFSVideoJobJournal{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(jobCallContext(t, "session-create-fail", "call-create-fail"), VideoRequest{Prompt: "fail"})
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if typed.Retryable {
		t.Fatalf("a 5xx create was marked retryable: %+v", typed)
	}
	if syncCalls != 0 {
		t.Fatalf("sync fallback was called %d times; only a missing job endpoint may fall back", syncCalls)
	}
	mu.Lock()
	defer mu.Unlock()
	if creates != 1 {
		t.Fatalf("create calls = %d, want exactly 1 (a 500 must not be retried)", creates)
	}
}

func TestOpenAIVideoJobContentRedirectUsesUncredentialedFetch(t *testing.T) {
	var assetAuth string
	var redirectCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_9","status":"queued"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_9":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_9","status":"completed","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_9/content":
			redirectCalls++
			http.Redirect(w, r, "/signed/asset.mp4", http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == "/signed/asset.mp4":
			assetAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("redirected-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval: time.Millisecond,
		Fetcher:      newTestFetcher(0),
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(jobCallContext(t, "session-redirect", "call-redirect"), VideoRequest{Prompt: "redirect"})
	if err != nil {
		t.Fatal(err)
	}
	if redirectCalls != 1 || string(batch.Assets[0].Data) != "redirected-mp4" {
		t.Fatalf("redirect calls = %d batch = %+v", redirectCalls, batch)
	}
	if assetAuth != "" {
		t.Fatalf("the redirect fetch forwarded the provider credential: %q", assetAuth)
	}
}

func TestOpenAIVideoJobContentJSONURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			_, _ = io.WriteString(w, `{"id":"video_json","status":"queued"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_json":
			_, _ = io.WriteString(w, `{"id":"video_json","status":"completed"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_json/content":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"url":"`+serverURL(r)+`/asset.mp4"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/asset.mp4":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("json-url-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval: time.Millisecond, Fetcher: newTestFetcher(0),
		Journal: &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(jobCallContext(t, "session-json", "call-json"), VideoRequest{Prompt: "json"})
	if err != nil {
		t.Fatal(err)
	}
	if string(batch.Assets[0].Data) != "json-url-mp4" || batch.Assets[0].Mime != "video/mp4" {
		t.Fatalf("asset = %+v", batch.Assets[0])
	}
}

func TestOpenAIVideoJobRejectsMultipleInputReferences(t *testing.T) {
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{BaseURL: "https://video.example/v1", Model: "vid", Journal: &LayerFSVideoJobJournal{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(jobCallContext(t, "session-many", "call-many"), VideoRequest{
		Prompt:             "many",
		ImageURL:           "data:image/png;base64,AAAA",
		ReferenceImageURLs: []string{"data:image/png;base64,BBBB"},
	})
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if typed.Kind != KindRequest || !strings.Contains(typed.Message, "one input reference") {
		t.Fatalf("error = %+v", typed)
	}
}

func TestOpenAIVideoJobAdapterResolvesSha256InputAndPersistsReference(t *testing.T) {
	store := openLayerFS(t)
	image := []byte("\x89PNG\r\n\x1a\njob-input")
	hash, _, err := store.PutBytes(image)
	if err != nil {
		t.Fatal(err)
	}
	fixture := newVideoJobServer(t)
	provider := newJobProviderWithStore(t, fixture.server.URL, store)
	adapter := &VideoAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		References: &ReferenceResolver{Store: store},
	}
	result, err := adapter.Generate(jobCallContext(t, "session-job", "call-job"), "session-job", VideoRequest{
		Prompt:   "animate this",
		ImageURL: hash.Prefixed(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Videos[0].Mime != "video/mp4" || result.Usage.Videos != 1 {
		t.Fatalf("result = %+v", result)
	}
	_, _, _, bodies := fixture.snapshot()
	reference, _ := bodies[0]["input_reference"].(map[string]any)
	want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	if reference["image_url"] != want {
		t.Fatalf("input_reference = %q, want %q", reference["image_url"], want)
	}
}

func openLayerFS(t *testing.T) *layerfs.Store {
	t.Helper()
	store, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestOpenAIVideoJobUsesRequestedDurationWhenProviderOmitsIt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			_, _ = io.WriteString(w, `{"id":"video_duration","status":"queued"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_duration":
			_, _ = io.WriteString(w, `{"id":"video_duration","status":"completed","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_duration/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("duration-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval: time.Millisecond,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(jobCallContext(t, "session-duration", "call-duration"), VideoRequest{Prompt: "duration", DurationSeconds: 4})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Assets[0].DurationMillis != 4000 {
		t.Fatalf("duration = %d, want the requested 4000ms", batch.Assets[0].DurationMillis)
	}
	if batch.Assets[0].Width != 0 || batch.Assets[0].Height != 0 {
		t.Fatalf("dimensions = %dx%d, want unknown", batch.Assets[0].Width, batch.Assets[0].Height)
	}
}

func TestOpenAIVideoJobReplayResumesJournaledJobWithoutCreatingAgain(t *testing.T) {
	var mu sync.Mutex
	creates := 0
	complete := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			mu.Lock()
			creates++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_replay","status":"queued","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_replay":
			mu.Lock()
			done := complete
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if !done {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, `{"error":{"message":"transient poll failure"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"video_replay","status":"completed","model":"vid-1","seconds":"3"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_replay/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("replay-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// The first attempt must time out *after* the create was journaled. A short
	// wall-clock budget (120ms) made the create itself race the deadline on a
	// loaded Windows runner, so the POST sometimes never reached the server and
	// the journal had nothing to replay (creates == 0). The create now runs
	// under a generous real budget and the timeout is a clock fact: the journal
	// commits the job id under a seam that moves the fake clock past the job
	// deadline, so poll returns KindTimeout without waiting.
	const jobTimeout = time.Minute
	base := time.Now()
	var fakeNanos atomic.Int64
	fakeNanos.Store(base.UnixNano())
	journal := &journalWithReserveGate{
		LayerFSVideoJobJournal: &LayerFSVideoJobJournal{Dir: t.TempDir()},
		afterPut: func() {
			fakeNanos.Store(base.Add(jobTimeout + time.Second).UnixNano())
		},
	}
	first, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval: 10 * time.Millisecond,
		JobTimeout:   jobTimeout,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	first.now = func() time.Time { return time.Unix(0, fakeNanos.Load()) }
	first.sleep = func(context.Context, time.Duration) error { return nil }
	_, err = first.GenerateVideo(jobCallContext(t, "session-replay", "call-replay"), VideoRequest{Prompt: "replay", DurationSeconds: 3})
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindTimeout {
		t.Fatalf("first attempt error = %v, want a timeout after the create was journaled", err)
	}
	mu.Lock()
	if creates != 1 {
		t.Fatalf("create calls after first attempt = %d, want 1", creates)
	}
	mu.Unlock()

	mu.Lock()
	complete = true
	mu.Unlock()
	second, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval: time.Millisecond,
		JobTimeout:   2 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := second.GenerateVideo(jobCallContext(t, "session-replay", "call-replay"), VideoRequest{Prompt: "replay", DurationSeconds: 3})
	if err != nil {
		t.Fatal(err)
	}
	if string(batch.Assets[0].Data) != "replay-mp4" {
		t.Fatalf("asset = %+v", batch.Assets[0])
	}
	mu.Lock()
	defer mu.Unlock()
	if creates != 1 {
		t.Fatalf("create calls after replay = %d, want still 1 (the journal must prevent a second POST)", creates)
	}
}

func TestOpenAIVideoJobMissingJournalOrToolCallIDFailsClosed(t *testing.T) {
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		creates++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	t.Run("missing journal", func(t *testing.T) {
		provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{BaseURL: server.URL, APIKey: "video-key", Model: "vid-model"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = provider.GenerateVideo(jobCallContext(t, "session-no-journal", "call-no-journal"), VideoRequest{Prompt: "x"})
		var typed *Error
		if !asAdapterError(err, &typed) || typed.Kind != KindConfig {
			t.Fatalf("error = %v, want config", err)
		}
	})
	t.Run("missing tool call id", func(t *testing.T) {
		provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
			BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
			Journal: &LayerFSVideoJobJournal{Dir: t.TempDir()},
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx := WithArtifactSession(context.Background(), "session-no-call")
		_, err = provider.GenerateVideo(ctx, VideoRequest{Prompt: "x"})
		var typed *Error
		if !asAdapterError(err, &typed) || typed.Kind != KindConfig {
			t.Fatalf("error = %v, want config", err)
		}
	})
	t.Run("missing session", func(t *testing.T) {
		provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
			BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
			Journal: &LayerFSVideoJobJournal{Dir: t.TempDir()},
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx := WithToolCallID(context.Background(), "call-no-session")
		_, err = provider.GenerateVideo(ctx, VideoRequest{Prompt: "x"})
		var typed *Error
		if !asAdapterError(err, &typed) || typed.Kind != KindConfig {
			t.Fatalf("error = %v, want config", err)
		}
	})
	if creates != 0 {
		t.Fatalf("create calls = %d, want 0 (fail before the billable POST)", creates)
	}
}

func TestOpenAIVideoJobFailureCodeIsSanitized(t *testing.T) {
	fixture := newVideoJobServer(t)
	fixture.poll = func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"video_123","status":"failed","error":{"code":"video-key","message":"provider denied the request"}}`)
	}
	provider := newJobProvider(t, fixture.server.URL)
	_, err := provider.GenerateVideo(jobCallContext(t, "session-code", "call-code"), VideoRequest{Prompt: "blocked"})
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if strings.Contains(typed.Message, "video-key") {
		t.Fatalf("error code leaked the provider credential: %q", typed.Message)
	}
	if !strings.Contains(typed.Message, "[redacted]") || !strings.Contains(typed.Message, "provider denied the request") {
		t.Fatalf("message = %q, want a redacted code and the provider detail", typed.Message)
	}
}

func TestOpenAIVideoJobContentJSONBase64Forms(t *testing.T) {
	videoBytes := []byte("json-b64-mp4")
	encoded := base64.StdEncoding.EncodeToString(videoBytes)
	tests := []struct {
		name string
		body string
	}{
		{name: "top-level b64_json", body: fmt.Sprintf(`{"b64_json":%q}`, encoded)},
		{name: "data string", body: fmt.Sprintf(`{"data":%q}`, encoded)},
		{name: "data object", body: fmt.Sprintf(`{"data":{"b64_json":%q}}`, encoded)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			contents := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/videos":
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"id":"video_json_b64","status":"queued"}`)
				case r.Method == http.MethodGet && r.URL.Path == "/videos/video_json_b64":
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"id":"video_json_b64","status":"completed","model":"vid-1"}`)
				case r.Method == http.MethodGet && r.URL.Path == "/videos/video_json_b64/content":
					contents++
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, test.body)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
				BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
				PollInterval: time.Millisecond,
				Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir()},
			})
			if err != nil {
				t.Fatal(err)
			}
			batch, err := provider.GenerateVideo(jobCallContext(t, "session-json-b64-"+test.name, "call-json-b64-"+test.name), VideoRequest{Prompt: "json"})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(batch.Assets[0].Data, videoBytes) || batch.Assets[0].Mime != "video/mp4" {
				t.Fatalf("asset = %+v, want the decoded bytes and video/mp4", batch.Assets[0])
			}
			if contents != 1 {
				t.Fatalf("content calls = %d, want 1", contents)
			}
		})
	}
}

func TestOpenAIVideoJobStreamsLargeLayerFSInput(t *testing.T) {
	store := openLayerFS(t)
	// 8MiB is deliberately large enough to exercise the streaming path; the
	// provider must not read the image or build its base64 string in memory.
	image := make([]byte, 8<<20)
	copy(image, []byte("\x89PNG\r\n\x1a\n"))
	for index := 8; index < len(image); index++ {
		image[index] = byte(index % 251)
	}
	hash, _, err := store.PutBytes(image)
	if err != nil {
		t.Fatal(err)
	}

	var bodyErr error
	var received string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				bodyErr = err
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			reference, _ := payload["input_reference"].(map[string]any)
			received, _ = reference["image_url"].(string)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_large","status":"queued","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_large":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_large","status":"completed","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_large/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("large-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval:  time.Millisecond,
		Store:         store,
		MaxAssetBytes: 16 << 20,
		Journal:       &LayerFSVideoJobJournal{Dir: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	adapter := &VideoAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		References: &ReferenceResolver{Store: store},
	}
	_, err = adapter.Generate(jobCallContext(t, "session-large", "call-large"), "session-large", VideoRequest{
		Prompt:   "animate a large image",
		ImageURL: hash.Prefixed(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if bodyErr != nil {
		t.Fatalf("create body was not valid JSON: %v", bodyErr)
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(received, prefix) {
		t.Fatalf("image_url = %q, want a png data URL", received[:min(len(received), 32)])
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(received, prefix))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, image) {
		t.Fatalf("streamed bytes differ: got %d bytes, want %d", len(decoded), len(image))
	}
}

func TestVideoToolPassesCallIDToProvider(t *testing.T) {
	provider := &callIDRecordingProvider{}
	tool := NewVideoTool(&VideoAdapter{Provider: provider, Store: &recordingStore{}})
	ctx := WithArtifactSession(context.Background(), "session-tool")
	result, err := tool.Execute(ctx, "call-tool-1", json.RawMessage(`{"prompt":"x"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("tool failed: %+v", result)
	}
	if provider.callID != "call-tool-1" || provider.requests != 1 {
		t.Fatalf("provider got call id %q after %d requests", provider.callID, provider.requests)
	}
	result, err = tool.Execute(ctx, "", json.RawMessage(`{"prompt":"x"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("an empty tool call id must fail before the provider")
	}
	if provider.requests != 1 {
		t.Fatalf("provider requests = %d, want 1", provider.requests)
	}
}

type callIDRecordingProvider struct {
	callID   string
	requests int
}

func (p *callIDRecordingProvider) GenerateVideo(ctx context.Context, _ VideoRequest) (VideoBatch, error) {
	p.callID, _ = ToolCallIDFromContext(ctx)
	p.requests++
	return VideoBatch{Assets: []ProviderAsset{{Data: []byte("mp4"), Mime: "video/mp4"}}}, nil
}

func TestOpenAIVideoJobConcurrentReplayClaimsOnce(t *testing.T) {
	var mu sync.Mutex
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			mu.Lock()
			creates++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_concurrent","status":"queued","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_concurrent":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_concurrent","status":"completed","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_concurrent/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("concurrent-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// The winner is gated between Reserve and Submit; the reservation already
	// published a lease, so the loser must wait for the winner's Put instead of
	// re-reading the record file while it renames (the Windows sharing
	// violation in #339/#342). The old 40ms response sleep proved nothing about
	// where the loser was and left it polling the record during Put.
	const reserveWait = time.Second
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
			ReserveWait: reserveWait,
			ReservePoll: 5 * time.Millisecond,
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
			// The winner's reservation body and its lease are durable before
			// Reserve returns (the afterReserve gate runs after that). Cross the
			// waiter's 1s budget only then, so this models "the budget expired
			// while a live winner owned the create" rather than "the budget
			// expired while the winner was still writing its reservation".
			<-reserveReturned
			fakeNanos.Add(int64(reserveWait + time.Millisecond))
			close(clockAdvanced)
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
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval: time.Millisecond,
		JobTimeout:   2 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := jobCallContext(t, "session-concurrent", "call-concurrent")
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for index := 0; index < 2; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := provider.GenerateVideo(ctx, VideoRequest{Prompt: "concurrent"})
			errs <- err
		}()
	}
	close(start)
	waitForTaskSignal(t, reserveReturned, "winner reservation")
	waitForTaskSignal(t, clockAdvanced, "replay waiter past its reserve budget")
	select {
	case <-parked:
	case err := <-errs:
		t.Fatalf("journal loser returned before parking on the winner Put: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for the replay waiter to park on the winner Put")
	}
	release()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent call failed: %v", err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if creates != 1 {
		t.Fatalf("create calls = %d, want exactly 1 for two concurrent copies of one tool call", creates)
	}
	// One blocking wait, ended by the winner's commit. More than one entry means
	// the seam returned without the commit and the loser re-read the record while
	// Put renamed over it: the Windows sharing violation in #339/#342.
	if waits := blockingWaits.Load(); waits != 1 {
		t.Fatalf("journal loser waited %d times, want exactly one blocking wait for the winner's Put", waits)
	}
	if reads := journal.pollWaitsDuringPut.Load(); reads != 0 {
		t.Fatalf("journal loser polled %d times inside the Put window, want it parked off the record file", reads)
	}
}

func TestOpenAIVideoJobConcurrentReplayWaitsOutReservationWindow(t *testing.T) {
	var mu sync.Mutex
	creates := 0
	reserveReturned := make(chan struct{})
	releaseWinner := make(chan struct{})
	var reserveOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseWinner) }) }
	defer release()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			mu.Lock()
			creates++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_concurrent","status":"queued","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_concurrent":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_concurrent","status":"completed","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/video_concurrent/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("concurrent-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// The winner is gated between Reserve and BeginSubmit, i.e. the interval
	// the reservation-time lease must cover on a slow (Windows) fsync. A 40ms
	// poll budget is far shorter than that gate. The old time.Sleep(200ms)
	// tried to keep the waiter inside Reserve until the release, but it proved
	// nothing about where the waiter was: on a slow Windows runner the waiter
	// could still be polling the record file when the winner's Put renamed
	// over it, and MoveFileEx fails with a sharing violation while a reader
	// holds the destination open (#339; same class for this video twin, #342).
	// Two deterministic seams replace the sleep:
	//
	//   - the journal clock is advanced past the waiter's 40ms budget
	//     explicitly, so the post-deadline lease branch is reached without
	//     betting on wall-clock scheduling;
	//   - the waiter parks until the winner's journal.Put has committed, so it
	//     holds no handle on the record file while Put renames over it.
	const reserveWait = 40 * time.Millisecond
	base := time.Now()
	var fakeNanos atomic.Int64
	fakeNanos.Store(base.UnixNano())
	// The waiter's Reserve deadline is its entry time (the fake clock still
	// reads base; only the sleep seam advances it) plus ReserveWait. Record it
	// so the post-deadline branch is asserted by fact, not merely assumed from
	// the seam being called twice.
	deadlineNanos := base.Add(reserveWait).UnixNano()
	journal := &journalWithReserveGate{
		LayerFSVideoJobJournal: &LayerFSVideoJobJournal{
			Dir:         t.TempDir(),
			ReserveWait: reserveWait,
			ReservePoll: time.Millisecond,
		},
		afterReserve: func() {
			reserveOnce.Do(func() { close(reserveReturned) })
			<-releaseWinner
		},
	}
	journal.now = func() time.Time { return time.Unix(0, fakeNanos.Load()) }
	putCommitted := make(chan struct{})
	var putOnce sync.Once
	var puts atomic.Int64
	journal.afterPut = func() {
		puts.Add(1)
		putOnce.Do(func() { close(putCommitted) })
	}
	clockAdvanced := make(chan struct{})
	parked := make(chan struct{})
	deadlineMissed := make(chan struct{})
	var advanceOnce, parkedOnce, deadlineMissedOnce sync.Once
	var postDeadlineSleeps atomic.Int64
	var observedWaitNow atomic.Int64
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
			// lease can keep it waiting.
			return nil
		}
		// Only the post-deadline lease branch may park: the pre-deadline poll
		// path is guarded by now < deadline, so a wait that sees
		// now >= deadline proves the waiter's own budget was crossed before it
		// waited on the winner's Put.
		nowNanos := fakeNanos.Load()
		observedWaitNow.Store(nowNanos)
		if nowNanos < deadlineNanos {
			deadlineMissedOnce.Do(func() { close(deadlineMissed) })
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
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		PollInterval: time.Millisecond,
		JobTimeout:   30 * time.Second,
		Journal:      journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := jobCallContext(t, "session-slow-create", "call-slow-create")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[0] = provider.GenerateVideo(ctx, VideoRequest{Prompt: "slow"})
	}()
	waitForTaskSignal(t, reserveReturned, "winner reservation")
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errs[1] = provider.GenerateVideo(ctx, VideoRequest{Prompt: "slow"})
	}()
	// The waiter has read the reservation, crossed its own 40ms budget and
	// parked in the lease-covered wait; it is off the journal files.
	waitForTaskSignal(t, clockAdvanced, "replay waiter past its reserve budget")
	select {
	case <-parked:
	case <-deadlineMissed:
		t.Fatalf("journal waiter entered the lease-covered wait at %s, before its deadline %s; the post-deadline lease branch was not exercised",
			time.Unix(0, observedWaitNow.Load()).Format(time.RFC3339Nano), time.Unix(0, deadlineNanos).Format(time.RFC3339Nano))
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the replay waiter to park on the winner Put")
	}
	release()
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", index, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if creates != 1 {
		t.Fatalf("create calls = %d, want exactly 1", creates)
	}
	// A waiter past its budget must block for the winner's Put exactly once.
	// More than one entry means the seam returned without the commit and the
	// waiter re-read the record while Put renamed over it: the Windows sharing
	// violation in #339/#342 (and a busy-poll on macOS).
	if waits := postDeadlineSleeps.Load(); waits != 1 {
		t.Fatalf("journal waiter entered the lease-covered wait %d times, want exactly one blocking wait for the winner's Put", waits)
	}
	// The blocking wait must have observed the journal clock past the waiter's
	// deadline: a seam that parks without crossing it would exercise the
	// pre-deadline poll path and never the lease-covered branch.
	if observed := observedWaitNow.Load(); observed < deadlineNanos {
		t.Fatalf("lease-covered wait observed journal now %s, want >= the waiter deadline %s",
			time.Unix(0, observed).Format(time.RFC3339Nano), time.Unix(0, deadlineNanos).Format(time.RFC3339Nano))
	}
	// Exactly one journal commit: the replay resumed the winner's job id and
	// never re-reserved.
	if committed := puts.Load(); committed != 1 {
		t.Fatalf("journal Put commits = %d, want exactly one", committed)
	}
}

func TestOpenAIVideoJobCreatingReservationFailsClosed(t *testing.T) {
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		creates++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	journal := &LayerFSVideoJobJournal{
		Dir:         t.TempDir(),
		ReserveWait: 20 * time.Millisecond,
		ReservePoll: 5 * time.Millisecond,
	}
	key, err := videoJobJournalKey("session-creating", "call-creating")
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := videoJobFingerprint(server.URL, "vid-model")
	if _, claimed, err := journal.Reserve(context.Background(), key, fingerprint); err != nil || !claimed {
		t.Fatalf("seed reservation: claimed=%v err=%v", claimed, err)
	}
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		Journal: journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(jobCallContext(t, "session-creating", "call-creating"), VideoRequest{Prompt: "x"})
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindConfig || typed.Retryable {
		t.Fatalf("error = %v, want a non-retryable config error for an unknown create outcome", err)
	}
	if !strings.Contains(typed.Message, "unknown outcome") {
		t.Fatalf("message = %q, want the unknown-outcome explanation", typed.Message)
	}
	if creates != 0 {
		t.Fatalf("create calls = %d, want 0", creates)
	}
}

func TestOpenAIVideoJobCorruptJournalFailsClosed(t *testing.T) {
	creates, polls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			creates++
		} else {
			polls++
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	journal := &LayerFSVideoJobJournal{
		Dir:         t.TempDir(),
		ReserveWait: 20 * time.Millisecond,
		ReservePoll: 5 * time.Millisecond,
	}
	if err := os.MkdirAll(journal.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key, err := videoJobJournalKey("session-corrupt", "call-corrupt")
	if err != nil {
		t.Fatal(err)
	}
	path, err := journal.recordPath(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"jobId":`), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		Journal: journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(jobCallContext(t, "session-corrupt", "call-corrupt"), VideoRequest{Prompt: "x"})
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindConfig || typed.Retryable {
		t.Fatalf("error = %v, want a non-retryable config error", err)
	}
	if creates != 0 || polls != 0 {
		t.Fatalf("wire calls = create %d poll %d, want 0/0", creates, polls)
	}
}

type failingReserveJournal struct {
	err error
}

func (f *failingReserveJournal) Reserve(context.Context, string, string) (VideoJobRecord, bool, error) {
	return VideoJobRecord{}, false, f.err
}

func (f *failingReserveJournal) Put(context.Context, string, VideoJobRecord) error { return nil }

func TestOpenAIVideoJobReserveFailureDoesNotCreate(t *testing.T) {
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		creates++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		Journal: &failingReserveJournal{err: &Error{
			Family: FamilyVideo, Op: "journal", Kind: KindArtifact,
			Message: "reservation store is unavailable",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(jobCallContext(t, "session-reserve-fail", "call-reserve-fail"), VideoRequest{Prompt: "x"})
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindArtifact || typed.Retryable {
		t.Fatalf("error = %v, want a non-retryable artifact error", err)
	}
	if creates != 0 {
		t.Fatalf("create calls = %d, want 0", creates)
	}
}

type putFailJournal struct {
	fingerprint string
	err         error
}

func (f *putFailJournal) Reserve(_ context.Context, _ string, fingerprint string) (VideoJobRecord, bool, error) {
	f.fingerprint = fingerprint
	return VideoJobRecord{Fingerprint: fingerprint, State: videoJobStateCreating}, true, nil
}

func (f *putFailJournal) Put(context.Context, string, VideoJobRecord) error { return f.err }

func TestOpenAIVideoJobPostCreateJournalFailureDoesNotPoll(t *testing.T) {
	creates, polls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			creates++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"video_put_fail","status":"queued"}`)
		case r.Method == http.MethodGet:
			polls++
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		Journal: &putFailJournal{err: &Error{
			Family: FamilyVideo, Op: "journal", Kind: KindArtifact,
			Message: "journal write failed",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(jobCallContext(t, "session-put-fail", "call-put-fail"), VideoRequest{Prompt: "x"})
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindArtifact || typed.Retryable {
		t.Fatalf("error = %v, want a non-retryable artifact error", err)
	}
	if creates != 1 || polls != 0 {
		t.Fatalf("wire calls = create %d poll %d, want 1/0 (job created, journal write failed)", creates, polls)
	}
}

func TestOpenAIVideoJobFingerprintMismatchDoesNotCreateOrPoll(t *testing.T) {
	creates, polls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			creates++
		} else {
			polls++
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	journal := &LayerFSVideoJobJournal{Dir: t.TempDir()}
	key, err := videoJobJournalKey("session-fp", "call-fp")
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Put(context.Background(), key, VideoJobRecord{
		JobID: "video_old", Fingerprint: "different-provider/model", State: videoJobStateCreated,
	}); err != nil {
		t.Fatal(err)
	}
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		Journal: journal,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(jobCallContext(t, "session-fp", "call-fp"), VideoRequest{Prompt: "x"})
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindConfig || typed.Retryable {
		t.Fatalf("error = %v, want a non-retryable config error", err)
	}
	if !strings.Contains(typed.Message, "different provider/model") {
		t.Fatalf("message = %q", typed.Message)
	}
	if creates != 0 || polls != 0 {
		t.Fatalf("wire calls = create %d poll %d, want 0/0", creates, polls)
	}
}

func TestOpenAIVideoJobFallbackHonorsJobDeadline(t *testing.T) {
	var creates, fallbacks atomic.Int32
	fallbackStarted := make(chan struct{})
	releaseFallback := make(chan struct{})
	var fallbackOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFallback) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/videos":
			creates.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"no videos endpoint"}}`)
		case "/videos/generations":
			fallbacks.Add(1)
			fallbackOnce.Do(func() { close(fallbackStarted) })
			// Hold the fallback open until the test has observed the job
			// deadline. A fixed 2s sleep made this test platform-dependent:
			// the old 500ms budget could expire before the first request left
			// the client on Windows (create 0 fallback 0), while on macOS the
			// 2s response arrived after the deadline.
			<-releaseFallback
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"model":"vid-legacy","data":[{"url":"`+serverURL(r)+`/asset.mp4","mime_type":"video/mp4"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	defer release()

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL: server.URL, APIKey: "video-key", Model: "vid-model",
		JobTimeout:   5 * time.Second,
		PollInterval: 5 * time.Millisecond,
		Journal:      &LayerFSVideoJobJournal{Dir: t.TempDir(), ReserveWait: 20 * time.Millisecond, ReservePoll: 5 * time.Millisecond},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := jobCallContext(t, "session-fallback-deadline", "call-fallback-deadline")
	errc := make(chan error, 1)
	go func() {
		_, err := provider.GenerateVideo(ctx, VideoRequest{Prompt: "fallback"})
		errc <- err
	}()
	select {
	case <-fallbackStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("fallback request never reached the server")
	}
	select {
	case err = <-errc:
	case <-time.After(10 * time.Second):
		t.Fatal("GenerateVideo did not return after the job deadline")
	}
	release()
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindTimeout || typed.Retryable {
		t.Fatalf("error = %v, want a non-retryable timeout honoring the job deadline", err)
	}
	if creates.Load() != 1 || fallbacks.Load() != 1 {
		t.Fatalf("wire calls = create %d fallback %d, want 1/1", creates.Load(), fallbacks.Load())
	}
}
