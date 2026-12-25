package pluginregistry_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/jixoai/keel/internal/pluginregistry"
)

// testExecutable returns an OS-absolute path. The registry contract requires
// filepath.IsAbs, which is false for a Unix-style path on Windows.
func testExecutable(name string) string {
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	return filepath.Join(root, "keel", name)
}

func processManifest() pluginregistry.Manifest {
	return pluginregistry.Manifest{
		ID:           "keel.board",
		Version:      "1.4.0",
		Runtime:      pluginregistry.RuntimeProcess,
		Capabilities: []string{"board", "tasks"},
		Executable:   testExecutable("keel-board-plugin"),
		Args:         []string{"--serve"},
	}
}

func inprocManifest() pluginregistry.Manifest {
	return pluginregistry.Manifest{
		ID:           "keel.identity",
		Version:      "0.3.1",
		Runtime:      pluginregistry.RuntimeInProc,
		Capabilities: []string{"identity"},
	}
}

func TestRegistryRegistersAndListsDeterministically(t *testing.T) {
	registry, err := pluginregistry.New(processManifest(), inprocManifest())
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	if registry.Len() != 2 {
		t.Fatalf("len = %d, want 2", registry.Len())
	}
	listed := registry.List()
	if len(listed) != 2 {
		t.Fatalf("list = %+v", listed)
	}
	if listed[0].ID != "keel.board" || listed[1].ID != "keel.identity" {
		t.Fatalf("list order = [%s, %s]", listed[0].ID, listed[1].ID)
	}
	manifest, ok := registry.Lookup("keel.board")
	if !ok {
		t.Fatal("keel.board is not registered")
	}
	if manifest.Runtime != pluginregistry.RuntimeProcess || manifest.Version != "1.4.0" {
		t.Fatalf("lookup = %+v", manifest)
	}
	if _, ok := registry.Lookup("missing"); ok {
		t.Fatal("missing plugin was reported present")
	}
}

func TestRegistryRefusesDuplicateID(t *testing.T) {
	registry, err := pluginregistry.New(processManifest())
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	duplicate := processManifest()
	duplicate.Version = "2.0.0"
	if err := registry.Register(duplicate); !errors.Is(err, pluginregistry.ErrDuplicateID) {
		t.Fatalf("duplicate register = %v, want ErrDuplicateID", err)
	}
	if registry.Len() != 1 {
		t.Fatalf("len after duplicate = %d", registry.Len())
	}
	if manifest, _ := registry.Lookup("keel.board"); manifest.Version != "1.4.0" {
		t.Fatalf("duplicate replaced the registered manifest: %+v", manifest)
	}
}

func TestRegistryCopiesManifestSlices(t *testing.T) {
	manifest := processManifest()
	registry, err := pluginregistry.New(manifest)
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	manifest.Capabilities[0] = "mutated"
	manifest.Args[0] = "mutated"
	listed := registry.List()[0]
	listed.Capabilities[0] = "mutated-again"
	stored, _ := registry.Lookup("keel.board")
	if stored.Capabilities[0] != "board" || stored.Args[0] != "--serve" {
		t.Fatalf("registry shares slices with the caller: %+v", stored)
	}
}

func TestManifestValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*pluginregistry.Manifest)
		want   error
	}{
		{
			name: "missing id",
			mutate: func(m *pluginregistry.Manifest) {
				m.ID = ""
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "path in id",
			mutate: func(m *pluginregistry.Manifest) {
				m.ID = "../escape"
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "empty version",
			mutate: func(m *pluginregistry.Manifest) {
				m.Version = ""
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "partial semver",
			mutate: func(m *pluginregistry.Manifest) {
				m.Version = "1.4"
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "leading zero",
			mutate: func(m *pluginregistry.Manifest) {
				m.Version = "01.4.0"
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "invalid prerelease",
			mutate: func(m *pluginregistry.Manifest) {
				m.Version = "1.4.0-rc_1"
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "unknown runtime",
			mutate: func(m *pluginregistry.Manifest) {
				m.Runtime = "dynamic"
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "process without executable",
			mutate: func(m *pluginregistry.Manifest) {
				m.Executable = ""
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "inproc with executable",
			mutate: func(m *pluginregistry.Manifest) {
				m.Runtime = pluginregistry.RuntimeInProc
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "duplicate capability",
			mutate: func(m *pluginregistry.Manifest) {
				m.Capabilities = []string{"board", "board"}
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "empty capability",
			mutate: func(m *pluginregistry.Manifest) {
				m.Capabilities = []string{""}
			},
			want: pluginregistry.ErrInvalidManifest,
		},
		{
			name: "shared object executable",
			mutate: func(m *pluginregistry.Manifest) {
				m.Executable = testExecutable("libboard.so")
			},
			want: pluginregistry.ErrRuntimeCodeLoading,
		},
		{
			name: "versioned shared object executable",
			mutate: func(m *pluginregistry.Manifest) {
				m.Executable = testExecutable("libboard.so.1")
			},
			want: pluginregistry.ErrRuntimeCodeLoading,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := processManifest()
			tc.mutate(&manifest)
			err := manifest.Validate()
			if !errors.Is(err, tc.want) {
				t.Fatalf("validate = %v, want %v", err, tc.want)
			}
			if !errors.Is(err, pluginregistry.ErrInvalidManifest) {
				t.Fatalf("validate = %v, want ErrInvalidManifest in the chain", err)
			}
		})
	}
}

func TestValidManifests(t *testing.T) {
	valid := []pluginregistry.Manifest{
		inprocManifest(),
		processManifest(),
		{
			ID:         "keel.compat",
			Version:    "2.0.0-rc.1+build.7",
			Runtime:    pluginregistry.RuntimeProcess,
			Executable: testExecutable("keel-compat-plugin"),
			Args:       []string{"serve", "--flag="},
		},
	}
	for _, manifest := range valid {
		if err := manifest.Validate(); err != nil {
			t.Fatalf("valid manifest %+v: %v", manifest, err)
		}
	}
}

func TestRefuseDynamicLoad(t *testing.T) {
	for _, path := range []string{
		"plugin.so",
		"/opt/keel/plugin.dylib",
		`C:\keel\plugin.dll`,
		"libplugin.so.2",
		"Plugin.DLL",
		"plugin.o",
		"libplugin.a",
		"plugin.wasm",
	} {
		if err := pluginregistry.RefuseDynamicLoad(path); !errors.Is(err, pluginregistry.ErrRuntimeCodeLoading) {
			t.Fatalf("RefuseDynamicLoad(%q) = %v", path, err)
		}
	}
	for _, path := range []string{
		"keel-board-plugin",
		"/opt/keel/keel-board-plugin.exe",
		"plugin-bundle",
	} {
		if err := pluginregistry.RefuseDynamicLoad(path); err != nil {
			t.Fatalf("RefuseDynamicLoad(%q) = %v, want nil", path, err)
		}
	}
}

func TestValidateIdentityDoesNotRequireAnExecutable(t *testing.T) {
	if err := pluginregistry.ValidateIdentity("keel.board", "1.4.0", []string{"board"}); err != nil {
		t.Fatalf("validate identity: %v", err)
	}
	if err := pluginregistry.ValidateIdentity("keel.board", "1.4", []string{"board"}); err == nil {
		t.Fatal("partial version was accepted")
	}
}

func TestRegistryIsConcurrentSafe(t *testing.T) {
	registry, err := pluginregistry.New()
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	var wait sync.WaitGroup
	for i := 0; i < 32; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			manifest := pluginregistry.Manifest{
				ID:           fmt.Sprintf("plugin.%d", index),
				Version:      "1.0.0",
				Runtime:      pluginregistry.RuntimeInProc,
				Capabilities: []string{fmt.Sprintf("cap.%d", index)},
			}
			_ = registry.Register(manifest)
			_ = registry.List()
			_, _ = registry.Lookup(manifest.ID)
		}(i)
	}
	wait.Wait()
	if registry.Len() == 0 {
		t.Fatal("no plugin was registered")
	}
}

func TestProcessExecutableMustBeAbsolute(t *testing.T) {
	manifest := processManifest()
	manifest.Executable = "bin/keel-board-plugin"
	if err := manifest.Validate(); !errors.Is(err, pluginregistry.ErrInvalidManifest) {
		t.Fatalf("relative executable = %v, want ErrInvalidManifest", err)
	}
}

func TestRegistryListIsIndependentOfInitOrder(t *testing.T) {
	first, err := pluginregistry.New(inprocManifest(), processManifest())
	if err != nil {
		t.Fatalf("new first: %v", err)
	}
	second, err := pluginregistry.New(processManifest(), inprocManifest())
	if err != nil {
		t.Fatalf("new second: %v", err)
	}
	for index := range first.List() {
		if first.List()[index].ID != second.List()[index].ID {
			t.Fatalf("list order differs: %+v vs %+v", first.List(), second.List())
		}
	}
}

func TestZeroValueRegistryIsSafe(t *testing.T) {
	var registry pluginregistry.Registry
	if registry.Len() != 0 {
		t.Fatalf("zero len = %d", registry.Len())
	}
	if registry.List() != nil {
		t.Fatalf("zero list = %+v", registry.List())
	}
	if _, ok := registry.Lookup("missing"); ok {
		t.Fatal("zero registry reported a plugin")
	}
	if err := registry.Register(inprocManifest()); err != nil {
		t.Fatalf("register on zero registry: %v", err)
	}
	if registry.Len() != 1 {
		t.Fatalf("len after zero register = %d", registry.Len())
	}
}

func TestRegistryRefusesDuplicateCapabilityAndCaseInsensitiveID(t *testing.T) {
	registry, err := pluginregistry.New(processManifest())
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	capabilityCollision := inprocManifest()
	capabilityCollision.Capabilities = []string{"board"}
	if err := registry.Register(capabilityCollision); !errors.Is(err, pluginregistry.ErrDuplicateCapability) {
		t.Fatalf("capability collision = %v, want ErrDuplicateCapability", err)
	}
	caseCollision := inprocManifest()
	caseCollision.ID = "KEEL.BOARD"
	if err := registry.Register(caseCollision); !errors.Is(err, pluginregistry.ErrDuplicateID) {
		t.Fatalf("case-insensitive duplicate = %v, want ErrDuplicateID", err)
	}
}

func TestValidateIDRejectsWindowsHostileNames(t *testing.T) {
	for _, id := range []string{"CON", "con.board", "NUL", "aux.plugin", "LPT1", "trailing."} {
		if err := pluginregistry.ValidateID(id); err == nil {
			t.Fatalf("ValidateID(%q) accepted a Windows-hostile name", id)
		}
	}
	for _, id := range []string{"keel.board", "console", "com10.plugin", "a-b_c.1"} {
		if err := pluginregistry.ValidateID(id); err != nil {
			t.Fatalf("ValidateID(%q) = %v", id, err)
		}
	}
}

func TestCapabilityImplementationsMayShareACapability(t *testing.T) {
	sqlite := pluginregistry.Manifest{
		ID: "keel.storage.sqlite", Version: "1.0.0", Runtime: pluginregistry.RuntimeInProc,
		Capabilities: []string{"storage"}, Implementation: "sqlite",
	}
	postgres := pluginregistry.Manifest{
		ID: "keel.storage.postgres", Version: "1.0.0", Runtime: pluginregistry.RuntimeInProc,
		Capabilities: []string{"storage"}, Implementation: "postgres",
	}
	registry, err := pluginregistry.New(sqlite, postgres)
	if err != nil {
		t.Fatalf("alternative storage implementations: %v", err)
	}
	if registry.Len() != 2 {
		t.Fatalf("len = %d", registry.Len())
	}
	duplicate := postgres
	duplicate.ID = "keel.storage.postgres.duplicate"
	if err := registry.Register(duplicate); !errors.Is(err, pluginregistry.ErrDuplicateCapability) {
		t.Fatalf("duplicate implementation = %v, want ErrDuplicateCapability", err)
	}
}
