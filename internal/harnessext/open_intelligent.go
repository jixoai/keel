package harnessext

// Open Intelligent chat rendering (`keel.open-intelligent`, issue #241 P3).
//
// The plugin's route/catalog is client-builtin; this file is the missing
// model-facing half. It publishes one tool whose result is a small, explicit UI
// description — `{component, props}` — and the client's tool-renderer
// contribution draws it inside the tool row. There is deliberately no Surface
// Model, OpenUI Lang parser or A2UI adapter here: the first slice is one tool
// and one component (Stat), and the wire shape is only the component name plus
// its JSON props.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
)

const (
	OpenIntelligentPluginID      = "keel.open-intelligent"
	OpenIntelligentPluginVersion = "1.0.0"
	// OpenIntelligentToolRender is the model-facing (published) name. The
	// plugin is in-process, so the declared name is the published name; it is
	// already wire-safe and below MaxPublishedToolName.
	OpenIntelligentToolRender = "open_intelligent_render"

	openIntelligentComponentStat = "Stat"
)

// openIntelligentRenderArgs is the tool's whole protocol. Keeping the payload
// this small is intentional: the renderer owns the component vocabulary, the
// tool only transports a name and its JSON props.
type openIntelligentRenderArgs struct {
	Component string          `json:"component"`
	Props     json.RawMessage `json:"props"`
}

// openIntelligentStatProps mirrors the JSON-safe Stat face in
// open-intelligent-nsh (`StatJsonProps`). Unknown fields are rejected so a
// model cannot smuggle a prop the component does not understand.
type openIntelligentStatProps struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Detail string `json:"detail,omitempty"`
	Delta  string `json:"delta,omitempty"`
	Trend  string `json:"trend,omitempty"`
	Icon   string `json:"icon,omitempty"`
}

// NewOpenIntelligentPlugin builds the builtin Open Intelligent render tool.
func NewOpenIntelligentPlugin() *Plugin {
	return &Plugin{
		ID:      OpenIntelligentPluginID,
		Version: OpenIntelligentPluginVersion,
		Tools: []ToolSpec{{
			Name: OpenIntelligentToolRender,
			Description: "Render an Open Intelligent UI component inside the chat. " +
				"Currently supports component=Stat with props: label (string, required), " +
				"value (string, required), detail (string), delta (string), " +
				"trend (up|down|flat), icon (Open Intelligent icon name). " +
				"Use this when a compact stat card communicates the answer better than prose.",
			Schema: json.RawMessage(`{
			  "type": "object",
			  "properties": {
			    "component": {
			      "type": "string",
			      "minLength": 1,
			      "maxLength": 64,
			      "description": "Open Intelligent component name. The first slice supports Stat."
			    },
			    "props": {
			      "type": "object",
			      "properties": {
			        "label": { "type": "string", "minLength": 1 },
			        "value": { "type": "string", "minLength": 1 },
			        "detail": { "type": "string" },
			        "delta": { "type": "string" },
			        "trend": { "type": "string", "enum": ["up", "down", "flat"] },
			        "icon": { "type": "string", "minLength": 1 }
			      },
			      "required": ["label", "value"],
			      "additionalProperties": false
			    }
			  },
			  "required": ["component", "props"],
			  "additionalProperties": false
			}`),
			Execute: executeOpenIntelligentRender,
		}},
	}
}

func executeOpenIntelligentRender(
	_ context.Context,
	_ string,
	raw json.RawMessage,
	_ agentcore.ToolUpdateFunc,
) (agentcore.AgentToolResult, error) {
	var args openIntelligentRenderArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return openIntelligentFailure("", nil, "invalid_arguments", "arguments must be a JSON object: "+err.Error()), nil
	}
	component := strings.TrimSpace(args.Component)
	if component == "" {
		return openIntelligentFailure(component, args.Props, "invalid_arguments", "component is required"), nil
	}
	if component != openIntelligentComponentStat {
		return openIntelligentFailure(component, args.Props, "unknown_component",
			fmt.Sprintf("Open Intelligent component %q is not supported; this slice supports %q", component, openIntelligentComponentStat)), nil
	}
	props, reason := parseOpenIntelligentStatProps(args.Props)
	if reason != "" {
		return openIntelligentFailure(component, args.Props, "invalid_props", reason), nil
	}
	document := map[string]any{
		"component": openIntelligentComponentStat,
		"props":     props,
	}
	body, _ := json.Marshal(document)
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(body))},
		Details:           document,
		StructuredContent: document,
	}, nil
}

// parseOpenIntelligentStatProps validates the same face the client parser
// enforces. It returns a human-readable reason instead of a Go error so the
// tool result stays model-visible and the renderer can show the failure.
func parseOpenIntelligentStatProps(raw json.RawMessage) (openIntelligentStatProps, string) {
	var props openIntelligentStatProps
	if len(bytes.TrimSpace(raw)) == 0 {
		return props, "Stat props are required"
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&props); err != nil {
		return props, "Stat props are invalid: " + err.Error()
	}
	if strings.TrimSpace(props.Label) == "" {
		return props, "Stat props.label must be a non-empty string"
	}
	if props.Value == "" {
		return props, "Stat props.value must be a non-empty string"
	}
	switch props.Trend {
	case "", "up", "down", "flat":
	default:
		return props, fmt.Sprintf("Stat props.trend %q must be up, down or flat", props.Trend)
	}
	return props, ""
}

func openIntelligentFailure(component string, props any, code, message string) agentcore.AgentToolResult {
	document := map[string]any{
		"component": component,
		"props":     props,
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	}
	body, _ := json.Marshal(document)
	isError := true
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(body))},
		Details:           document,
		StructuredContent: document,
		IsError:           &isError,
	}
}
