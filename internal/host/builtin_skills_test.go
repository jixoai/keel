package host

import (
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/builtinskills"
)

// TestBuiltinSkillsAreLowestPriorityFallback pins the discovery precedence:
// built-in manuals are visible to every assembly as the lowest-priority root,
// a same-name configured-root skill overrides them without a collision
// warning, and the index marks built-ins with <source>builtin</source>.
func TestBuiltinSkillsDefaultsVisibleWithSource(t *testing.T) {
	h, warnings, err := New(Config{Preamble: "base", IncludeBuiltins: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	prompt := h.SystemPrompt()
	for _, name := range builtinskills.Names() {
		if !strings.Contains(prompt, "<name>"+name+"</name>") {
			t.Fatalf("default prompt missing built-in %q", name)
		}
	}
	if got := strings.Count(prompt, "<source>builtin</source>"); got != len(builtinskills.Names()) {
		t.Fatalf("default prompt source markers = %d, want %d", got, len(builtinskills.Names()))
	}
	tool, ok := h.Tools().Get("skills")
	if !ok {
		t.Fatal("skills tool missing")
	}
	result, err := tool.Execute(t.Context(), "call-1", []byte(`{"action":"ls"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	listText := agentcore.ContentToText(result.Content)
	for _, name := range builtinskills.Names() {
		if !strings.Contains(listText, `"name":"`+name+`"`) || !strings.Contains(listText, `"source":"builtin"`) {
			t.Fatalf("skills ls missing built-in %q with source: %s", name, listText)
		}
	}
	view, err := tool.Execute(t.Context(), "call-2", []byte(`{"action":"view","name":"keel-overview"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if viewText := agentcore.ContentToText(view.Content); !strings.Contains(viewText, "## What it is") {
		t.Fatalf("skills view did not return the built-in body: %q", viewText)
	}
}

func TestBuiltinSkillCanBeShadowedByConfiguredRootWithoutWarning(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "keel-overview", "Custom overview body.")
	h, warnings, err := New(Config{Preamble: "base", SkillRoots: []string{root}, IncludeBuiltins: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("shadowing a builtin produced warnings: %v", warnings)
	}
	prompt := h.SystemPrompt()
	if strings.Contains(prompt, "<source>builtin</source>") {
		// Other built-ins still carry the marker; the shadowed one must not be
		// duplicated and its configured location wins.
		if strings.Count(prompt, "<name>keel-overview</name>") != 1 {
			t.Fatalf("keel-overview listed more than once:\n%s", prompt)
		}
	}
	// The discovered root's skill has no source; the builtin fallback did not
	// add a second record.
	var found int
	for _, skill := range h.Skills() {
		if skill.Name == "keel-overview" {
			found++
			if skill.Source == "builtin" {
				t.Fatal("configured-root skill was replaced by the builtin fallback")
			}
			if !strings.Contains(skill.Path, root) {
				t.Fatalf("keel-overview path = %q, want the configured root", skill.Path)
			}
		}
	}
	if found != 1 {
		t.Fatalf("keel-overview count = %d, want 1", found)
	}
}

func TestDisableBuiltinSkillsOmitsManualsAndRefreshKeepsPolicy(t *testing.T) {
	h, warnings, err := New(Config{Preamble: "base", IncludeBuiltins: true, DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	if strings.Contains(h.SystemPrompt(), "keel-overview") {
		t.Fatal("disabled assembly advertised a built-in manual")
	}
	for _, skill := range h.Skills() {
		if skill.Source == "builtin" {
			t.Fatalf("disabled assembly discovered builtin %q", skill.Name)
		}
	}
	if _, err := h.RefreshSkills(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.SystemPrompt(), "keel-overview") {
		t.Fatal("RefreshSkills resurrected a disabled builtin")
	}

	// Enabled assembly refreshes with the same built-ins: a skill installed
	// after boot (configured root created later) is discovered and overrides
	// the builtin on refresh.
	root := t.TempDir()
	live, warnings, err := New(Config{Preamble: "base", SkillRoots: []string{root}, IncludeBuiltins: true})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("New: err=%v warnings=%v", err, warnings)
	}
	writeSkill(t, root, "keel-overview", "Refreshed override.")
	if _, err := live.RefreshSkills(); err != nil {
		t.Fatal(err)
	}
	var source string
	for _, skill := range live.Skills() {
		if skill.Name == "keel-overview" {
			source = skill.Source
		}
	}
	if source == "builtin" {
		t.Fatal("RefreshSkills kept the builtin instead of the newly discovered configured skill")
	}
	if strings.Count(live.SystemPrompt(), "<name>keel-overview</name>") != 1 {
		t.Fatal("RefreshSkills duplicated keel-overview")
	}
}

func TestBuiltinSkillDisableModelInvocationSemanticsAreUnchanged(t *testing.T) {
	// Built-in manuals do not declare disable-model-invocation: they are part of
	// the index and ls. A configured disabled skill keeps being hidden.
	builtins, err := builtinskills.Skills()
	if err != nil {
		t.Fatal(err)
	}
	for _, skill := range builtins {
		if skill.DisableModelInvocation {
			t.Fatalf("built-in %q disabled model invocation", skill.Name)
		}
	}
	h, _, err := New(Config{Preamble: "base", IncludeBuiltins: true})
	if err != nil {
		t.Fatal(err)
	}
	// All builtins are visible in Skills() and VisibleSkills().
	if len(h.VisibleSkills()) < len(builtins) {
		t.Fatalf("visible skills = %d, want at least %d builtins", len(h.VisibleSkills()), len(builtins))
	}
}
