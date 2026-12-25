package toolsurface

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
)

// The model-facing owner schema must expose the capability boundary as data:
// the action property is an enum of the closed set, not a free-form string.
func TestOwnerSchemaEnumeratesClosedActionSet(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(ownerSchema(), &schema); err != nil {
		t.Fatal(err)
	}
	action, ok := schema.Properties["action"]
	if !ok {
		t.Fatal("owner schema has no action property")
	}
	if len(action.Enum) != len(ownerActions) {
		t.Fatalf("enum = %v, want %v", action.Enum, ownerActions)
	}
	for index, want := range ownerActions {
		if action.Enum[index] != want {
			t.Fatalf("enum[%d] = %q, want %q", index, action.Enum[index], want)
		}
	}
}

// The harness-enforced schema MUST leave action open: an enum there would be
// rejected by generic validation before Execute and replace the typed owner
// envelope (code, availableActions, hint, next_action) with an untyped
// ValidationErrorResult whose structured content is null.
func TestOwnerValidationSchemaLeavesActionOpen(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(ownerValidationSchema(), &schema); err != nil {
		t.Fatal(err)
	}
	action, ok := schema.Properties["action"]
	if !ok {
		t.Fatal("owner validation schema has no action property")
	}
	if len(action.Enum) != 0 {
		t.Fatalf("validation action enum = %v, want no enum (it would preempt the typed unknown_action envelope)", action.Enum)
	}
	if got := agenttool.ValidationSchemaOf(NewOwnerTool(nil)); string(got) != string(ownerValidationSchema()) {
		t.Fatalf("NewOwnerTool validation schema = %s, want the open schema", got)
	}
	if got := agenttool.ValidationSchemaOf(&actionTool{schema: ownerSchema()}); string(got) != string(ownerSchema()) {
		t.Fatal("a tool without a validation schema must fall back to its advertised schema")
	}
	if got := agenttool.ValidationSchemaOf(&gatedTool{inner: NewOwnerTool(nil)}); string(got) != string(ownerValidationSchema()) {
		t.Fatal("the taskId gate must forward the inner validation schema")
	}
}

// The description must state the closed set and the "not supported -> use X"
// mapping in prose as well, because a model reading the description (not the
// schema) still needs the capability boundary.
func TestOwnerDescriptionStatesCapabilityBoundary(t *testing.T) {
	description := NewOwnerTool(nil).Description()
	for _, want := range []string{
		"closed action set", "These are the ONLY supported operations",
		"Not supported -> use", "NEVER create_bot with an existing botId",
		"hint", "next_action", "state",
	} {
		if !strings.Contains(description, want) {
			t.Fatalf("owner description is missing %q", want)
		}
	}
	for _, action := range ownerActions {
		if !strings.Contains(description, action) {
			t.Fatalf("owner description is missing action %q", action)
		}
	}
}

// The description's copy-paste example is guidance too. It must not show a
// partial permissions list: following it verbatim would replace the stored set
// and silently revoke keys the Bot still holds.
func TestOwnerDescriptionExampleDoesNotReplacePermissions(t *testing.T) {
	description := NewOwnerTool(nil).Description()
	if strings.Contains(description, `permissions:["file.read"]`) {
		t.Fatal("owner description shows a partial permissions example; copying it would revoke existing keys")
	}
	for _, want := range []string{"omits permissions", "replaces the stored set", "every key the Bot already holds"} {
		if !strings.Contains(description, want) {
			t.Fatalf("owner description does not explain the additive permission repair %q", want)
		}
	}
}

// Feedback merges into the existing envelope: no field is renamed, and the
// model-visible text is the same document as StructuredContent.
func TestErrorResultWithFeedbackPreservesEnvelope(t *testing.T) {
	result, err := ErrorResultWithFeedback(CodeConflict, Owner, "bot \"x\" already exists",
		map[string]any{"botId": "x"},
		ToolFeedback{
			Hint: "use update_bot",
			NextAction: NextAction(Owner, ActionUpdateBot, map[string]any{
				"action": ActionUpdateBot, "botId": "x",
			}),
		})
	if err != nil {
		t.Fatal(err)
	}
	document, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %T", result.StructuredContent)
	}
	problem, ok := document["error"].(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v", document)
	}
	if problem["code"] != CodeConflict || problem["tool"] != Owner ||
		problem["message"] != "bot \"x\" already exists" || problem["botId"] != "x" {
		t.Fatalf("existing envelope fields changed: %+v", problem)
	}
	if problem["hint"] != "use update_bot" {
		t.Fatalf("hint = %v", problem["hint"])
	}
	next, ok := problem["next_action"].(*ToolNextAction)
	if !ok || next.Action != ActionUpdateBot {
		t.Fatalf("next_action = %#v", problem["next_action"])
	}
	text := agentcore.ContentToText(result.Content)
	for _, want := range []string{"\"code\":\"conflict\"", "\"hint\":\"use update_bot\"", "\"next_action\""} {
		if !strings.Contains(text, want) {
			t.Fatalf("text content = %s, missing %s", text, want)
		}
	}
}

// Success feedback only adds state; the action's own keys stay untouched.
func TestWithFeedbackAddsStateWithoutRenaming(t *testing.T) {
	document := map[string]any{"bot": map[string]any{"botId": "x", "tools": []string{"read"}}}
	state := &ToolState{Changed: []string{"permissions"}, Values: map[string]any{"botId": "x"}}
	merged := WithFeedback(document, ToolFeedback{Hint: "updated", State: state})
	if merged["hint"] != "updated" {
		t.Fatalf("hint = %v", merged["hint"])
	}
	bot, ok := merged["bot"].(map[string]any)
	if !ok || bot["botId"] != "x" {
		t.Fatalf("existing success document changed: %+v", merged)
	}
	if merged["state"] != state {
		t.Fatalf("state = %#v", merged["state"])
	}
}

// Unknown actions remain typed and now teach the closed set in prose.
func TestUnknownActionCarriesHint(t *testing.T) {
	tool := NewOwnerTool(&refusingOwnerBackend{})
	result, err := tool.Execute(context.Background(), "call-1",
		json.RawMessage(`{"action":"delete_everything"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	document, _ := result.StructuredContent.(map[string]any)
	problem, _ := document["error"].(map[string]any)
	if problem["code"] != CodeUnknownAction {
		t.Fatalf("code = %v", problem["code"])
	}
	hint, _ := problem["hint"].(string)
	if !strings.Contains(hint, "closed action set") || !strings.Contains(hint, ActionUpdateBot) {
		t.Fatalf("unknown-action hint does not teach the set: %q", hint)
	}
	available, ok := problem["availableActions"].([]string)
	if !ok || len(available) != len(ownerActions) {
		t.Fatalf("availableActions = %#v", problem["availableActions"])
	}
}
