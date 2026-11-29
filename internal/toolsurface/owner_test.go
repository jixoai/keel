package toolsurface

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
)

type recordingOwnerBackend struct {
	action string
	raw    json.RawMessage
}

func (b *recordingOwnerBackend) Invoke(_ context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error) {
	b.action = action
	b.raw = append([]byte(nil), args...)
	return agentcore.AgentToolResult{
		Content: agentcore.ContentList{agentcore.NewTextContent("ok")},
	}, nil
}

func TestOwnerToolDispatchesItsClosedActions(t *testing.T) {
	backend := &recordingOwnerBackend{}
	tool := NewOwnerTool(backend)
	if tool.Name() != Owner {
		t.Fatalf("name = %q", tool.Name())
	}
	for _, action := range []string{ActionCreateBot, ActionCreateTeam, ActionListBots, ActionListTeams} {
		args, _ := json.Marshal(map[string]any{"action": action, "name": "x"})
		if _, err := tool.Execute(context.Background(), "call-1", args, nil); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if backend.action != action {
			t.Fatalf("backend action = %q, want %q", backend.action, action)
		}
	}
	if tool.ExecutionMode() != agentcore.ToolExecutionSequential {
		t.Fatal("owner identity writes must run sequentially")
	}
}

func TestOwnerToolUnknownActionIsTyped(t *testing.T) {
	tool := NewOwnerTool(&recordingOwnerBackend{})
	result, err := tool.Execute(context.Background(), "call-1",
		json.RawMessage(`{"action":"delete_everything"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("unknown action did not produce an error result")
	}
	document, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %T", result.StructuredContent)
	}
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != CodeUnknownAction {
		t.Fatalf("code = %v, want %s", inner["code"], CodeUnknownAction)
	}
}

func TestOwnerToolWithoutBackendIsNotWired(t *testing.T) {
	tool := NewOwnerTool(nil)
	result, err := tool.Execute(context.Background(), "call-1",
		json.RawMessage(`{"action":"list_bots"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("nil backend did not fail closed")
	}
}
