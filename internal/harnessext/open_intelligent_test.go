package harnessext

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/pluginpkg/builtin"
)

func openIntelligentTool(t *testing.T) ToolSpec {
	t.Helper()
	plugin := NewOpenIntelligentPlugin()
	if plugin.ID != OpenIntelligentPluginID {
		t.Fatalf("plugin id = %q", plugin.ID)
	}
	if len(plugin.Tools) != 1 {
		t.Fatalf("tools = %d, want exactly one", len(plugin.Tools))
	}
	return plugin.Tools[0]
}

func runOpenIntelligentTool(t *testing.T, args string) agentcore.AgentToolResult {
	t.Helper()
	result, err := openIntelligentTool(t).Execute(context.Background(), "call-1", json.RawMessage(args), nil)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	return result
}

func resultDocument(t *testing.T, result agentcore.AgentToolResult) map[string]any {
	t.Helper()
	document, ok := result.Details.(map[string]any)
	if !ok {
		t.Fatalf("details = %#v, want an object", result.Details)
	}
	return document
}

func resultText(result agentcore.AgentToolResult) string {
	var out strings.Builder
	for _, block := range result.Content {
		if text, ok := block.(agentcore.TextContent); ok {
			out.WriteString(text.Text)
		}
	}
	return out.String()
}

func TestOpenIntelligentRenderPublishesOneWireSafeTool(t *testing.T) {
	manifest, ok := builtin.Manifest(OpenIntelligentPluginID)
	if !ok {
		t.Fatal("builtin manifest is missing")
	}
	published := manifest.PublishedTools()
	if len(published) != 1 {
		t.Fatalf("published tools = %#v, want one", published)
	}
	tool := published[0]
	if tool.Declared != OpenIntelligentToolRender || tool.Published != OpenIntelligentToolRender {
		t.Fatalf("published tool = %#v", tool)
	}
	if len(OpenIntelligentToolRender) > pluginpkg.MaxPublishedToolName ||
		!pluginpkg.ValidPublishedToolName(OpenIntelligentToolRender) {
		t.Fatalf("tool name %q is not wire-safe", OpenIntelligentToolRender)
	}
	if len(manifest.Permissions.Tools) != 1 || manifest.Permissions.Tools[0] != OpenIntelligentToolRender {
		t.Fatalf("permissions.tools = %v", manifest.Permissions.Tools)
	}
}

func TestOpenIntelligentRenderReturnsStatDocument(t *testing.T) {
	result := runOpenIntelligentTool(t, `{
		"component": "Stat",
		"props": {"label": "Deploys", "value": "128", "delta": "+12%", "trend": "up", "icon": "activity"}
	}`)
	if result.IsError != nil && *result.IsError {
		t.Fatalf("unexpected error result: %#v", result.Details)
	}
	document := resultDocument(t, result)
	if document["component"] != "Stat" {
		t.Fatalf("component = %#v", document["component"])
	}
	props, ok := document["props"].(openIntelligentStatProps)
	if !ok {
		t.Fatalf("props = %#v, want the typed Stat props", document["props"])
	}
	if props.Label != "Deploys" || props.Value != "128" || props.Delta != "+12%" || props.Trend != "up" || props.Icon != "activity" {
		t.Fatalf("props = %#v", props)
	}
	text := resultText(result)
	if !strings.Contains(text, `"component":"Stat"`) || !strings.Contains(text, `"value":"128"`) {
		t.Fatalf("model-facing text = %q", text)
	}
	if result.StructuredContent == nil {
		t.Fatal("structuredContent is missing")
	}
}

func TestOpenIntelligentRenderRejectsUnknownComponentWithRenderableError(t *testing.T) {
	result := runOpenIntelligentTool(t, `{
		"component": "Nope",
		"props": {"label": "Deploys", "value": "128"}
	}`)
	if result.IsError == nil || !*result.IsError {
		t.Fatal("unknown component must be an error result")
	}
	document := resultDocument(t, result)
	if document["component"] != "Nope" {
		t.Fatalf("component = %#v", document["component"])
	}
	failure, ok := document["error"].(map[string]any)
	if !ok || failure["code"] != "unknown_component" {
		t.Fatalf("error = %#v", document["error"])
	}
	text := resultText(result)
	if !strings.Contains(text, "Nope") || !strings.Contains(text, "Stat") {
		t.Fatalf("error text = %q", text)
	}
}

func TestOpenIntelligentRenderRejectsInvalidStatProps(t *testing.T) {
	cases := map[string]string{
		"missing label":  `{"component":"Stat","props":{"value":"1"}}`,
		"non-string":     `{"component":"Stat","props":{"label":"x","value":7}}`,
		"bad trend":      `{"component":"Stat","props":{"label":"x","value":"1","trend":"sideways"}}`,
		"unknown field":  `{"component":"Stat","props":{"label":"x","value":"1","extra":true}}`,
		"props required": `{"component":"Stat"}`,
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			result := runOpenIntelligentTool(t, args)
			if result.IsError == nil || !*result.IsError {
				t.Fatalf("invalid props must be an error result: %#v", result.Details)
			}
			document := resultDocument(t, result)
			failure, ok := document["error"].(map[string]any)
			if !ok || failure["code"] != "invalid_props" {
				t.Fatalf("error = %#v", document["error"])
			}
		})
	}
}
