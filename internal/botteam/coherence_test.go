package botteam

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/toolsurface"
)

func TestRequiredKeyCoversDeclaredTools(t *testing.T) {
	cases := []struct {
		tool   string
		action string
		key    string
	}{
		{"read", "", KeyFileRead},
		{"write", "", KeyFileWrite},
		{"edit", "", KeyFileWrite},
		{"bash", "run", KeyShellExec},
		{"bash", "jobs", KeyShellExec},
		{"bash", "checkpoint", KeyFileWrite},
		{"bash", "decide", KeyShellExec},
		{"skills", "ls", KeySkillRead},
		{"skills", "manage", KeySkillManage},
		{"tasks", "list", KeyTaskRead},
		{"agent", "spawn", KeyBotInvoke},
		// An omitted action falls back to the tool's first declared key.
		{"bash", "", KeyShellExec},
		{"skills", "", KeySkillRead},
	}
	for _, tc := range cases {
		key, ok := RequiredKey(tc.tool, tc.action)
		if !ok || key != tc.key {
			t.Fatalf("RequiredKey(%q,%q) = %q,%v want %q", tc.tool, tc.action, key, ok, tc.key)
		}
	}
	// A tool outside the builtin catalog is not flagged here (its runtime key is
	// checked by toolauth at call time, not by the builtin derivation).
	for _, tool := range []string{"owner", "custom_plugin_tool", ""} {
		if _, ok := RequiredKey(tool, ""); ok {
			t.Fatalf("tool %q unexpectedly declared a coherence key", tool)
		}
	}
}

func TestToolRequiredKeysExpandsAggregates(t *testing.T) {
	cases := map[string][]string{
		"read":    {KeyFileRead},
		"write":   {KeyFileWrite},
		"bash":    {KeyFileWrite, KeyShellExec},
		"skills":  {KeySkillManage, KeySkillRead},
		"tasks":   {KeyTaskRead, KeyTaskWrite},
		"agent":   {KeyBotInvoke},
		"approve": {KeyApprovalRead, KeyApprovalWrite},
		"notify":  {KeyNotificationRead, KeyNotificationWrite},
	}
	for tool, want := range cases {
		got := ToolRequiredKeys(tool)
		if len(got) != len(want) {
			t.Fatalf("ToolRequiredKeys(%q) = %v, want %v", tool, got, want)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("ToolRequiredKeys(%q) = %v, want %v", tool, got, want)
			}
		}
	}
}

func TestCheckToolPermissionCoherence(t *testing.T) {
	// Full coverage: no unusable tools.
	unusable, missing, err := CheckToolPermissionCoherence(
		[]string{"read", "write", "edit", "bash"},
		[]string{KeyFileRead, KeyFileWrite, KeyShellExec, KeyTaskRead})
	if err != nil || len(unusable) != 0 || len(missing) != 0 {
		t.Fatalf("coherent harness flagged: unusable=%v missing=%v err=%v", unusable, missing, err)
	}

	// Missing file.write -> write and edit unusable; the key named once.
	unusable, missing, err = CheckToolPermissionCoherence(
		[]string{"read", "write", "edit"},
		[]string{KeyFileRead})
	if err != nil {
		t.Fatal(err)
	}
	if len(unusable) != 2 || unusable[0] != "write" || unusable[1] != "edit" {
		t.Fatalf("unusable = %v, want [write edit]", unusable)
	}
	if len(missing) != 1 || missing[0] != KeyFileWrite {
		t.Fatalf("missing = %v, want [%s]", missing, KeyFileWrite)
	}

	// Empty permissions with declared tools: every tool unusable.
	unusable, missing, err = CheckToolPermissionCoherence(
		[]string{"read", "write", "bash"},
		nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(unusable) != 3 {
		t.Fatalf("unusable = %v, want all three tools", unusable)
	}
	if len(missing) != 3 {
		t.Fatalf("missing = %v, want file.read, file.write, shell.exec", missing)
	}

	// An aggregate tool is unusable if ANY of its action keys is missing.
	unusable, missing, err = CheckToolPermissionCoherence(
		[]string{"tasks"},
		[]string{KeyTaskRead})
	if err != nil {
		t.Fatal(err)
	}
	if len(unusable) != 1 || unusable[0] != "tasks" {
		t.Fatalf("tasks with only task.read = %v, want unusable", unusable)
	}
	if len(missing) != 1 || missing[0] != KeyTaskWrite {
		t.Fatalf("missing = %v, want [task.write]", missing)
	}

	// A tool outside the catalog is usable: no denial on plugin/project tools.
	unusable, missing, err = CheckToolPermissionCoherence(
		[]string{"custom_plugin_tool", "read"},
		[]string{KeyFileRead})
	if err != nil || len(unusable) != 0 || len(missing) != 0 {
		t.Fatalf("non-catalog tools flagged: unusable=%v missing=%v err=%v", unusable, missing, err)
	}
}

func TestToolPermissionKeys(t *testing.T) {
	keys := ToolPermissionKeys([]string{"read", "write", "edit", "bash", "custom_plugin_tool"})
	want := map[string]bool{KeyFileRead: true, KeyFileWrite: true, KeyShellExec: true}
	if len(keys) != len(want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	for _, key := range keys {
		if !want[key] {
			t.Fatalf("unexpected derived key %q", key)
		}
	}
}

// TestDomainCatalogMatchesRuntimeCatalog pins every domain row to the runtime
// tool-surface catalog, in both directions for the builtin tools: the domain
// copy cannot drift by changing a key, dropping an action, or growing a row the
// runtime does not declare. This is the guard the earlier comment only
// promised; without it a runtime mapping change would silently make a Bot's
// coherence verdict wrong.
func TestDomainCatalogMatchesRuntimeCatalog(t *testing.T) {
	type entry struct{ tool, action string }
	runtime := make(map[entry]string)
	for _, row := range toolsurface.ToolPermissionManifest() {
		key := entry{tool: row.Tool, action: row.Action}
		if previous, duplicate := runtime[key]; duplicate {
			t.Fatalf("runtime catalog declares %v twice (%q, %q)", key, previous, row.Key)
		}
		runtime[key] = row.Key
	}
	domain := make(map[entry]string)
	for _, row := range ToolPermissionCatalog() {
		key := entry{tool: row.Tool, action: row.Action}
		if previous, duplicate := domain[key]; duplicate {
			t.Fatalf("domain catalog declares %v twice (%q, %q)", key, previous, row.Key)
		}
		domain[key] = row.Key
	}

	// Every domain row must exist in the runtime catalog with the same key.
	for key, want := range domain {
		got, ok := runtime[key]
		if !ok {
			t.Fatalf("domain row %v (%s) is not declared by the runtime catalog", key, want)
		}
		if got != want {
			t.Fatalf("domain row %v = %s, runtime = %s", key, want, got)
		}
	}

	// Every builtin tool action must exist in the domain catalog with the same
	// key, so a new bash/read/... action cannot be omitted from the copy.
	builtins := make(map[string]bool)
	for _, name := range toolsurface.BuiltinNames() {
		builtins[name] = true
	}
	for key, want := range runtime {
		if !builtins[key.tool] {
			continue
		}
		got, ok := domain[key]
		if !ok {
			t.Fatalf("runtime row %v (%s) is missing from the domain catalog", key, want)
		}
		if got != want {
			t.Fatalf("runtime row %v = %s, domain = %s", key, want, got)
		}
	}

	// The domain copy is the builtin surface only; a product extra (owner, media,
	// decisions) must never be coerced into a builtin tool's needed-key set.
	for key := range domain {
		if !builtins[key.tool] {
			t.Fatalf("domain catalog has a non-builtin row %v", key)
		}
	}
}

func TestBotValidateHarnessCoherence(t *testing.T) {
	base := func(tools, permissions []string) Bot {
		return Bot{
			ID: "coherence-bot", Name: "Coherence", ProfileID: uuid.New(),
			ModelKind:    ModelKindText,
			DefaultModel: ModelRef{ProviderID: "p", ModelID: "m"},
			Harness: Harness{
				Tools: tools,
				Context: HarnessContext{
					Permissions: permissions,
				},
			},
		}
	}

	// Shape-only Validate remains permissive for a stored bot with no perms.
	loose := base([]string{"read", "write"}, nil)
	if err := loose.Validate(); err != nil {
		t.Fatalf("plain Validate rejected an incoherent harness: %v", err)
	}

	// The coherence gate refuses it and names the missing keys.
	coherent := base([]string{"read", "write"}, []string{KeyFileRead})
	err := coherent.ValidateHarnessCoherence()
	if !HasCode(err, CodeIncoherentHarness) {
		t.Fatalf("err = %v, want code %s", err, CodeIncoherentHarness)
	}

	// A fully covered harness passes.
	covered := base([]string{"read", "write"}, []string{KeyFileRead, KeyFileWrite})
	if err := covered.ValidateHarnessCoherence(); err != nil {
		t.Fatalf("coherent harness rejected: %v", err)
	}
}
