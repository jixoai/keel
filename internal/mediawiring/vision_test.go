package mediawiring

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

	"github.com/jixoai/keel/internal/mediaadapter"
)

type visionFixture struct {
	mu       sync.Mutex
	requests []recordedRequest
	server   *httptest.Server
}

func newVisionFixture(t *testing.T) *visionFixture {
	t.Helper()
	fixture := &visionFixture{}
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fixture.mu.Lock()
		fixture.requests = append(fixture.requests, recordedRequest{
			Method: r.Method, Path: r.URL.Path,
			Auth: r.Header.Get("Authorization"), Body: string(body),
		})
		fixture.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/systemone":
			_, _ = io.WriteString(w, `{"id":"dec-1","model":"jev-1.14","answers":{"target":{"type":"box","box":{"top":0.2,"bottom":0.6,"left":0.1,"right":0.4},"confidence":0.8}},"usage":{"input_tokens":30,"output_tokens":4}}`)
		case "/chat/completions":
			_, _ = io.WriteString(w, `{"model":"v1","choices":[{"message":{"content":"{\"bbox\":{\"x\":0.1,\"y\":0.2,\"w\":0.3,\"h\":0.4},\"action\":{\"type\":\"click\",\"button\":\"left\",\"click_count\":1},\"confidence\":0.9}"}}],"usage":{"prompt_tokens":12,"completion_tokens":8}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (f *visionFixture) snapshot() []recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedRequest(nil), f.requests...)
}

func (f *visionFixture) count(path string) int {
	count := 0
	for _, request := range f.snapshot() {
		if request.Path == path {
			count++
		}
	}
	return count
}

func visionDecisionDocument(serverURL string) json.RawMessage {
	return json.RawMessage(`{
	  "providers": [
	    {"id": "judge", "type": "decision",
	     "api": {"type": "openai-chat-completions", "baseUrl": "` + serverURL + `"},
	     "access": {"type": "api-key", "env": "DECISION_KEY"},
	     "modelIds": ["jev-1.14"],
	     "decision": {"adapter": "typesafe"}}
	  ]
	}`)
}

func visionChatDocument(serverURL string) json.RawMessage {
	return json.RawMessage(`{
	  "providers": [
	    {"id": "eyes", "type": "llm",
	     "api": {"type": "openai-chat-completions", "baseUrl": "` + serverURL + `"},
	     "access": {"type": "api-key", "env": "VISION_KEY"},
	     "modelIds": ["v1"]}
	  ],
	  "providerModelRules": [
	    {"providerId": "eyes", "modelId": "v1", "config": {
	      "properties": {
	        "contextWindow": 128000,
	        "inputFormat": {"text": true, "image": true},
	        "outputFormat": {"text": true},
	        "supportsToolCall": true,
	        "supportsJsonSchemaOutput": true
	      },
	      "options": {
	        "reasoningLevel": {"values": ["off"], "map": {"off": {}}},
	        "maxOutputTokens": {"max": 1024, "map": {"": {}}}
	      }
	    }}
	  ]
	}`)
}

type fakeDeskFrameSource struct {
	info      mediaadapter.DeskFrameInfo
	data      []byte
	opened    int
	snapshots int
}

func (f *fakeDeskFrameSource) Snapshot(context.Context, string) (mediaadapter.DeskFrameInfo, error) {
	f.snapshots++
	return f.info, nil
}

func (f *fakeDeskFrameSource) OpenFrame(context.Context, string) (io.ReadCloser, error) {
	f.opened++
	return io.NopCloser(strings.NewReader(string(f.data))), nil
}

func TestBuildWiresDecisionVisionGroundingTool(t *testing.T) {
	fixture := newVisionFixture(t)
	store := openArtifactStore(t)
	bytes := []byte("\x89PNG\r\n\x1a\nscreenshot-bytes")
	hash, _, err := store.PutBytes(bytes)
	if err != nil {
		t.Fatal(err)
	}
	result := Build(Options{
		Models:     visionDecisionDocument(fixture.server.URL),
		Credential: credentialLookup(map[string]string{"DECISION_KEY": "decision-key"}),
		Artifacts:  store,
		HTTPClient: fixture.server.Client(),
	})
	if !result.Wired(FamilyVision) {
		t.Fatalf("vision family not wired: %+v", result.Families[FamilyVision])
	}
	tool := findTool(t, result.Tools, "vision_ground")
	if tool == nil {
		t.Fatal("vision_ground tool missing")
	}
	outcome := runTool(t, result.Tools, "vision_ground",
		`{"image_ref":"`+hash.Prefixed()+`","question":"where is send?"}`, "session-vision")
	if outcome.IsError {
		t.Fatalf("vision_ground failed: %s", contentText(t, outcome.Result))
	}
	var output mediaadapter.VisionGroundOutput
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &output); err != nil {
		t.Fatal(err)
	}
	if output.Provider != mediaadapter.VisionProviderDecision || output.Model != "jev-1.14" {
		t.Fatalf("output = %+v", output)
	}
	if output.BBox == nil || *output.BBox != (mediaadapter.VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.4}) {
		t.Fatalf("bbox = %+v", output.BBox)
	}
	if output.Target != nil {
		t.Fatalf("non-Desk layerfs reference produced a target: %+v", output.Target)
	}
	if len(output.Warnings) == 0 || !strings.Contains(strings.Join(output.Warnings, " "), "snapshot_id") {
		t.Fatalf("warnings = %v", output.Warnings)
	}
	if output.Image.Source != "blob" || output.Image.Bytes != int64(len(bytes)) {
		t.Fatalf("image fact = %+v", output.Image)
	}
	request := findRequest(t, fixture.snapshot(), "/v1/systemone")
	encoded := base64.StdEncoding.EncodeToString(bytes)
	if !strings.Contains(request.Body, `"image_url":"data:image/png;base64,`+encoded+`"`) {
		t.Fatalf("request did not stream the layerfs image: %s", request.Body)
	}
	if request.Auth != "Bearer decision-key" {
		t.Fatalf("auth = %q", request.Auth)
	}
}

func TestBuildWiresVisionChatGroundingTool(t *testing.T) {
	fixture := newVisionFixture(t)
	store := openArtifactStore(t)
	bytes := []byte("\x89PNG\r\n\x1a\nscreenshot-bytes")
	hash, _, err := store.PutBytes(bytes)
	if err != nil {
		t.Fatal(err)
	}
	result := Build(Options{
		Models:     visionChatDocument(fixture.server.URL),
		Credential: credentialLookup(map[string]string{"VISION_KEY": "vision-key"}),
		Artifacts:  store,
		HTTPClient: fixture.server.Client(),
	})
	if !result.Wired(FamilyVision) {
		t.Fatalf("vision family not wired: %+v", result.Families[FamilyVision])
	}
	outcome := runTool(t, result.Tools, "vision_ground",
		`{"image_ref":"`+hash.Prefixed()+`","question":"where is send?"}`, "session-vision")
	if outcome.IsError {
		t.Fatalf("vision_ground failed: %s", contentText(t, outcome.Result))
	}
	var output mediaadapter.VisionGroundOutput
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &output); err != nil {
		t.Fatal(err)
	}
	if output.Provider != mediaadapter.VisionProviderChat || output.Model != "v1" {
		t.Fatalf("output = %+v", output)
	}
	request := findRequest(t, fixture.snapshot(), "/chat/completions")
	if request.Auth != "Bearer vision-key" {
		t.Fatalf("auth = %q", request.Auth)
	}
	if !strings.Contains(request.Body, base64.StdEncoding.EncodeToString(bytes)) {
		t.Fatalf("request did not stream the image: %s", request.Body)
	}
}

func TestBuildKeepsMissingVisionCredentialFailClosed(t *testing.T) {
	fixture := newVisionFixture(t)
	result := Build(Options{
		Models:     visionDecisionDocument(fixture.server.URL),
		Credential: credentialLookup(map[string]string{}),
		Artifacts:  openArtifactStore(t),
		HTTPClient: fixture.server.Client(),
	})
	if !result.Wired(FamilyVision) {
		t.Fatalf("a configured vision provider must keep its tool: %+v", result.Families[FamilyVision])
	}
	outcome := runTool(t, result.Tools, "vision_ground",
		`{"image_ref":"data:image/png;base64,AAAA","question":"where?"}`, "session-vision")
	if !outcome.IsError {
		t.Fatal("missing credential must fail closed")
	}
	var failure mediaadapter.ToolFailure
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.ErrorType != string(mediaadapter.KindMissingCredentials) {
		t.Fatalf("error type = %q, body %s", failure.ErrorType, contentText(t, outcome.Result))
	}
	if fixture.count("/v1/systemone") != 0 {
		t.Fatal("a provider with no credential was called")
	}
}

func TestBuildOmitsVisionWhenNoCandidateIsConfigured(t *testing.T) {
	result := Build(Options{})
	if result.Families[FamilyVision].Configured || result.Families[FamilyVision].Wired {
		t.Fatalf("vision state = %+v, want absent", result.Families[FamilyVision])
	}
	if tool := findTool(t, result.Tools, "vision_ground"); tool != nil {
		t.Fatal("vision_ground was wired without a provider")
	}
}

func TestVisionGroundUsesDeskSnapshotStream(t *testing.T) {
	fixture := newVisionFixture(t)
	payload := []byte("desk-frame-bytes")
	frames := &fakeDeskFrameSource{
		info: mediaadapter.DeskFrameInfo{
			SnapshotID: "snap_1", Mime: "image/png", Width: 1280, Height: 832,
			Bytes: int64(len(payload)), SHA256: "abc",
		},
		data: payload,
	}
	result := Build(Options{
		Models:     visionChatDocument(fixture.server.URL),
		Credential: credentialLookup(map[string]string{"VISION_KEY": "vision-key"}),
		Artifacts:  openArtifactStore(t),
		HTTPClient: fixture.server.Client(),
		DeskFrames: frames,
	})
	outcome := runTool(t, result.Tools, "vision_ground",
		`{"image_ref":{"snapshot_id":"snap_1","mime":"image/png","bytes":`+jsonInt(len(payload))+`,"width":1280,"height":832,"sha256":"abc"},"question":"where?"}`,
		"session-vision")
	if outcome.IsError {
		t.Fatalf("vision_ground failed: %s", contentText(t, outcome.Result))
	}
	var output mediaadapter.VisionGroundOutput
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &output); err != nil {
		t.Fatal(err)
	}
	if output.Frame.NormalizedSpace != "capture_bounds" || output.Frame.Width != 1280 || output.Frame.Height != 832 {
		t.Fatalf("frame = %+v", output.Frame)
	}
	if output.Image.Source != "desk_frame" || output.Image.SnapshotID != "snap_1" {
		t.Fatalf("image fact = %+v", output.Image)
	}
	if output.Target == nil || output.Target.Kind != "bbox" || output.Target.Space != "normalized_0_1" {
		t.Fatalf("act-ready target = %+v", output.Target)
	}
	if frames.opened != 1 {
		t.Fatalf("frame opened %d times", frames.opened)
	}
	if frames.snapshots != 1 {
		t.Fatalf("trusted metadata read %d times, want 1 even with caller metadata", frames.snapshots)
	}
	request := findRequest(t, fixture.snapshot(), "/chat/completions")
	if !strings.Contains(request.Body, base64.StdEncoding.EncodeToString(payload)) {
		t.Fatalf("request did not stream the Desk frame: %s", request.Body)
	}
}

func TestVisionGroundRejectsRemoteURLs(t *testing.T) {
	fixture := newVisionFixture(t)
	result := Build(Options{
		Models:     visionDecisionDocument(fixture.server.URL),
		Credential: credentialLookup(map[string]string{"DECISION_KEY": "key"}),
		Artifacts:  openArtifactStore(t),
		HTTPClient: fixture.server.Client(),
	})
	outcome := runTool(t, result.Tools, "vision_ground",
		`{"image_ref":{"url":"http://example.com/shot.png"},"question":"where?"}`, "session-vision")
	if !outcome.IsError {
		t.Fatal("remote URL was accepted")
	}
	var failure mediaadapter.ToolFailure
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.ErrorType != string(mediaadapter.KindRequest) {
		t.Fatalf("error type = %q", failure.ErrorType)
	}
	if fixture.count("/v1/systemone") != 0 {
		t.Fatal("a rejected reference reached the provider")
	}
}

func jsonInt(value int) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func TestVisionGroundRejectsForgedDeskMetadata(t *testing.T) {
	fixture := newVisionFixture(t)
	payload := []byte("\x89PNG\r\n\x1a\nframe")
	frames := &fakeDeskFrameSource{
		info: mediaadapter.DeskFrameInfo{
			SnapshotID: "snap_1", Mime: "image/png", Width: 1280, Height: 832,
			Bytes: int64(len(payload)), SHA256: "abc",
		},
		data: payload,
	}
	result := Build(Options{
		Models:     visionChatDocument(fixture.server.URL),
		Credential: credentialLookup(map[string]string{"VISION_KEY": "vision-key"}),
		Artifacts:  openArtifactStore(t),
		HTTPClient: fixture.server.Client(),
		DeskFrames: frames,
	})
	outcome := runTool(t, result.Tools, "vision_ground",
		`{"image_ref":{"snapshot_id":"snap_1","mime":"image/png","bytes":`+jsonInt(len(payload)+1)+`,"width":1280,"height":832,"sha256":"abc"},"question":"where?"}`,
		"session-vision")
	if !outcome.IsError {
		t.Fatal("forged bytes were accepted")
	}
	if frames.opened != 0 || fixture.count("/chat/completions") != 0 {
		t.Fatal("forged metadata reached the frame or provider")
	}
}
