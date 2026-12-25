package main

import "testing"

// The root template must never default to a shell or language interpreter:
// mapping one is an explicit operator capability (design §3.1). The explicit
// environment list still wins, so an operator can opt in.
func TestRootTemplateDefaultCommandsExcludeInterpreters(t *testing.T) {
	defaults := sandboxHostCommandNames("")
	want := []string{"browser", "git"}
	if len(defaults) != len(want) {
		t.Fatalf("default host commands = %v, want %v", defaults, want)
	}
	for index, name := range want {
		if defaults[index] != name {
			t.Fatalf("default host commands = %v, want %v", defaults, want)
		}
	}
	blocked := map[string]bool{
		"sh": true, "bash": true, "zsh": true, "dash": true,
		"node": true, "python": true, "python3": true,
	}
	for _, name := range defaults {
		if blocked[name] {
			t.Fatalf("default root template contains interpreter %q (defaults=%v)", name, defaults)
		}
	}
	explicit := sandboxHostCommandNames("sh,node")
	if len(explicit) != 2 || explicit[0] != "sh" || explicit[1] != "node" {
		t.Fatalf("explicit host commands = %v, want [sh node]", explicit)
	}
}
