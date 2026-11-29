package plugincatalog

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/pluginpkg"
)

const testKeelVersion = "0.6.2"

func repoPluginsRoot() string { return filepath.Join("..", "..", "plugins") }

func loadRepoCatalog(t *testing.T) Catalog {
	t.Helper()
	catalog, err := ReadFile(filepath.Join(repoPluginsRoot(), "catalog.json"), testKeelVersion)
	if err != nil {
		t.Fatalf("read repository catalog: %v", err)
	}
	return catalog
}

func TestRepositoryCatalogIsGeneratedFromPackages(t *testing.T) {
	problems, err := Check(repoPluginsRoot(), filepath.Join(repoPluginsRoot(), "catalog.json"), testKeelVersion)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(problems) > 0 {
		t.Fatalf("catalog is stale: %v", problems)
	}
	catalog := loadRepoCatalog(t)
	if len(catalog.Official) == 0 {
		t.Fatal("the official catalog is empty")
	}
	byID := map[string]OfficialEntry{}
	for _, entry := range catalog.Official {
		byID[entry.ID] = entry
	}
	oar, ok := byID["keel.oar"]
	if !ok {
		t.Fatal("keel.oar is missing")
	}
	if oar.Status != "deferred" || strings.TrimSpace(oar.StatusNote) == "" {
		t.Fatalf("keel.oar = %+v, want deferred with a note", oar)
	}
	search, ok := byID["keel.web-search"]
	if !ok {
		t.Fatal("keel.web-search is missing")
	}
	if search.Name != "Web Search" || search.Integrity.Digest == "" {
		t.Fatalf("keel.web-search = %+v", search)
	}
	if len(search.Capabilities.Tools) != 1 || search.Capabilities.Tools[0] != "keel_web-search_search" {
		t.Fatalf("published tools = %v", search.Capabilities.Tools)
	}
	if len(search.Permissions.Net) != 6 {
		t.Fatalf("net permissions = %v", search.Permissions.Net)
	}
}

func TestCheckDetectsAStaleOfficialEntry(t *testing.T) {
	catalog := loadRepoCatalog(t)
	catalog.Official[0].Version = "9.9.9"
	raw, err := Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err := Check(repoPluginsRoot(), path, testKeelVersion)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(problems) == 0 || !strings.Contains(problems[0].Message, "differs from the package manifest") {
		t.Fatalf("problems = %v", problems)
	}
}

func TestBuildRejectsAnIncompatibleOfficialPackage(t *testing.T) {
	if _, err := Build(repoPluginsRoot(), "2.0.0", "0123456789abcdef0123456789abcdef01234567", nil); err == nil {
		t.Fatal("Build accepted packages whose engines.keel excludes 2.0.0")
	}
}

func TestValidateOfficialAndCommunitySeparation(t *testing.T) {
	catalog := loadRepoCatalog(t)
	if problems := Validate(catalog, testKeelVersion); len(problems) > 0 {
		t.Fatalf("repository catalog is invalid: %v", problems)
	}

	official := catalog.Official[0]
	official.Support = SupportCommunity
	if problems := Validate(Catalog{Schema: Schema, Official: []OfficialEntry{official}, Community: []CommunityEntry{}}, testKeelVersion); len(problems) == 0 {
		t.Fatal("an official entry with community support was accepted")
	}

	community := CommunityEntry{
		ID:          "acme.demo",
		Name:        "Acme Demo",
		Version:     "0.1.0",
		Description: "A listed third-party plugin.",
		Source: CommunitySource{
			Kind:   "external-repository",
			Repo:   "https://example.com/acme/demo",
			Commit: strings.Repeat("a", 40),
			URL:    "https://example.com/acme/demo/tree/" + strings.Repeat("a", 40),
		},
		Artifact: CommunityArtifact{
			URL:  "https://example.com/acme/demo/releases/download/v0.1.0/demo.tgz",
			Name: "demo.tgz",
			Size: 1024,
		},
		License:   "MIT",
		Author:    "Acme",
		Integrity: Integrity{Algorithm: "sha256", Digest: strings.Repeat("b", 64), Scope: "release-archive"},
		Status:    "listed",
		Support:   SupportCommunity,
		Endorsed:  boolPtr(false),
	}
	base := Catalog{Schema: Schema, Official: catalog.Official, Community: []CommunityEntry{community}}
	if problems := Validate(base, testKeelVersion); len(problems) > 0 {
		t.Fatalf("valid community entry rejected: %v", problems)
	}

	bad := community
	bad.ID = "keel.demo"
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 || !strings.Contains(problems[0].Field, "community[0].id") {
		t.Fatalf("reserved official namespace accepted: %v", problems)
	}

	bad = community
	bad.Endorsed = boolPtr(true)
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("an endorsed community entry was accepted")
	}

	bad = community
	bad.Endorsed = nil
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a community entry without endorsed was accepted")
	}

	bad = community
	bad.ID = "acme.demo"
	bad.Capabilities.Tools = []string{"keel_web-search_search"}
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a community tool outside the entry namespace was accepted")
	}

	bad = community
	bad.Capabilities.Commands = []string{"other:run"}
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a community command outside the entry namespace was accepted")
	}

	bad = community
	bad.Source.URL = "https://example.com/acme/demo/tree/main"
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a floating community source URL was accepted")
	}

	bad = community
	bad.Source.URL = "https://user:pass@example.com/acme/demo/tree/" + strings.Repeat("a", 40)
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a community URL with credentials was accepted")
	}

	bad = community
	bad.Description = "Acme\u202edemo"
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a bidi override in a community listing was accepted")
	}

	bad = community
	bad.Artifact.Size = 0
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a community artifact without a positive size was accepted")
	}

	bad = community
	bad.ID = "keel"
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("the exact reserved id keel was accepted")
	}

	bad = community
	bad.Capabilities.Tools = []string{"acme_demo_"}
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("an empty tool suffix was accepted")
	}

	bad = community
	bad.Capabilities.Commands = []string{"acme.demo:"}
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("an empty command suffix was accepted")
	}

	bad = community
	bad.Capabilities.Slots = []string{"acme.demo."}
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("an empty slot suffix was accepted")
	}

	bad = community
	bad.Source.URL += "/nested"
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a source URL with an extra path was accepted")
	}

	bad = community
	bad.Description = "Acme\u200b demo"
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a zero-width character was accepted")
	}

	bad = community
	bad.Source.Commit = "abc"
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("a short commit was accepted")
	}
}

func TestMarshalIsDeterministicAndRoundTrips(t *testing.T) {
	catalog := loadRepoCatalog(t)
	first, err := Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatal("Marshal is not deterministic")
	}
	var decoded Catalog
	if err := json.Unmarshal(first, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Official) != len(catalog.Official) {
		t.Fatalf("round trip official = %d", len(decoded.Official))
	}
	if !strings.HasSuffix(string(first), "\n") {
		t.Fatal("the catalog document has no trailing newline")
	}
}

// TestPermissionsAndToolsAreProjectedFromTheManifest pins the one projection
// rule: the catalog repeats the manifest's declared permission budget and the
// published tool names, never a hand-written summary. A catalog that says a
// plugin needs fewer hosts than its manifest is a security-relevant lie.
func TestPermissionsAndToolsAreProjectedFromTheManifest(t *testing.T) {
	dir := filepath.Join(repoPluginsRoot(), "keel.web-search")
	manifest, err := pluginpkg.ParseManifest(mustRead(t, filepath.Join(dir, "plugin.yaml")))
	if err != nil {
		t.Fatal(err)
	}
	if err := manifest.Validate(pluginpkg.Environment{KeelVersion: testKeelVersion}); err != nil {
		t.Fatal(err)
	}
	catalog := loadRepoCatalog(t)
	var entry OfficialEntry
	for _, candidate := range catalog.Official {
		if candidate.ID == manifest.ID {
			entry = candidate
		}
	}
	if entry.ID == "" {
		t.Fatalf("%s is missing from the catalog", manifest.ID)
	}
	if strings.Join(entry.Permissions.Net, ",") != strings.Join(sortedUnique(manifest.Permissions.Net), ",") {
		t.Fatalf("catalog net = %v, manifest = %v", entry.Permissions.Net, manifest.Permissions.Net)
	}
	var published []string
	for _, tool := range manifest.PublishedTools() {
		published = append(published, tool.Published)
	}
	if strings.Join(entry.Capabilities.Tools, ",") != strings.Join(sortedUnique(published), ",") {
		t.Fatalf("catalog tools = %v, manifest = %v", entry.Capabilities.Tools, published)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestCatalogRejectsAnUnknownHookEvent is the P1 regression: the catalog gate
// must use the same closed hook-event set as install. A package that declares a
// bogus event is refused at generation instead of being listed and then failing
// when someone tries to enable it.
func TestCatalogRejectsAnUnknownHookEvent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "plugins")
	dir := filepath.Join(root, "demo.hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `id: demo.hooks
name: Demo Hooks
version: 0.1.0
kind: in-process
description: A package with an event outside the closed set.
provides:
  hooks: [bogus.event]
extensibility:
  doc: EXTENSIBILITY.md
  schema: extensibility.json
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "EXTENSIBILITY.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ext := `{"schema":"keel.plugin-extensibility/1","plugin":"demo.hooks","version":"0.1.0","summary":"demo","slots":[],"contributes":[],"configuration":[],"hooks":[],"providers":[],"examples":[],"limits":[]}`
	if err := os.WriteFile(filepath.Join(dir, "extensibility.json"), []byte(ext), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(root, testKeelVersion, "0123456789abcdef0123456789abcdef01234567", nil); err == nil || !strings.Contains(err.Error(), "provides.hooks[0]") {
		t.Fatalf("Build accepted an unknown hook event: %v", err)
	}
	path := filepath.Join(repoPluginsRoot(), "catalog.json")
	if _, err := Check(root, path, testKeelVersion); err == nil || !strings.Contains(err.Error(), "provides.hooks[0]") {
		t.Fatalf("Check accepted an unknown hook event: %v", err)
	}
}

func boolPtr(value bool) *bool { return &value }

// TestOfficialSourceAndEnginesSyntaxAreValidatedEvenWithoutAHostVersion pins
// the shape checks that the API uses with an empty keelVersion: the source must
// be the canonical path pinned to a release ref, and the engines range must
// parse. A host-version comparison is a separate, optional gate.
func TestOfficialSourceAndEnginesSyntaxAreValidatedEvenWithoutAHostVersion(t *testing.T) {
	catalog := loadRepoCatalog(t)
	entry := catalog.Official[0]
	bad := entry
	bad.Source.Path = "plugins/../elsewhere"
	if problems := Validate(Catalog{Schema: Schema, Official: []OfficialEntry{bad}, Community: []CommunityEntry{}}, ""); len(problems) == 0 {
		t.Fatal("a non-canonical official source path was accepted")
	}
	bad = entry
	bad.Source.Ref = ""
	bad.Source.URL = "https://github.com/jixoai/keel/tree/main/" + bad.Source.Path
	if problems := Validate(Catalog{Schema: Schema, Official: []OfficialEntry{bad}, Community: []CommunityEntry{}}, ""); len(problems) == 0 {
		t.Fatal("a floating official source URL was accepted")
	}
	bad = entry
	bad.Engines.Keel = "not-a-range"
	if problems := Validate(Catalog{Schema: Schema, Official: []OfficialEntry{bad}, Community: []CommunityEntry{}}, ""); len(problems) == 0 {
		t.Fatal("an invalid engines range was accepted without a host version")
	}
}

func writeMinimalOfficialPackage(t *testing.T, root, id string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: " + id + `
name: Minimal Package
version: 0.1.0
kind: in-process
description: A package used by the catalog generator tests.
extensibility:
  doc: EXTENSIBILITY.md
  schema: extensibility.json
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "EXTENSIBILITY.md"), []byte("# minimal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ext := `{"schema":"keel.plugin-extensibility/1","plugin":"` + id + `","version":"0.1.0","summary":"minimal","slots":[],"contributes":[],"configuration":[],"hooks":[],"providers":[],"examples":[],"limits":[]}`
	if err := os.WriteFile(filepath.Join(dir, "extensibility.json"), []byte(ext), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestBuildUsesTheExplicitSourceRef pins the P1 rule: the tree ref is an
// input, not the host version. The digest is the package tree at that ref.
func TestBuildUsesTheExplicitSourceRef(t *testing.T) {
	root := filepath.Join(t.TempDir(), "custom-root")
	dir := writeMinimalOfficialPackage(t, root, "demo.ref")
	ref := strings.Repeat("c", 40)
	catalog, err := Build(root, testKeelVersion, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Official) != 1 {
		t.Fatalf("official entries = %d", len(catalog.Official))
	}
	entry := catalog.Official[0]
	if entry.Source.Ref != ref {
		t.Fatalf("source.ref = %q, want explicit %q", entry.Source.Ref, ref)
	}
	wantURL := "https://github.com/jixoai/keel/tree/" + ref + "/plugins/demo.ref"
	if entry.Source.URL != wantURL {
		t.Fatalf("source.url = %q, want %q", entry.Source.URL, wantURL)
	}
	hash, err := pluginpkg.HashTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Integrity.Digest != hash {
		t.Fatalf("integrity digest = %q, want package tree %q", entry.Integrity.Digest, hash)
	}
	if _, err := Build(root, testKeelVersion, "main", nil); err == nil {
		t.Fatal("Build accepted a branch name as the source ref")
	}
}

// TestSourceRefMatchesACommittedGitTree is the fixture half: create a real git
// commit, pass its SHA as the explicit ref, and confirm the catalog digest is
// the tree hash of that checkout.
func TestSourceRefMatchesACommittedGitTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	repo := t.TempDir()
	root := filepath.Join(repo, "plugins")
	dir := writeMinimalOfficialPackage(t, root, "demo.git")
	runGit := func(args ...string) string {
		t.Helper()
		command := exec.Command("git", args...)
		command.Dir = repo
		command.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=catalog-test", "GIT_AUTHOR_EMAIL=catalog-test@example.com",
			"GIT_COMMITTER_NAME=catalog-test", "GIT_COMMITTER_EMAIL=catalog-test@example.com",
		)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	runGit("init", "-q")
	runGit("add", ".")
	runGit("commit", "-q", "-m", "package fixture")
	ref := runGit("rev-parse", "HEAD")
	if status := runGit("status", "--porcelain"); status != "" {
		t.Fatalf("fixture checkout is dirty: %q", status)
	}
	catalog, err := Build(root, testKeelVersion, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	entry := catalog.Official[0]
	if entry.Source.Ref != ref {
		t.Fatalf("source.ref = %q, want commit %q", entry.Source.Ref, ref)
	}
	hash, err := pluginpkg.HashTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Integrity.Digest != hash {
		t.Fatalf("integrity digest = %q, want tree hash %q at %s", entry.Integrity.Digest, hash, ref)
	}
}
