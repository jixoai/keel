package harnessapi

// The ModelSettingsApplied hook contract: an accepted PUT/DELETE invokes the
// post-apply hook once, after the store and runtime state are consistent; a
// rejected document, a reload failure and an idempotent reset that had no
// override to clear do not.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/modelcfg"
)

type appliedRecorder struct {
	mu      sync.Mutex
	tenants []uuid.UUID
}

func (a *appliedRecorder) record(_ context.Context, tenantID uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tenants = append(a.tenants, tenantID)
}

func (a *appliedRecorder) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.tenants)
}

func TestModelSettingsAppliedHookFiresOnlyOnAcceptedWrites(t *testing.T) {
	settings := newFakeModelSettingsStore()
	runtime := &fakeSettingsRuntime{
		deployment: json.RawMessage(`{"selection":{"providerId":"s2api","modelId":"deepseek-v4.1-flash"}}`),
		candidate:  ModelCandidate{Selection: modelcfg.Selection{ProviderID: "s2api", ModelID: "claude-sonnet-5"}},
	}
	applied := &appliedRecorder{}
	server := settingsServer(t, func(cfg *Config) {
		cfg.ModelSettingsStore = settings
		cfg.ModelSettingsRuntime = runtime
		cfg.ModelSettingsApplied = applied.record
	})
	client := server.Client()
	tenant := uuid.New()

	// A rejected document (validation issues) never fires the hook.
	runtime.issues = []modelcfg.Issue{{Field: "selection.modelId", Message: "unknown model"}}
	if code := doSettingsJSON(t, client, http.MethodPut, server.URL+"/v1/settings/models", tenant,
		map[string]any{"selection": map[string]any{"modelId": "nope"}}, nil); code != 400 {
		t.Fatalf("rejected PUT = %d, want 400", code)
	}
	if applied.count() != 0 {
		t.Fatalf("rejected PUT fired the hook %d times", applied.count())
	}
	runtime.issues = nil

	// A reload failure (validated, runtime refused assembly) is compensated and
	// never fires the hook.
	runtime.applyErr = errors.New("assembly refused")
	if code := doSettingsJSON(t, client, http.MethodPut, server.URL+"/v1/settings/models", tenant,
		map[string]any{"selection": map[string]any{"modelId": "claude-sonnet-5"}}, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("reload-failure PUT = %d, want 422", code)
	}
	if applied.count() != 0 {
		t.Fatalf("reload-failure PUT fired the hook %d times", applied.count())
	}
	runtime.applyErr = nil

	// An accepted PUT fires it once for the tenant.
	if code := doSettingsJSON(t, client, http.MethodPut, server.URL+"/v1/settings/models", tenant,
		map[string]any{"selection": map[string]any{"modelId": "claude-sonnet-5"}}, nil); code != 200 {
		t.Fatalf("accepted PUT = %d", code)
	}
	if applied.count() != 1 || applied.tenants[0] != tenant {
		t.Fatalf("accepted PUT hook calls = %d (%v), want 1 for %s", applied.count(), applied.tenants, tenant)
	}

	// An accepted DELETE fires it once more.
	if code := doSettingsJSON(t, client, http.MethodDelete, server.URL+"/v1/settings/models", tenant, nil, nil); code != 200 {
		t.Fatalf("accepted DELETE = %d", code)
	}
	if applied.count() != 2 {
		t.Fatalf("accepted DELETE hook calls = %d, want 2 total", applied.count())
	}

	// A repeated reset (no override stored) is idempotent and does not fire.
	if code := doSettingsJSON(t, client, http.MethodDelete, server.URL+"/v1/settings/models", tenant, nil, nil); code != 200 {
		t.Fatalf("idempotent DELETE = %d", code)
	}
	if applied.count() != 2 {
		t.Fatalf("idempotent DELETE fired the hook: calls = %d, want 2", applied.count())
	}
}
