package sandbox

// Equivalence test for the 1.2 delegation: the sandbox command rule language
// now runs through internal/execpolicy. This file keeps a test-only reference
// copy of the pre-delegation logic (commandView, builtinView, commandAliases,
// hostExecutables, guardianCommands) and pins that the delegated path returns
// the same view and the same validation outcome for the same fixtures.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

// --- reference copies of the old logic (test-only) -------------------------

func refCommandView(def Definition, catalog []string) []string {
	denied := make(map[string]bool, len(def.Commands.Rules))
	named := make(map[string]bool, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		if rule.Mode == ModeDeny {
			denied[rule.Name] = true
			continue
		}
		named[rule.Name] = true
	}
	view := make([]string, 0, len(named)+len(def.Commands.Rules))
	seen := make(map[string]bool, len(named)+len(def.Commands.Rules))
	add := func(name string) {
		if name == "" || denied[name] || seen[name] {
			return
		}
		seen[name] = true
		view = append(view, name)
	}
	if def.Commands.Default == ModeDeny {
		for name := range named {
			add(name)
		}
		for name := range sandboxBuiltins {
			if denied[name] || !catalogHas(catalog, name) {
				continue
			}
			if named[name] {
				add(name)
			}
		}
		return view
	}
	for _, name := range catalog {
		add(name)
	}
	for _, rule := range def.Commands.Rules {
		if rule.Executable != "" && rule.Mode != ModeDeny {
			add(rule.Name)
		}
	}
	return view
}

func refBuiltinView(def Definition) map[string]bool {
	denied := make(map[string]bool, len(def.Commands.Rules))
	named := make(map[string]bool, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		if rule.Mode == ModeDeny {
			denied[rule.Name] = true
			continue
		}
		named[rule.Name] = true
	}
	out := make(map[string]bool, len(sandboxBuiltins))
	for name := range sandboxBuiltins {
		if denied[name] {
			continue
		}
		switch def.Commands.Default {
		case ModeDeny:
			if named[name] || name == ":" || name == "true" || name == "false" {
				out[name] = true
			}
		default:
			out[name] = true
		}
	}
	return out
}

func refCommandAliases(def Definition) map[string]string {
	out := make(map[string]string, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		if rule.Alias == "" || rule.Mode == ModeDeny {
			continue
		}
		out[rule.Alias] = rule.Name
	}
	return out
}

func refHostExecutables(def Definition) map[string]string {
	out := make(map[string]string, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		if rule.Mode == ModeDeny || rule.Executable == "" {
			continue
		}
		out[rule.Name] = rule.Executable
	}
	return out
}

func refGuardianCommands(def Definition) map[string]bool {
	out := make(map[string]bool, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		if rule.Mode == ModeGuardian {
			out[rule.Name] = true
		}
	}
	return out
}

func sortedNames(names []string) []string {
	out := append([]string(nil), names...)
	sort.Strings(out)
	return out
}

func sameStrings(a, b []string) bool {
	a, b = sortedNames(a), sortedNames(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSandboxDelegationEquivalenceViews(t *testing.T) {
	t.Parallel()
	catalog := bashbridge.DefaultCommandNames()
	fixtures := []Definition{
		{Commands: CommandPolicy{Default: ModeDeny, Rules: []CommandRule{{Mode: ModeAllow, Name: "cat"}, {Mode: ModeAllow, Name: "ls", Alias: "dir"}}}},
		{Commands: CommandPolicy{Default: ModeDeny, Rules: []CommandRule{{Mode: ModeGuardian, Name: "cat"}, {Mode: ModeAllow, Name: "printf"}, {Mode: ModeDeny, Name: "printf"}}}},
		{Commands: CommandPolicy{Default: ModeAllow, Rules: []CommandRule{{Mode: ModeDeny, Name: "rm"}, {Mode: ModeDeny, Name: "printf"}, {Mode: ModeGuardian, Name: "ls"}}}},
		{Commands: CommandPolicy{Default: ModeAllow, Rules: []CommandRule{{Mode: ModeAllow, Name: "echo", Alias: "say"}}}},
		{Commands: CommandPolicy{Default: ModeDeny, Rules: []CommandRule{{Mode: ModeAllow, Name: "emit", Executable: "/x/emit", Alias: "say"}, {Mode: ModeAllow, Name: "echo"}}}},
	}
	for index, def := range fixtures {
		if got, want := sortedNames(def.commandView(catalog)), sortedNames(refCommandView(def, catalog)); !sameStrings(got, want) {
			t.Fatalf("fixture %d commandView = %v, want %v", index, got, want)
		}
		gotBuiltin, wantBuiltin := def.builtinView(), refBuiltinView(def)
		if len(gotBuiltin) != len(wantBuiltin) {
			t.Fatalf("fixture %d builtinView = %v, want %v", index, gotBuiltin, wantBuiltin)
		}
		for name, want := range wantBuiltin {
			if gotBuiltin[name] != want {
				t.Fatalf("fixture %d builtin %q = %v, want %v", index, name, gotBuiltin[name], want)
			}
		}
		if got, want := def.commandAliases(), refCommandAliases(def); !sameMap(got, want) {
			t.Fatalf("fixture %d aliases = %v, want %v", index, got, want)
		}
		if got, want := def.hostExecutables(), refHostExecutables(def); !sameMap(got, want) {
			t.Fatalf("fixture %d hostExecutables = %v, want %v", index, got, want)
		}
		if got, want := def.guardianCommands(), refGuardianCommands(def); !sameBoolMap(got, want) {
			t.Fatalf("fixture %d guardianCommands = %v, want %v", index, got, want)
		}
	}
}

func sameMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func sameBoolMap(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func TestSandboxDelegationEquivalenceValidation(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	base := func(rules ...CommandRule) Definition {
		return Definition{
			Name: "eq", Kind: KindHost, Owner: Owner{TenantID: uuid.New(), BotID: "b"},
			Mounts:   []Mount{{Point: "/host", HostPath: root, ReadOnly: true}},
			Commands: CommandPolicy{Default: ModeDeny, Rules: rules},
		}
	}
	catalog := catalogFor(t, root)
	valid := []Definition{
		base(CommandRule{Mode: ModeAllow, Name: "cat"}),
		base(CommandRule{Mode: ModeAllow, Name: "cat", Alias: "peek"}),
		base(CommandRule{Mode: ModeGuardian, Name: "cat"}, CommandRule{Mode: ModeAllow, Name: "ls"}),
	}
	for index, def := range valid {
		if _, err := catalog.Validate(def); err != nil {
			t.Fatalf("valid fixture %d refused: %v", index, err)
		}
	}

	invalid := []struct {
		name  string
		def   Definition
		code  Code
		subst string
	}{
		{"guardian alias", base(CommandRule{Mode: ModeGuardian, Name: "cat", Alias: "peek"}, CommandRule{Mode: ModeAllow, Name: "ls"}), CodeInvalid, "guardian rule cannot alias"},
		{"deny alias", base(CommandRule{Mode: ModeDeny, Name: "cat", Alias: "peek"}, CommandRule{Mode: ModeAllow, Name: "ls"}), CodeInvalid, "deny rule cannot alias"},
		{"duplicate name", base(CommandRule{Mode: ModeAllow, Name: "cat"}, CommandRule{Mode: ModeDeny, Name: "cat"}), CodeInvalid, "duplicate rule for"},
		{"unknown registry command", base(CommandRule{Mode: ModeAllow, Name: "definitely-not-a-command"}), CodeInvalid, "is not a gbash registry command"},
		{"alias repeats name", base(CommandRule{Mode: ModeAllow, Name: "cat", Alias: "cat"}), CodeInvalid, "repeats the command name"},
		{"alias shadows registry", base(CommandRule{Mode: ModeAllow, Name: "cat", Alias: "ls"}), CodeInvalid, "shadows a registry command"},
		{"invalid rule mode", base(CommandRule{Mode: RuleMode("maybe"), Name: "cat"}), CodeInvalid, `mode "maybe" is not allow, deny or guardian`},
	}
	for _, tc := range invalid {
		_, err := catalog.Validate(tc.def)
		if err == nil {
			t.Fatalf("%s: accepted", tc.name)
		}
		if CodeOf(err) != tc.code {
			t.Fatalf("%s: code = %v, want %v (%v)", tc.name, CodeOf(err), tc.code, err)
		}
		if !strings.Contains(err.Error(), tc.subst) {
			t.Fatalf("%s: err = %v, want substring %q", tc.name, err, tc.subst)
		}
	}

	// Blacklist mode still needs the acknowledgement, and a default-deny policy
	// with only deny rules is refused.
	blacklist := base(CommandRule{Mode: ModeDeny, Name: "rm"})
	blacklist.Commands.Default = ModeAllow
	if _, err := catalog.Validate(blacklist); err == nil {
		t.Fatal("blacklist without acknowledgement accepted")
	}
	blacklist.Commands.DefaultAllowAcknowledged = true
	if _, err := catalog.Validate(blacklist); err != nil {
		t.Fatalf("acknowledged blacklist refused: %v", err)
	}
	onlyDeny := base(CommandRule{Mode: ModeDeny, Name: "rm"})
	if _, err := catalog.Validate(onlyDeny); err == nil || !strings.Contains(err.Error(), "needs at least one allow or guardian command rule") {
		t.Fatalf("default-deny with only deny = %v, want the historical message", err)
	}

	// A host executable outside the configured roots is refused with the typed
	// sandbox host-command code through the shared resolver on platforms that
	// support host commands; on Windows/js the typed unsupported code is the
	// historical behavior (Catalog.ResolveExecutable returns it first).
	execRoot := t.TempDir()
	outside := t.TempDir()
	outsideExec := writeMappedExecutable(t, outside, "outside", "exit 0\n")
	hostCatalog, err := NewCatalogWithHost([]string{root}, nil, []string{execRoot}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatal(err)
	}
	def := base(CommandRule{Mode: ModeAllow, Name: "outside", Executable: outsideExec})
	// On a platform where host commands are unsupported (Windows/js) the old
	// Catalog.ResolveExecutable returned CodeUnsupported before any containment
	// check; the delegated resolver keeps that contract. On supported platforms
	// the containment refusal is the typed host-command code.
	if _, err := hostCatalog.Validate(def); hostCatalog.HostCommandsSupported() {
		if CodeOf(err) != CodeHostCommandDenied {
			t.Fatalf("outside executable = %v, want %v", err, CodeHostCommandDenied)
		}
	} else if CodeOf(err) != CodeUnsupported {
		t.Fatalf("outside executable on unsupported platform = %v, want %v", err, CodeUnsupported)
	}
	// A non-executable mapping is invalid (or unsupported platform typed).
	plain := filepath.Join(execRoot, "plain")
	if err := os.WriteFile(plain, []byte("not exec"), 0o644); err != nil {
		t.Fatal(err)
	}
	nonExec := base(CommandRule{Mode: ModeAllow, Name: "plain", Executable: plain})
	if _, err := hostCatalog.Validate(nonExec); hostCatalog.HostCommandsSupported() {
		if CodeOf(err) != CodeInvalid {
			t.Fatalf("non-executable = %v, want %v", err, CodeInvalid)
		}
	} else if CodeOf(err) != CodeUnsupported {
		t.Fatalf("non-executable on unsupported platform = %v, want %v", err, CodeUnsupported)
	}
}
