package main

// The storage subcommands split positional words from flags before handing the
// flags to the standard library flag set, because Go's flag package stops at the
// first non-flag argument: `keel storage bind --json board team` would otherwise
// lose both scope words.
//
// These tests carry no build tag: the splitter is pure argument work and a
// regression in it must fail in the default build. The end-to-end bind cases
// live in storage_test.go, which needs a real SQLite core.

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

// TestSplitStoragePositional pins the reported bug and the forms it must keep
// working. A boolean flag never consumes the next token; a value flag always
// does; "--" ends flag parsing.
func TestSplitStoragePositional(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		positional []string
		flags      []string
	}{
		{
			// The reported failure: `board` was consumed as --json's value.
			name:       "boolean flag before the positionals",
			args:       []string{"--json", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"--json"},
		},
		{
			name:       "boolean flag after the positionals",
			args:       []string{"board", "team", "--json"},
			positional: []string{"board", "team"},
			flags:      []string{"--json"},
		},
		{
			name:       "single-dash boolean form",
			args:       []string{"-json", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"-json"},
		},
		{
			name:       "inline boolean value",
			args:       []string{"--json=true", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"--json=true"},
		},
		{
			name:       "help before the positionals does not consume them",
			args:       []string{"--help", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"--help"},
		},
		{
			name:       "short help",
			args:       []string{"-h", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"-h"},
		},
		{
			name:       "value flag before the positionals still consumes",
			args:       []string{"--project", ".", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"--project", "."},
		},
		{
			name:       "value flag after the positionals",
			args:       []string{"board", "team", "--project", "."},
			positional: []string{"board", "team"},
			flags:      []string{"--project", "."},
		},
		{
			name:       "inline value flag consumes nothing",
			args:       []string{"--project=.", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"--project=."},
		},
		{
			name:       "numeric value flag",
			args:       []string{"board", "team", "--expected-revision", "5"},
			positional: []string{"board", "team"},
			flags:      []string{"--expected-revision", "5"},
		},
		{
			name:       "numeric value flag before the positionals",
			args:       []string{"--expected-revision", "5", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"--expected-revision", "5"},
		},
		{
			name:       "mixed boolean and value flags",
			args:       []string{"--json", "board", "team", "--expected-revision", "5", "--project", "."},
			positional: []string{"board", "team"},
			flags:      []string{"--json", "--expected-revision", "5", "--project", "."},
		},
		{
			name:       "terminator makes every following token positional",
			args:       []string{"board", "team", "--", "--json"},
			positional: []string{"board", "team", "--json"},
			flags:      nil,
		},
		{
			name:       "terminator before the positionals",
			args:       []string{"--", "board", "team"},
			positional: []string{"board", "team"},
			flags:      nil,
		},
		{
			name:       "a known boolean followed by a value flag keeps the pair",
			args:       []string{"--json", "--project", ".", "board", "team"},
			positional: []string{"board", "team"},
			flags:      []string{"--json", "--project", "."},
		},
		{
			name:       "no flags at all",
			args:       []string{"board", "team"},
			positional: []string{"board", "team"},
			flags:      nil,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			positional, flags := splitStoragePositional(test.args)
			if !reflect.DeepEqual(positional, test.positional) {
				t.Fatalf("positional = %v, want %v (args %v)", positional, test.positional, test.args)
			}
			if !reflect.DeepEqual(flags, test.flags) {
				t.Fatalf("flags = %v, want %v (args %v)", flags, test.flags, test.args)
			}
		})
	}
}

// TestStorageBooleanFlagsMatchTheDeclaredFlagSet pins the boolean set against
// the flag set `bind` actually declares: a boolean flag missing here would
// consume a positional again, and a name here the flag set does not define would
// be a parse error.
func TestStorageBooleanFlagsMatchTheDeclaredFlagSet(t *testing.T) {
	fs, _ := newStorageFlagSet("bind", io.Discard)
	fs.Int64("expected-revision", 0, "")
	fs.String("actor", "", "")
	// Every known boolean must be a real flag of the set (help/h are served by
	// the subcommand dispatcher, not by this FlagSet).
	for name := range storageBooleanFlags {
		trimmed := strings.TrimLeft(name, "-")
		switch trimmed {
		case "help", "h":
			continue
		}
		if fs.Lookup(trimmed) == nil {
			t.Fatalf("%q is in storageBooleanFlags but the bind flag set does not define it", name)
		}
	}
	// And the one boolean the command tree offers is registered.
	if fs.Lookup("json") == nil {
		t.Fatal("bind does not define --json")
	}
	for _, name := range []string{"--json", "-json", "--help", "-h"} {
		if !storageBooleanFlags[name] {
			t.Fatalf("%q is not registered as a boolean flag", name)
		}
	}
	// A value flag must NOT be in the boolean set: consuming its value is the
	// correct behavior.
	for _, name := range []string{"--project", "-project", "--config", "--expected-revision", "--actor"} {
		if storageBooleanFlags[name] {
			t.Fatalf("%q must not be treated as a boolean flag", name)
		}
	}
}
