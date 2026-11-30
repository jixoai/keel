package deploymentconfig

import "testing"

// TestDefaultCoreModulesEnabled pins the compatibility default: a project
// without a [modules] table keeps the historical serve graph (identity and
// placement assembled), while an explicit false disables the module.
func TestDefaultCoreModulesEnabled(t *testing.T) {
	config := defaultConfig()
	if !config.Modules.Identity || !config.Modules.Placement {
		t.Fatalf("default modules = %+v, want identity and placement enabled", config.Modules)
	}
}
