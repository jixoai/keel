package pluginpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func metadataManifest(metadata string) string {
	return `id: acme.metadata
version: 1.0.0
kind: in-process
description: metadata fixture
metadata:
` + metadata
}

func parseAndValidate(t *testing.T, raw string) (*Manifest, error) {
	t.Helper()
	manifest, err := ParseManifest([]byte(raw))
	if err != nil {
		return nil, err
	}
	return manifest, manifest.Validate(Environment{})
}

func TestProductMetadataParseAndCanonicalJSON(t *testing.T) {
	manifest, err := parseAndValidate(t, metadataManifest(`  lens.fde2e.com/apps:
    - order: 20
      id: geo
      icon: radar
  acme.example/panel:
    title: Acme
    flags: [true, false, null]
`))
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(manifest.Metadata) != 2 {
		t.Fatalf("metadata = %+v", manifest.Metadata)
	}
	apps := string(manifest.Metadata["lens.fde2e.com/apps"])
	wantApps := `[{"icon":"radar","id":"geo","order":20}]`
	if apps != wantApps {
		t.Fatalf("canonical apps = %s, want %s", apps, wantApps)
	}
	panel := string(manifest.Metadata["acme.example/panel"])
	wantPanel := `{"flags":[true,false,null],"title":"Acme"}`
	if panel != wantPanel {
		t.Fatalf("canonical panel = %s, want %s", panel, wantPanel)
	}

	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	var decoded Manifest
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if string(decoded.Metadata["lens.fde2e.com/apps"]) != wantApps ||
		string(decoded.Metadata["acme.example/panel"]) != wantPanel {
		t.Fatalf("metadata JSON round-trip = %+v", decoded.Metadata)
	}
}

func TestProductMetadataUnknownNamespaceIsPreserved(t *testing.T) {
	manifest, err := parseAndValidate(t, metadataManifest("  future.vendor.example/apps: {anything: 1}\n"))
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if got := string(manifest.Metadata["future.vendor.example/apps"]); got != `{"anything":1}` {
		t.Fatalf("unknown namespace = %q", got)
	}
}

func TestProductMetadataValidationFields(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"uppercase namespace", "  Lens.fde2e.com/apps: 1\n", `metadata["Lens.fde2e.com/apps"]`},
		{"missing domain dot", "  lens/apps: 1\n", `metadata["lens/apps"]`},
		{"leading hyphen", "  -lens.example/apps: 1\n", `metadata["-lens.example/apps"]`},
		{"empty name", "  lens.example/: 1\n", `metadata["lens.example/"]`},
		{"bad name", "  lens.example/-apps: 1\n", `metadata["lens.example/-apps"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseAndValidate(t, metadataManifest(tc.body))
			if err == nil {
				t.Fatal("invalid metadata was accepted")
			}
			if tc.want != "" {
				fields := FieldErrors(err)
				if len(fields) == 0 || !strings.Contains(fields[0].Field, "metadata") || !strings.Contains(fields[0].Field, tc.want) {
					t.Fatalf("fields = %+v, want metadata field for %s", fields, tc.want)
				}
			}
		})
	}
}

func TestProductMetadataRejectsYAMLOnlyValues(t *testing.T) {
	for name, body := range map[string]string{
		"timestamp": "  lens.example/apps: 2026-01-01\n",
		"binary":    "  lens.example/apps: !!binary aGVsbG8=\n",
		"alias":     "  lens.example/apps: &x {a: 1}\n  lens.example/other: *x\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseAndValidate(t, metadataManifest(body)); err == nil {
				t.Fatal("YAML-only value was accepted")
			}
		})
	}
}

func TestProductMetadataDuplicateNamespace(t *testing.T) {
	raw := metadataManifest("  lens.example/apps: 1\n  lens.example/apps: 2\n")
	if _, err := parseAndValidate(t, raw); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate namespace err = %v", err)
	}
}

func TestProductMetadataLimits(t *testing.T) {
	t.Run("namespace count", func(t *testing.T) {
		var builder strings.Builder
		for i := 0; i <= MaxProductNamespaces; i++ {
			builder.WriteString("  ns")
			builder.WriteString(strconv.Itoa(i))
			builder.WriteString(".example/apps: 1\n")
		}
		_, err := parseAndValidate(t, metadataManifest(builder.String()))
		if err == nil || !strings.Contains(err.Error(), "namespaces") {
			t.Fatalf("count limit err = %v", err)
		}
	})
	t.Run("value size", func(t *testing.T) {
		raw := metadataManifest("  lens.example/apps: \"" + strings.Repeat("x", MaxProductMetadataValue+1) + "\"\n")
		_, err := parseAndValidate(t, raw)
		if err == nil || !strings.Contains(err.Error(), "bytes") {
			t.Fatalf("value limit err = %v", err)
		}
	})
	t.Run("total size", func(t *testing.T) {
		var builder strings.Builder
		for i := 0; i < 5; i++ {
			builder.WriteString("  ns")
			builder.WriteString(strconv.Itoa(i))
			builder.WriteString(".example/apps: \"")
			builder.WriteString(strings.Repeat("x", 14*1024))
			builder.WriteString("\"\n")
		}
		_, err := parseAndValidate(t, metadataManifest(builder.String()))
		if err == nil || !strings.Contains(err.Error(), "metadata is") {
			t.Fatalf("total limit err = %v", err)
		}
	})
	t.Run("depth", func(t *testing.T) {
		value := strings.Repeat("[", MaxProductMetadataDepth+1) + "1" + strings.Repeat("]", MaxProductMetadataDepth+1)
		_, err := parseAndValidate(t, metadataManifest("  lens.example/apps: "+value+"\n"))
		if err == nil || !strings.Contains(err.Error(), "nesting") {
			t.Fatalf("depth limit err = %v", err)
		}
	})
}

func TestProductMetadataChangesPackageHash(t *testing.T) {
	write := func(t *testing.T, metadata string) string {
		t.Helper()
		dir := t.TempDir()
		body := metadataManifest(metadata)
		if err := os.WriteFile(filepath.Join(dir, PluginFileName), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	first := LoadDir(write(t, "  lens.example/apps: {order: 1}\n"), Environment{})
	second := LoadDir(write(t, "  lens.example/apps: {order: 2}\n"), Environment{})
	if !first.Usable() || !second.Usable() {
		t.Fatalf("packages unusable: %+v / %+v", first.Problem, second.Problem)
	}
	if first.Hash == second.Hash {
		t.Fatalf("metadata-only change did not alter the package hash: %s", first.Hash)
	}
}
