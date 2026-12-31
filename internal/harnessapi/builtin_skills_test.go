package harnessapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/builtinskills"
	"github.com/jixoai/keel/internal/skilllib"
)

func newBuiltinSkillServer(t *testing.T) (*skilllib.Library, func(*Config)) {
	t.Helper()
	builtins, err := builtinskills.Skills()
	if err != nil {
		t.Fatalf("builtinskills.Skills: %v", err)
	}
	library := skilllib.New(skilllib.Options{Root: t.TempDir(), Builtins: builtins})
	return library, func(cfg *Config) { cfg.Skills = library }
}

// TestSkillSettingsExposeBuiltinManuals pins the settings wire: built-ins are
// listed with trust/source "builtin", readable in detail, declared in
// policy.trustValues, and read-only through update/pin/unpin/remove (409
// builtin_read_only) until a tenant skill of the same name overrides them.
func TestSkillSettingsExposeBuiltinManuals(t *testing.T) {
	_, mutate := newBuiltinSkillServer(t)
	server := settingsServer(t, mutate)
	client := server.Client()
	tenant := uuid.New()

	var listed skillsResponse
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/settings/skills", tenant, nil, &listed); code != 200 {
		t.Fatalf("GET list = %d", code)
	}
	names := builtinskills.Names()
	if len(listed.Skills) != len(names) {
		t.Fatalf("listed %d skills, want %d builtins", len(listed.Skills), len(names))
	}
	for _, name := range names {
		var record *skilllib.Record
		for index := range listed.Skills {
			if listed.Skills[index].Name == name {
				record = &listed.Skills[index]
				break
			}
		}
		if record == nil {
			t.Fatalf("listed skills missing builtin %q", name)
		}
		if record.Trust != skilllib.TrustBuiltin || record.Source != skilllib.TrustBuiltin {
			t.Fatalf("%s trust/source = %q/%q", name, record.Trust, record.Source)
		}
		if record.Path != "builtin/"+name {
			t.Fatalf("%s path = %q", name, record.Path)
		}
	}
	hasBuiltin := false
	for _, value := range listed.Policy.TrustValues {
		if value == skilllib.TrustBuiltin {
			hasBuiltin = true
		}
	}
	if !hasBuiltin {
		t.Fatalf("policy.trustValues = %v, want builtin included", listed.Policy.TrustValues)
	}
	if listed.Root != "" {
		t.Fatalf("built-in list leaked root: %q", listed.Root)
	}

	// Detail returns the manual body and files.
	var detail skilllib.Detail
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/settings/skills/keel-overview", tenant, nil, &detail); code != 200 {
		t.Fatalf("GET builtin detail = %d", code)
	}
	if detail.Trust != skilllib.TrustBuiltin || !strings.Contains(detail.Body, "## What it is") || len(detail.Files) == 0 {
		t.Fatalf("builtin detail = %+v", detail)
	}

	// Read-only operations are 409 builtin_read_only.
	for _, probe := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/settings/skills/keel-overview/update"},
		{http.MethodPost, "/v1/settings/skills/keel-overview/pin"},
		{http.MethodPost, "/v1/settings/skills/keel-overview/unpin"},
		{http.MethodDelete, "/v1/settings/skills/keel-overview"},
	} {
		var refusal map[string]any
		code := doSettingsJSON(t, client, probe.method, server.URL+probe.path, tenant, map[string]any{}, &refusal)
		if code != http.StatusConflict || refusal["code"] != skilllib.CodeBuiltinReadOnly {
			t.Fatalf("%s %s = %d %+v, want 409 builtin_read_only", probe.method, probe.path, code, refusal)
		}
	}

	// A tenant skill with the same name overrides the built-in on every read.
	var installed skilllib.Record
	if code := doSettingsJSON(t, client, http.MethodPost, server.URL+"/v1/settings/skills", tenant, map[string]any{
		"name": "keel-overview", "description": "Tenant overview", "body": "# Tenant overview\n",
	}, &installed); code != 201 {
		t.Fatalf("install override = %d", code)
	}
	if installed.Trust == skilllib.TrustBuiltin || installed.Description != "Tenant overview" {
		t.Fatalf("override record = %+v", installed)
	}
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/settings/skills", tenant, nil, &listed); code != 200 {
		t.Fatalf("GET after override = %d", code)
	}
	if len(listed.Skills) != len(names) {
		t.Fatalf("override changed skill count: %d want %d", len(listed.Skills), len(names))
	}
	for _, record := range listed.Skills {
		if record.Name == "keel-overview" && record.Trust == skilllib.TrustBuiltin {
			t.Fatalf("built-in still preferred after override: %+v", record)
		}
	}
	// Removing the override restores the built-in.
	var removed map[string]any
	if code := doSettingsJSON(t, client, http.MethodDelete, server.URL+"/v1/settings/skills/keel-overview", tenant, nil, &removed); code != 200 {
		t.Fatalf("remove override = %d", code)
	}
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/settings/skills/keel-overview", tenant, nil, &detail); code != 200 {
		t.Fatalf("GET restored builtin = %d", code)
	}
	if detail.Trust != skilllib.TrustBuiltin || !strings.Contains(detail.Body, "## What it is") {
		t.Fatalf("restored builtin detail = %+v", detail)
	}
}

func TestSkillSettingsBuiltinVisibleToEveryTenant(t *testing.T) {
	_, mutate := newBuiltinSkillServer(t)
	server := settingsServer(t, mutate)
	client := server.Client()
	for _, tenant := range []uuid.UUID{uuid.New(), uuid.New()} {
		var listed skillsResponse
		if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/settings/skills", tenant, nil, &listed); code != 200 {
			t.Fatalf("GET list for tenant = %d", code)
		}
		if len(listed.Skills) != len(builtinskills.Names()) {
			t.Fatalf("tenant %s listed %d skills, want the builtins on every tenant", tenant, len(listed.Skills))
		}
	}
}
