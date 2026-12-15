package boardintegration

// The sync switch at the HTTP boundary: board.manage is required, the write is
// idempotent, a disabled switch can be re-enabled through the same route, and
// the tenant document keeps its other keys.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// TestSyncSwitchBootOffThenEnablePG proves the switch is not a restart-only
// configuration write: a process that booted with sync off still loads its
// configured entries, and enabling the switch brings them into the read model
// without restarting.
func TestSyncSwitchBootOffThenEnablePG(t *testing.T) {
	env := newTestEnvBefore(t, nil, func(e *testEnv) {
		if _, err := e.st.SetTenantConfig(context.Background(), e.tenant, json.RawMessage(
			`{"board":{"enabled":true,"sync":{"enabled":false}}}`,
		)); err != nil {
			t.Fatalf("seed tenant config: %v", err)
		}
		e.addSlackEntry(t, true)
	})
	server := env.server()

	// Sync is off: the status read is still available with the switch value,
	// while every entry read stays 404 sync_disabled.
	statusResp := env.do(t, server, http.MethodGet, "/v1/board/sync/status", "alice", nil)
	if statusResp.status != http.StatusOK {
		t.Fatalf("disabled status = %d %s", statusResp.status, statusResp.body)
	}
	var disabledStatus struct {
		SyncEnabled *bool `json:"syncEnabled"`
	}
	env.decode(t, statusResp, &disabledStatus)
	if disabledStatus.SyncEnabled == nil || *disabledStatus.SyncEnabled {
		t.Fatalf("disabled syncEnabled = %v", disabledStatus.SyncEnabled)
	}
	if resp := env.do(t, server, http.MethodGet, "/v1/board/sync/entries", "alice", nil); resp.status != http.StatusNotFound || !containsCode(resp.body, "sync_disabled") {
		t.Fatalf("sync off entries = %d %s", resp.status, resp.body)
	}

	enabled := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "alice", map[string]any{"enabled": true})
	var mutation syncSwitchMutation
	env.decode(t, enabled, &mutation)
	if !mutation.SyncEnabled {
		t.Fatalf("enable response = %+v", mutation)
	}
	resp := env.do(t, server, http.MethodGet, "/v1/board/sync/entries", "alice", nil)
	if resp.status != http.StatusOK {
		t.Fatalf("entries after enable = %d %s", resp.status, resp.body)
	}
	var entries struct {
		Entries []struct {
			Key string `json:"key"`
		} `json:"entries"`
	}
	env.decode(t, resp, &entries)
	if len(entries.Entries) != 1 || entries.Entries[0].Key != "slack" {
		t.Fatalf("entries after enable = %+v", entries.Entries)
	}
}

// TestSyncSwitchNoOpInvalidatesFlagsPG covers the no-op success path: the
// tenant document was changed by an admin PUT after this process cached
// "sync off". Repeating the already-current value must still drop the cache,
// or the client's immediate status read sees the stale switch for one TTL.
func TestSyncSwitchNoOpInvalidatesFlagsPG(t *testing.T) {
	env := newTestEnvBefore(t, func(options *Options) {
		options.TenantFlagsTTL = time.Hour
	}, func(e *testEnv) {
		if _, err := e.st.SetTenantConfig(context.Background(), e.tenant, json.RawMessage(
			`{"board":{"enabled":true,"sync":{"enabled":false}}}`,
		)); err != nil {
			t.Fatalf("seed tenant config: %v", err)
		}
	})
	server := env.server()

	// Prime the long-lived cache with the off value.
	if resp := env.do(t, server, http.MethodGet, "/v1/board/channels", "alice", nil); resp.status != http.StatusOK {
		t.Fatalf("prime channels = %d %s", resp.status, resp.body)
	}
	// An admin PUT (or another replica) enables sync without this process
	// knowing; the document is now true while the cache still says false.
	if _, err := env.st.SetTenantConfig(context.Background(), env.tenant, json.RawMessage(
		`{"board":{"enabled":true,"sync":{"enabled":true}}}`,
	)); err != nil {
		t.Fatalf("external enable: %v", err)
	}
	noop := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "alice", map[string]any{"enabled": true})
	var mutation syncSwitchMutation
	env.decode(t, noop, &mutation)
	if !mutation.SyncEnabled {
		t.Fatalf("no-op response = %+v", mutation)
	}
	// The no-op must have invalidated the cache; otherwise this is 404
	// sync_disabled from the stale flag read.
	status := env.do(t, server, http.MethodGet, "/v1/board/sync/status", "alice", nil)
	if status.status != http.StatusOK {
		t.Fatalf("status after no-op = %d %s", status.status, status.body)
	}
	var body struct {
		SyncEnabled *bool `json:"syncEnabled"`
	}
	env.decode(t, status, &body)
	if body.SyncEnabled == nil || !*body.SyncEnabled {
		t.Fatalf("syncEnabled after no-op = %v", body.SyncEnabled)
	}
}

func TestSyncSwitchEndpointPG(t *testing.T) {
	env := newTestEnvBefore(t, nil, func(e *testEnv) {
		if _, err := e.st.SetTenantConfig(context.Background(), e.tenant, json.RawMessage(
			`{"board":{"enabled":true,"sync":{"enabled":false}},"telemetry":{"adapter":"memory"}}`,
		)); err != nil {
			t.Fatalf("seed tenant config: %v", err)
		}
	})
	server := env.server()
	ctx := context.Background()

	// With sync off, the status read and the switch answer; every other sync
	// route is 404 sync_disabled.
	statusOff := env.do(t, server, http.MethodGet, "/v1/board/sync/status", "alice", nil)
	if statusOff.status != http.StatusOK {
		t.Fatalf("sync off status = %d %s", statusOff.status, statusOff.body)
	}
	var statusOffBody struct {
		SyncEnabled *bool `json:"syncEnabled"`
	}
	env.decode(t, statusOff, &statusOffBody)
	if statusOffBody.SyncEnabled == nil || *statusOffBody.SyncEnabled {
		t.Fatalf("sync off status syncEnabled = %v", statusOffBody.SyncEnabled)
	}
	if resp := env.do(t, server, http.MethodGet, "/v1/board/sync/entries", "alice", nil); resp.status != http.StatusNotFound || !containsCode(resp.body, "sync_disabled") {
		t.Fatalf("sync off entries = %d %s", resp.status, resp.body)
	}

	// bob has board.write but not board.manage.
	denied := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "bob", map[string]any{"enabled": true})
	if denied.status != http.StatusForbidden || !containsCode(denied.body, "forbidden") {
		t.Fatalf("bob enable = %d %s", denied.status, denied.body)
	}

	// A strict body: unknown fields and a missing value are rejected.
	for _, body := range []map[string]any{
		{"enabled": true, "extra": 1},
		{"enabled": "yes"},
		{},
	} {
		resp := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "alice", body)
		if resp.status != http.StatusBadRequest {
			t.Fatalf("invalid body %v = %d %s", body, resp.status, resp.body)
		}
	}

	// alice is a tenant manager: enabling takes effect immediately.
	enabled := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "alice", map[string]any{"enabled": true})
	var mutation syncSwitchMutation
	env.decode(t, enabled, &mutation)
	if !mutation.SyncEnabled || !mutation.BoardEnabled {
		t.Fatalf("enable response = %+v", mutation)
	}
	status := env.do(t, server, http.MethodGet, "/v1/board/sync/status", "alice", nil)
	if status.status != http.StatusOK {
		t.Fatalf("status after enable = %d %s", status.status, status.body)
	}
	var statusBody struct {
		SyncEnabled *bool `json:"syncEnabled"`
	}
	env.decode(t, status, &statusBody)
	if statusBody.SyncEnabled == nil || !*statusBody.SyncEnabled {
		t.Fatalf("syncEnabled after enable = %v", statusBody.SyncEnabled)
	}

	// The document keeps the unrelated telemetry section.
	record, err := env.st.GetTenantConfig(ctx, env.tenant)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(record.Config, &document); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if document["telemetry"].(map[string]any)["adapter"] != "memory" {
		t.Fatalf("telemetry was lost: %s", record.Config)
	}

	// Repeating the value is idempotent: same revision, same document.
	before := record.Revision
	repeat := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "alice", map[string]any{"enabled": true})
	var repeated syncSwitchMutation
	env.decode(t, repeat, &repeated)
	if !repeated.SyncEnabled || repeated.Revision != before {
		t.Fatalf("idempotent response = %+v, revision before = %d", repeated, before)
	}
	afterRecord, err := env.st.GetTenantConfig(ctx, env.tenant)
	if err != nil {
		t.Fatalf("read config after repeat: %v", err)
	}
	if afterRecord.Revision != before || string(afterRecord.Config) != string(record.Config) {
		t.Fatalf("repeat rewrote the document: revision %d -> %d", before, afterRecord.Revision)
	}

	// Disabling returns the page to the sync_disabled face.
	disabled := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "alice", map[string]any{"enabled": false})
	var off syncSwitchMutation
	env.decode(t, disabled, &off)
	if off.SyncEnabled {
		t.Fatalf("disable response = %+v", off)
	}
	statusAfter := env.do(t, server, http.MethodGet, "/v1/board/sync/status", "alice", nil)
	if statusAfter.status != http.StatusOK {
		t.Fatalf("status after disable = %d %s", statusAfter.status, statusAfter.body)
	}
	var afterBody struct {
		SyncEnabled *bool `json:"syncEnabled"`
	}
	env.decode(t, statusAfter, &afterBody)
	if afterBody.SyncEnabled == nil || *afterBody.SyncEnabled {
		t.Fatalf("status after disable syncEnabled = %v", afterBody.SyncEnabled)
	}

	// Another tenant's manager cannot flip this deployment's sync.
	if resp := env.do(t, server, http.MethodPost, "/v1/board/sync/enabled", "dave", map[string]any{"enabled": true}); resp.status != http.StatusNotFound {
		t.Fatalf("cross-tenant enable = %d %s", resp.status, resp.body)
	}
}
