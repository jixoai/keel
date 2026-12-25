package deploymentconfig

import "testing"

// TestDefaultCoreModulesEnabled pins the compatibility default: a project
// without a [modules] table keeps the historical serve graph (identity and
// placement assembled), and since issue #146 the task board is on as well so
// no install or upgrade needs a configuration step. Superagent stays opt-in
// (it needs operator facts). An explicit false disables any of them.
func TestDefaultCoreModulesEnabled(t *testing.T) {
	config := defaultConfig()
	if !config.Modules.Identity || !config.Modules.Placement || !config.Modules.Board.Enabled {
		t.Fatalf("default modules = %+v, want identity, placement and board enabled", config.Modules)
	}
	if config.Modules.Superagent.Enabled {
		t.Fatalf("default superagent = %+v, want opt-in", config.Modules.Superagent)
	}
}
