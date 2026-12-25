package harnessext

// keel.skills plugin tests (change keel-skills-official-plugin): the four
// internal tools delegate to the skill library seam, the not_wired contract when
// no library is wired, and the linked-file view path over a real skill directory.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/pluginpkg/builtin"
	"github.com/jixoai/keel/internal/skills"
)

// fakeSkillsLibrary scripts the skill library behind keel.skills.
type fakeSkillsLibrary struct {
	installed []skills.Skill
	manageOp  string
	sourceOp  string
	args      json.RawMessage
	err       error
}

func (f *fakeSkillsLibrary) SkillsList(context.Context) ([]skills.Skill, error) {
	return f.installed, f.err
}

func (f *fakeSkillsLibrary) SkillsManage(_ context.Context, op string, args json.RawMessage) (any, error) {
	f.manageOp = op
	f.args = append(json.RawMessage(nil), args...)
	if f.err != nil {
		return nil, f.err
	}
	return map[string]any{"status": "updated", "skill": map[string]any{"name": "learned"}}, nil
}

func (f *fakeSkillsLibrary) SkillsSources(_ context.Context, op string, args json.RawMessage) (any, error) {
	f.sourceOp = op
	f.args = append(json.RawMessage(nil), args...)
	if f.err != nil {
		return nil, f.err
	}
	return map[string]any{"sources": []any{}}, nil
}

func skillsToolSpec(t *testing.T, plugin *Plugin, name string) ToolSpec {
	t.Helper()
	for _, spec := range plugin.Tools {
		if spec.Name == name {
			return spec
		}
	}
	t.Fatalf("plugin has no tool %s", name)
	return ToolSpec{}
}

func runSkillsTool(t *testing.T, spec ToolSpec, ctx context.Context, args string) (agentcore.AgentToolResult, map[string]any) {
	t.Helper()
	result, err := spec.Execute(ctx, "call-1", json.RawMessage(args), nil)
	if err != nil {
		t.Fatalf("%s execute: %v", spec.Name, err)
	}
	document, _ := result.StructuredContent.(map[string]any)
	return result, document
}

// skillsPluginSkillOnDisk materialises a skill directory with a parsed SKILL.md
// and the given support files.
func skillsPluginSkillOnDisk(t *testing.T, name string, files map[string][]byte) skills.Skill {
	t.Helper()
	dir := t.TempDir()
	skillDir := filepath.Join(dir, name)
	for rel, content := range files {
		path := filepath.Join(skillDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(skillDir, skills.SkillFileName))
	if err != nil {
		t.Fatal(err)
	}
	parsed, warnings, err := skills.ParseSKILLMD(raw, filepath.Join(skillDir, skills.SkillFileName))
	if err != nil {
		t.Fatalf("parse SKILL.md: %v", err)
	}
	if parsed == nil {
		t.Fatalf("SKILL.md did not parse: %v", warnings)
	}
	return *parsed
}

func TestSkillsPluginDeclaresFourInternalTools(t *testing.T) {
	plugin := NewSkillsPlugin(SkillsOptions{})
	if plugin.ID != SkillsPluginID || plugin.Version != SkillsPluginVersion {
		t.Fatalf("plugin id/version = %s/%s", plugin.ID, plugin.Version)
	}
	want := map[string]bool{
		SkillsToolLs:      false,
		SkillsToolView:    false,
		SkillsToolManage:  false,
		SkillsToolSources: false,
	}
	for _, spec := range plugin.Tools {
		if _, ok := want[spec.Name]; !ok {
			t.Fatalf("unexpected tool %q", spec.Name)
		}
		if !spec.Internal {
			t.Fatalf("tool %q must stay Internal (never published to the model)", spec.Name)
		}
		if spec.Execute == nil {
			t.Fatalf("tool %q has no executor", spec.Name)
		}
		want[spec.Name] = true
	}
	for name, seen := range want {
		if !seen {
			t.Fatalf("plugin does not declare %s", name)
		}
	}
	if len(plugin.Tools) != 4 {
		t.Fatalf("tools = %d, want 4", len(plugin.Tools))
	}
	if len(plugin.Hooks) != 0 || len(plugin.Triggers) != 0 || len(plugin.Effects) != 0 {
		t.Fatalf("keel.skills must not declare hooks/triggers/effects: %+v", plugin)
	}
}

func TestSkillsPluginNotWired(t *testing.T) {
	plugin := NewSkillsPlugin(SkillsOptions{})
	calls := map[string]string{
		SkillsToolLs:      `{}`,
		SkillsToolView:    `{"name":"pdf"}`,
		SkillsToolManage:  `{"op":"create","name":"x"}`,
		SkillsToolSources: `{"op":"list"}`,
	}
	for name, args := range calls {
		result, document := runSkillsTool(t, skillsToolSpec(t, plugin, name), context.Background(), args)
		if result.IsError == nil || !*result.IsError {
			t.Fatalf("%s without a library is not an error: %+v", name, result)
		}
		problem, ok := document["error"].(map[string]any)
		if !ok {
			t.Fatalf("%s document = %+v", name, document)
		}
		if problem["code"] != "not_wired" {
			t.Fatalf("%s code = %v, want not_wired", name, problem["code"])
		}
		if problem["tool"] != name {
			t.Fatalf("%s reports tool %v", name, problem["tool"])
		}
	}
}

func TestSkillsPluginLsAndViewUseTheLibrary(t *testing.T) {
	visible := skillsPluginSkillOnDisk(t, "pdf", map[string][]byte{
		"SKILL.md":          []byte("---\nname: pdf\ndescription: A test skill.\n---\n\nUse the reference.\n"),
		"references/api.md": []byte("# API\n"),
	})
	hidden := skills.Skill{Name: "secret", Description: "hidden", Path: "/skills/secret/SKILL.md", DisableModelInvocation: true}
	library := &fakeSkillsLibrary{installed: []skills.Skill{visible, hidden}}
	plugin := NewSkillsPlugin(SkillsOptions{Library: library})

	_, document := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolLs), context.Background(), `{}`)
	if document["count"] != 1 {
		t.Fatalf("ls count = %v (hidden skill must be filtered)", document["count"])
	}
	items, _ := document["skills"].([]map[string]any)
	if len(items) != 1 || items[0]["name"] != "pdf" {
		t.Fatalf("ls items = %+v", document["skills"])
	}

	_, view := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolView), context.Background(), `{"name":"pdf"}`)
	if view["body"] != "Use the reference." {
		t.Fatalf("view body = %v", view["body"])
	}
	linked, ok := view["linkedFiles"].(map[string][]string)
	if !ok {
		t.Fatalf("linkedFiles = %#v", view["linkedFiles"])
	}
	if got := strings.Join(linked["references"], ","); got != "api.md" {
		t.Fatalf("linkedFiles.references = %q", got)
	}

	_, missing := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolView), context.Background(), `{"name":"nope"}`)
	problem := missing["error"].(map[string]any)
	if problem["code"] != "not_found" {
		t.Fatalf("missing skill code = %v", problem["code"])
	}
}

func TestSkillsPluginViewReadsLinkedFile(t *testing.T) {
	skill := skillsPluginSkillOnDisk(t, "pdf", map[string][]byte{
		"SKILL.md":              []byte("---\nname: pdf\ndescription: A test skill.\n---\n\nbody\n"),
		"references/api.md":     []byte("# API\n"),
		"references/big.md":     []byte(strings.Repeat("a", skills.MaxSupportFileBytes+1)),
		"assets/image.png":      []byte{0x89, 'P', 'N', 'G', 0x00},
		"references/.hidden.md": []byte("hidden"),
	})
	library := &fakeSkillsLibrary{installed: []skills.Skill{skill}}
	plugin := NewSkillsPlugin(SkillsOptions{Library: library})
	spec := skillsToolSpec(t, plugin, SkillsToolView)

	result, document := runSkillsTool(t, spec, context.Background(), `{"name":"pdf","file":"references/api.md"}`)
	if result.IsError != nil && *result.IsError {
		t.Fatalf("linked file is an error: %+v", document)
	}
	if document["path"] != "references/api.md" || document["content"] != "# API\n" {
		t.Fatalf("linked file = %+v", document)
	}
	if document["bytes"] != int64(len("# API\n")) {
		t.Fatalf("bytes = %v", document["bytes"])
	}

	_, alias := runSkillsTool(t, spec, context.Background(), `{"name":"pdf","filePath":"references/api.md"}`)
	if alias["path"] != "references/api.md" {
		t.Fatalf("filePath alias = %+v", alias)
	}

	cases := map[string]struct {
		args string
		code string
	}{
		"traversal":    {`{"name":"pdf","file":"../secret"}`, "invalid_arguments"},
		"absolute":     {`{"name":"pdf","file":"/etc/passwd"}`, "invalid_arguments"},
		"hidden":       {`{"name":"pdf","file":"references/.hidden.md"}`, "invalid_arguments"},
		"missing":      {`{"name":"pdf","file":"references/nope.md"}`, "not_found"},
		"oversized":    {`{"name":"pdf","file":"references/big.md"}`, "file_too_large"},
		"binary":       {`{"name":"pdf","file":"assets/image.png"}`, "file_not_text"},
		"missing name": {`{"file":"references/api.md"}`, "invalid_arguments"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, document := runSkillsTool(t, spec, context.Background(), tc.args)
			problem, ok := document["error"].(map[string]any)
			if !ok {
				t.Fatalf("%s document = %+v", name, document)
			}
			if problem["code"] != tc.code {
				t.Fatalf("%s code = %v, want %s", name, problem["code"], tc.code)
			}
		})
	}
}

func TestSkillsPluginManageAndSourcesRouteToTheLibrary(t *testing.T) {
	library := &fakeSkillsLibrary{}
	plugin := NewSkillsPlugin(SkillsOptions{Library: library})

	_, document := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolManage), context.Background(),
		`{"op":"create","name":"learned","description":"d","body":"b"}`)
	if library.manageOp != "create" {
		t.Fatalf("manage op = %q", library.manageOp)
	}
	if document["status"] != "updated" {
		t.Fatalf("manage document = %+v", document)
	}
	// The alternate spelling reaches the same route.
	runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolManage), context.Background(),
		`{"manageAction":"patch","name":"learned"}`)
	if library.manageOp != "patch" {
		t.Fatalf("manageAction spelling = %q", library.manageOp)
	}

	_, sources := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolSources), context.Background(),
		`{"sourceAction":"list"}`)
	if library.sourceOp != "list" {
		t.Fatalf("sources op = %q", library.sourceOp)
	}
	if _, ok := sources["sources"]; !ok {
		t.Fatalf("sources document = %+v", sources)
	}

	// Unknown and missing nested actions are invalid_arguments with the closed
	// list, before the library is touched.
	for _, args := range []string{`{"op":"delete_everything"}`, `{}`} {
		_, document := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolManage), context.Background(), args)
		problem := document["error"].(map[string]any)
		if problem["code"] != "invalid_arguments" {
			t.Fatalf("%s code = %v", args, problem["code"])
		}
	}
}

func TestSkillsPluginErrorCarriesTheLibraryCode(t *testing.T) {
	library := &fakeSkillsLibrary{err: errors.New("library exploded")}
	plugin := NewSkillsPlugin(SkillsOptions{Library: library})
	_, document := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolLs), context.Background(), `{}`)
	problem := document["error"].(map[string]any)
	if problem["code"] != "backend_error" {
		t.Fatalf("library failure code = %v", problem["code"])
	}
}

func TestSkillsPluginLinkedFilesMatchResolverInventory(t *testing.T) {
	skill := skillsPluginSkillOnDisk(t, "pdf", map[string][]byte{
		"SKILL.md":                  []byte("---\nname: pdf\ndescription: A test skill.\n---\n\nbody\n"),
		"references/guides/deep.md": []byte("deep"),
		"templates/plan.md":         []byte("plan"),
	})
	library := &fakeSkillsLibrary{installed: []skills.Skill{skill}}
	plugin := NewSkillsPlugin(SkillsOptions{Library: library})
	_, view := runSkillsTool(t, skillsToolSpec(t, plugin, SkillsToolView), context.Background(), `{"name":"pdf"}`)
	linked, ok := view["linkedFiles"].(map[string][]string)
	if !ok {
		t.Fatalf("linkedFiles = %#v", view["linkedFiles"])
	}
	want := skills.ListSupportFiles(skill.Dir())
	if len(linked) != len(want) {
		t.Fatalf("linkedFiles roots = %v, inventory roots = %v", linked, want)
	}
	for root, entries := range want {
		if strings.Join(linked[root], ",") != strings.Join(entries, ",") {
			t.Fatalf("%s = %v, want %v", root, linked[root], entries)
		}
	}
}

func TestSkillsManifestMatchesThePluginContract(t *testing.T) {
	manifest, ok := builtin.Manifest(SkillsPluginID)
	if !ok {
		t.Fatalf("no embedded manifest for %s", SkillsPluginID)
	}
	if manifest.Version != SkillsPluginVersion || manifest.Kind != pluginpkg.KindInProcess {
		t.Fatalf("manifest = %s %s, want %s %s", manifest.Version, manifest.Kind, SkillsPluginVersion, pluginpkg.KindInProcess)
	}
	if manifest.Source.Type != pluginpkg.SourceBuiltin {
		t.Fatalf("manifest source.type = %q, want builtin", manifest.Source.Type)
	}
	// The permissions.tools list is the published internal tool surface: it
	// must name exactly the four tools the Go plugin registers, so an operator
	// reading the manifest sees the truth.
	got := append([]string(nil), manifest.Permissions.Tools...)
	sort.Strings(got)
	want := []string{SkillsToolLs, SkillsToolManage, SkillsToolSources, SkillsToolView}
	sort.Strings(want)
	if !equalStrings(got, want) {
		t.Fatalf("manifest permissions.tools = %v, want %v", got, want)
	}
}

// TestSkillsPluginDispatchesThroughTheManager proves the plugin entity is real:
// the builtin manifest boots the plugin, its internal tools are reachable
// through Manager.InvokeToolResult (the plugin UI bridge path), they stay out
// of the model surface, and disabling the plugin removes them — the spec's
// "Plugin can be disabled" scenario.
func TestSkillsPluginDispatchesThroughTheManager(t *testing.T) {
	manifest, ok := builtin.Manifest(SkillsPluginID)
	if !ok {
		t.Fatalf("no embedded manifest for %s", SkillsPluginID)
	}
	library := &fakeSkillsLibrary{installed: []skills.Skill{{
		Name: "pdf", Description: "A test skill.", Path: "/skills/pdf/SKILL.md", Body: "body",
	}}}
	harness := newManagerHarness(t, t.TempDir(), []Builtin{{
		Manifest:       manifest,
		Factory:        func() *Plugin { return NewSkillsPlugin(SkillsOptions{Library: library}) },
		DefaultEnabled: true,
	}})
	ctx := context.Background()
	if err := harness.manager.Boot(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := harness.manager.InvokeToolResult(ctx, SkillsPluginID, SkillsToolLs, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("invoke %s: %v", SkillsToolLs, err)
	}
	document, _ := result.StructuredContent.(map[string]any)
	if document["count"] != 1 {
		t.Fatalf("ls through the manager = %+v", document)
	}
	// The four tools are internal: the model-facing publication stays empty.
	if surface := harness.tools.list(); len(surface) != 0 {
		t.Fatalf("model surface = %v, want none (tools are Internal)", surface)
	}

	if _, err := harness.manager.Disable(ctx, SkillsPluginID, AuditContext{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.manager.InvokeToolResult(ctx, SkillsPluginID, SkillsToolLs, json.RawMessage(`{}`)); !errors.Is(err, ErrPluginState) {
		t.Fatalf("disabled plugin invoke = %v, want ErrPluginState", err)
	}
}
