package mediawiring

// Runtime media selection tests (issue jixoai/keel#133, PR2): a Bot's
// media.image/media.video reference outranks the tenant family default, and an
// unusable reference is a typed config failure that never calls a provider.
// The fixtures record every request, so "no provider request" is proven by the
// wire counter, not by inspecting an error message alone.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
	"github.com/jixoai/keel/internal/mediaadapter"
)

const mediaRoutingDocumentTemplate = `{
  "providers": [
    {"id": "img-default", "type": "image",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER"},
     "access": {"type": "api-key", "env": "IMG_DEFAULT_KEY"},
     "modelIds": ["img-default-1"]},
    {"id": "img-bot", "type": "image",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER"},
     "access": {"type": "api-key", "env": "IMG_BOT_KEY"},
     "modelIds": ["img-bot-1"]},
    {"id": "img-off", "type": "image",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER"},
     "access": {"type": "api-key", "env": "IMG_OFF_KEY"},
     "modelIds": ["img-off-1"]},
    {"id": "img-dead", "type": "image",
     "api": {"type": "openai-chat-completions", "baseUrl": ""},
     "access": {"type": "api-key", "env": "IMG_DEAD_KEY"},
     "modelIds": ["img-dead-1"]},
    {"id": "img-nocred", "type": "image",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER"},
     "access": {"type": "api-key", "env": "IMG_NOCRED_KEY"},
     "modelIds": ["img-nocred-1"]},
    {"id": "vid-default", "type": "video",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER"},
     "access": {"type": "api-key", "env": "VID_DEFAULT_KEY"},
     "modelIds": ["vid-default-1"]},
    {"id": "vid-bot", "type": "video",
     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER"},
     "access": {"type": "api-key", "env": "VID_BOT_KEY"},
     "modelIds": ["vid-bot-1"]}
  ],
  "modelRules": [
    {"match": "img-off-1", "config": {"enabled": false}}
  ],
  "selection": {"providerId": "img-default", "modelId": "img-default-1"}
}`

func mediaRoutingDocument(serverURL string) json.RawMessage {
	return json.RawMessage(strings.ReplaceAll(mediaRoutingDocumentTemplate, "SERVER", serverURL))
}

func routingCredentials() map[string]string {
	return map[string]string{
		"IMG_DEFAULT_KEY": "img-default-key",
		"IMG_BOT_KEY":     "img-bot-key",
		"IMG_OFF_KEY":     "img-off-key",
		"IMG_DEAD_KEY":    "img-dead-key",
		"VID_DEFAULT_KEY": "vid-default-key",
		"VID_BOT_KEY":     "vid-bot-key",
		// IMG_NOCRED_KEY is intentionally absent: the provider is executable but
		// its credential cannot be resolved.
	}
}

func runToolWithMediaSelection(t *testing.T, tools []agentcore.AgentTool, name, args, session string, selection agentcore.MediaSelection) agentcore.AgentToolCallOutcome {
	t.Helper()
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: "tenant-1", SessionID: session,
	})
	ctx = agentcore.WithMediaSelection(ctx, selection)
	return agenttool.RunToolCall(ctx, agentcore.AgentToolCall{
		ID: "call-" + name, Name: name, Arguments: json.RawMessage(args),
	}, agenttool.RunToolCallOptions{Tools: tools})
}

func wireModel(t *testing.T, request recordedRequest) string {
	t.Helper()
	var wire map[string]any
	if err := json.Unmarshal([]byte(request.Body), &wire); err != nil {
		t.Fatalf("decode wire body: %v (%s)", err, request.Body)
	}
	model, _ := wire["model"].(string)
	return model
}

func requireConfigFailure(t *testing.T, outcome agentcore.AgentToolCallOutcome) mediaadapter.ToolFailure {
	t.Helper()
	if !outcome.IsError {
		t.Fatalf("expected a typed failure, got %s", contentText(t, outcome.Result))
	}
	var failure mediaadapter.ToolFailure
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &failure); err != nil {
		t.Fatalf("decode tool failure: %v", err)
	}
	if failure.ErrorType != string(mediaadapter.KindConfig) {
		t.Fatalf("error_type = %q, want %q (%+v)", failure.ErrorType, mediaadapter.KindConfig, failure)
	}
	return failure
}

func TestMediaSelectionFallsBackToTenantFamilyDefault(t *testing.T) {
	server := newMediaServer(t)
	result := Build(Options{
		Models:     mediaRoutingDocument(server.server.URL),
		Credential: credentialLookup(routingCredentials()),
		Artifacts:  openArtifactStore(t),
		Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
	})

	// No selection stamped: the tenant's image selection and the first enabled
	// video model answer exactly as they did before PR2.
	image := runTool(t, result.Tools, "image_generate", `{"prompt":"a lighthouse"}`, "session-default-image")
	if image.IsError {
		t.Fatalf("image_generate failed: %s", contentText(t, image.Result))
	}
	video := runTool(t, result.Tools, "video_generate", `{"prompt":"a paper boat"}`, "session-default-video")
	if video.IsError {
		t.Fatalf("video_generate failed: %s", contentText(t, video.Result))
	}

	imageRequests := requestsFor(server.snapshot(), "/images/generations")
	if len(imageRequests) != 1 {
		t.Fatalf("image requests = %+v, want one", imageRequests)
	}
	if got := wireModel(t, imageRequests[0]); got != "img-default-1" {
		t.Fatalf("image model = %q, want img-default-1", got)
	}
	if imageRequests[0].Auth != "Bearer img-default-key" {
		t.Fatalf("image auth = %q", imageRequests[0].Auth)
	}
	videoRequests := requestsFor(server.snapshot(), "/videos/generations")
	if len(videoRequests) != 1 {
		t.Fatalf("video requests = %+v, want one", videoRequests)
	}
	if got := wireModel(t, videoRequests[0]); got != "vid-default-1" {
		t.Fatalf("video model = %q, want vid-default-1", got)
	}
}

func TestMediaSelectionOverridesTheFamilyDefault(t *testing.T) {
	server := newMediaServer(t)
	result := Build(Options{
		Models:     mediaRoutingDocument(server.server.URL),
		Credential: credentialLookup(routingCredentials()),
		Artifacts:  openArtifactStore(t),
		Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
	})

	selection := agentcore.MediaSelection{
		Image: agentcore.MediaModelRef{ProviderID: "img-bot", ModelID: "img-bot-1"},
		Video: agentcore.MediaModelRef{ProviderID: "vid-bot", ModelID: "vid-bot-1"},
	}
	image := runToolWithMediaSelection(t, result.Tools, "image_generate",
		`{"prompt":"a lighthouse"}`, "session-bot-image", selection)
	if image.IsError {
		t.Fatalf("image_generate failed: %s", contentText(t, image.Result))
	}
	video := runToolWithMediaSelection(t, result.Tools, "video_generate",
		`{"prompt":"a paper boat"}`, "session-bot-video", selection)
	if video.IsError {
		t.Fatalf("video_generate failed: %s", contentText(t, video.Result))
	}

	imageRequests := requestsFor(server.snapshot(), "/images/generations")
	if len(imageRequests) != 1 {
		t.Fatalf("image requests = %+v, want one (the default must not be called)", imageRequests)
	}
	if got := wireModel(t, imageRequests[0]); got != "img-bot-1" {
		t.Fatalf("image model = %q, want the bot model img-bot-1", got)
	}
	if imageRequests[0].Auth != "Bearer img-bot-key" {
		t.Fatalf("image auth = %q, want the bot provider credential", imageRequests[0].Auth)
	}
	videoRequests := requestsFor(server.snapshot(), "/videos/generations")
	if len(videoRequests) != 1 {
		t.Fatalf("video requests = %+v, want one", videoRequests)
	}
	if got := wireModel(t, videoRequests[0]); got != "vid-bot-1" {
		t.Fatalf("video model = %q, want the bot model vid-bot-1", got)
	}
	if videoRequests[0].Auth != "Bearer vid-bot-key" {
		t.Fatalf("video auth = %q", videoRequests[0].Auth)
	}
}

func TestMediaSelectionIsPerFamily(t *testing.T) {
	server := newMediaServer(t)
	result := Build(Options{
		Models:     mediaRoutingDocument(server.server.URL),
		Credential: credentialLookup(routingCredentials()),
		Artifacts:  openArtifactStore(t),
		Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
	})

	// Only the image family is overridden: video must keep its family default.
	selection := agentcore.MediaSelection{
		Image: agentcore.MediaModelRef{ProviderID: "img-bot", ModelID: "img-bot-1"},
	}
	if outcome := runToolWithMediaSelection(t, result.Tools, "image_generate",
		`{"prompt":"a lighthouse"}`, "session-image-only", selection); outcome.IsError {
		t.Fatalf("image_generate failed: %s", contentText(t, outcome.Result))
	}
	if outcome := runToolWithMediaSelection(t, result.Tools, "video_generate",
		`{"prompt":"a paper boat"}`, "session-video-default", selection); outcome.IsError {
		t.Fatalf("video_generate failed: %s", contentText(t, outcome.Result))
	}
	videoRequests := requestsFor(server.snapshot(), "/videos/generations")
	if len(videoRequests) != 1 || wireModel(t, videoRequests[0]) != "vid-default-1" {
		t.Fatalf("video requests = %+v, want the family default", videoRequests)
	}
}

func TestMediaSelectionFailsClosedWithoutFallback(t *testing.T) {
	tests := []struct {
		name      string
		tool      string
		selection agentcore.MediaSelection
		wantIn    string
	}{
		{
			name:      "disabled model",
			tool:      "image_generate",
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img-off", ModelID: "img-off-1"}},
			wantIn:    "is disabled",
		},
		{
			name:      "deleted provider",
			tool:      "image_generate",
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"}},
			wantIn:    "does not exist",
		},
		{
			name:      "wrong family",
			tool:      "image_generate",
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "vid-default", ModelID: "vid-default-1"}},
			wantIn:    "video model",
		},
		{
			name:      "non-executable provider",
			tool:      "image_generate",
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img-dead", ModelID: "img-dead-1"}},
			wantIn:    "not executable",
		},
		{
			name:      "credential missing",
			tool:      "image_generate",
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img-nocred", ModelID: "img-nocred-1"}},
			wantIn:    "no usable credential",
		},
		{
			name:      "half reference provider only",
			tool:      "image_generate",
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img-bot"}},
			wantIn:    "incomplete",
		},
		{
			name:      "half reference model only",
			tool:      "image_generate",
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ModelID: "img-bot-1"}},
			wantIn:    "incomplete",
		},
		{
			name:      "video deleted provider",
			tool:      "video_generate",
			selection: agentcore.MediaSelection{Video: agentcore.MediaModelRef{ProviderID: "ghost-video", ModelID: "ghost-video-1"}},
			wantIn:    "does not exist",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newMediaServer(t)
			result := Build(Options{
				Models:     mediaRoutingDocument(server.server.URL),
				Credential: credentialLookup(routingCredentials()),
				Artifacts:  openArtifactStore(t),
				Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
			})
			outcome := runToolWithMediaSelection(t, result.Tools, test.tool,
				`{"prompt":"must not reach the wire"}`, "session-invalid", test.selection)
			failure := requireConfigFailure(t, outcome)
			if !strings.Contains(failure.Error, "media.") || !strings.Contains(failure.Error, test.wantIn) {
				t.Fatalf("failure = %q, want media.<family> and %q", failure.Error, test.wantIn)
			}
			if got := len(server.snapshot()); got != 0 {
				t.Fatalf("provider requests = %+v, want none (no family-default fallback)", server.snapshot())
			}
		})
	}
}

func TestMediaSelectionToolExistsWhenNoDefaultIsExecutable(t *testing.T) {
	// A tenant whose only image model is disabled still exposes image_generate
	// so a Bot reference to it fails with a typed config error instead of the
	// tool silently disappearing (the "never silently fall back" rule).
	server := newMediaServer(t)
	document := json.RawMessage(`{
	  "providers": [
	    {"id": "img-off", "type": "image",
	     "api": {"type": "openai-chat-completions", "baseUrl": "` + server.server.URL + `"},
	     "access": {"type": "api-key", "env": "IMG_OFF_KEY"},
	     "modelIds": ["img-off-1"]}
	  ],
	  "modelRules": [
	    {"match": "img-off-1", "config": {"enabled": false}}
	  ]
	}`)
	result := Build(Options{
		Models:     document,
		Credential: credentialLookup(routingCredentials()),
		Artifacts:  openArtifactStore(t),
		Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
	})
	tool := findTool(t, result.Tools, "image_generate")
	if tool == nil {
		t.Fatalf("image_generate is absent with a declared but disabled family: %+v", result.Families)
	}
	outcome := runToolWithMediaSelection(t, result.Tools, "image_generate",
		`{"prompt":"must not reach the wire"}`, "session-no-default",
		agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img-off", ModelID: "img-off-1"}})
	requireConfigFailure(t, outcome)
	if got := len(server.snapshot()); got != 0 {
		t.Fatalf("provider requests = %+v, want none", server.snapshot())
	}
}

func requestsFor(requests []recordedRequest, path string) []recordedRequest {
	var out []recordedRequest
	for _, request := range requests {
		if request.Path == path {
			out = append(out, request)
		}
	}
	return out
}
