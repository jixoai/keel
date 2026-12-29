package toolsurface

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/access"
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

// refusingOwnerBackend mirrors the production owner backend's unknown-action
// contract: the aggregate tool delegates an out-of-set action so the backend
// can return the full typed envelope, not the generic validation error.
type refusingOwnerBackend struct {
	action string
}

func (b *refusingOwnerBackend) Invoke(_ context.Context, action string, _ json.RawMessage) (agentcore.AgentToolResult, error) {
	b.action = action
	result, err := ErrorResultWithFeedback(CodeUnknownAction, Owner,
		"unknown action "+action, map[string]any{"availableActions": OwnerActions()},
		ToolFeedback{
			Hint: fmt.Sprintf("owner has a closed action set; %s is not one of them. Use one of: %s. "+
				"list_bots/list_teams show current identity state and list_permissions shows the permission catalog.",
				action, strings.Join(OwnerActions(), ", ")),
			NextAction: NextAction(Owner, ActionListPermissions, map[string]any{
				"action": ActionListPermissions,
			}),
		})
	return result, err
}

func TestOwnerToolDispatchesItsClosedActions(t *testing.T) {
	backend := &recordingOwnerBackend{}
	tool := NewOwnerTool(backend)
	if tool.Name() != Owner {
		t.Fatalf("name = %q", tool.Name())
	}
	for _, action := range []string{ActionCreateBot, ActionCreateTeam, ActionListBots, ActionListTeams, ActionConfigureCU, ActionListSessions} {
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
	backend := &refusingOwnerBackend{}
	tool := NewOwnerTool(backend)
	result, err := tool.Execute(context.Background(), "call-1",
		json.RawMessage(`{"action":"delete_everything"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if backend.action != "delete_everything" {
		t.Fatalf("backend action = %q, want the out-of-set action delegated to the owner envelope", backend.action)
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
	if hint, _ := inner["hint"].(string); hint == "" {
		t.Fatalf("unknown-action envelope has no hint: %+v", inner)
	}
	if _, ok := inner["next_action"]; !ok {
		t.Fatalf("unknown-action envelope has no next_action: %+v", inner)
	}
	available, ok := inner["availableActions"].([]string)
	if !ok || len(available) != len(OwnerActions()) {
		t.Fatalf("availableActions = %#v", inner["availableActions"])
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

// TestOwnerToolSchemaAndDescriptionExposeConfigureCU pins the closed action set
// at the model boundary: the enum, the description and the permission registry
// must all name configure_cu and list_sessions, and no second builtin tool may
// appear.
func TestOwnerToolSchemaAndDescriptionExposeConfigureCU(t *testing.T) {
	tool := NewOwnerTool(nil)
	schema := string(tool.Schema())
	if !strings.Contains(schema, `"`+ActionConfigureCU+`"`) {
		t.Fatalf("owner schema does not expose %q: %s", ActionConfigureCU, schema)
	}
	if !strings.Contains(schema, `"`+ActionListSessions+`"`) {
		t.Fatalf("owner schema does not expose %q: %s", ActionListSessions, schema)
	}
	if !strings.Contains(tool.Description(), ActionConfigureCU) {
		t.Fatalf("owner description does not mention %q", ActionConfigureCU)
	}
	if !strings.Contains(tool.Description(), ActionListSessions) {
		t.Fatalf("owner description does not mention %q", ActionListSessions)
	}
	if _, ok := RequiredKey(Owner, ActionConfigureCU); !ok {
		t.Fatalf("owner.%s has no permission declaration", ActionConfigureCU)
	}
	if key, ok := RequiredKey(Owner, ActionListSessions); !ok || key != access.KeySessionRead {
		t.Fatalf("owner.%s permission = %q/%v, want %s", ActionListSessions, key, ok, access.KeySessionRead)
	}
	if got := len(BuiltinNames()); got != 11 {
		t.Fatalf("builtin tool count = %d, want the constant 11; configure_cu/list_sessions must stay owner actions", got)
	}
	actions := OwnerActions()
	foundCU, foundSessions := false, false
	for _, action := range actions {
		switch action {
		case ActionConfigureCU:
			foundCU = true
		case ActionListSessions:
			foundSessions = true
		}
	}
	if !foundCU || !foundSessions || len(actions) != 11 {
		t.Fatalf("owner actions = %v, want the ten existing actions plus %q", actions, ActionListSessions)
	}
}
