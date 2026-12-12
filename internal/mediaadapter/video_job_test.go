package mediaadapter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{
		BaseURL:      serverURL,
		APIKey:       "video-key",
		Model:        "vid-model",
		PollInterval: time.Millisecond,
		JobTimeout:   2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func TestOpenAIVideoJobCreatesPollsAndDownloadsContent(t *testing.T) {
	fixture := newVideoJobServer(t)
	provider := newJobProvider(t, fixture.server.URL)

	batch, err := provider.GenerateVideo(context.Background(), VideoRequest{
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

	_, err := provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "blocked"})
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

	_, err := provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "cancel me"})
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
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "slow"})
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
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "fallback"})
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
	var syncCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/videos":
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

	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{BaseURL: server.URL, APIKey: "video-key", Model: "vid-model"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "fail"})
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
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "redirect"})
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
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "json"})
	if err != nil {
		t.Fatal(err)
	}
	if string(batch.Assets[0].Data) != "json-url-mp4" || batch.Assets[0].Mime != "video/mp4" {
		t.Fatalf("asset = %+v", batch.Assets[0])
	}
}

func TestOpenAIVideoJobRejectsMultipleInputReferences(t *testing.T) {
	provider, err := NewOpenAIVideoProvider(OpenAIVideoConfig{BaseURL: "https://video.example/v1", Model: "vid"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.GenerateVideo(context.Background(), VideoRequest{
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
	provider := newJobProvider(t, fixture.server.URL)
	adapter := &VideoAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		References: &ReferenceResolver{Store: store},
	}
	result, err := adapter.Generate(context.Background(), "session-job", VideoRequest{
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
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := provider.GenerateVideo(context.Background(), VideoRequest{Prompt: "duration", DurationSeconds: 4})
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
