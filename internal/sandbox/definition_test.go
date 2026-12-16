package sandbox

// Definition-model and rule-evaluator tests. These run without the service or a
// shell, so slice A (the rule language) is verifiable on its own; the
// service-level equivalents live in security_test.go and exercise the same
// invariants end to end.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

func catalogFor(t *testing.T, roots ...string) Catalog {
	t.Helper()
	catalog, err := NewCatalog(roots, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	return catalog
}

func pureHostDefinition(tenant uuid.UUID, root string, commands ...string) Definition {
	rules := make([]CommandRule, 0, len(commands))
	for _, name := range commands {
		rules = append(rules, CommandRule{Mode: ModeAllow, Name: name})
	}
	return Definition{
		Name:     "host-files",
		Kind:     KindHost,
		Owner:    Owner{TenantID: tenant, BotID: "bot-owner"},
		Mounts:   []Mount{{Point: "/host", HostPath: root, ReadOnly: true}},
		Commands: CommandPolicy{Default: ModeDeny, Rules: rules},
	}
}

// TestDefinitionRefusesGuardianCommandAlias pins the create-time half of the
// guardian-alias bypass: a guardian rule may not also register an alias name.
func TestDefinitionRefusesGuardianCommandAlias(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	def := pureHostDefinition(uuid.New(), root)
	def.Commands.Rules = []CommandRule{
		{Mode: ModeGuardian, Name: "cat", Alias: "peek"},
		{Mode: ModeAllow, Name: "ls"},
	}
	if _, err := catalogFor(t, root).Validate(def); err == nil {
		t.Fatal("a guardian command rule with an alias was accepted")
	} else if !strings.Contains(err.Error(), "guardian rule cannot alias") {
		t.Fatalf("refusal = %v, want the guardian-alias message", err)
	}
}

// TestDefinitionRefusesFileAliasOverProtectedPath pins the create-time half of
// the file-alias bypass for both deny and guardian rules.
func TestDefinitionRefusesFileAliasOverProtectedPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, protected := range []RuleMode{ModeDeny, ModeGuardian} {
		def := pureHostDefinition(uuid.New(), root, "cat")
		def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
			{Mode: ModeAllow, Path: "/host/docs", Alias: "/pub"},
			{Mode: protected, Path: "/host/docs/secret.txt"},
		}}
		if _, err := catalogFor(t, root).Validate(def); err == nil {
			t.Fatalf("%s rule: an alias overlapping a protected subtree was accepted", protected)
		}
	}
}

// TestEvaluatorTranslatesAliasPaths pins the second line of defence: an alias
// path is matched against the source subtree's rules, so a guardian or deny rule
// cannot be routed around even for a definition that skipped create validation.
func TestEvaluatorTranslatesAliasPaths(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	def := pureHostDefinition(uuid.New(), root, "cat")
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/host/docs", Alias: "/pub"},
		{Mode: ModeGuardian, Path: "/host/docs/secret.txt"},
	}}
	if decision := def.decideFile(bashbridge.PathRead, "/host/docs/secret.txt"); !decision.guardian {
		t.Fatalf("source path decision = %+v, want guardian", decision)
	}
	if decision := def.decideFile(bashbridge.PathRead, "/pub/secret.txt"); !decision.guardian {
		t.Fatalf("alias path decision = %+v, want guardian", decision)
	}
	def.Files.Rules[1].Mode = ModeDeny
	if decision := def.decideFile(bashbridge.PathRead, "/pub/secret.txt"); decision.allowed {
		t.Fatalf("alias path decision = %+v, want a deny", decision)
	}
	if decision := def.decideFile(bashbridge.PathRead, "/pub/readme.md"); !decision.allowed {
		t.Fatalf("unprotected alias path decision = %+v, want allow", decision)
	}
}

// TestDefinitionBlacklistNeedsAcknowledgement pins that blacklist mode is never
// a silent default, and that the acknowledged form validates.
func TestDefinitionBlacklistNeedsAcknowledgement(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	def := pureHostDefinition(uuid.New(), root)
	def.Commands = CommandPolicy{Default: ModeAllow, Rules: []CommandRule{{Mode: ModeDeny, Name: "rm"}}}
	if _, err := catalogFor(t, root).Validate(def); err == nil {
		t.Fatal("commands.default=allow was accepted without an acknowledgement")
	}
	def.Commands.DefaultAllowAcknowledged = true
	if _, err := catalogFor(t, root).Validate(def); err != nil {
		t.Fatalf("acknowledged blacklist rejected: %v", err)
	}
}

// TestDefinitionRefusesHostRootSlash pins that the host root "/" is never a
// mount and never a catalog host root.
func TestDefinitionRefusesHostRootSlash(t *testing.T) {
	t.Parallel()
	if _, err := NewCatalog([]string{"/"}, nil, []string{"ls"}); err == nil {
		t.Fatal("catalog accepted / as a host root")
	}
	root := t.TempDir()
	def := pureHostDefinition(uuid.New(), "/")
	if _, err := catalogFor(t, root).Validate(def); err == nil {
		t.Fatal("a definition mapping the host root / was accepted")
	}
}

// TestDescribeLooseningPinsTheWeakeningSet pinpoints what counts as a loosening.
func TestDescribeLooseningPinsTheWeakeningSet(t *testing.T) {
	t.Parallel()
	current := Definition{
		Mounts:   []Mount{{Point: "/host", HostPath: "/srv/a", ReadOnly: true}},
		Files:    FilePolicy{Default: ModeDeny},
		Commands: CommandPolicy{Default: ModeDeny},
	}
	current.Mounts = []Mount{{Point: "/host", HostPath: "/srv/a", ReadOnly: true}}
	// Make the mount paths resolvable-independent: DescribeLoosening only
	// compares strings, so absolute paths do not need to exist.
	cases := []struct {
		name    string
		mutate  func(*Definition)
		loosing bool
	}{
		{"no change", func(*Definition) {}, false},
		{"add a deny rule", func(d *Definition) {
			d.Commands.Rules = append(d.Commands.Rules, CommandRule{Mode: ModeDeny, Name: "rm"})
		}, false},
		{"deny default to guardian rule", func(d *Definition) {
			// deny -> guardian is weaker: a guardian can approve a later read.
			d.Files.Rules = append(d.Files.Rules, FileRule{Mode: ModeGuardian, Path: "/host/x"})
		}, true},
		{"deny default to an allow rule", func(d *Definition) {
			d.Files.Rules = append(d.Files.Rules, FileRule{Mode: ModeAllow, Path: "/host/x"})
		}, true},
		{"deny default plus a deny rule", func(d *Definition) {
			d.Files.Rules = append(d.Files.Rules, FileRule{Mode: ModeDeny, Path: "/host/x"})
		}, false},
		{"commands default to allow", func(d *Definition) {
			d.Commands.Default = ModeAllow
			d.Commands.DefaultAllowAcknowledged = true
		}, true},
		{"files default to allow", func(d *Definition) { d.Files.Default = ModeAllow }, true},
		{"a new mount", func(d *Definition) {
			d.Mounts = append(d.Mounts, Mount{Point: "/host2", HostPath: "/srv/b", ReadOnly: true})
		}, true},
		{"a mount moves", func(d *Definition) { d.Mounts[0].HostPath = "/srv/b" }, true},
		{"a new alias", func(d *Definition) {
			d.Files.Rules = append(d.Files.Rules, FileRule{Mode: ModeAllow, Path: "/host/a", Alias: "/pub"})
		}, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := current
			candidate.Mounts = append([]Mount(nil), current.Mounts...)
			candidate.Files.Rules = append([]FileRule(nil), current.Files.Rules...)
			candidate.Commands.Rules = append([]CommandRule(nil), current.Commands.Rules...)
			testCase.mutate(&candidate)
			got := DescribeLoosening(current, candidate)
			if testCase.loosing && len(got) == 0 {
				t.Fatal("a loosening was not detected")
			}
			if !testCase.loosing && len(got) != 0 {
				t.Fatalf("no loosening expected, got %v", got)
			}
		})
	}
}

// TestUpdateCannotStripGuardianRules covers the two shapes: deleting the
// guardian rule and downgrading it to allow.
func TestUpdateCannotStripGuardianRules(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"delete", "downgrade", "default"} {
		t.Run(name, func(t *testing.T) {
			current := pureHostDefinition(uuid.New(), t.TempDir())
			// The default decides whether removing a guardian loosens: with
			// files.default=allow the path becomes readable, with deny it becomes
			// stricter. The dangerous shape (the reviewer's probe) is allow.
			current.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
				{Mode: ModeGuardian, Path: "/host/secret.txt"},
			}}
			candidate := current
			switch name {
			case "delete":
				candidate.Files.Rules = nil
			case "downgrade":
				candidate.Files.Rules = []FileRule{{Mode: ModeAllow, Path: "/host/secret.txt"}}
			case "default":
				// Already allow; the loosening shape here is the guardian losing
				// its rule under the allowing default.
				candidate.Files.Rules = nil
			}
			if len(DescribeLoosening(current, candidate)) == 0 {
				t.Fatalf("%s: a loosening was not detected", name)
			}
		})
	}
}

// TestValidateReturnsAnIndependentCopy pins the storage invariant the
// host-protection index relies on: a stored definition never aliases the
// caller's mount/rule slices or ENV map, so a later caller mutation cannot
// change the rules a sibling's protection is derived from.
func TestValidateReturnsAnIndependentCopy(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	def := pureHostDefinition(uuid.New(), root, "cat")
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/host/x"},
	}}
	def.Env = map[string]string{"A": "1"}
	validated, err := catalogFor(t, root).Validate(def)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	validated.Mounts[0].HostPath = "/changed-mount"
	validated.Files.Rules[0].Path = "/host/changed"
	validated.Commands.Rules[0].Name = "changed-command"
	validated.Env["B"] = "2"
	if def.Mounts[0].HostPath != root {
		t.Fatalf("the caller's mount was mutated: %q", def.Mounts[0].HostPath)
	}
	if def.Files.Rules[0].Path != "/host/x" {
		t.Fatalf("the caller's file rule was mutated: %q", def.Files.Rules[0].Path)
	}
	if def.Commands.Rules[0].Name != "cat" {
		t.Fatalf("the caller's command rule was mutated: %q", def.Commands.Rules[0].Name)
	}
	if _, ok := def.Env["B"]; ok {
		t.Fatal("the caller's ENV map was mutated")
	}
}
