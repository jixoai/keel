package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/mediawiring"
)

// staticTool is a minimal host tool used to prove a host-served name wins over
// the media fallback.
type staticTool struct {
	name string
}

func (t staticTool) Name() string            { return t.name }
func (t staticTool) Description() string     { return "static test tool" }
func (t staticTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t staticTool) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}
func (t staticTool) Execute(context.Context, string, json.RawMessage, agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	return agentcore.AgentToolResult{Content: agentcore.ContentList{agentcore.NewTextContent("host tool")}}, nil
}

func fallbackFailure(t *testing.T, tool agentcore.AgentTool) mediaadapter.ToolFailure {
	t.Helper()
	result, err := tool.Execute(context.Background(), "call", json.RawMessage(`{"prompt":"x"}`), nil)
	if err != nil {
		t.Fatalf("execute %s: %v", tool.Name(), err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatalf("%s did not fail closed: %+v", tool.Name(), result)
	}
	text, ok := result.Content[0].(agentcore.TextContent)
	if !ok {
		t.Fatalf("%s content = %T", tool.Name(), result.Content[0])
	}
	var failure mediaadapter.ToolFailure
	if err := json.Unmarshal([]byte(text.Text), &failure); err != nil {
		t.Fatalf("decode %s failure: %v (%s)", tool.Name(), err, text.Text)
	}
	if failure.ErrorType != string(mediaadapter.KindConfig) {
		t.Fatalf("%s error_type = %q, want config", tool.Name(), failure.ErrorType)
	}
	return failure
}

// TestToolsForRunAddsFailClosedMediaToolForUnwiredSelection is the P1 review
// fix: a Bot selection whose family the host did not wire must still expose the
// media tool, and the call must return the typed config error (not "unknown
// tool"). No provider exists in this test, so no request is possible.
func TestToolsForRunAddsFailClosedMediaToolForUnwiredSelection(t *testing.T) {
	r := &Runner{Logger: discardLog(), MediaFallbacks: mediawiring.FailClosedMediaTools}

	selection := agentcore.MediaSelection{
		Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"},
		Video: agentcore.MediaModelRef{ProviderID: "vid-bot"},
	}
	registry, err := r.toolsForRun(RunSurface{
		AgentID: "bot_media",
		ToolIDs: map[string]bool{"image_generate": true, "video_generate": true},
		Media:   selection,
	}, "session-fallback")
	if err != nil {
		t.Fatalf("toolsForRun: %v", err)
	}
	image, ok := registry.Get("image_generate")
	if !ok {
		t.Fatal("image_generate fallback is missing from the attempt registry")
	}
	if failure := fallbackFailure(t, image); failure.Error == "" {
		t.Fatal("image fallback failure has no message")
	}
	video, ok := registry.Get("video_generate")
	if !ok {
		t.Fatal("video_generate fallback is missing from the attempt registry")
	}
	if failure := fallbackFailure(t, video); failure.Error == "" {
		t.Fatal("video fallback failure has no message")
	}
}

func TestToolsForRunKeepsPrePR2AbsentFamilyWithoutSelection(t *testing.T) {
	r := &Runner{Logger: discardLog(), MediaFallbacks: mediawiring.FailClosedMediaTools}
	registry, err := r.toolsForRun(RunSurface{
		AgentID: "bot_media",
		ToolIDs: map[string]bool{"image_generate": true},
	}, "session-no-selection")
	if err != nil {
		t.Fatalf("toolsForRun: %v", err)
	}
	if _, ok := registry.Get("image_generate"); ok {
		t.Fatal("a zero media selection must not manufacture a media tool")
	}
}

func TestToolsForRunHonorsTheHarnessWhitelistForFallbacks(t *testing.T) {
	r := &Runner{Logger: discardLog(), MediaFallbacks: mediawiring.FailClosedMediaTools}
	registry, err := r.toolsForRun(RunSurface{
		AgentID: "bot_media",
		ToolIDs: map[string]bool{"image_generate": false},
		Media: agentcore.MediaSelection{
			Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"},
		},
	}, "session-not-granted")
	if err != nil {
		t.Fatalf("toolsForRun: %v", err)
	}
	if _, ok := registry.Get("image_generate"); ok {
		t.Fatal("the fallback must not grant a tool the Harness did not grant")
	}
}

func TestToolsForRunPrefersAHostServedMediaTool(t *testing.T) {
	host := agenttool.NewToolRegistry()
	if err := host.Register(staticTool{name: "image_generate"}); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Logger: discardLog(), MediaFallbacks: mediawiring.FailClosedMediaTools, Tools: host}
	registry, err := r.toolsForRun(RunSurface{
		AgentID: "bot_media",
		ToolIDs: map[string]bool{"image_generate": true},
		Media: agentcore.MediaSelection{
			Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"},
		},
	}, "session-host-wins")
	if err != nil {
		t.Fatalf("toolsForRun: %v", err)
	}
	tool, ok := registry.Get("image_generate")
	if !ok {
		t.Fatal("image_generate missing")
	}
	result, err := tool.Execute(context.Background(), "call", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatal("the host-served tool was replaced by the fail-closed fallback")
	}
}

// TestSurfaceMediaSelectionClearsParentContext pins the P2-5 review fix: an
// attempt with no Bot media choice stamps the zero value, so a parent context's
// selection (for example an out-of-band caller) cannot leak into this attempt.
func TestSurfaceMediaSelectionClearsParentContext(t *testing.T) {
	parent := agentcore.WithMediaSelection(context.Background(), agentcore.MediaSelection{
		Image: agentcore.MediaModelRef{ProviderID: "img-bot", ModelID: "img-bot-1"},
	})
	child := withSurfaceMediaSelection(parent, RunSurface{})
	got, ok := agentcore.MediaSelectionFromContext(child)
	if !ok {
		t.Fatal("the child attempt must stamp its own (zero) media selection")
	}
	if !got.IsZero() {
		t.Fatalf("child media selection = %+v, want zero (family default)", got)
	}
}

// TestFailClosedMediaToolFillsAHostBuildWithoutTheFamily pins the full P1
// chain: the host Build has no image tool (absent family), the Bot still selects
// one, and the attempt surface gains the fail-closed tool instead of reporting
// an unknown tool.
func TestFailClosedMediaToolFillsAHostBuildWithoutTheFamily(t *testing.T) {
	built := mediawiring.Build(mediawiring.Options{Models: json.RawMessage(`{"providers": []}`)})
	if tool := findToolNamed(built.Tools, "image_generate"); tool != nil {
		t.Fatalf("the host must not wire image_generate for an absent family: %+v", built.Families)
	}
	r := &Runner{Logger: discardLog(), MediaFallbacks: mediawiring.FailClosedMediaTools}
	registry, err := r.toolsForRun(RunSurface{
		AgentID: "bot_media",
		ToolIDs: map[string]bool{"image_generate": true},
		Media: agentcore.MediaSelection{
			Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"},
		},
	}, "session-absent-family")
	if err != nil {
		t.Fatalf("toolsForRun: %v", err)
	}
	image, ok := registry.Get("image_generate")
	if !ok {
		t.Fatal("the attempt surface lost image_generate")
	}
	fallbackFailure(t, image)
}

func findToolNamed(tools []agentcore.AgentTool, name string) agentcore.AgentTool {
	for _, tool := range tools {
		if tool.Name() == name {
			return tool
		}
	}
	return nil
}

func TestToolsForRunDoesNotDuplicateTeamDelegationPrimitive(t *testing.T) {
	host := agenttool.NewToolRegistry()
	if err := host.Register(staticTool{name: SpawnToolName}); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Logger: discardLog(), Tools: host}
	registry, err := r.toolsForRun(RunSurface{
		AgentID:  "captain",
		TeamMode: true,
		ToolIDs:  map[string]bool{SpawnToolName: true},
	}, "session-team")
	if err != nil {
		t.Fatalf("toolsForRun: %v", err)
	}
	if _, ok := registry.Get(SpawnToolName); !ok {
		t.Fatal("the team delegation primitive is missing")
	}
}

// TestFailClosedMediaToolFillsAHostBuildWithoutExecutableFamily closes the
// disabled-only and demo-only cases through the runner: Build leaves the family
// unwired (pre-PR2), and a Bot selection still gets the typed config tool.
func TestFailClosedMediaToolFillsAHostBuildWithoutExecutableFamily(t *testing.T) {
	tests := []struct {
		name      string
		models    string
		selection agentcore.MediaSelection
	}{
		{
			name: "disabled-only family",
			models: `{
			  "providers": [
			    {"id": "img-off", "type": "image",
			     "api": {"type": "openai-chat-completions", "baseUrl": "https://img.example.invalid/v1"},
			     "access": {"type": "api-key", "env": "IMG_OFF_KEY"},
			     "modelIds": ["img-off-1"]}
			  ],
			  "modelRules": [{"match": "img-off-1", "config": {"enabled": false}}]
			}`,
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "img-off", ModelID: "img-off-1"}},
		},
		{
			name: "demo-only family",
			models: `{
			  "providers": [
			    {"id": "demo-img", "type": "image",
			     "api": {"type": "demo"},
			     "access": {"type": "none"},
			     "modelIds": ["demo-img-1"]}
			  ]
			}`,
			selection: agentcore.MediaSelection{Image: agentcore.MediaModelRef{ProviderID: "demo-img", ModelID: "demo-img-1"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			built := mediawiring.Build(mediawiring.Options{Models: json.RawMessage(test.models)})
			if tool := findToolNamed(built.Tools, "image_generate"); tool != nil {
				t.Fatalf("the host must not wire image_generate: %+v", built.Families)
			}
			r := &Runner{Logger: discardLog(), MediaFallbacks: mediawiring.FailClosedMediaTools}
			registry, err := r.toolsForRun(RunSurface{
				AgentID: "bot_media",
				ToolIDs: map[string]bool{"image_generate": true},
				Media:   test.selection,
			}, "session-unwired-family")
			if err != nil {
				t.Fatalf("toolsForRun: %v", err)
			}
			image, ok := registry.Get("image_generate")
			if !ok {
				t.Fatal("the attempt surface lost image_generate")
			}
			fallbackFailure(t, image)
		})
	}
}

func TestToolsForRunWithoutBindingKeepsTheHostRegistry(t *testing.T) {
	host := agenttool.NewToolRegistry()
	if err := host.Register(staticTool{name: "echo"}); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Logger: discardLog(), MediaFallbacks: mediawiring.FailClosedMediaTools, Tools: host}
	registry, err := r.toolsForRun(RunSurface{
		Media: agentcore.MediaSelection{
			Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"},
		},
	}, "session-no-binding")
	if err != nil {
		t.Fatalf("toolsForRun: %v", err)
	}
	if registry != host {
		t.Fatal("a run without a binding must keep the host registry, not filter it")
	}
}
