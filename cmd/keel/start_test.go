package main

import "testing"

// TestLocalProductModules pins keel start's core module graph: the bundled
// product must assemble identity and placement even without a project document.
func TestLocalProductModules(t *testing.T) {
	modules := localProductModules()
	if !modules.Identity || !modules.Placement {
		t.Fatalf("local product modules = %+v, want identity and placement", modules)
	}
	if modules.Board.Enabled || modules.Superagent.Enabled {
		t.Fatalf("local product enabled an opt-in module: %+v", modules)
	}
}
