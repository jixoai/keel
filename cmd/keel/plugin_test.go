package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCatalogTestPackage(t *testing.T, root, manifest string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, "demo.validate")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const validInProcessManifest = `id: demo.validate
name: Demo Validate
version: 0.1.0
kind: in-process
description: A package that only exists in the validator test.
`

func TestPluginValidateAcceptsAValidPackage(t *testing.T) {
	root := t.TempDir()
	dir := writeCatalogTestPackage(t, root, validInProcessManifest, nil)
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"validate", dir}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("validate = %d, stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "OK   "+dir) || !strings.Contains(stdout.String(), "demo.validate 0.1.0") {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

func TestPluginValidateOfficialGateRequiresNameAndDocs(t *testing.T) {
	root := t.TempDir()
	dir := writeCatalogTestPackage(t, root, `id: demo.validate
version: 0.1.0
kind: in-process
description: No name and no extensibility documents.
`, map[string]string{
		"EXTENSIBILITY.md":   "# demo\n",
		"extensibility.json": `{"schema":"keel.plugin-extensibility/1","plugin":"demo.validate","version":"0.1.0","summary":"demo","slots":[],"contributes":[],"configuration":[],"hooks":[],"providers":[],"examples":[],"limits":[]}`,
	})
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"validate", "--official", dir}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("official validate = %d, want 1; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "name: official packages MUST declare name") {
		t.Fatalf("stdout = %s", stdout.String())
	}

	nameOnly := writeCatalogTestPackage(t, t.TempDir(), validInProcessManifest, nil)
	stdout.Reset()
	stderr.Reset()
	code = runPluginCmd([]string{"validate", "--official", nameOnly}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stdout.String(), "extensibility") {
		t.Fatalf("official validate without docs = %d stdout=%s", code, stdout.String())
	}
}

func TestPluginValidateRejectsAnIncompatibleVersion(t *testing.T) {
	root := t.TempDir()
	dir := writeCatalogTestPackage(t, root, `id: demo.validate
name: Demo Validate
version: 0.1.0
kind: in-process
description: Requires a future host.
engines:
  keel: ">=9.0.0"
`, nil)
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"validate", "--keel-version", "0.6.2", dir}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("validate = %d, want 1; stdout=%s", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "requires keel >=9.0.0") {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

func TestPluginValidateJSONReportsFieldErrors(t *testing.T) {
	root := t.TempDir()
	dir := writeCatalogTestPackage(t, root, `id: Bad ID
version: nope
kind: unknown
description: ""
`, nil)
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"validate", "--json", dir}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("validate = %d, want 1", code)
	}
	var body struct {
		Packages []pluginValidation `json:"packages"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	if len(body.Packages) != 1 || body.Packages[0].OK || len(body.Packages[0].Fields) == 0 {
		t.Fatalf("packages = %+v", body.Packages)
	}
}

func TestPluginListShowsOfficialAndTheDeferredPackage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"list"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("list = %d stderr=%s", code, stderr.String())
	}
	for _, want := range []string{"Official plugins (", "keel.web-search", "keel.oar", "deferred", "Context Memory"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("list output does not mention %q:\n%s", want, stdout.String())
		}
	}

	stdout.Reset()
	code = runPluginCmd([]string{"list", "--community"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "Community listings") || !strings.Contains(stdout.String(), "not endorsed") {
		t.Fatalf("community list = %d\n%s", code, stdout.String())
	}
}

func TestPluginListJSONIsTheCatalogDocument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runPluginCmd([]string{"list", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("list --json = %d stderr=%s", code, stderr.String())
	}
	var body struct {
		Schema   string `json:"schema"`
		Official []struct {
			ID        string `json:"id"`
			Integrity struct {
				Digest string `json:"digest"`
			} `json:"integrity"`
		} `json:"official"`
		Community []any `json:"community"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Schema != "keel.plugin-catalog/1" || len(body.Official) == 0 || body.Community == nil {
		t.Fatalf("catalog = %+v", body)
	}
	if len(body.Official[0].Integrity.Digest) != 64 {
		t.Fatalf("integrity = %+v", body.Official[0].Integrity)
	}
}

func TestPluginCatalogCheckAgainstTheRepository(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"catalog", "--check", "--plugins", filepath.Join("..", "..", "plugins"), "--path", filepath.Join("..", "..", "plugins", "catalog.json")}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("catalog --check = %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "official") {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

func TestPluginCatalogWritePreservesCommunity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "plugins")
	writeCatalogTestPackage(t, root, `id: demo.validate
name: Demo Validate
version: 0.1.0
kind: in-process
description: A package that only exists in the catalog writer test.
extensibility:
  doc: EXTENSIBILITY.md
  schema: extensibility.json
`, map[string]string{
		"EXTENSIBILITY.md":   "# demo\n",
		"extensibility.json": `{"schema":"keel.plugin-extensibility/1","plugin":"demo.validate","version":"0.1.0","summary":"demo","slots":[],"contributes":[],"configuration":[],"hooks":[],"providers":[],"examples":[],"limits":[]}`,
	})
	catalogPath := filepath.Join(t.TempDir(), "catalog.json")
	community := `{
  "schema": "keel.plugin-catalog/1",
  "official": [],
  "community": [{
    "id": "acme.demo",
    "name": "Acme Demo",
    "version": "0.2.0",
    "description": "A listed third-party plugin.",
    "capabilities": {"tools": [], "hooks": [], "triggers": [], "commands": [], "cli": [], "providers": [], "slots": []},
    "permissions": {},
    "source": {"kind": "external-repository", "repo": "https://example.com/acme/demo", "commit": "0123456789abcdef0123456789abcdef01234567", "url": "https://example.com/acme/demo/tree/0123456789abcdef0123456789abcdef01234567"},
    "license": "MIT",
    "author": "Acme",
    "artifact": {"url": "https://example.com/acme/demo/releases/download/v0.2.0/demo.tgz", "name": "demo.tgz", "size": 1024},
    "integrity": {"algorithm": "sha256", "digest": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "scope": "release-archive"},
    "status": "listed",
    "support": "community",
    "endorsed": false
  }]
}`
	if err := os.WriteFile(catalogPath, []byte(community), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"catalog", "--write", "--source-ref", "0123456789abcdef0123456789abcdef01234567", "--plugins", root, "--path", catalogPath, "--keel-version", "0.6.2"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("catalog --write = %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Official []struct {
			ID string `json:"id"`
		} `json:"official"`
		Community []struct {
			ID       string `json:"id"`
			Endorsed bool   `json:"endorsed"`
		} `json:"community"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Official) != 1 || body.Official[0].ID != "demo.validate" {
		t.Fatalf("official = %+v", body.Official)
	}
	if len(body.Community) != 1 || body.Community[0].ID != "acme.demo" || body.Community[0].Endorsed {
		t.Fatalf("community = %+v", body.Community)
	}
}

// TestPluginCatalogRefusesUnknownHookEvent is the CLI half of the P1
// regression: both generation modes use the install path's closed hook set.
func TestPluginCatalogRefusesUnknownHookEvent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "plugins")
	writeCatalogTestPackage(t, root, `id: demo.hooks
name: Demo Hooks
version: 0.1.0
kind: in-process
description: A package with an event outside the closed set.
provides:
  hooks: [bogus.event]
extensibility:
  doc: EXTENSIBILITY.md
  schema: extensibility.json
`, map[string]string{
		"EXTENSIBILITY.md":   "# demo\n",
		"extensibility.json": `{"schema":"keel.plugin-extensibility/1","plugin":"demo.hooks","version":"0.1.0","summary":"demo","slots":[],"contributes":[],"configuration":[],"hooks":[],"providers":[],"examples":[],"limits":[]}`,
	})
	catalogPath := filepath.Join(t.TempDir(), "catalog.json")
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"catalog", "--write", "--source-ref", "0123456789abcdef0123456789abcdef01234567", "--plugins", root, "--path", catalogPath, "--keel-version", "0.6.2"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "provides.hooks[0]") {
		t.Fatalf("catalog --write accepted an unknown hook: code=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	repoCatalog := filepath.Join("..", "..", "plugins", "catalog.json")
	code = runPluginCmd([]string{"catalog", "--check", "--plugins", root, "--path", repoCatalog, "--keel-version", "0.6.2"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "provides.hooks[0]") {
		t.Fatalf("catalog --check accepted an unknown hook: code=%d stderr=%s", code, stderr.String())
	}
}

// TestPluginCatalogWriteRequiresSourceRef pins the explicit tree-ref rule: a
// write is refused without the commit/tag whose package trees were hashed.
func TestPluginCatalogWriteRequiresSourceRef(t *testing.T) {
	root := filepath.Join(t.TempDir(), "plugins")
	writeCatalogTestPackage(t, root, validInProcessManifest, nil)
	var stdout, stderr bytes.Buffer
	code := runPluginCmd([]string{"catalog", "--write", "--plugins", root, "--path", filepath.Join(t.TempDir(), "catalog.json")}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "--source-ref") {
		t.Fatalf("catalog --write without --source-ref = %d, stderr=%s", code, stderr.String())
	}
}
