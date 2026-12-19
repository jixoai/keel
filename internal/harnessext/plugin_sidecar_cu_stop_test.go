package harnessext

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/gateway"
	"github.com/jixoai/keel/internal/pluginpkg"
)

// TestSidecarDispatchStopGateReturnsEStopped proves the loader path (qualified
// tool name -> toolSpec.Execute -> gate) refuses a latched computer_use before
// touching the child/connection. The loader intentionally has no live sidecar
// instance: reaching clientOf would return a "plugin not loaded" error instead
// of the typed E_STOPPED receipt.
func TestSidecarDispatchStopGateReturnsEStopped(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session, RunID: "run-1"}
	controller := NewCUStopController()
	controller.RunStarted(scope)
	controller.MarkStopped(CUStop{Code: CUStopUserTakeover, Reason: "user_input"})

	loader := NewSidecarLoader(SidecarOptions{CUController: controller})
	manifest := &pluginpkg.Manifest{ID: "keel.computer-use", Version: "1.0.0"}
	spec := loader.toolSpec(manifest, gateway.ToolDefinition{
		Name:        "computer_use",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}, "keel_computer-use_computer_use", false)

	ctx := WithRunScope(context.Background(), scope)
	result, err := spec.Execute(ctx, "call-latched", json.RawMessage(
		`{"command":{"name":"act.vision.click","task_id":"task-1/wechat"}}`), nil)
	if err != nil {
		t.Fatalf("latched dispatch returned a Go error instead of E_STOPPED: %v", err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("latched dispatch is not an error result")
	}
	text := result.Content[0].(agentcore.TextContent).Text
	if !strings.Contains(text, "E_STOPPED") || !strings.Contains(text, "user_takeover") {
		t.Fatalf("receipt = %s", text)
	}
	if controller.ActiveCalls() != 0 {
		t.Fatalf("the latched call was tracked as active: %d", controller.ActiveCalls())
	}
}

// TestSidecarDispatchStopGateAllowsNormalCall proves the same qualified catalog
// path is not globally latched: without a stop, the call reaches the loader's
// normal child lookup (and here fails for "plugin not loaded"), rather than
// being short-circuited as E_STOPPED.
func TestSidecarDispatchStopGateAllowsNormalCall(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	scope := RunScope{TenantID: tenant, SessionID: session, RunID: "run-normal"}
	controller := NewCUStopController()

	loader := NewSidecarLoader(SidecarOptions{CUController: controller})
	manifest := &pluginpkg.Manifest{ID: "keel.computer-use", Version: "1.0.0"}
	spec := loader.toolSpec(manifest, gateway.ToolDefinition{
		Name:        "computer_use",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}, "keel_computer-use_computer_use", false)

	ctx := WithRunScope(context.Background(), scope)
	result, err := spec.Execute(ctx, "call-normal", json.RawMessage(
		`{"command":{"name":"act.vision.click","task_id":"task-1/wechat"}}`), nil)
	if err != nil && strings.Contains(err.Error(), "E_STOPPED") {
		t.Fatalf("normal dispatch was refused as stopped: %v", err)
	}
	for _, content := range result.Content {
		if text, ok := content.(agentcore.TextContent); ok && strings.Contains(text.Text, "E_STOPPED") {
			t.Fatalf("normal dispatch returned E_STOPPED: %s", text.Text)
		}
	}
}
