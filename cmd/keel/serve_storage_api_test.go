package main

// Serve integration for the storage surface: a real SQLite manager, the real
// serve graph, the real HTTP routes. The lite deployment authenticates every
// request as its local-admin super admin, so this test exercises the same
// authorization path a deployment does.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	if len(engines.Engines) != 1 || engines.Engines[0].Kind != "sqlite" || !engines.Engines[0].BuiltIn {
		t.Fatalf("engines = %+v, want the one built-in sqlite engine", engines.Engines)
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

// TestServeStorageEventsIntegration proves the served graph exposes the SSE tail
// over HTTP: storage.events is true, the first frame is the current snapshot,
// and a committed rebind reaches an already-open stream as a storage fact.
func TestServeStorageEventsIntegration(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	client := liteClient(t)
	base := "http://" + run.addr

	if features := liteCapabilities(t, client, base); !features["storage.events"] {
		t.Fatalf("storage.events = false on a mount-based deployment (features %+v)", features)
	}

	// Open the stream with a cancellable context; the frame reader stops on
	// cancellation. The stream's own frames are parsed by waitSSEEvent.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/storage/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("content type = %q", contentType)
	}
	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(response.Body)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	waitSSEEvent(t, lines, "snapshot", `"coreMount":"local"`)

	// A rebind committed through the API reaches the open stream: the stream
	// subscribes before the write, so no fact is lost. The data line is read
	// once and asserted on both fields (the frame is a single data line).
	status, body := storageServeJSON(t, client, http.MethodPut, base+"/v1/storage/bindings", map[string]any{
		"bindings": map[string]string{storageregistry.ScopeBoard: "local"}, "expectedRevision": 1,
	})
	if status != http.StatusOK {
		t.Fatalf("rebind = %d body=%s", status, body)
	}
	bindingData := waitStorageFact(t, lines)
	for _, want := range []string{`"type":"bindings"`, `"revision":2`, `"scopes":["board"]`} {
		if !strings.Contains(bindingData, want) {
			t.Fatalf("binding fact %q missing %q", bindingData, want)
		}
	}

	// The probe path publishes the mount fact too.
	status, body = storageServeJSON(t, client, http.MethodPost, base+"/v1/storage/mounts/local/probe", nil)
	if status != http.StatusOK {
		t.Fatalf("probe = %d body=%s", status, body)
	}
	mountData := waitStorageFact(t, lines)
	for _, want := range []string{`"type":"mount"`, `"mount":"local"`, `"health":"healthy"`} {
		if !strings.Contains(mountData, want) {
			t.Fatalf("mount fact %q missing %q", mountData, want)
		}
	}
}

// waitStorageFact waits for one storage frame and returns its data line.
func waitStorageFact(t *testing.T, lines <-chan string) string {
	t.Helper()
	deadline := time.After(3 * time.Second)
	event := ""
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("SSE closed before a storage fact")
			}
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
				continue
			}
			if strings.HasPrefix(line, "data: ") && event == "storage" {
				return strings.TrimSpace(strings.TrimPrefix(line, "data: "))
			}
		case <-deadline:
			t.Fatalf("no storage fact arrived (last event %q)", event)
		}
	}
}
