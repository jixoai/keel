package builtinskills

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/skills"
)

var expectedBuiltinNames = []string{
	"keel-access-sandbox",
	"keel-board-sessions",
	"keel-bots-teams",
	"keel-cli",
	"keel-models",
	"keel-overview",
	"keel-settings",
	"keel-skills",
}

func TestBuiltinCatalogIsExactAndSorted(t *testing.T) {
	names := Names()
	if !reflect.DeepEqual(names, expectedBuiltinNames) {
		t.Fatalf("Names() = %v, want %v", names, expectedBuiltinNames)
	}
	bundles, err := Bundles()
	if err != nil {
		t.Fatalf("Bundles: %v", err)
	}
	if len(bundles) != len(expectedBuiltinNames) {
		t.Fatalf("Bundles() returned %d skills, want %d", len(bundles), len(expectedBuiltinNames))
	}
	for index, bundle := range bundles {
		if bundle == nil || bundle.Skill == nil {
			t.Fatalf("Bundles()[%d] is empty", index)
		}
		if bundle.Skill.Name != expectedBuiltinNames[index] {
			t.Fatalf("Bundles()[%d].Name = %q, want %q", index, bundle.Skill.Name, expectedBuiltinNames[index])
		}
		if bundle.Skill.Source != SourceBuiltin {
			t.Fatalf("%s Source = %q, want %q", bundle.Skill.Name, bundle.Skill.Source, SourceBuiltin)
		}
		if bundle.Hash == "" || len(bundle.Files) == 0 {
			t.Fatalf("%s bundle has no manifest hash/files: %+v", bundle.Skill.Name, bundle.Files)
		}
	}
	root, err := Root()
	if err != nil {
		t.Fatalf("Root: %v", err)
	}
	if !filepath.IsAbs(root) || !strings.Contains(root, "keel-builtin-skills") {
		t.Fatalf("Root() = %q, want an absolute materialised path", root)
	}
	root2, err := Root()
	if err != nil || root2 != root {
		t.Fatalf("Root() not stable: %q then %q (%v)", root, root2, err)
	}
	for _, bundle := range bundles {
		dir := filepath.Join(root, bundle.Skill.Name)
		if got := bundle.Skill.Dir(); got != dir {
			t.Fatalf("%s Dir() = %q, want %q", bundle.Skill.Name, got, dir)
		}
		if _, err := os.Stat(filepath.Join(dir, skills.SkillFileName)); err != nil {
			t.Fatalf("%s SKILL.md missing: %v", bundle.Skill.Name, err)
		}
	}
}

func TestBuiltinManualsFollowStructureAndAgentSkillsRules(t *testing.T) {
	bundles, err := Bundles()
	if err != nil {
		t.Fatalf("Bundles: %v", err)
	}
	requiredHeadings := []string{
		"## What it is",
		"## When to use",
		"## How to use",
		"## Boundaries and forbidden",
		"## Example commands",
		"## On failure",
	}
	for _, bundle := range bundles {
		skill := bundle.Skill
		t.Run(skill.Name, func(t *testing.T) {
			if len(skill.Name) > skills.MaxNameLength {
				t.Fatalf("name exceeds %d chars", skills.MaxNameLength)
			}
			if strings.HasPrefix(skill.Name, "-") || strings.HasSuffix(skill.Name, "-") || strings.Contains(skill.Name, "--") {
				t.Fatalf("name %q is not lowercase kebab", skill.Name)
			}
			if filepath.Base(skill.Dir()) != skill.Name {
				t.Fatalf("directory %q does not match skill name %q", filepath.Base(skill.Dir()), skill.Name)
			}
			if strings.TrimSpace(skill.Description) == "" {
				t.Fatal("description is empty")
			}
			if got := len([]rune(skill.Description)); got > skills.MaxDescriptionLength {
				t.Fatalf("description has %d runes, limit %d", got, skills.MaxDescriptionLength)
			}
			// Parse again from disk: no warnings, and the bundle hash matches the
			// materialised bytes (the settings/CLI hash is the same identity).
			raw, err := os.ReadFile(skill.Path)
			if err != nil {
				t.Fatalf("read SKILL.md: %v", err)
			}
			parsed, warnings, err := skills.ParseSKILLMD(raw, skill.Path)
			if err != nil {
				t.Fatalf("ParseSKILLMD: %v", err)
			}
			if parsed == nil || len(warnings) > 0 {
				t.Fatalf("SKILL.md did not parse cleanly: skill=%v warnings=%v", parsed, warnings)
			}
			if parsed.Name != skill.Name || parsed.Description != skill.Description {
				t.Fatalf("frontmatter drift: name=%q description=%q", parsed.Name, parsed.Description)
			}
			if _, err := skills.LoadBundle(skill.Dir()); err != nil {
				t.Fatalf("LoadBundle: %v", err)
			}
			if bundle.Hash == "" || len(bundle.Files) == 0 {
				t.Fatalf("bundle manifest is empty: %+v", bundle.Files)
			}
			hasSkillFile := false
			for _, file := range bundle.Files {
				if file.Path == skills.SkillFileName {
					hasSkillFile = true
					if file.Hash != skills.ContentHash(raw) {
						t.Fatalf("manifest hash for SKILL.md = %q, want %q", file.Hash, skills.ContentHash(raw))
					}
				}
			}
			if !hasSkillFile {
				t.Fatal("bundle manifest has no SKILL.md")
			}
			body := "\n" + skill.Body + "\n"
			positions := make([]int, 0, len(requiredHeadings))
			for _, heading := range requiredHeadings {
				if strings.Count(body, "\n"+heading+"\n") != 1 {
					t.Fatalf("manual must have exactly one %q heading", heading)
				}
				positions = append(positions, strings.Index(body, "\n"+heading+"\n"))
			}
			if !sort.IntsAreSorted(positions) {
				t.Fatalf("manual headings are out of order: %v", positions)
			}
			for _, marker := range []string{"TODO", "TBD", "FIXME"} {
				if strings.Contains(skill.Body, marker) {
					t.Fatalf("manual contains placeholder marker %q", marker)
				}
			}
			if !strings.Contains(skill.Body, "```") {
				t.Fatal("manual has no fenced example block")
			}
		})
	}
}

func TestEmbeddedFilesTreeIsSafeAndComplete(t *testing.T) {
	files, err := embeddedFiles()
	if err != nil {
		t.Fatalf("embeddedFiles: %v", err)
	}
	if len(files) < len(expectedBuiltinNames) {
		t.Fatalf("embedded tree has %d files, want at least one SKILL.md per skill", len(files))
	}
	for _, name := range expectedBuiltinNames {
		key := name + "/" + skills.SkillFileName
		if _, ok := files[key]; !ok {
			t.Fatalf("embedded tree is missing %s", key)
		}
	}
	identity := treeIdentity(files)
	if len(identity) != 32 {
		t.Fatalf("treeIdentity = %q, want 32 hex chars", identity)
	}
	copied := make(map[string][]byte, len(files))
	for path, content := range files {
		copied[path] = append([]byte(nil), content...)
	}
	if got := treeIdentity(copied); got != identity {
		t.Fatalf("treeIdentity changed across copies: %q vs %q", got, identity)
	}
	root, err := Root()
	if err != nil {
		t.Fatalf("Root: %v", err)
	}
	if !treeComplete(root, files) {
		t.Fatalf("materialised root %q is incomplete", root)
	}
}

func TestTreeCompleteDetectsSameLengthTamperingAndRepairs(t *testing.T) {
	files := map[string][]byte{
		"keel-demo/SKILL.md":        []byte("---\nname: keel-demo\n---\n\nbody A\n"),
		"keel-demo/references/a.md": []byte("reference A\n"),
	}
	root := t.TempDir()
	if treeComplete(root, files) {
		t.Fatal("empty directory reported complete")
	}
	if err := os.MkdirAll(filepath.Join(root, "keel-demo", "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		target := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.WriteFile(target, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !treeComplete(root, files) {
		t.Fatal("complete tree reported incomplete")
	}
	// Same byte length, different content: a size-only check would wrongly
	// accept this; the byte comparison must reject it.
	tampered := []byte("---\nname: keel-demo\n---\n\nbody B\n")
	if len(tampered) != len(files["keel-demo/SKILL.md"]) {
		t.Fatalf("test fixture tampered length %d != %d", len(tampered), len(files["keel-demo/SKILL.md"]))
	}
	if err := os.WriteFile(filepath.Join(root, "keel-demo", skills.SkillFileName), tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	if treeComplete(root, files) {
		t.Fatal("same-length tampered file reported complete")
	}
	// A missing file is also incomplete.
	if err := os.Remove(filepath.Join(root, "keel-demo", "references", "a.md")); err != nil {
		t.Fatal(err)
	}
	if treeComplete(root, files) {
		t.Fatal("tree with a missing file reported complete")
	}
}

func TestBundlesReturnsIndependentSlices(t *testing.T) {
	first, err := Bundles()
	if err != nil {
		t.Fatal(err)
	}
	second, err := Bundles()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) {
		t.Fatalf("Bundles() lengths differ: %d vs %d", len(first), len(second))
	}
	if &first[0] == &second[0] {
		t.Fatal("Bundles() returned the shared cache slice")
	}
	for index := range first {
		if first[index].Hash != second[index].Hash || first[index].Skill.Name != second[index].Skill.Name {
			t.Fatalf("Bundles() content drifted at %d", index)
		}
	}
	skillsList, err := Skills()
	if err != nil {
		t.Fatal(err)
	}
	if len(skillsList) != len(expectedBuiltinNames) {
		t.Fatalf("Skills() returned %d entries", len(skillsList))
	}
	for _, skill := range skillsList {
		if skill.Source != SourceBuiltin {
			t.Fatalf("Skills() entry %q has source %q", skill.Name, skill.Source)
		}
	}
}
