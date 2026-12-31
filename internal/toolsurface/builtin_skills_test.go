package toolsurface_test

import (
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/builtinskills"
	"github.com/jixoai/keel/internal/skills"
	"github.com/jixoai/keel/internal/toolsurface"
)

// TestSkillsLsAndViewCarryBuiltinSource pins the model-facing attribution:
// built-in manuals carry source "builtin" in both ls and view, an ordinary
// discovered skill carries no source field, and view returns the full manual
// body for the builtin.
func TestSkillsLsAndViewCarryBuiltinSource(t *testing.T) {
	builtins, err := builtinskills.Skills()
	if err != nil {
		t.Fatalf("builtinskills.Skills: %v", err)
	}
	ordinary := skills.Skill{Name: "local-skill", Description: "A tenant skill", Path: "/skills/local-skill/SKILL.md", Body: "Local body."}
	registry := builtinRegistry(t, toolsurface.Backends{}, append(append([]skills.Skill(nil), builtins...), ordinary)...)
	tool := registry[toolsurface.Skills]

	list := runAction(t, tool, `{"action":"ls"}`)
	listText := agentcore.ContentToText(list.Content)
	for _, skill := range builtins {
		if !strings.Contains(listText, `"name":"`+skill.Name+`"`) {
			t.Fatalf("skills ls missing builtin %q", skill.Name)
		}
	}
	if strings.Count(listText, `"source":"builtin"`) != len(builtins) {
		t.Fatalf("ls builtin source labels = %d, want %d:\n%s",
			strings.Count(listText, `"source":"builtin"`), len(builtins), listText)
	}
	if strings.Contains(listText, `"name":"local-skill"`) && strings.Contains(listText, `"name":"local-skill","description":"A tenant skill","path":"/skills/local-skill/SKILL.md","source"`) {
		t.Fatalf("ordinary skill unexpectedly carries a source: %s", listText)
	}
	document, ok := list.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("ls structured content = %#v", list.StructuredContent)
	}
	items, _ := document["skills"].([]map[string]string)
	for _, item := range items {
		if item["name"] == "local-skill" {
			if _, present := item["source"]; present {
				t.Fatalf("ordinary skill carries source: %+v", item)
			}
		}
		if _, isBuiltin := builtinNameSet(builtins)[item["name"]]; isBuiltin && item["source"] != builtinskills.SourceBuiltin {
			t.Fatalf("builtin %q source = %q", item["name"], item["source"])
		}
	}

	view := runAction(t, tool, `{"action":"view","name":"keel-overview"}`)
	viewDocument, ok := view.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("view structured content = %#v", view.StructuredContent)
	}
	if viewDocument["source"] != builtinskills.SourceBuiltin {
		t.Fatalf("view source = %v, want builtin", viewDocument["source"])
	}
	body, _ := viewDocument["body"].(string)
	if !strings.Contains(body, "## What it is") || !strings.Contains(body, "## Boundaries and forbidden") {
		t.Fatalf("view body is not the full manual: %q", body)
	}
	if text := agentcore.ContentToText(view.Content); !strings.Contains(text, "## What it is") {
		t.Fatalf("view text = %q", text)
	}

	// An ordinary skill's view has no source field.
	ordinaryView := runAction(t, tool, `{"action":"view","name":"local-skill"}`)
	ordinaryDocument := ordinaryView.StructuredContent.(map[string]any)
	if _, present := ordinaryDocument["source"]; present {
		t.Fatalf("ordinary view carries source: %+v", ordinaryDocument)
	}

	// A built-in declared disable-model-invocation would be hidden, but none is;
	// hidden skills remain hidden as before (existing semantics).
	hidden := skills.Skill{Name: "hidden-skill", Description: "hidden", DisableModelInvocation: true, Path: "/skills/hidden/SKILL.md"}
	registry = builtinRegistry(t, toolsurface.Backends{}, hidden)
	result := runAction(t, registry[toolsurface.Skills], `{"action":"ls"}`)
	if strings.Contains(agentcore.ContentToText(result.Content), "hidden-skill") {
		t.Fatal("a disabled skill leaked into ls after builtins were added")
	}
}

func builtinNameSet(builtins []skills.Skill) map[string]bool {
	out := make(map[string]bool, len(builtins))
	for _, skill := range builtins {
		out[skill.Name] = true
	}
	return out
}
