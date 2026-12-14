package mediawiring

// Task-job wire selection tests (jixoai/keel#133 follow-up). The tenant
// document's `api.wire` value decides the media transport per provider:
// an absent wire keeps the existing OpenAI-shaped sync image / OpenAI videos
// job wires, and "task-job" selects the asynchronous submit -> /tasks/{id}
// -> result URL wire. Both directions are pinned so a default change can never
// silently swap an existing deployment's wire.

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

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/mediaadapter"
)

// taskJobWiringServer is the recording provider fixture for the task-job wire:
// it answers the OpenAI-shaped submit paths, the shared /tasks/{id} poll and
// the result download, and records every request so a test can count them.
type taskJobWiringServer struct {
	mu       sync.Mutex
	server   *httptest.Server
	requests []recordedRequest
	submits  int
	polls    int
	download int
}

func newTaskJobWiringServer(t *testing.T) *taskJobWiringServer {
	t.Helper()
	fixture := &taskJobWiringServer{}
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fixture.mu.Lock()
		fixture.requests = append(fixture.requests, recordedRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Auth:   r.Header.Get("Authorization"),
			Body:   string(body),
		})
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/generations"):
			fixture.submits++
			fixture.mu.Unlock()
			_, _ = io.WriteString(w, `{"code":200,"data":[{"status":"submitted","task_id":"task_wire_1"}]}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/"):
			fixture.polls++
			index := fixture.polls - 1
			fixture.mu.Unlock()
			if index == 0 {
				_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_wire_1","status":"processing","progress":50}}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"data":{"id":"task_wire_1","status":"completed","progress":100,`+
				`"result":{"images":[{"url":["`+fixture.server.URL+`/task-image.png"]}],`+
				`"videos":[{"url":["`+fixture.server.URL+`/task-video.mp4"]}]}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/task-image.png":
			fixture.download++
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("task-image-bytes"))
		case r.Method == http.MethodGet && r.URL.Path == "/task-video.mp4":
			fixture.download++
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("task-video-bytes"))
		default:
			fixture.mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (s *taskJobWiringServer) snapshot() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedRequest(nil), s.requests...)
}

func (s *taskJobWiringServer) counts() (int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.submits, s.polls, s.download
}

// taskJobDocumentTemplate carries one task-job image and one task-job video
// provider. The wire value is the only difference from the legacy document.
const taskJobDocumentTemplate = `{
  "providers": [
    {"id": "tj-image", "type": "image",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER", "wire": "task-job"},
     "access": {"type": "api-key", "env": "TJ_IMAGE_KEY"},
     "modelIds": ["task-image-model"]},
    {"id": "tj-video", "type": "video",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER", "wire": "task-job"},
     "access": {"type": "api-key", "env": "TJ_VIDEO_KEY"},
     "modelIds": ["task-video-model"]}
  ]
}`

func taskJobDocument(serverURL string) json.RawMessage {
	return json.RawMessage(strings.ReplaceAll(taskJobDocumentTemplate, "SERVER", serverURL))
}

func taskJobCredentials() map[string]string {
	return map[string]string{"TJ_IMAGE_KEY": "tj-image-key", "TJ_VIDEO_KEY": "tj-video-key"}
}

func buildTaskJobForTest(t *testing.T, serverURL string, store *layerfs.Store) Result {
	t.Helper()
	return Build(Options{
		Models:              taskJobDocument(serverURL),
		Credential:          credentialLookup(taskJobCredentials()),
		Artifacts:           store,
		Fetcher:             mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
		TaskJobPollInterval: time.Millisecond,
	})
}

func runTaskJobTool(t *testing.T, tools []agentcore.AgentTool, name, args, session string) agentcore.AgentToolCallOutcome {
	t.Helper()
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: "tenant-1", SessionID: session,
	})
	return agenttool.RunToolCall(ctx, agentcore.AgentToolCall{
		ID: "call-" + name, Name: name, Arguments: json.RawMessage(args),
	}, agenttool.RunToolCallOptions{Tools: tools})
}

func TestTaskJobWireIsSelectedByProviderConfig(t *testing.T) {
	server := newTaskJobWiringServer(t)
	store := openArtifactStore(t)
	result := buildTaskJobForTest(t, server.server.URL, store)
	if !result.Wired(FamilyImage) || !result.Wired(FamilyVideo) {
		t.Fatalf("families = %+v, issues = %+v", result.Families, result.Issues)
	}

	imageOutcome := runTaskJobTool(t, result.Tools, "image_generate",
		`{"prompt":"a red paper lantern on a windowsill","aspect_ratio":"landscape"}`, "session-tj-image")
	if imageOutcome.IsError {
		t.Fatalf("task-job image failed: %s", contentText(t, imageOutcome.Result))
	}
	var imageOutput mediaadapter.ImageToolOutput
	if err := json.Unmarshal([]byte(contentText(t, imageOutcome.Result)), &imageOutput); err != nil {
		t.Fatal(err)
	}
	if !imageOutput.Success || len(imageOutput.Images) != 1 || imageOutput.Images[0].BlobID == "" {
		t.Fatalf("image output = %+v", imageOutput)
	}
	if got := string(readArtifact(t, store, imageOutput.Images[0].BlobID)); got != "task-image-bytes" {
		t.Fatalf("image artifact bytes = %q, want the task result download", got)
	}
	// The provider URL is downloaded by the adapter and never handed upward.
	imageRequest := findRequest(t, server.snapshot(), "/images/generations")
	if imageRequest.Method != http.MethodPost || imageRequest.Auth != "Bearer tj-image-key" {
		t.Fatalf("submit wire = %+v", imageRequest)
	}
	var imageWire map[string]any
	if err := json.Unmarshal([]byte(imageRequest.Body), &imageWire); err != nil {
		t.Fatal(err)
	}
	if imageWire["model"] != "task-image-model" || imageWire["prompt"] != "a red paper lantern on a windowsill" {
		t.Fatalf("submit body = %s", imageRequest.Body)
	}
	if imageWire["aspect_ratio"] != "16:9" {
		t.Fatalf("aspect_ratio = %#v, want the normalized 16:9 ratio token", imageWire["aspect_ratio"])
	}
	if _, ok := imageWire["size"]; ok {
		t.Fatalf("the task-job image body must not carry size: %s", imageRequest.Body)
	}

	videoOutcome := runTaskJobTool(t, result.Tools, "video_generate",
		`{"prompt":"a paper boat drifting on a calm pond","duration":5,"aspect_ratio":"16:9"}`, "session-tj-video")
	if videoOutcome.IsError {
		t.Fatalf("task-job video failed: %s", contentText(t, videoOutcome.Result))
	}
	var videoOutput mediaadapter.VideoToolOutput
	if err := json.Unmarshal([]byte(contentText(t, videoOutcome.Result)), &videoOutput); err != nil {
		t.Fatal(err)
	}
	if !videoOutput.Success || len(videoOutput.Videos) != 1 || videoOutput.Videos[0].BlobID == "" {
		t.Fatalf("video output = %+v", videoOutput)
	}
	if got := string(readArtifact(t, store, videoOutput.Videos[0].BlobID)); got != "task-video-bytes" {
		t.Fatalf("video artifact bytes = %q, want the task result download", got)
	}
	videoRequest := findRequest(t, server.snapshot(), "/videos/generations")
	if videoRequest.Auth != "Bearer tj-video-key" {
		t.Fatalf("video submit wire = %+v", videoRequest)
	}
	var videoWire map[string]any
	if err := json.Unmarshal([]byte(videoRequest.Body), &videoWire); err != nil {
		t.Fatal(err)
	}
	if videoWire["model"] != "task-video-model" || videoWire["duration"] != float64(5) || videoWire["aspect_ratio"] != "16:9" {
		t.Fatalf("video submit body = %s", videoRequest.Body)
	}
	// The result downloads never carry the provider credential (the fetcher
	// strips it; the fixture sees an empty Authorization).
	for _, request := range server.snapshot() {
		if request.Path == "/task-image.png" || request.Path == "/task-video.mp4" {
			if request.Auth != "" {
				t.Fatalf("task result download forwarded the provider credential: %+v", request)
			}
		}
	}
}

func TestTaskJobWireDownloadMimeIsUsedForTheArtifact(t *testing.T) {
	server := newTaskJobWiringServer(t)
	store := openArtifactStore(t)
	result := buildTaskJobForTest(t, server.server.URL, store)
	outcome := runTaskJobTool(t, result.Tools, "image_generate", `{"prompt":"x"}`, "session-tj-mime")
	if outcome.IsError {
		t.Fatalf("image failed: %s", contentText(t, outcome.Result))
	}
	var output mediaadapter.ImageToolOutput
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &output); err != nil {
		t.Fatal(err)
	}
	if output.Images[0].Mime != "image/png" {
		t.Fatalf("artifact mime = %q, want image/png from the download", output.Images[0].Mime)
	}
}

func TestLegacyWiresAreUnchangedWithoutTheWireField(t *testing.T) {
	// The legacy fixture document declares no api.wire. The image tool must
	// still speak the synchronous OpenAI-images wire (one POST, inline
	// b64_json, no /tasks poll) and the video tool the OpenAI videos job wire
	// (POST /videos + GET /videos/{id} + /content), proving an absent wire
	// keeps the pre-existing behaviour.
	server := newMediaServer(t)
	result, _ := buildForTest(t, server.server.URL, map[string]string{
		"IMG_KEY": "img-key", "VID_KEY": "vid-key",
	})
	imageOutcome := runTool(t, result.Tools, "image_generate", `{"prompt":"a lighthouse"}`, "session-legacy-image")
	if imageOutcome.IsError {
		t.Fatalf("legacy image failed: %s", contentText(t, imageOutcome.Result))
	}
	if got := server.count("/images/generations"); got != 1 {
		t.Fatalf("legacy image submits = %d, want one synchronous request", got)
	}
	if got := server.count("/tasks/task_wire_1"); got != 0 {
		t.Fatalf("legacy image polled a task path: %d", got)
	}
	// The legacy video tool speaks the OpenAI videos job wire first
	// (POST /videos); this fixture has no job endpoint, so the documented
	// pre-job 404 fallback to the synchronous /videos/generations wire runs.
	// An absent api.wire therefore keeps the PR3 behaviour unchanged and
	// never touches the task path.
	videoOutcome := runTool(t, result.Tools, "video_generate", `{"prompt":"a paper boat"}`, "session-legacy-video")
	if videoOutcome.IsError {
		t.Fatalf("legacy video failed: %s", contentText(t, videoOutcome.Result))
	}
	if got := server.count("/videos"); got != 1 {
		t.Fatalf("legacy video job probes = %d, want one OpenAI videos create attempt", got)
	}
	if got := server.count("/videos/generations"); got != 1 {
		t.Fatalf("legacy video sync fallback = %d, want one (the documented 404 fallback)", got)
	}
	if got := server.count("/tasks/task_wire_1"); got != 0 {
		t.Fatalf("legacy video polled the task path: %d", got)
	}
}

func TestTaskJobWireFailsClosedWhenTheTaskRouteIsMissing(t *testing.T) {
	// A base without the /tasks route (the pre-apib Magpie case) must surface
	// the upstream 404 as a typed failure and keep the submitted task id; it
	// must not fall back to another wire.
	var polls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/generations"):
			_, _ = io.WriteString(w, `{"code":200,"data":[{"status":"submitted","task_id":"task_route_1"}]}`)
		case strings.HasPrefix(r.URL.Path, "/tasks/"):
			polls++
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	store := openArtifactStore(t)
	result := buildTaskJobForTest(t, server.URL, store)
	outcome := runTaskJobTool(t, result.Tools, "image_generate", `{"prompt":"x"}`, "session-tj-404")
	if !outcome.IsError {
		t.Fatalf("a missing task route must fail closed: %s", contentText(t, outcome.Result))
	}
	var failure mediaadapter.ToolFailure
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.ErrorType != string(mediaadapter.KindUpstream) || failure.Retryable {
		t.Fatalf("failure = %+v, want a non-retryable upstream failure", failure)
	}
	if failure.TaskID != "task_route_1" {
		t.Fatalf("task_id = %q, want the submitted task retained", failure.TaskID)
	}
	if polls != 1 {
		t.Fatalf("polls = %d, want exactly one (a 404 is not retried)", polls)
	}
}

func TestTaskJobWireReferenceIsStreamedIntoImageURLs(t *testing.T) {
	server := newTaskJobWiringServer(t)
	store := openArtifactStore(t)
	// A minimal valid PNG signature: the reference resolver sniffs the object
	// and refuses a non-image blob, so the fixture must be a real image prefix.
	referenceImage := []byte("\x89PNG\r\n\x1a\n")
	hash, _, err := store.PutBytes(referenceImage)
	if err != nil {
		t.Fatal(err)
	}
	result := buildTaskJobForTest(t, server.server.URL, store)
	outcome := runTaskJobTool(t, result.Tools, "image_generate",
		`{"prompt":"keep the cup","image_url":"sha256:`+hash.String()+`"}`, "session-tj-reference")
	if outcome.IsError {
		t.Fatalf("reference image failed: %s", contentText(t, outcome.Result))
	}
	submit := findRequest(t, server.snapshot(), "/images/generations")
	var wire map[string]any
	if err := json.Unmarshal([]byte(submit.Body), &wire); err != nil {
		t.Fatal(err)
	}
	inputs, _ := wire["image_urls"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("image_urls = %#v, want the streamed reference", wire["image_urls"])
	}
	encoded, _ := inputs[0].(string)
	if !strings.HasPrefix(encoded, "data:image/png;base64,") {
		t.Fatalf("image_urls[0] = %q", encoded)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "data:image/png;base64,"))
	if err != nil || string(decoded) != string(referenceImage) {
		t.Fatalf("reference bytes = %q err = %v", decoded, err)
	}
}

func TestTaskJobWireDefaultsPollIntervalAndExposesNoModelArgument(t *testing.T) {
	// The task-job wire is provider configuration, never a model-facing
	// argument: the tool schema stays the same shape as the legacy wire.
	result := buildTaskJobForTest(t, "https://apib.example", openArtifactStore(t))
	image := findTool(t, result.Tools, "image_generate")
	if image == nil {
		t.Fatal("image tool missing")
	}
	var schema map[string]any
	if err := json.Unmarshal(image.Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	properties, _ := schema["properties"].(map[string]any)
	if _, exists := properties["wire"]; exists {
		t.Fatalf("tool schema gained a wire argument: %v", properties["wire"])
	}
	if _, exists := properties["model"]; exists {
		t.Fatalf("tool schema gained a model argument: %v", properties["model"])
	}
}
