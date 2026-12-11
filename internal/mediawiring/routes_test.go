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
	"github.com/jixoai/keel/internal/modelcfg"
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
	if got := decodeImageOutput(t, image).Model; got != "img-default-1" {
		t.Fatalf("image tool.result.model = %q, want img-default-1", got)
	}
	video := runTool(t, result.Tools, "video_generate", `{"prompt":"a paper boat"}`, "session-default-video")
	if video.IsError {
		t.Fatalf("video_generate failed: %s", contentText(t, video.Result))
	}
	if got := decodeVideoOutput(t, video).Model; got != "vid-default-1" {
		t.Fatalf("video tool.result.model = %q, want vid-default-1", got)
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
	if got := decodeImageOutput(t, image).Model; got != "img-bot-1" {
		t.Fatalf("image tool.result.model = %q, want img-bot-1", got)
	}
	video := runToolWithMediaSelection(t, result.Tools, "video_generate",
		`{"prompt":"a paper boat"}`, "session-bot-video", selection)
	if video.IsError {
		t.Fatalf("video_generate failed: %s", contentText(t, video.Result))
	}
	if got := decodeVideoOutput(t, video).Model; got != "vid-bot-1" {
		t.Fatalf("video tool.result.model = %q, want vid-bot-1", got)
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

// TestBuildOmitsFamilyWithoutExecutableDefault pins the pre-PR2 host behavior:
// a family whose only model is disabled has no executable default, so the host
// does not wire its tool. The per-attempt fallback (not Build) is what gives a
// Bot selection a typed config error; see the agent fallback tests.
func TestBuildOmitsFamilyWithoutExecutableDefault(t *testing.T) {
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
	if tool := findTool(t, result.Tools, "image_generate"); tool != nil {
		t.Fatalf("image_generate must not be wired without an executable default: %+v", result.Families)
	}
	if result.Families[FamilyImage].Configured || result.Families[FamilyImage].Wired {
		t.Fatalf("image state = %+v, want absent", result.Families[FamilyImage])
	}
	if got := len(server.snapshot()); got != 0 {
		t.Fatalf("provider requests = %+v, want none", server.snapshot())
	}
}

// TestMediaSelectionExecutesStoredModelOutsideWriteSurfaceFlags pins the
// accepted runtime boundary: the write surface requires provider selectable and
// model executable, but a stored reference may predate those flags. The runtime
// checks the wire facts (provider executable, model enabled, credential), so a
// minimal model still executes.
func TestMediaSelectionExecutesStoredModelOutsideWriteSurfaceFlags(t *testing.T) {
	server := newMediaServer(t)
	document := json.RawMessage(strings.Replace(
		string(mediaRoutingDocument(server.server.URL)),
		`"modelRules": [`,
		`"modelRules": [{"match": "img-bot-1", "config": {"properties": null, "options": null}},`,
		1))
	// Prove the fixture really is outside the write-surface gates: the provider
	// is executable, but neither it nor the model is selectable/complete.
	resolved, err := resolve(Options{Models: document})
	if err != nil {
		t.Fatal(err)
	}
	var provider modelcfg.ProviderView
	var model modelcfg.ModelView
	for _, candidate := range resolved.resolution.Providers {
		if candidate.ProviderID != "img-bot" {
			continue
		}
		provider = candidate
		for _, candidateModel := range candidate.Models {
			if candidateModel.ModelID == "img-bot-1" {
				model = candidateModel
			}
		}
	}
	if !provider.Executable || !model.Enabled {
		t.Fatalf("fixture must be wire-executable: provider=%+v model=%+v", provider, model)
	}
	if provider.Selectable || model.Executable || model.Selectable {
		t.Fatalf("fixture must be outside the write-surface gates: provider=%+v model=%+v", provider, model)
	}
	result := Build(Options{
		Models:     document,
		Credential: credentialLookup(routingCredentials()),
		Artifacts:  openArtifactStore(t),
		Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
	})
	selection := agentcore.MediaSelection{
		Image: agentcore.MediaModelRef{ProviderID: "img-bot", ModelID: "img-bot-1"},
	}
	outcome := runToolWithMediaSelection(t, result.Tools, "image_generate",
		`{"prompt":"a lighthouse"}`, "session-stored-minimal", selection)
	if outcome.IsError {
		t.Fatalf("a stored reference outside the write-surface flags must still execute: %s", contentText(t, outcome.Result))
	}
	if got := decodeImageOutput(t, outcome).Model; got != "img-bot-1" {
		t.Fatalf("tool.result.model = %q, want img-bot-1", got)
	}
}

// TestFailClosedMediaToolsShapes pins the per-attempt fallback tool: real names
// and schemas, a typed config failure for every call, and an "incomplete"
// reason for a stored half reference. It never needs a provider.
func TestFailClosedMediaToolsShapes(t *testing.T) {
	tools := FailClosedMediaTools(agentcore.MediaSelection{
		Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"},
		Video: agentcore.MediaModelRef{ProviderID: "vid-bot"},
	})
	if len(tools) != 2 {
		t.Fatalf("fallback tools = %d, want image+video", len(tools))
	}
	image := findTool(t, tools, "image_generate")
	if image == nil {
		t.Fatalf("image fallback missing: %v", tools)
	}
	imageOutcome := runTool(t, tools, "image_generate", `{"prompt":"x"}`, "session-fallback")
	imageFailure := requireConfigFailure(t, imageOutcome)
	if !strings.Contains(imageFailure.Error, "ghost/ghost-1") {
		t.Fatalf("image fallback error = %q", imageFailure.Error)
	}
	video := findTool(t, tools, "video_generate")
	if video == nil {
		t.Fatalf("video fallback missing: %v", tools)
	}
	videoOutcome := runTool(t, tools, "video_generate", `{"prompt":"x"}`, "session-fallback")
	videoFailure := requireConfigFailure(t, videoOutcome)
	if !strings.Contains(videoFailure.Error, "incomplete") {
		t.Fatalf("video fallback error = %q, want incomplete", videoFailure.Error)
	}
}

func decodeImageOutput(t *testing.T, outcome agentcore.AgentToolCallOutcome) mediaadapter.ImageToolOutput {
	t.Helper()
	var output mediaadapter.ImageToolOutput
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &output); err != nil {
		t.Fatalf("decode image output: %v", err)
	}
	return output
}

func decodeVideoOutput(t *testing.T, outcome agentcore.AgentToolCallOutcome) mediaadapter.VideoToolOutput {
	t.Helper()
	var output mediaadapter.VideoToolOutput
	if err := json.Unmarshal([]byte(contentText(t, outcome.Result)), &output); err != nil {
		t.Fatalf("decode video output: %v", err)
	}
	return output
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

// TestFailClosedMediaToolsCoverUnwiredFamilies pins the P1 review cases where
// the host cannot wire a family at all: a live provider whose selected model was
// removed, an absent family, and a demo-only family. Build stays pre-PR2 (no
// tool), while the per-attempt fallback keeps the capability and fails typed.
func TestFailClosedMediaToolsCoverUnwiredFamilies(t *testing.T) {
	tests := []struct {
		name      string
		models    json.RawMessage
		selection agentcore.MediaSelection
		wantIn    string
	}{
		{
			name: "provider alive but selected model removed",
			models: json.RawMessage(`{
			  "providers": [
			    {"id": "img", "type": "image",
			     "api": {"type": "openai-chat-completions", "baseUrl": "SERVER"},
			     "access": {"type": "api-key", "env": "IMG_BOT_KEY"},
			     "modelIds": []}
			  ]
			}`),
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img", ModelID: "img-bot-1"}},
			wantIn:    "not available",
		},
		{
			name:      "family absent",
			models:    json.RawMessage(`{"providers": []}`),
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"}},
			wantIn:    "not available",
		},
		{
			name: "demo-only family",
			models: json.RawMessage(`{
			  "providers": [
			    {"id": "demo-img", "type": "image",
			     "api": {"type": "demo"},
			     "access": {"type": "none"},
			     "modelIds": ["demo-img-1"]}
			  ]
			}`),
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "demo-img", ModelID: "demo-img-1"}},
			wantIn:    "not available",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newMediaServer(t)
			document := json.RawMessage(strings.ReplaceAll(string(test.models), "SERVER", server.server.URL))
			result := Build(Options{
				Models:     document,
				Credential: credentialLookup(routingCredentials()),
				Artifacts:  openArtifactStore(t),
				Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
			})
			if tool := findTool(t, result.Tools, "image_generate"); tool != nil {
				t.Fatalf("the host must not wire image_generate for this document: %+v", result.Families)
			}
			tools := FailClosedMediaTools(test.selection)
			image := findTool(t, tools, "image_generate")
			if image == nil {
				t.Fatalf("the per-attempt fallback is missing: %v", tools)
			}
			failure := requireConfigFailure(t, runTool(t, tools, "image_generate", `{"prompt":"x"}`, "session-unwired"))
			if !strings.Contains(failure.Error, test.wantIn) {
				t.Fatalf("fallback error = %q, want %q", failure.Error, test.wantIn)
			}
			if got := len(server.snapshot()); got != 0 {
				t.Fatalf("provider requests = %+v, want none", server.snapshot())
			}
		})
	}
}

// TestMediaCredentialsResolveOnlyWhenARouteIsUsed is the P2-1 review fix: Build
// records route metadata without touching the credential resolver, and one tool
// call resolves exactly the selected route's credential.
func TestMediaCredentialsResolveOnlyWhenARouteIsUsed(t *testing.T) {
	server := newMediaServer(t)
	base := credentialLookup(routingCredentials())
	calls := 0
	credential := func(access modelcfg.Access) (string, string) {
		calls++
		return base(access)
	}
	result := Build(Options{
		Models:     mediaRoutingDocument(server.server.URL),
		Credential: credential,
		Artifacts:  openArtifactStore(t),
		Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
	})
	if calls != 0 {
		t.Fatalf("Build resolved %d credentials; it must only record route metadata", calls)
	}
	outcome := runToolWithMediaSelection(t, result.Tools, "image_generate",
		`{"prompt":"a lighthouse"}`, "session-lazy-credential",
		agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img-bot", ModelID: "img-bot-1"}})
	if outcome.IsError {
		t.Fatalf("image_generate failed: %s", contentText(t, outcome.Result))
	}
	if calls != 1 {
		t.Fatalf("credential calls = %d, want exactly the selected route", calls)
	}
}
