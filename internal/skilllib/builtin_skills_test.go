package skilllib_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/builtinskills"
	"github.com/jixoai/keel/internal/skilllib"
	"github.com/jixoai/keel/internal/skills"
)

func newBuiltinLibrary(t *testing.T) *skilllib.Library {
	t.Helper()
	builtins, err := builtinskills.Skills()
	if err != nil {
		t.Fatalf("builtinskills.Skills: %v", err)
	}
	return skilllib.New(skilllib.Options{Root: t.TempDir(), Builtins: builtins})
}

func builtinRecord(t *testing.T, snapshot skilllib.Snapshot, name string) skilllib.Record {
	t.Helper()
	for _, record := range snapshot.Skills {
		if record.Name == name {
			return record
		}
	}
	t.Fatalf("snapshot has no record %q", name)
	return skilllib.Record{}
}

func TestBuiltinsListedWithBuiltinTrustAndLogicalPaths(t *testing.T) {
	library := newBuiltinLibrary(t)
	names := builtinskills.Names()
	snapshot, err := library.List(testTenant, true)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(snapshot.Skills) != len(names) {
		t.Fatalf("List returned %d skills, want %d builtins: %+v", len(snapshot.Skills), len(names), snapshot.Skills)
	}
	for _, name := range names {
		record := builtinRecord(t, snapshot, name)
		if record.Trust != skilllib.TrustBuiltin || record.Source != skilllib.TrustBuiltin {
			t.Fatalf("%s trust/source = %q/%q, want builtin", name, record.Trust, record.Source)
		}
		if record.Path != "builtin/"+name {
			t.Fatalf("%s path = %q, want logical builtin/<name>", name, record.Path)
		}
		if strings.HasPrefix(record.Path, "/") || record.ActivePath != "" {
			t.Fatalf("%s leaked a host path: path=%q active=%q", name, record.Path, record.ActivePath)
		}
		if record.CurrentHash == "" || len(record.Versions) != 1 || record.FileCount == 0 || record.Bytes == 0 {
			t.Fatalf("%s record is incomplete: %+v", name, record)
		}
		if record.Description == "" || record.Conflict != "" || record.UpdateAvailable {
			t.Fatalf("%s unexpected state: %+v", name, record)
		}
	}
	// Sorted by name: builtins and tenant skills are ordered together.
	for index := 1; index < len(snapshot.Skills); index++ {
		if snapshot.Skills[index-1].Name > snapshot.Skills[index].Name {
			t.Fatalf("List not sorted at %d: %q > %q", index, snapshot.Skills[index-1].Name, snapshot.Skills[index].Name)
		}
	}

	detail, err := library.Show(testTenant, "keel-overview")
	if err != nil {
		t.Fatalf("Show builtin: %v", err)
	}
	if detail.Trust != skilllib.TrustBuiltin || detail.Body == "" || !strings.Contains(detail.Body, "## What it is") {
		t.Fatalf("builtin detail = %+v", detail)
	}
	if len(detail.Files) == 0 || detail.Files[0].Path != skills.SkillFileName {
		t.Fatalf("builtin detail files = %+v", detail.Files)
	}
}

func TestBuiltinLibraryOperationsRefuseReadOnly(t *testing.T) {
	library := newBuiltinLibrary(t)
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: testTenant.String(), SessionID: uuid.New().String(),
	})
	for _, op := range []struct {
		name string
		run  func() error
	}{
		{"update", func() error {
			_, err := library.Update(testTenant, "keel-overview", skilllib.UpdateRequest{})
			return err
		}},
		{"pin", func() error { _, err := library.Pin(testTenant, "keel-overview", ""); return err }},
		{"unpin", func() error { _, err := library.Unpin(testTenant, "keel-overview"); return err }},
		{"remove", func() error { _, err := library.Remove(testTenant, "keel-overview"); return err }},
		{"bundle", func() error { _, err := library.Bundle(testTenant, "keel-overview"); return err }},
		{"backend delete", func() error {
			_, err := library.SkillsManage(ctx, "delete", []byte(`{"name":"keel-overview"}`))
			return err
		}},
	} {
		t.Run(op.name, func(t *testing.T) {
			err := op.run()
			if err == nil {
				t.Fatalf("%s on a built-in succeeded", op.name)
			}
			requireCode(t, err, skilllib.CodeBuiltinReadOnly)
		})
	}
	// Nothing changed.
	snapshot, err := library.List(testTenant, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Skills) != len(builtinskills.Names()) {
		t.Fatalf("built-in count changed after refusals: %+v", snapshot.Skills)
	}
	// A missing name is still not_found (not builtin_read_only).
	_, err = library.Update(testTenant, "no-such-skill", skilllib.UpdateRequest{})
	requireCode(t, err, skilllib.CodeNotFound)
	_, err = library.Remove(testTenant, "no-such-skill")
	requireCode(t, err, skilllib.CodeNotFound)
}

func TestTenantOverrideShadowsBuiltinAndRemoveRestoresIt(t *testing.T) {
	library := newBuiltinLibrary(t)
	installed, err := library.Install(testTenant, skilllib.InstallRequest{
		Name: "keel-overview", Description: "Tenant override", Body: "# Tenant override\n",
	})
	if err != nil {
		t.Fatalf("Install override: %v", err)
	}
	if installed.Trust == skilllib.TrustBuiltin {
		t.Fatal("tenant override reported builtin trust")
	}
	snapshot, err := library.List(testTenant, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Skills) != len(builtinskills.Names()) {
		t.Fatalf("override duplicated the name: %d skills", len(snapshot.Skills))
	}
	record := builtinRecord(t, snapshot, "keel-overview")
	if record.Trust == skilllib.TrustBuiltin || record.Description != "Tenant override" || record.Path != "active/keel-overview" {
		t.Fatalf("override record = %+v", record)
	}
	// Operations address the tenant skill, not the builtin.
	if _, err := library.Pin(testTenant, "keel-overview", ""); err != nil {
		t.Fatalf("Pin override: %v", err)
	}
	if _, err := library.Unpin(testTenant, "keel-overview"); err != nil {
		t.Fatalf("Unpin override: %v", err)
	}
	if _, err := library.Update(testTenant, "keel-overview", skilllib.UpdateRequest{Description: "d", Body: "b2"}); err != nil {
		t.Fatalf("Update override: %v", err)
	}
	detail, err := library.Show(testTenant, "keel-overview")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Trust == skilllib.TrustBuiltin || !strings.Contains(detail.Body, "b2") {
		t.Fatalf("Show override = %+v", detail)
	}
	// Removing the tenant skill restores the built-in fallback.
	removed, err := library.Remove(testTenant, "keel-overview")
	if err != nil || !removed {
		t.Fatalf("Remove override = %v, %v", removed, err)
	}
	snapshot, err = library.List(testTenant, false)
	if err != nil {
		t.Fatal(err)
	}
	restored := builtinRecord(t, snapshot, "keel-overview")
	if restored.Trust != skilllib.TrustBuiltin || restored.Source != skilllib.TrustBuiltin {
		t.Fatalf("removing override did not restore the builtin: %+v", restored)
	}
}

func TestSkillsForDiscoveryIncludesBuiltinsAndHonoursOverride(t *testing.T) {
	library := newBuiltinLibrary(t)
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: testTenant.String(), SessionID: uuid.New().String(),
	})
	discovered, err := library.SkillsForDiscovery(ctx, testTenant)
	if err != nil {
		t.Fatalf("SkillsForDiscovery: %v", err)
	}
	if len(discovered) != len(builtinskills.Names()) {
		t.Fatalf("discovery returned %d skills, want %d builtins", len(discovered), len(builtinskills.Names()))
	}
	for _, skill := range discovered {
		if skill.Source != builtinskills.SourceBuiltin {
			t.Fatalf("discovered builtin %q source = %q", skill.Name, skill.Source)
		}
	}
	// The backend face (SkillsList) merges the same list.
	listed, err := library.SkillsList(ctx)
	if err != nil {
		t.Fatalf("SkillsList: %v", err)
	}
	if len(listed) != len(builtinskills.Names()) {
		t.Fatalf("SkillsList returned %d skills", len(listed))
	}
	// Install a tenant override; discovery returns the tenant version instead.
	if _, err := library.Install(testTenant, skilllib.InstallRequest{
		Name: "keel-settings", Description: "Override settings", Body: "# Override\n",
	}); err != nil {
		t.Fatal(err)
	}
	discovered, err = library.SkillsForDiscovery(ctx, testTenant)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, skill := range discovered {
		if skill.Name == "keel-settings" {
			found++
			if skill.Source == builtinskills.SourceBuiltin || !strings.Contains(skill.Body, "# Override") {
				t.Fatalf("override discovery = %+v", skill)
			}
		}
	}
	if found != 1 {
		t.Fatalf("keel-settings discovered %d times", found)
	}
	// The model-facing manage create can shadow a builtin name and does not
	// touch the builtin itself.
	created, err := library.SkillsManage(ctx, "create", []byte(`{"name":"keel-cli","description":"tenant cli","body":"custom"}`))
	if err != nil {
		t.Fatalf("manage create override: %v", err)
	}
	record, ok := created.(skilllib.Record)
	if !ok || record.Trust == skilllib.TrustBuiltin || record.Name != "keel-cli" {
		t.Fatalf("manage create returned %#v", created)
	}
	nilTenant := uuid.New()
	if _, err := library.List(nilTenant, false); err != nil {
		t.Fatal(err)
	}
	snapshot, err := library.List(nilTenant, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := builtinRecord(t, snapshot, "keel-cli"); got.Trust != skilllib.TrustBuiltin {
		t.Fatalf("another tenant sees the override: %+v", got)
	}
}

func TestBuiltinLibraryWithoutBuiltinsStaysTenantOnly(t *testing.T) {
	library := newLibrary(t)
	snapshot, err := library.List(testTenant, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Skills) != 0 {
		t.Fatalf("tenant-only library listed builtins: %+v", snapshot.Skills)
	}
	_, err = library.Show(testTenant, "keel-overview")
	requireCode(t, err, skilllib.CodeNotFound)
	if _, err := library.Update(testTenant, "keel-overview", skilllib.UpdateRequest{}); err == nil {
		t.Fatal("tenant-only library allowed update of an absent name")
	} else {
		requireCode(t, err, skilllib.CodeNotFound)
	}
}
