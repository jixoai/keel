//go:build sqlite

package main

// Serve integration for the storage surface: a real SQLite manager, the real
// serve graph, the real HTTP routes. The lite deployment authenticates every
// request as its local-admin super admin, so this test exercises the same
// authorization path a deployment does.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
)

// storageServeJSON performs one JSON request against the running lite server.
func storageServeJSON(t *testing.T, client *http.Client, method, url string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	return liteDo(t, client, method, url, reader, "")
}

// TestServeStorageAPIIntegration proves the served graph exposes the topology
// over HTTP and that a committed rebind through PUT /v1/storage/bindings is
// persisted (visible to a manager reopened on the same file) and reports
// restartRequired.
func TestServeStorageAPIIntegration(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	client := liteClient(t)
	base := "http://" + run.addr

	// The capabilities say the surface is wired: a client gates its controls on
	// these flags.
	features := liteCapabilities(t, client, base)
	for _, key := range []string{"storage.manage", "storage.mounts", "storage.engines", "storage.bindings"} {
		if !features[key] {
			t.Fatalf("capability %q = false on a mount-based deployment (features %+v)", key, features)
		}
	}

	// GET engines: static descriptors, no database read.
	status, body := storageServeJSON(t, client, http.MethodGet, base+"/v1/storage/engines", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /v1/storage/engines = %d body=%s", status, body)
	}
	var engines struct {
		Engines []struct {
			Kind    string `json:"kind"`
			BuiltIn bool   `json:"builtIn"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(body, &engines); err != nil {
		t.Fatalf("engines body: %v (%s)", err, body)
	}
	if len(engines.Engines) != 2 {
		t.Fatalf("engines = %+v", engines.Engines)
	}

	// GET mounts: the declared mount, its core flag, health and revision.
	status, body = storageServeJSON(t, client, http.MethodGet, base+"/v1/storage/mounts", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /v1/storage/mounts = %d body=%s", status, body)
	}
	var mounts struct {
		CoreMount        string `json:"coreMount"`
		BindingsRevision int64  `json:"bindingsRevision"`
		Mounts           []struct {
			Name        string   `json:"name"`
			Engine      string   `json:"engine"`
			Core        bool     `json:"core"`
			BoundScopes []string `json:"boundScopes"`
			Location    string   `json:"location"`
			Health      string   `json:"health"`
		} `json:"mounts"`
	}
	if err := json.Unmarshal(body, &mounts); err != nil {
		t.Fatalf("mounts body: %v (%s)", err, body)
	}
	if mounts.CoreMount != "local" || len(mounts.Mounts) != 1 {
		t.Fatalf("mounts = %+v", mounts)
	}
	if mounts.Mounts[0].Name != "local" || !mounts.Mounts[0].Core ||
		mounts.Mounts[0].Engine != "sqlite" || mounts.Mounts[0].Health == "" {
		t.Fatalf("mount = %+v", mounts.Mounts[0])
	}
	if mounts.BindingsRevision < 1 {
		t.Fatalf("bindings revision = %d", mounts.BindingsRevision)
	}
	if strings.Contains(string(body), "postgres://") {
		t.Fatalf("mounts body leaks a DSN: %s", body)
	}

	// GET one mount and probe it.
	status, body = storageServeJSON(t, client, http.MethodGet, base+"/v1/storage/mounts/local", nil)
	if status != http.StatusOK {
		t.Fatalf("GET one mount = %d body=%s", status, body)
	}
	status, body = storageServeJSON(t, client, http.MethodPost, base+"/v1/storage/mounts/local/probe", nil)
	if status != http.StatusOK {
		t.Fatalf("probe = %d body=%s", status, body)
	}
	var probe struct {
		Mount struct {
			Health string `json:"health"`
			Detail string `json:"detail"`
		} `json:"mount"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		t.Fatalf("probe body: %v (%s)", err, body)
	}
	if probe.Mount.Health != storagemount.HealthHealthy || probe.Error != "" {
		t.Fatalf("probe = %+v", probe)
	}
	// An undeclared mount is a 404.
	status, _ = storageServeJSON(t, client, http.MethodGet, base+"/v1/storage/mounts/nope", nil)
	if status != http.StatusNotFound {
		t.Fatalf("unknown mount = %d", status)
	}
	// GET bindings: the seeded matrix at revision 1.
	status, body = storageServeJSON(t, client, http.MethodGet, base+"/v1/storage/bindings", nil)
	if status != http.StatusOK {
		t.Fatalf("GET bindings = %d body=%s", status, body)
	}
	var bindings struct {
		Revision int64 `json:"revision"`
		Bindings []struct {
			Scope string `json:"scope"`
			Mount string `json:"mount"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(body, &bindings); err != nil {
		t.Fatalf("bindings body: %v (%s)", err, body)
	}
	if bindings.Revision != 1 || len(bindings.Bindings) != 3 {
		t.Fatalf("bindings = %+v", bindings)
	}
	for _, binding := range bindings.Bindings {
		if binding.Scope == storageregistry.ScopeCore && binding.Mount != "local" {
			t.Fatalf("core binding = %+v", binding)
		}
	}

	// A rebind to the only declared mount still moves the revision: the write
	// path is the registry CAS, not a no-op shortcut.
	status, body = storageServeJSON(t, client, http.MethodPut, base+"/v1/storage/bindings", map[string]any{
		"bindings": map[string]string{storageregistry.ScopeBoard: "local"}, "expectedRevision": 1,
	})
	if status != http.StatusOK {
		t.Fatalf("PUT bindings = %d body=%s", status, body)
	}
	var written struct {
		Revision        int64 `json:"revision"`
		RestartRequired bool  `json:"restartRequired"`
		Bindings        []struct {
			Scope string `json:"scope"`
			Mount string `json:"mount"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(body, &written); err != nil {
		t.Fatalf("write body: %v (%s)", err, body)
	}
	if written.Revision != 2 || !written.RestartRequired {
		t.Fatalf("write = %+v", written)
	}
	if len(written.Bindings) != 3 {
		t.Fatalf("committed bindings = %+v", written.Bindings)
	}

	// A stale revision is a 409 and changes nothing.
	status, body = storageServeJSON(t, client, http.MethodPut, base+"/v1/storage/bindings", map[string]any{
		"bindings": map[string]string{storageregistry.ScopeBoard: "local"}, "expectedRevision": 1,
	})
	if status != http.StatusConflict {
		t.Fatalf("stale PUT = %d body=%s", status, body)
	}
	// core is refused with its own code (the API answers 400).
	status, body = storageServeJSON(t, client, http.MethodPut, base+"/v1/storage/bindings", map[string]any{
		"bindings": map[string]string{storageregistry.ScopeCore: "local"}, "expectedRevision": 2,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("core PUT = %d body=%s", status, body)
	}
	if !strings.Contains(string(body), "core_immutable") {
		t.Fatalf("core refusal code missing: %s", body)
	}
	// An undeclared target is a 400.
	status, body = storageServeJSON(t, client, http.MethodPut, base+"/v1/storage/bindings", map[string]any{
		"bindings": map[string]string{storageregistry.ScopeBoard: "missing-mount"}, "expectedRevision": 2,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("undeclared target PUT = %d body=%s", status, body)
	}

	// The commit is durable: a manager reopened on the same file reads revision
	// 2 and every row carries it.
	core := filepath.Join(project.root, "data", "control.db")
	if _, err := os.Stat(core); err != nil {
		t.Fatalf("core control file missing: %v", err)
	}
	reopened, err := storagemount.Open(t.Context(), project.opts.Storage, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("reopen manager: %v", err)
	}
	defer reopened.Close()
	set := reopened.Bindings()
	if set.Revision != 2 {
		t.Fatalf("persisted revision = %d, want 2", set.Revision)
	}
	for _, binding := range set.Bindings {
		if binding.Revision != 2 {
			t.Fatalf("binding row %+v is not stamped with the global revision", binding)
		}
	}
}
