package toolsurface

import (
	"testing"

	"github.com/jixoai/keel/internal/access"
)

// The official FDE2E device tools are plugin-published names, but their
// permission mapping is explicit: every action of `keel_browser-use_browser`
// needs browser.use and every action of `keel_computer-use_computer` needs
// computer.use. toolauth additionally requires plugin.invoke (tested in
// internal/toolauth); this test pins the toolsurface half.
func TestFDE2EDeviceToolPermissionMapping(t *testing.T) {
	cases := []struct {
		tool    string
		actions []string
		key     string
	}{
		{BrowserUse, []string{ActionBind, ActionStatus, ActionTargets, ActionRun, ActionStop, ActionResume}, access.KeyBrowserUse},
		{ComputerUse, []string{ActionBind, ActionStatus, ActionTargets, ActionRun, ActionStop}, access.KeyComputerUse},
	}
	for _, test := range cases {
		for _, action := range test.actions {
			key, declared := RequiredKey(test.tool, action)
			if !declared {
				t.Fatalf("%s.%s has no explicit declaration", test.tool, action)
			}
			if key != test.key {
				t.Fatalf("%s.%s key = %q, want %q", test.tool, action, key, test.key)
			}
		}
		// An unknown action still takes the tool's fail-closed default, so a
		// model cannot bypass the device key by naming an action the sidecar
		// will reject.
		if key, declared := RequiredKey(test.tool, "not-an-action"); !declared || key != test.key {
			t.Fatalf("%s unknown action = %q/%v, want %q/true", test.tool, key, declared, test.key)
		}
	}
}

func TestFDE2EDeviceToolsAreAggregateTools(t *testing.T) {
	if got := ActionOf(BrowserUse, []byte(`{"action":"run","command":{"cmd":"open"}}`)); got != ActionRun {
		t.Fatalf("browser action = %q", got)
	}
	if got := ActionOf(ComputerUse, []byte(`{"action":"stop"}`)); got != ActionStop {
		t.Fatalf("computer action = %q", got)
	}
	if got := ActionOf(ComputerUse, []byte(`not json`)); got != "" {
		t.Fatalf("malformed action = %q, want empty", got)
	}
}

func TestFDE2EDeviceKeysAreRegistered(t *testing.T) {
	for _, key := range []string{access.KeyBrowserUse, access.KeyComputerUse} {
		spec, ok := access.Lookup(key)
		if !ok {
			t.Fatalf("key %q is not registered", key)
		}
		if spec.Risk != access.RiskHigh {
			t.Fatalf("%s risk = %q, want high", key, spec.Risk)
		}
		if spec.Relation != access.RelationNone {
			t.Fatalf("%s relation = %q, want none", key, spec.Relation)
		}
		if !spec.AllowsScope(access.ScopeTenant) {
			t.Fatalf("%s does not allow tenant scope", key)
		}
	}
	preset, ok := access.LookupBuiltinGroup("bot-operator")
	if !ok {
		t.Fatal("bot-operator preset missing")
	}
	held := map[string]bool{}
	for _, grant := range preset.Grants {
		held[grant.Key] = true
	}
	for _, key := range []string{access.KeyBrowserUse, access.KeyComputerUse, access.KeyPluginInvoke} {
		if !held[key] {
			t.Fatalf("bot-operator does not hold %q", key)
		}
	}
}
