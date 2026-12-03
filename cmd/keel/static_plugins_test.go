package main

// Static process-plugin configuration wiring (change keel-plugin-runtime). The
// lifecycle itself is covered by internal/pluginassembly; these tests pin the
// config→spec conversion and the deterministic serve refusal for an enabled
// inproc declaration.

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
)

func TestStaticPluginSpecsFromConfig(t *testing.T) {
	plugins := []deploymentconfig.PluginConfig{
		{
			ID: "com.example.search", Runtime: deploymentconfig.PluginProcess, Enabled: true,
			Version: "1.4.0", Executable: "/opt/keel/search",
			Capabilities:  []string{"search.query", "search.index"},
			Args:          []string{"--mode", "serve"},
			Env:           map[string]string{"LOG_LEVEL": "info"},
			DataNamespace: "com.example.search",
		},
		{ID: "keel.board", Runtime: deploymentconfig.PluginInProc, Enabled: false},
	}
	specs := staticPluginSpecs(plugins)
	if len(specs) != 2 {
		t.Fatalf("specs = %+v", specs)
	}
	if specs[0].ID != "com.example.search" || specs[0].Executable != "/opt/keel/search" ||
		specs[0].Version != "1.4.0" || !specs[0].Enabled ||
		len(specs[0].Capabilities) != 2 || len(specs[0].Args) != 2 ||
		specs[0].Env["LOG_LEVEL"] != "info" || specs[0].DataNamespace != "com.example.search" {
		t.Fatalf("process spec = %+v", specs[0])
	}
	if specs[1].Enabled {
		t.Fatalf("disabled plugin became enabled: %+v", specs[1])
	}
	// The conversion owns its slices/maps: mutating the spec must not mutate
	// the loaded configuration.
	specs[0].Capabilities[0] = "mutated"
	specs[0].Env["LOG_LEVEL"] = "mutated"
	if plugins[0].Capabilities[0] != "search.query" || plugins[0].Env["LOG_LEVEL"] != "info" {
		t.Fatal("staticPluginSpecs aliased the loaded configuration")
	}
	if !hasEnabledProcessPlugin(plugins) {
		t.Fatal("enabled process plugin was not detected")
	}
	if hasEnabledProcessPlugin([]deploymentconfig.PluginConfig{{ID: "inproc", Enabled: true}}) {
		t.Fatal("an enabled inproc-only list reported a process plugin")
	}
}

func TestStaticPluginStateDirPrecedence(t *testing.T) {
	tenant := uuid.New()
	t.Setenv("KEEL_PLUGIN_STATE_DIR", "")
	t.Setenv("KEEL_HOME", "/tmp/keel-home-test")
	got := pluginStateDir(serveOptions{TenantID: tenant})
	if !strings.HasPrefix(got, filepath.Join("/tmp/keel-home-test", "plugin-state", tenant.String())) {
		t.Fatalf("state dir = %q, not scoped under the home base", got)
	}
	explicit := pluginStateDir(serveOptions{TenantID: tenant, PluginsStateDir: "/explicit"})
	if !strings.HasPrefix(explicit, filepath.Join("/explicit", tenant.String())) {
		t.Fatalf("explicit state dir = %q, not scoped under the explicit base", explicit)
	}
	t.Setenv("KEEL_PLUGIN_STATE_DIR", "/env")
	got = pluginStateDir(serveOptions{TenantID: tenant})
	if !strings.HasPrefix(got, filepath.Join("/env", tenant.String())) {
		t.Fatalf("env state dir = %q, not scoped under the env base", got)
	}
}

func TestPluginStateDirScopesByTenantAndProject(t *testing.T) {
	t.Setenv("KEEL_PLUGIN_STATE_DIR", "")
	t.Setenv("KEEL_HOME", "/tmp/keel-scope-test")
	tenantA, tenantB := uuid.New(), uuid.New()
	one := pluginStateDir(serveOptions{TenantID: tenantA, ProjectHome: "/projects/one"})
	two := pluginStateDir(serveOptions{TenantID: tenantA, ProjectHome: "/projects/two"})
	if one == two {
		t.Fatalf("two projects share one plugin state dir: %q", one)
	}
	otherTenant := pluginStateDir(serveOptions{TenantID: tenantB, ProjectHome: "/projects/one"})
	if one == otherTenant {
		t.Fatalf("two tenants share one plugin state dir: %q", one)
	}
}

func TestDaemonPreflightRejectsSharedPluginStateScope(t *testing.T) {
	tenant := uuid.New().String()
	project := func(root, addr string) daemonProject {
		cfg := deploymentconfig.Config{
			Server: deploymentconfig.ServerConfig{Addr: addr, Tenant: tenant},
		}
		cfg.Project.Roots = []string{root}
		return daemonProject{
			Root: root, Name: filepath.Base(root),
			Config: &deploymentconfig.Project{Root: root, Config: cfg},
		}
	}
	d := &daemon{projects: []daemonProject{
		project("/projects/a", "127.0.0.1:19001"),
		project("/projects/a", "127.0.0.1:19002"),
	}}
	if err := d.preflight(); !errors.Is(err, ErrDuplicateProjectTopology) {
		t.Fatalf("shared plugin scope error = %v, want ErrDuplicateProjectTopology", err)
	}
	d = &daemon{projects: []daemonProject{
		project("/projects/a", "127.0.0.1:19001"),
		project("/projects/b", "127.0.0.1:19002"),
	}}
	if err := d.preflight(); err != nil {
		t.Fatalf("distinct plugin scopes were refused: %v", err)
	}
}

func TestRejectUnimplementedServeConfigForStaticPlugins(t *testing.T) {
	if err := rejectUnimplementedServeConfig(serveOptions{
		Plugins: []deploymentconfig.PluginConfig{{
			ID: "test.echo", Runtime: deploymentconfig.PluginProcess, Enabled: true,
			Version: "1.0.0", Executable: "/opt/keel/echo", Capabilities: []string{"echo"},
		}},
	}); err != nil {
		t.Fatalf("an enabled process plugin was refused: %v", err)
	}
	err := rejectUnimplementedServeConfig(serveOptions{
		Plugins: []deploymentconfig.PluginConfig{{ID: "keel.board", Enabled: true}},
	})
	if !errors.Is(err, ErrNotImplementedInBuild) {
		t.Fatalf("inproc refusal error = %v, want ErrNotImplementedInBuild", err)
	}
}
