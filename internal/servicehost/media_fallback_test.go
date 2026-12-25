package servicehost

// The production media-fallback seam (issue jixoai/keel#133, PR2 delta review).
// The P1 fix is only effective if newPiLoopFactory wires runner.MediaFallbacks
// when a binding reader is present. This test boots the runtime with that
// reader and proves the seam is non-nil and returns a typed config failure for a
// Bot selection whose family the host cannot wire, with zero provider requests.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/loadout"
)

func mediaFallbackTextDocument(serverURL string) string {
	return strings.ReplaceAll(`{
	  "providers": [
	    {"id": "tenant-gw", "name": "tenant-gw",
	     "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example.invalid/v1"},
	     "access": {"type": "api-key", "env": "TENANT_GW_KEY"},
	     "modelIds": ["deepseek-v4.1-flash"]}
	  ],
	  "selection": {"providerId": "tenant-gw", "modelId": "deepseek-v4.1-flash"}
	}`, "SERVER", serverURL)
}

func bootMediaRuntimeWithBindingReader(t *testing.T, document string, lookup map[string]string, artifacts *layerfs.Store, reader BindingReader) *Runtime {
	t.Helper()
	st := kernel.NewMemStore()
	k := kernel.New(st, kernel.Options{})
	rt, err := Boot(context.Background(), Config{
		Seams:     Seams{Committer: k, Reader: k, Leases: k, External: k, Runs: fakeMirror{}, Logger: discardLogger()},
		Tenant:    host.TenantConfig{Models: json.RawMessage(document)},
		LLM:       testLLM(lookup, ""),
		RuntimeID: "test-runtime",
		Bindings:  BindingsOptions{Reader: reader},
		Product:   mediaProduct(t, lookup, artifacts),
	})
	if err != nil {
		t.Fatalf("Boot: %v", err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	return rt
}

func TestRuntimeWiresMediaFallbacksForABoundBotSelection(t *testing.T) {
	wire := newMediaWire(t)
	artifacts, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer artifacts.Close()
	rt := bootMediaRuntimeWithBindingReader(t,
		mediaFallbackTextDocument(wire.server.URL),
		map[string]string{"TENANT_GW_KEY": "gw-key"}, artifacts, &fakeBindingReader{})

	instance, ok := rt.engine.Lookup(loadout.ServicePiLoop)
	if !ok {
		t.Fatal("the runtime has no pi-loop instance")
	}
	loop, ok := instance.(*loopService)
	if !ok {
		t.Fatalf("pi-loop instance = %T", instance)
	}
	runner := loop.Runner()
	if runner.MediaFallbacks == nil {
		t.Fatal("runner.MediaFallbacks is nil: the production seam is not wired")
	}

	selection := agentcore.MediaSelection{
		Image: agentcore.MediaModelRef{ProviderID: "ghost", ModelID: "ghost-1"},
		Video: agentcore.MediaModelRef{ProviderID: "vid"},
	}
	tools := runner.MediaFallbacks(selection)
	if len(tools) != 2 {
		t.Fatalf("fallback tools = %d, want image+video", len(tools))
	}
	image := findServiceTool(tools, "image_generate")
	if image == nil {
		t.Fatalf("image_generate fallback missing: %v", tools)
	}
	result, err := image.Execute(context.Background(), "call", json.RawMessage(`{"prompt":"x"}`), nil)
	if err != nil {
		t.Fatalf("execute image fallback: %v", err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatalf("image fallback did not fail closed: %+v", result)
	}
	if wire.count() != 0 {
		t.Fatalf("provider requests = %d, want 0", wire.count())
	}
}

func findServiceTool(tools []agentcore.AgentTool, name string) agentcore.AgentTool {
	for _, tool := range tools {
		if tool.Name() == name {
			return tool
		}
	}
	return nil
}
