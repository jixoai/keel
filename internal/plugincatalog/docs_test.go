package plugincatalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAuthoringDocsExistAndNameTheGates keeps the documented authoring path from
// rotting away from the commands it tells authors to run. A documentation link
// that is not backed by a file (or a command that no longer exists in the CLI
// usage) is a lie the user discovers at the first step, so it fails here.
func TestAuthoringDocsExistAndNameTheGates(t *testing.T) {
	root := filepath.Join("..", "..")
	files := map[string][]string{
		"docs/PLUGIN-AUTHORING.md": {
			"keel plugin validate",
			"keel plugin catalog --check",
			"plugins/catalog.json",
			"endorsed",
		},
		"docs/COMMUNITY-PLUGINS.md": {
			"support: \"community\"",
			"endorsed: false",
			"source.commit",
			"not endorsed",
		},
		"docs/PLUGIN-CATALOG.md": {
			"plugins/catalog.json",
			"keel plugin list",
		},
		"CONTRIBUTING.md": {
			"docs/PLUGIN-AUTHORING.md",
			"docs/COMMUNITY-PLUGINS.md",
		},
	}
	for name, wants := range files {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		text := string(raw)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not mention %q", name, want)
			}
		}
	}
}

// TestCatalogDocumentIsCheckedIn pins the generated document's location: the
// README/docs and the CLI default all name plugins/catalog.json, so a move must
// update them together.
func TestCatalogDocumentIsCheckedIn(t *testing.T) {
	path := filepath.Join(repoPluginsRoot(), "catalog.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	catalog := loadRepoCatalog(t)
	if catalog.Schema != Schema {
		t.Fatalf("schema = %q", catalog.Schema)
	}
}
