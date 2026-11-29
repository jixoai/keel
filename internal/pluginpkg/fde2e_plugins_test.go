package pluginpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFDE2EPluginPackages pins the two official FDE2E packages: their manifests
// pass the official gate, the published tool names are wire-safe, the
// permission declarations match the documented environment and the shared
// sidecar core cannot drift between the two packages.
func TestFDE2EPluginPackages(t *testing.T) {
	root := filepath.Join("..", "..", "plugins")
	cases := []struct {
		dir       string
		id        string
		localTool string
		published string
		net       []string
		env       []string
	}{
		{
			dir:       "keel.browser-use",
			id:        "keel.browser-use",
			localTool: "browser",
			published: "keel_browser-use_browser",
			net:       []string{"127.0.0.1", "localhost", "fde2e.com", "*.fde2e.com"},
			env: []string{
				"KEEL_FDE2E_OMNI_URL", "KEEL_FDE2E_PROFILE_ID", "KEEL_FDE2E_BOUND_PROFILE_ID",
				"KEEL_FDE2E_INTERNAL_TOKEN", "KEEL_FDE2E_SESSION_KEY", "KEEL_FDE2E_TIMEOUT_MS",
				"KEEL_FDE2E_ALLOW_ANY_HOST",
			},
		},
		{
			dir:       "keel.computer-use",
			id:        "keel.computer-use",
			localTool: "computer",
			published: "keel_computer-use_computer",
			net:       []string{"127.0.0.1", "localhost", "fde2e.com", "*.fde2e.com"},
			env: []string{
				"KEEL_FDE2E_OMNI_URL", "KEEL_FDE2E_PROFILE_ID", "KEEL_FDE2E_BOUND_PROFILE_ID",
				"KEEL_FDE2E_INTERNAL_TOKEN", "KEEL_FDE2E_SESSION_KEY", "KEEL_FDE2E_TIMEOUT_MS",
				"KEEL_FDE2E_ALLOW_ANY_HOST", "KEEL_FDE2E_CU_STOPCTL", "KEEL_FDE2E_CU_STOP_TIMEOUT_MS",
			},
		},
	}
	for _, test := range cases {
		t.Run(test.id, func(t *testing.T) {
			dir := filepath.Join(root, test.dir)
			pkg := LoadDir(dir, Environment{KeelVersion: "0.1.0", RequireExtensibility: true})
			if !pkg.Usable() {
				t.Fatalf("%s: %v", dir, pkg.Problem)
			}
			manifest := pkg.Manifest
			if manifest.ID != test.id || manifest.Kind != KindSidecar {
				t.Fatalf("manifest = %s/%s", manifest.ID, manifest.Kind)
			}
			if manifest.ResolvedLayer() != LayerProvider {
				t.Fatalf("layer = %s", manifest.ResolvedLayer())
			}
			tools := manifest.PublishedTools()
			if len(tools) != 1 || tools[0].Local != test.localTool || tools[0].Published != test.published {
				t.Fatalf("published tools = %+v", tools)
			}
			if !ValidPublishedToolName(test.published) {
				t.Fatalf("%q is not wire safe", test.published)
			}
			for _, host := range test.net {
				if !containsString(manifest.Permissions.Net, host) {
					t.Fatalf("permissions.net = %v, want %q", manifest.Permissions.Net, host)
				}
			}
			if !containsString(manifest.Permissions.Secrets, "KEEL_FDE2E_INTERNAL_TOKEN") {
				t.Fatalf("permissions.secrets = %v", manifest.Permissions.Secrets)
			}
			for _, name := range test.env {
				if !containsString(manifest.Entry.Env, name) {
					t.Fatalf("entry.env = %v, want %q", manifest.Entry.Env, name)
				}
			}
			if manifest.Extensibility == nil || manifest.Extensibility.Doc == "" || manifest.Extensibility.Schema == "" {
				t.Fatalf("official package has no extensibility declaration")
			}
		})
	}

	// The two sidecars share one core; a change to one without the other would
	// silently fork the HTTP/error/redaction behavior.
	browser, err := os.ReadFile(filepath.Join(root, "keel.browser-use", "bridge-core.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	computer, err := os.ReadFile(filepath.Join(root, "keel.computer-use", "bridge-core.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if string(browser) != string(computer) {
		t.Fatal("bridge-core.mjs differs between keel.browser-use and keel.computer-use")
	}

	// The sidecars are thin wrappers that must call the right shared entry.
	for dir, want := range map[string]string{
		"keel.browser-use":  "runBrowserSidecar",
		"keel.computer-use": "runComputerSidecar",
	} {
		raw, err := os.ReadFile(filepath.Join(root, dir, "sidecar.mjs"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), want) {
			t.Fatalf("%s/sidecar.mjs does not call %s", dir, want)
		}
	}
}

// TestManifestAcceptsLeadingWildcardNetHost pins the validator change that lets
// the FDE2E packages declare the same `*.suffix` grammar the permission policy
// already matches. A full URL or a bare `*` remains invalid.
func TestManifestAcceptsLeadingWildcardNetHost(t *testing.T) {
	raw := `id: demo.wildcard
version: 1.0.0
kind: sidecar
description: "wildcard host"
permissions:
  net: ["*.fde2e.com", "127.0.0.1", "api-*.example.com"]
provides:
  tools: [probe]
entry:
  command: [node, sidecar.mjs]
`
	manifest, err := ParseManifest([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := manifest.Validate(testEnv()); err != nil {
		t.Fatalf("validate: %v", err)
	}
	for _, bad := range []string{"http://x/ y", "*", "*.", "**"} {
		if hostPattern.MatchString(bad) {
			t.Fatalf("host pattern %q was accepted", bad)
		}
	}
}
