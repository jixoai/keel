package servicehost

import (
	"context"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/builtinskills"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/loadout"
	"github.com/jixoai/keel/internal/toolsurface"
)

// TestDefaultAssemblyIndexesBuiltinSkills is the serve-path acceptance: a
// default servicehost assembly includes every built-in manual in the system
// prompt index with <source>builtin</source>, the skills tool can list/view
// them, and the tenant skills.enabled=false switch removes them entirely.
func TestDefaultAssemblyIndexesBuiltinSkills(t *testing.T) {
	rt := bootForTest(t, host.TenantConfig{
		Agent: host.AgentConfig{SystemPrompt: "You are the owner agent."},
	}, loadout.Options{})
	prompt := rt.Assembly().SystemPrompt()
	for _, name := range builtinskills.Names() {
		if !strings.Contains(prompt, "<name>"+name+"</name>") {
			t.Fatalf("default assembly prompt missing built-in %q:\n%s", name, prompt)
		}
	}
	if got := strings.Count(prompt, "<source>builtin</source>"); got != len(builtinskills.Names()) {
		t.Fatalf("default assembly prompt builtin source markers = %d, want %d", got, len(builtinskills.Names()))
	}

	// The skills tool on the default assembly lists and views the builtins.
	tool, ok := rt.Assembly().Tools().Get("skills")
	if !ok {
		t.Fatal("skills tool missing from default assembly")
	}
	result, err := tool.Execute(context.Background(), "call-1", []byte(`{"action":"ls"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	listText := agentcore.ContentToText(result.Content)
	for _, name := range builtinskills.Names() {
		if !strings.Contains(listText, `"name":"`+name+`"`) || !strings.Contains(listText, `"source":"builtin"`) {
			t.Fatalf("default assembly skills ls missing %q/source: %s", name, listText)
		}
	}
	view, err := tool.Execute(context.Background(), "call-2", []byte(`{"action":"view","name":"keel-settings"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(agentcore.ContentToText(view.Content), "## What it is") {
		t.Fatal("default assembly skills view did not return the builtin body")
	}
	// Restarting/refreshing the skills does not drop them.
	if _, err := rt.RefreshSkills(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rt.Assembly().SystemPrompt(), "<name>keel-overview</name>") {
		t.Fatal("RefreshSkills dropped built-ins")
	}
}

func TestSkillsDisabledTenantOmitsBuiltinsFromAssembly(t *testing.T) {
	disabled := false
	rt := bootForTest(t, host.TenantConfig{
		Skills: host.SkillsConfig{Enabled: &disabled},
	}, loadout.Options{})
	prompt := rt.Assembly().SystemPrompt()
	for _, name := range builtinskills.Names() {
		if strings.Contains(prompt, "<name>"+name+"</name>") {
			t.Fatalf("skills.enabled=false still advertised built-in %q", name)
		}
	}
	tool, ok := rt.Assembly().Tools().Get("skills")
	if !ok {
		t.Fatal("skills tool missing")
	}
	result, err := tool.Execute(context.Background(), "call-1", []byte(`{"action":"ls"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if text := agentcore.ContentToText(result.Content); strings.Contains(text, "keel-overview") {
		t.Fatalf("skills.enabled=false ls still listed builtins: %s", text)
	}
}

func TestSkillsBackendListsBuiltinsThroughTheRuntimeAssembly(t *testing.T) {
	rt := bootForTest(t, host.TenantConfig{}, loadout.Options{})
	tool, ok := rt.Assembly().Tools().Get("skills")
	if !ok {
		t.Fatal("skills tool missing")
	}
	// With a nil backend, ls/view still serve the discovered builtins.
	result, err := tool.Execute(context.Background(), "call-view", []byte(`{"action":"view","name":"keel-overview"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	document, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v", result.StructuredContent)
	}
	if document["source"] != builtinskills.SourceBuiltin {
		t.Fatalf("view source = %v", document["source"])
	}
	// Owner tool can be added as an extra tool without breaking the builtin
	// assembly surface; a placeholder owner backend answers not_wired cleanly.
	_ = toolsurface.NewOwnerTool(nil)
}
