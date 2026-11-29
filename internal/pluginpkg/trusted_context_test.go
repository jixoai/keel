package pluginpkg

import (
	"strings"
	"testing"
)

func trustedContextManifest() *Manifest {
	return &Manifest{
		ID:          "lens.sidecar",
		Version:     "1.0.0",
		Kind:        KindSidecar,
		Description: "Lens sidecar.",
		Engines:     Engines{Keel: ">=0.1.0 <1.0.0"},
		Provides:    Provides{Tools: []string{"lens_search", "lens_fetch"}},
		Permissions: Permissions{Tools: []string{"lens_search", "lens_fetch"}},
		TrustedContext: TrustedContext{
			Tools:       []string{"lens_search"},
			Permissions: []string{"session.read", "plugin.invoke"},
		},
		Entry: Entry{Command: []string{"node", "sidecar.js"}},
	}
}

func trustedContextEnv() Environment {
	known := map[string]bool{"session.read": true, "plugin.invoke": true}
	env := testEnv()
	env.KnownPermissionKey = func(key string) bool { return known[key] }
	return env
}

func TestTrustedContextDeclarationIsAccepted(t *testing.T) {
	manifest := trustedContextManifest()
	if err := manifest.Validate(trustedContextEnv()); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !manifest.RequiresTrustedContext("lens_search") {
		t.Fatal("the declared tool does not require trusted context")
	}
	if !manifest.RequiresTrustedContext("lens.sidecar.lens_search") {
		t.Fatal("the qualified spelling does not require trusted context")
	}
	if manifest.RequiresTrustedContext("lens_fetch") || manifest.RequiresTrustedContext("other") {
		t.Fatal("an undeclared tool requires trusted context")
	}
	// A manifest that declares the qualified spelling still marks the local
	// name the sidecar speaks (and vice versa).
	qualified := trustedContextManifest()
	qualified.TrustedContext.Tools = []string{"lens.sidecar.lens_search"}
	if !qualified.RequiresTrustedContext("lens_search") {
		t.Fatal("a qualified trusted declaration does not mark the local tool")
	}
	if got := manifest.TrustedPermissions(); strings.Join(got, ",") != "plugin.invoke,session.read" {
		t.Fatalf("trusted permissions = %v", got)
	}
}

func TestTrustedContextRejectsUnknownPermissionKey(t *testing.T) {
	manifest := trustedContextManifest()
	manifest.TrustedContext.Permissions = append(manifest.TrustedContext.Permissions, "root.everything")
	err := manifest.Validate(trustedContextEnv())
	requireField(t, err, "trusted_context.permissions[2]")
}

func TestTrustedContextRejectsUndeclaredTool(t *testing.T) {
	manifest := trustedContextManifest()
	manifest.TrustedContext.Tools = []string{"not_declared"}
	err := manifest.Validate(trustedContextEnv())
	requireField(t, err, "trusted_context.tools[0]")
}

func TestTrustedContextIsSidecarOnly(t *testing.T) {
	manifest := trustedContextManifest()
	manifest.Kind = KindInProcess
	manifest.Entry = Entry{}
	err := manifest.Validate(trustedContextEnv())
	requireField(t, err, "trusted_context.tools")
}

func TestTrustedContextPermissionsNeedATool(t *testing.T) {
	manifest := trustedContextManifest()
	manifest.TrustedContext.Tools = nil
	err := manifest.Validate(trustedContextEnv())
	requireField(t, err, "trusted_context.tools")
}

func TestTrustedContextParsesYAML(t *testing.T) {
	raw := []byte(`
id: lens.sidecar
version: 1.0.0
kind: sidecar
description: Lens sidecar
provides:
  tools: [lens_search]
trusted_context:
  tools: [lens_search]
  permissions: [session.read]
entry:
  command: [node, sidecar.js]
`)
	manifest, err := ParseManifest(raw)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if !manifest.RequiresTrustedContext("lens_search") || len(manifest.TrustedContext.Permissions) != 1 {
		t.Fatalf("trusted context = %+v", manifest.TrustedContext)
	}
}
