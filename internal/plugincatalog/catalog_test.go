package plugincatalog

import (
	"encoding/json"
	"os"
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
	if len(catalog.Official) != 4 {
		t.Fatalf("official entries = %d, want 4", len(catalog.Official))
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
	if _, err := Build(repoPluginsRoot(), "2.0.0", nil); err == nil {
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
		License:   "MIT",
		Author:    "Acme",
		Integrity: Integrity{Algorithm: "sha256", Digest: strings.Repeat("b", 64), Scope: "release-archive"},
		Status:    "listed",
		Support:   SupportCommunity,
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
	bad.Endorsed = true
	base.Community = []CommunityEntry{bad}
	if problems := Validate(base, testKeelVersion); len(problems) == 0 {
		t.Fatal("an endorsed community entry was accepted")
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
