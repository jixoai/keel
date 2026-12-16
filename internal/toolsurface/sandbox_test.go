package toolsurface

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
)

type sandboxBackendFake struct {
	action string
}

func (f *sandboxBackendFake) Invoke(_ context.Context, action string, _ json.RawMessage) (agentcore.AgentToolResult, error) {
	f.action = action
	return agentcore.AgentToolResult{StructuredContent: map[string]any{"ok": true}}, nil
}

// TestSandboxToolSurface pins the product extra tool contract: the closed action
// set, the not_wired answer without a backend and the backend delegation.
func TestSandboxToolSurface(t *testing.T) {
	if names := BuiltinNames(); len(names) != 11 {
		t.Fatalf("builtin surface = %d tools, want 11 (sandbox is a product extra)", len(names))
	}
	backend := &sandboxBackendFake{}
	tool := NewSandboxTool(backend)
	if tool.Name() != Sandbox {
		t.Fatalf("tool name = %q", tool.Name())
	}
	// The model-facing description must disclose that file/command rules do not
	// confine the mapped binary's own syscalls.
	if !strings.Contains(sandboxToolDescription, "do not confine the mapped binary's own syscalls") {
		t.Fatal("sandbox tool description omits the mapped-binary syscall boundary")
	}
	result, err := tool.Execute(context.Background(), "call-1", json.RawMessage(`{"action":"mount_host"}`), nil)
	if err != nil {
		t.Fatalf("unknown action err = %v", err)
	}
	problem := toolErrorDocument(t, result)
	if problem["code"] != CodeUnknownAction {
		t.Fatalf("unknown action code = %v", problem["code"])
	}
	if backend.action != "" {
		t.Fatalf("backend saw %q, want no call", backend.action)
	}

	result, err = tool.Execute(context.Background(), "call-2", json.RawMessage(`{"action":"list"}`), nil)
	if err != nil {
		t.Fatalf("list err = %v", err)
	}
	if backend.action != ActionList {
		t.Fatalf("backend action = %q, want list", backend.action)
	}
	if result.IsError != nil {
		t.Fatalf("list result is an error: %+v", result)
	}

	result, err = tool.Execute(context.Background(), "call-3",
		json.RawMessage(`{"action":"decide","requestId":"req-1","decision":"deny","reason":"no"}`), nil)
	if err != nil {
		t.Fatalf("decide err = %v", err)
	}
	if backend.action != ActionDecide {
		t.Fatalf("backend action = %q, want decide", backend.action)
	}
	if result.IsError != nil {
		t.Fatalf("decide result is an error: %+v", result)
	}
}

func TestSandboxToolWithoutBackend(t *testing.T) {
	tool := NewSandboxTool(nil)
	result, err := tool.Execute(context.Background(), "call-1", json.RawMessage(`{"action":"run","sandbox":"x","command":"ls"}`), nil)
	if err != nil {
		t.Fatalf("execute err = %v", err)
	}
	problem := toolErrorDocument(t, result)
	if problem["code"] != CodeNotWired {
		t.Fatalf("code = %v, want %s", problem["code"], CodeNotWired)
	}
}

func toolErrorDocument(t *testing.T, result agentcore.AgentToolResult) map[string]any {
	t.Helper()
	document, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v", result.StructuredContent)
	}
	problem, ok := document["error"].(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v, want an error document", document)
	}
	return problem
}
