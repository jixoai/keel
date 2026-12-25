package servicehost

// The settings write path (change keel-model-settings): a models document that
// passes ValidateModelsDocument must serve new runs after ApplyModels, keep the
// in-flight generation untouched, and go back to the deployment document on a
// reset; a rejected reload must keep the previous generation serving.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/loadout"
	"github.com/jixoai/keel/internal/store"
)

// documentWithSelection rewrites the shared test document's default selection.
func documentWithSelection(t *testing.T, providerID, modelID, level string) json.RawMessage {
	t.Helper()
	selection := `{"providerId": "` + providerID + `", "modelId": "` + modelID + `"`
	if level != "" {
		selection += `, "reasoningLevel": "` + level + `"`
	}
	selection += `}`
	document := strings.Replace(modelsDocument,
		`"selection": {"providerId": "tenant-gw", "modelId": "deepseek-v4.1-flash", "reasoningLevel": "high"}`,
		`"selection": `+selection, 1)
	if !strings.Contains(document, `"providerId": "`+providerID+`"`) {
		t.Fatalf("selection rewrite failed for %s/%s", providerID, modelID)
	}
	return json.RawMessage(document)
}

// TestModelsDocumentWritePathServesNewRuns is the process-level R3 gate: a
// validated document applies to the next run without a restart, an in-flight
// run keeps the generation it pinned, and a reset returns to the deployment
// document.
func TestModelsDocumentWritePathServesNewRuns(t *testing.T) {
	ctx := context.Background()
	rt := bootWithLLM(t,
		host.TenantConfig{Models: json.RawMessage(modelsDocument)},
		testLLM(map[string]string{"TENANT_GW_KEY": "gw-key", "ANTHROPIC_API_KEY": "anthropic-key"}, "flat-key"))
	t.Cleanup(func() { rt.Close(context.Background()) })

	bootRevision := rt.Snapshot().Revision
	// The deployment document serves tenant-gw/deepseek-v4.1-flash at high.
	if got := rt.ProviderName() + "/" + rt.Model(); got != "tenant-gw/deepseek-v4.1-flash" {
		t.Fatalf("deployment identity = %s", got)
	}
	inflight, err := rt.Binding().Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire in-flight: %v", err)
	}
	defer inflight.Release(ctx)
	oldActive, err := inflight.Runner().Models.Resolve(ctx, kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("in-flight resolve: %v", err)
	}
	if oldActive.ProviderID != "tenant-gw" || oldActive.APIKey != "gw-key" || oldActive.ThinkingLevel != "high" {
		t.Fatalf("in-flight identity = %s/%s %q", oldActive.ProviderID, oldActive.Model, oldActive.ThinkingLevel)
	}

	// The candidate document is validated through the same construction the
	// generation runs; the summary reports what it would serve.
	next := documentWithSelection(t, "anthropic", "claude-sonnet-4-5", "low")
	candidate, issues, err := rt.ValidateModelsDocument(next)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("a valid document must not report issues: %+v", issues)
	}
	if candidate.Selection.ProviderID != "anthropic" || candidate.Selection.ModelID != "claude-sonnet-4-5" ||
		candidate.Selection.ReasoningLevel != "low" {
		t.Fatalf("candidate selection = %+v", candidate.Selection)
	}
	// The summary counts what this process can actually serve: at least the
	// document's two credentialed providers (hidden-gw is not part of the
	// resolution at all).
	if candidate.ProvidersExecutable < 2 || candidate.ModelsSelectable < 2 {
		t.Fatalf("candidate summary = %d providers / %d models, want at least the document's two",
			candidate.ProvidersExecutable, candidate.ModelsSelectable)
	}

	snap, err := rt.ApplyModels(ctx, next)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if snap.Revision != bootRevision+1 {
		t.Fatalf("apply revision = %d, want the boot revision + 1 (%d)", snap.Revision, bootRevision+1)
	}
	if got := rt.ProviderName() + "/" + rt.Model(); got != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("identity after apply = %s, want the new document's", got)
	}
	// The candidate summary describes exactly the generation that got applied.
	applied := rt.Models().(*modelsService)
	if candidate.ProvidersExecutable != applied.ProvidersExecutable() ||
		candidate.ModelsSelectable != applied.ModelsSelectable() {
		t.Fatalf("candidate summary (%d/%d) differs from the applied generation (%d/%d)",
			candidate.ProvidersExecutable, candidate.ModelsSelectable,
			applied.ProvidersExecutable(), applied.ModelsSelectable())
	}

	// A new run resolves the new identity, with the new credential.
	fresh, err := rt.Binding().Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire after apply: %v", err)
	}
	defer fresh.Release(ctx)
	newActive, err := fresh.Runner().Models.Resolve(ctx, kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("new resolve: %v", err)
	}
	if newActive.ProviderID != "anthropic" || newActive.Model != "claude-sonnet-4-5" {
		t.Fatalf("new identity = %s/%s", newActive.ProviderID, newActive.Model)
	}
	if newActive.APIKey != "anthropic-key" || newActive.ThinkingLevel != "low" || newActive.Stream == nil {
		t.Fatalf("new attempt composition = key %q level %q stream %v",
			newActive.APIKey, newActive.ThinkingLevel, newActive.Stream != nil)
	}

	// The in-flight run keeps its pinned generation: same model, same key.
	pinned, err := inflight.Runner().Models.Resolve(ctx, kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("pinned resolve: %v", err)
	}
	if pinned.Model != oldActive.Model || pinned.APIKey != oldActive.APIKey {
		t.Fatalf("the in-flight generation changed under the run: %s/%s", pinned.ProviderID, pinned.Model)
	}

	// Resetting returns to the deployment document.
	reset, err := rt.ApplyModels(ctx, nil)
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if reset.Revision != bootRevision+2 {
		t.Fatalf("reset revision = %d, want the boot revision + 2 (%d)", reset.Revision, bootRevision+2)
	}
	afterReset, err := rt.Binding().Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire after reset: %v", err)
	}
	defer afterReset.Release(ctx)
	resetActive, err := afterReset.Runner().Models.Resolve(ctx, kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("reset resolve: %v", err)
	}
	if resetActive.ProviderID != "tenant-gw" || resetActive.APIKey != "gw-key" {
		t.Fatalf("reset identity = %s/%s, want the deployment document's", resetActive.ProviderID, resetActive.Model)
	}
	if rt.DeploymentModels() == nil {
		t.Fatal("the deployment document must stay readable after a reset")
	}
}

// TestModelsDocumentValidationRejections covers the write-path gate: unknown
// identities, unexecutable providers and a document that clears the default
// selection all come back as field-path issues, and nothing is applied.
func TestModelsDocumentValidationRejections(t *testing.T) {
	ctx := context.Background()
	rt := bootWithLLM(t,
		host.TenantConfig{Models: json.RawMessage(modelsDocument)},
		testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key"))
	t.Cleanup(func() { rt.Close(context.Background()) })
	before := rt.Snapshot()

	cases := []struct {
		name      string
		document  string
		wantField string
	}{
		{
			name:      "unknown model",
			document:  string(documentWithSelection(t, "tenant-gw", "no-such-model", "high")),
			wantField: "selection.modelId",
		},
		{
			name:      "unknown provider",
			document:  `{"selection":{"providerId":"nope","modelId":"deepseek-v4.1-flash"}}`,
			wantField: "selection.providerId",
		},
		{
			name:      "clears the serving default selection",
			document:  `{"providers":[{"id":"tenant-gw","modelIds":["deepseek-v4.1-flash"]}]}`,
			wantField: "selection.modelId",
		},
		{
			name: "incomplete provider",
			document: `{"providers":[{"id":"broken","api":{"type":"openai-chat-completions"},
				"access":{"type":"api-key","env":"BROKEN_KEY"},"modelIds":["m1"]}],
				"selection":{"providerId":"broken","modelId":"m1"}}`,
			wantField: "selection",
		},
		{
			name:      "unsupported api type in the patch",
			document:  `{"providers":[{"id":"broken","api":{"type":"carrier-pigeon"},"modelIds":["m1"]}]}`,
			wantField: "document",
		},
		{
			name:      "unknown reasoning level",
			document:  string(documentWithSelection(t, "tenant-gw", "deepseek-v4.1-flash", "maximum")),
			wantField: "selection.reasoningLevel",
		},
		{
			name:      "document shape",
			document:  `{"providers":"not-an-array"}`,
			wantField: "document",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues, err := rt.ValidateModelsDocument(json.RawMessage(tc.document))
			if err != nil {
				t.Fatalf("validate: %v", err)
			}
			if len(issues) == 0 {
				t.Fatal("the document must be refused with issues")
			}
			if !strings.HasPrefix(issues[0].Field, tc.wantField) {
				t.Fatalf("first issue field = %q, want prefix %q (issues %+v)", issues[0].Field, tc.wantField, issues)
			}
			for _, issue := range issues {
				if strings.Contains(issue.Message, "gw-key") || strings.Contains(issue.Message, "flat-key") {
					t.Fatalf("an issue leaked a credential value: %+v", issue)
				}
			}
		})
	}
	// No rejected validation may have touched the runtime.
	if after := rt.Snapshot(); after.Revision != before.Revision || after.Generation != before.Generation {
		t.Fatalf("a rejected validation changed the generation: before %d/%d after %d/%d",
			before.Revision, before.Generation, after.Revision, after.Generation)
	}
	if rt.Models() == nil {
		t.Fatal("the serving generation must stay intact")
	}
	active, err := rt.Models().Resolve(ctx, kernel.Scope{}, nil)
	if err != nil || active.ProviderID != "tenant-gw" {
		t.Fatalf("the deployment identity must keep resolving: %+v (%v)", active, err)
	}
}

// TestModelsDocumentValidationReportsCredentialFieldPaths: a credential the
// process cannot resolve is reported where the operator edits it
// (providers[id].access.*), not as a generic document failure. A variable that
// is set but empty never falls back to the process key, so this is a real
// refusal even when a flat key exists.
func TestModelsDocumentValidationReportsCredentialFieldPaths(t *testing.T) {
	llm := testLLM(map[string]string{"TENANT_GW_KEY": "gw-key", "EMPTY_KEY": ""}, "flat-key")
	rt := bootWithLLM(t, host.TenantConfig{Models: json.RawMessage(modelsDocument)}, llm)
	t.Cleanup(func() { rt.Close(context.Background()) })

	document := json.RawMessage(`{"providers":[{"id":"nokey",
		"api":{"type":"openai-chat-completions","baseUrl":"https://nokey.example.invalid/v1"},
		"access":{"type":"api-key","env":"EMPTY_KEY"},"modelIds":["m1"]}],
		"selection":{"providerId":"nokey","modelId":"m1"}}`)
	_, issues, err := rt.ValidateModelsDocument(document)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(issues) == 0 {
		t.Fatal("an unresolvable credential must be refused")
	}
	if issues[0].Field != "providers[nokey].access.env" {
		t.Fatalf("credential issue field = %q, want providers[nokey].access.env (issues %+v)", issues[0].Field, issues)
	}
	if !strings.Contains(issues[0].Message, "EMPTY_KEY") {
		t.Fatalf("the issue must name the variable: %+v", issues[0])
	}
}

// TestRejectedReloadKeepsTheServingGeneration is R1's "failure does not adopt"
// gate: a reload whose new generation cannot activate is rejected AND the
// runtime that was serving keeps serving (the engine had already adopted the
// broken graph, so the rejection must roll back).
func TestRejectedReloadKeepsTheServingGeneration(t *testing.T) {
	ctx := context.Background()
	rt := bootWithLLM(t,
		host.TenantConfig{Models: json.RawMessage(modelsDocument)},
		testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key"))
	t.Cleanup(func() { rt.Close(context.Background()) })
	before := rt.Snapshot()

	broken := host.TenantConfig{Models: json.RawMessage(`{"providers":[{"id":"broken","api":{"type":"carrier-pigeon"},
		"access":{"type":"api-key","env":"BROKEN_KEY"},"modelIds":["m1"]}],
		"selection":{"providerId":"broken","modelId":"m1"}}`)}
	if _, err := rt.Reload(ctx, broken, loadout.Options{Revision: 9}); err == nil {
		t.Fatal("a document that cannot activate must be rejected")
	}
	if rt.Models() == nil {
		t.Fatal("the previous generation must keep serving after a rejected reload")
	}
	active, err := rt.Models().Resolve(ctx, kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("resolve after rejection: %v", err)
	}
	if active.ProviderID != "tenant-gw" || active.APIKey != "gw-key" {
		t.Fatalf("identity after rejection = %s/%s", active.ProviderID, active.Model)
	}
	if got := rt.ProviderName() + "/" + rt.Model(); got != "tenant-gw/deepseek-v4.1-flash" {
		t.Fatalf("advertised identity after rejection = %s", got)
	}
	if after := rt.Snapshot(); after.Revision != before.Revision {
		t.Fatalf("a rejected reload must not move the revision: %d -> %d", before.Revision, after.Revision)
	}
	fresh, err := rt.Binding().Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire after rejection: %v", err)
	}
	defer fresh.Release(ctx)
	if fresh.Runner().Models == nil {
		t.Fatal("a new run must still resolve a model service")
	}
	resolved, err := fresh.Runner().Models.Resolve(ctx, kernel.Scope{}, nil)
	if err != nil || resolved.ProviderID != "tenant-gw" {
		t.Fatalf("a new run after rejection = %+v (%v)", resolved, err)
	}
}

// TestStoredSecretResolvesAnAttempt is the K3/K4 integration gate: with the
// real store and a real SecretBox, `access.ref: secret:NAME` resolves the
// attempt's credential from the tenant secret store, and without one the same
// document fails closed naming the secret — never falling back to the
// environment that happens to hold the name.
func TestStoredSecretResolvesAnAttempt(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	box, err := store.NewSecretBox(bytes.Repeat([]byte{0x5a}, 32))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	tenant := uuid.New()
	const plaintext = "stored-gateway-key"
	if _, err := st.PutTenantSecret(ctx, tenant, "gw_key", []byte(plaintext), box); err != nil {
		t.Fatalf("put secret: %v", err)
	}

	document := json.RawMessage(`{"providers":[{"id":"store-gw",
		"api":{"type":"openai-chat-completions","baseUrl":"https://gw.example.invalid/v1"},
		"access":{"type":"api-key","ref":"secret:gw_key"},"modelIds":["m1"]}],
		"selection":{"providerId":"store-gw","modelId":"m1"}}`)

	// The hosting process's lookup closure: decrypt the tenant's secret.
	lookup := func(name string) (string, bool) {
		value, found, err := st.GetTenantSecret(ctx, tenant, name, box)
		if err != nil || !found || len(value) == 0 {
			return "", false
		}
		return string(value), true
	}
	llm := testLLM(map[string]string{"gw_key": "environment-decoy"}, "flat-key")
	llm.LookupSecret = lookup
	rt := bootWithLLM(t, host.TenantConfig{Models: document}, llm)
	t.Cleanup(func() { rt.Close(context.Background()) })

	active, err := rt.Models().Resolve(ctx, kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if active.APIKey != plaintext {
		t.Fatalf("APIKey = %q, want the stored secret (the environment value must not be used)", active.APIKey)
	}

	// Without the secret store the same document is refused, naming the secret
	// and never leaking the value or the environment decoy. (The runtime below
	// boots on the shared document, which needs no secret, and is then asked to
	// validate the secret-bearing one.)
	noStore := bootWithLLM(t, host.TenantConfig{Models: json.RawMessage(modelsDocument)},
		testLLM(map[string]string{"gw_key": "environment-decoy"}, "flat-key"))
	t.Cleanup(func() { noStore.Close(context.Background()) })
	if noStore.Models() == nil {
		t.Fatal("the deployment generation could not be assembled")
	}
	_, rejected, err := noStore.ValidateModelsDocument(document)
	if err != nil {
		t.Fatalf("validate without a secret store: %v", err)
	}
	if len(rejected) == 0 {
		t.Fatal("a secret: reference without a secret store must be refused")
	}
	rendered, _ := json.Marshal(rejected)
	if !strings.Contains(string(rendered), "gw_key") || !strings.Contains(string(rendered), "KEEL_SECRET_KEY") {
		t.Fatalf("the refusal must name the secret and the missing store: %s", rendered)
	}
	if strings.Contains(string(rendered), plaintext) || strings.Contains(string(rendered), "environment-decoy") {
		t.Fatalf("the refusal leaked a credential: %s", rendered)
	}
}

// TestBootFallsBackToTheDeploymentDocumentWhenTheOverrideCannotBeServed pins
// the anti-brick rule: a stored override whose credentials no longer resolve
// (a deleted secret, an unset environment variable) must not take the
// deployment down on the next boot. The deployment document serves, the boot
// says exactly which override it refused, and the settings read can name it so
// the operator fixes or deletes the row.
func TestBootFallsBackToTheDeploymentDocumentWhenTheOverrideCannotBeServed(t *testing.T) {
	deployment := json.RawMessage(`{
		"providers":[{"id":"dep-gw","api":{"type":"openai-chat-completions","baseUrl":"https://dep.example.invalid/v1"},
			"access":{"type":"api-key","env":"DEP_KEY"},"modelIds":["deepseek-v4.1-flash"]}],
		"selection":{"providerId":"dep-gw","modelId":"deepseek-v4.1-flash"}}`)
	// The stored override references a tenant secret this process cannot
	// resolve: LookupSecret is nil, which is exactly the "no secret store /
	// nothing stored" state that used to fail boot.
	override := json.RawMessage(`{
		"providers":[{"id":"stored-gw","api":{"type":"openai-chat-completions","baseUrl":"https://stored.example.invalid/v1"},
			"access":{"type":"api-key","ref":"secret:GONE_KEY"},"modelIds":["deepseek-v4.1-flash"]}],
		"selection":{"providerId":"stored-gw","modelId":"deepseek-v4.1-flash"}}`)

	st := kernel.NewMemStore()
	k := kernel.New(st, kernel.Options{})
	rt, err := Boot(context.Background(), Config{
		Seams:            Seams{Committer: k, Reader: k, Leases: k, External: k, Runs: fakeMirror{}, Logger: discardLogger()},
		Tenant:           host.TenantConfig{Models: override},
		LLM:              testLLM(map[string]string{"DEP_KEY": "env-value"}, ""),
		DeploymentModels: deployment,
		OverrideRevision: 9,
		RuntimeID:        "test-runtime",
	})
	if err != nil {
		t.Fatalf("a stored override that cannot be served must fall back, not fail boot: %v", err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })

	rejected, ok := rt.RejectedModelsOverride()
	if !ok {
		t.Fatal("the fallback must be reported")
	}
	if rejected.Revision != 9 {
		t.Fatalf("rejected revision = %d, want 9", rejected.Revision)
	}
	if !strings.Contains(rejected.Reason, "GONE_KEY") {
		t.Fatalf("the reason must name the credential that vanished: %q", rejected.Reason)
	}
	// What is serving is the deployment document, not the refused override.
	service := rt.Models()
	if service == nil {
		t.Fatal("the deployment document must serve after the fallback")
	}
	if got := service.DefaultSelection(); got.ProviderID != "dep-gw" {
		t.Fatalf("serving provider = %q, want the deployment one (dep-gw)", got.ProviderID)
	}
}

// TestBootKeepsFailingWhenTheDeploymentDocumentItselfIsBroken pins the other
// half: the fallback is only for the stored override — a deployment document
// this process cannot serve is still fatal, because it is the deployment's own
// file.
func TestBootKeepsFailingWhenTheDeploymentDocumentItselfIsBroken(t *testing.T) {
	broken := json.RawMessage(`{"providers":[{"id":"x","api":{"type":"carrier-pigeon"}}]}`)
	st := kernel.NewMemStore()
	k := kernel.New(st, kernel.Options{})
	rt, err := Boot(context.Background(), Config{
		Seams:            Seams{Committer: k, Reader: k, Leases: k, External: k, Runs: fakeMirror{}, Logger: discardLogger()},
		Tenant:           host.TenantConfig{Models: broken},
		DeploymentModels: broken,
		RuntimeID:        "test-runtime",
	})
	if err == nil {
		rt.Close(context.Background())
		t.Fatal("a broken deployment document must still fail boot")
	}
	if !strings.Contains(err.Error(), "api.type") {
		t.Fatalf("boot error must carry the resolver's diagnostic: %v", err)
	}
}

// modelsDocumentNoDefault is the fresh-deployment shape issue #55 starts from:
// the tenant document names providers but no default selection.
const modelsDocumentNoDefault = `{
  "providers": [
    {"id": "tenant-gw", "name": "tenant-gw",
     "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example.invalid/v1"},
     "access": {"type": "api-key", "env": "TENANT_GW_KEY"},
     "modelIds": ["deepseek-v4.1-flash"]}
  ]
}`

// bootstrapDraftDocument is what the add-provider flow writes before its first
// probe: the serving providers plus the new one, no selection.
const bootstrapDraftDocument = `{
  "providers": [
    {"id": "tenant-gw", "name": "tenant-gw",
     "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example.invalid/v1"},
     "access": {"type": "api-key", "env": "TENANT_GW_KEY"},
     "modelIds": ["deepseek-v4.1-flash"]},
    {"id": "magpie-bootstrap", "name": "Magpie",
     "api": {"type": "openai-chat-completions", "baseUrl": "https://magpie.example.invalid/v1"},
     "access": {"type": "none"},
     "modelIds": ["deepseek-v4.1-flash"]}
  ]
}`

// TestModelsDocumentValidationAllowsBootstrapWithoutDefaultSelection pins the
// issue #55 contract: before any default exists, the write path accepts a
// provider-only candidate, returns the zero selection instead of inventing one,
// and the applied generation serves runs that carry their own selection.
func TestModelsDocumentValidationAllowsBootstrapWithoutDefaultSelection(t *testing.T) {
	ctx := context.Background()
	rt := bootWithLLM(t,
		host.TenantConfig{Models: json.RawMessage(modelsDocumentNoDefault)},
		testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key"))
	t.Cleanup(func() { rt.Close(context.Background()) })

	service := rt.Models()
	if service == nil {
		t.Fatal("a document with providers and no selection must still boot")
	}
	if got := service.DefaultSelection(); got.ModelID != "" || got.ProviderID != "" {
		t.Fatalf("fresh deployment default = %+v, want none", got)
	}
	if _, err := service.Resolve(ctx, kernel.Scope{}, nil); err == nil {
		t.Fatal("a run without its own selection must fail while the document names no default")
	}
	revision := rt.Snapshot().Revision

	candidate, issues, err := rt.ValidateModelsDocument(json.RawMessage(bootstrapDraftDocument))
	if err != nil {
		t.Fatalf("validate bootstrap draft: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("a provider-only draft on a default-less deployment must be accepted: %+v", issues)
	}
	if candidate.Selection.ProviderID != "" || candidate.Selection.ModelID != "" {
		t.Fatalf("bootstrap candidate invented a selection: %+v", candidate.Selection)
	}
	if candidate.ProvidersExecutable < 2 || candidate.ModelsSelectable < 2 {
		t.Fatalf("bootstrap summary = %d providers / %d models, want the two credentialed providers",
			candidate.ProvidersExecutable, candidate.ModelsSelectable)
	}

	snap, err := rt.ApplyModels(ctx, json.RawMessage(bootstrapDraftDocument))
	if err != nil {
		t.Fatalf("apply bootstrap draft: %v", err)
	}
	if snap.Revision != revision+1 {
		t.Fatalf("apply revision = %d, want %d", snap.Revision, revision+1)
	}
	applied := rt.Models()
	if applied == nil {
		t.Fatal("the applied bootstrap document must serve")
	}
	if got := applied.DefaultSelection(); got.ModelID != "" {
		t.Fatalf("applying the draft invented a default: %+v", got)
	}
	// A run that carries its own selection resolves against the applied
	// document; a run with no selection still has nowhere to resolve.
	active, err := applied.Resolve(ctx, kernel.Scope{}, json.RawMessage(
		`{"providerId":"magpie-bootstrap","modelId":"deepseek-v4.1-flash"}`))
	if err != nil {
		t.Fatalf("explicit selection after bootstrap: %v", err)
	}
	if active.ProviderID != "magpie-bootstrap" || active.Model != "deepseek-v4.1-flash" {
		t.Fatalf("explicit selection resolved to %s/%s", active.ProviderID, active.Model)
	}
	if _, err := applied.Resolve(ctx, kernel.Scope{}, nil); err == nil {
		t.Fatal("a run without a selection must still fail after the bootstrap draft")
	}
}

// TestModelsDocumentValidationStillRefusesClearingTheServingDefault pins the
// other half: once a default exists, a candidate that drops it is refused with
// the same field path, and the serving generation is untouched.
func TestModelsDocumentValidationStillRefusesClearingTheServingDefault(t *testing.T) {
	rt := bootWithLLM(t,
		host.TenantConfig{Models: json.RawMessage(modelsDocument)},
		testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key"))
	t.Cleanup(func() { rt.Close(context.Background()) })
	before := rt.Snapshot()

	_, issues, err := rt.ValidateModelsDocument(json.RawMessage(bootstrapDraftDocument))
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(issues) != 1 || issues[0].Field != "selection.modelId" {
		t.Fatalf("clearing the serving default issues = %+v, want selection.modelId", issues)
	}
	if !strings.Contains(issues[0].Message, "a default selection is required") {
		t.Fatalf("refusal message = %q, want the existing default-selection contract", issues[0].Message)
	}
	if after := rt.Snapshot(); after.Revision != before.Revision || after.Generation != before.Generation {
		t.Fatalf("a refused clear changed the generation: %d/%d -> %d/%d",
			before.Revision, before.Generation, after.Revision, after.Generation)
	}
	if got := rt.Models().DefaultSelection(); got.ProviderID != "tenant-gw" || got.ModelID != "deepseek-v4.1-flash" {
		t.Fatalf("the serving default changed after a refused clear: %+v", got)
	}
}

// TestModelsDocumentValidationProviderIDOnlySelection pins the other half of
// the selection vocabulary (issue #62): the server's defaultSelectionIssues
// treats any non-zero selection as executable, so a providerId with no modelId
// is refused with selection.modelId in BOTH serving states. Before any default
// exists the candidate must not be mistaken for the zero-value "no default"
// spelling, and after a default exists it must not fall through to the
// "clearing the default" message either.
func TestModelsDocumentValidationProviderIDOnlySelection(t *testing.T) {
	providerIDOnly := json.RawMessage(`{
		"providers": [
			{"id": "tenant-gw", "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example.invalid/v1"},
			 "access": {"type": "api-key", "env": "TENANT_GW_KEY"}, "modelIds": ["deepseek-v4.1-flash"]}
		],
		"selection": {"providerId": "tenant-gw", "modelId": ""}
	}`)
	zeroSelection := json.RawMessage(`{
		"providers": [
			{"id": "tenant-gw", "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example.invalid/v1"},
			 "access": {"type": "api-key", "env": "TENANT_GW_KEY"}, "modelIds": ["deepseek-v4.1-flash"]}
		],
		"selection": {"providerId": "", "modelId": ""}
	}`)
	llm := testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key")

	t.Run("no serving default", func(t *testing.T) {
		rt := bootWithLLM(t, host.TenantConfig{Models: json.RawMessage(modelsDocumentNoDefault)}, llm)
		t.Cleanup(func() { rt.Close(context.Background()) })

		_, issues, err := rt.ValidateModelsDocument(providerIDOnly)
		if err != nil {
			t.Fatalf("validate providerId-only: %v", err)
		}
		if len(issues) != 1 || issues[0].Field != "selection.modelId" {
			t.Fatalf("providerId-only issues = %+v, want selection.modelId", issues)
		}
		if !strings.Contains(issues[0].Message, "model id is required") {
			t.Fatalf("providerId-only message = %q, want the factory's model-id verdict", issues[0].Message)
		}
		// The zero-value selection is the only legal "no default" spelling.
		if _, issues, err := rt.ValidateModelsDocument(zeroSelection); err != nil || len(issues) > 0 {
			t.Fatalf("zero-value selection = %+v / %v, want accepted", issues, err)
		}
	})

	t.Run("serving default", func(t *testing.T) {
		rt := bootWithLLM(t, host.TenantConfig{Models: json.RawMessage(modelsDocument)}, llm)
		t.Cleanup(func() { rt.Close(context.Background()) })

		_, issues, err := rt.ValidateModelsDocument(providerIDOnly)
		if err != nil {
			t.Fatalf("validate providerId-only: %v", err)
		}
		if len(issues) != 1 || issues[0].Field != "selection.modelId" {
			t.Fatalf("providerId-only issues = %+v, want selection.modelId", issues)
		}
		// The verdict is the providerId-only issue, not the clearing-default
		// message: the selection is malformed before it is a removal.
		if strings.Contains(issues[0].Message, "a default selection is required") {
			t.Fatalf("providerId-only was reported as a cleared default: %q", issues[0].Message)
		}
		if !strings.Contains(issues[0].Message, "model id is required") {
			t.Fatalf("providerId-only message = %q, want the factory's model-id verdict", issues[0].Message)
		}
	})
}

// TestModelsDocumentValidationEmptyProvidersBoundary pins the delete-last-
// provider edge of issue #62. The boundary itself is unchanged by the
// bootstrap change: an empty providers array with the zero selection is a
// legal document while no serving default exists (the extreme provider-only
// draft), and the write path refuses the same document once it would drop a
// serving default — the delete path must clear the selection explicitly, and
// the refusal must leave the serving generation intact (no dangling default).
func TestModelsDocumentValidationEmptyProvidersBoundary(t *testing.T) {
	ctx := context.Background()
	empty := json.RawMessage(`{"providers":[]}`)

	t.Run("no serving default", func(t *testing.T) {
		rt := bootWithLLM(t,
			host.TenantConfig{Models: json.RawMessage(modelsDocumentNoDefault)},
			testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key"))
		t.Cleanup(func() { rt.Close(context.Background()) })

		candidate, issues, err := rt.ValidateModelsDocument(empty)
		if err != nil {
			t.Fatalf("validate empty providers: %v", err)
		}
		if len(issues) != 0 {
			t.Fatalf("an empty providers array with no default must be accepted: %+v", issues)
		}
		if candidate.Selection.ProviderID != "" || candidate.Selection.ModelID != "" {
			t.Fatalf("empty document invented a selection: %+v", candidate.Selection)
		}
		// The builtin catalog still resolves when the document declares no
		// providers; the acceptance fact is the empty issue list, not an empty
		// catalog (the write path's removal protection compares these ids).
		if len(candidate.ProviderIDs) == 0 {
			t.Fatal("the builtin catalog should still resolve providers for an empty document")
		}
		if _, err := rt.ApplyModels(ctx, empty); err != nil {
			t.Fatalf("apply empty providers: %v", err)
		}
		if rt.Models() == nil {
			t.Fatal("the applied empty document must still carry a model service")
		}
		if got := rt.Models().DefaultSelection(); got.ProviderID != "" || got.ModelID != "" {
			t.Fatalf("the empty document invented a default: %+v", got)
		}
	})

	t.Run("serving default", func(t *testing.T) {
		rt := bootWithLLM(t,
			host.TenantConfig{Models: json.RawMessage(modelsDocument)},
			testLLM(map[string]string{"TENANT_GW_KEY": "gw-key"}, "flat-key"))
		t.Cleanup(func() { rt.Close(context.Background()) })
		before := rt.Snapshot()

		// What deleteProvider writes when the deleted row was the only
		// provider: providers [] and the selection key gone (an explicit clear).
		_, issues, err := rt.ValidateModelsDocument(empty)
		if err != nil {
			t.Fatalf("validate: %v", err)
		}
		if len(issues) != 1 || issues[0].Field != "selection.modelId" {
			t.Fatalf("deleting the only provider issues = %+v, want selection.modelId", issues)
		}
		if !strings.Contains(issues[0].Message, "a default selection is required") {
			t.Fatalf("refusal message = %q, want the existing default-selection contract", issues[0].Message)
		}
		if after := rt.Snapshot(); after.Revision != before.Revision || after.Generation != before.Generation {
			t.Fatalf("a refused delete changed the generation: %d/%d -> %d/%d",
				before.Revision, before.Generation, after.Revision, after.Generation)
		}
		if got := rt.Models().DefaultSelection(); got.ProviderID != "tenant-gw" || got.ModelID != "deepseek-v4.1-flash" {
			t.Fatalf("the serving default changed after a refused delete: %+v", got)
		}
	})
}

// TestModelsDocumentAcceptsProviderLogo is the real-runtime half of the
// provider-logo write path (issues #145/#161): modelcfg's strict nested decode
// must accept the `logo: {fileId}` field the settings UI writes, while the
// retired recipe shape is still refused. The ownership/completion/raster check
// lives in harnessapi's settings write path and is tested there against a real
// modelcfg runtime.
func TestModelsDocumentAcceptsProviderLogo(t *testing.T) {
	rt := bootWithLLM(t,
		host.TenantConfig{Models: json.RawMessage(modelsDocument)},
		testLLM(map[string]string{"TENANT_GW_KEY": "gw-key", "ANTHROPIC_API_KEY": "anthropic-key"}, "flat-key"))
	t.Cleanup(func() { rt.Close(context.Background()) })

	fileID := uuid.NewString()
	logoDocument := strings.Replace(modelsDocument,
		`"modelIds": ["deepseek-v4.1-flash"]},`,
		`"modelIds": ["deepseek-v4.1-flash"], "logo": {"fileId": "`+fileID+`"}},`, 1)
	if !strings.Contains(logoDocument, `"logo": {"fileId": "`+fileID+`"}`) {
		t.Fatal("logo document rewrite failed")
	}
	if _, issues, err := rt.ValidateModelsDocument(json.RawMessage(logoDocument)); err != nil {
		t.Fatalf("real runtime validate logo document: %v", err)
	} else if len(issues) != 0 {
		t.Fatalf("real runtime refused a valid provider logo: %+v", issues)
	}
	// The same document without the field still resolves.
	if _, issues, err := rt.ValidateModelsDocument(json.RawMessage(modelsDocument)); err != nil {
		t.Fatalf("real runtime validate base document: %v", err)
	} else if len(issues) != 0 {
		t.Fatalf("real runtime refused the base document: %+v", issues)
	}
	// The retired recipe shape is rejected by the strict nested decode, not
	// silently accepted as an empty logo.
	bad := strings.Replace(logoDocument, `"logo": {"fileId": "`+fileID+`"}`, `"logo": {"text": "A"}`, 1)
	if _, issues, err := rt.ValidateModelsDocument(json.RawMessage(bad)); err != nil {
		t.Fatalf("real runtime validate malformed logo: %v", err)
	} else if len(issues) == 0 {
		t.Fatal("real runtime accepted a retired provider-logo recipe")
	}
	// The shape requires the fileId: an empty object is not "no logo".
	empty := strings.Replace(logoDocument, `"logo": {"fileId": "`+fileID+`"}`, `"logo": {}`, 1)
	if _, issues, err := rt.ValidateModelsDocument(json.RawMessage(empty)); err != nil {
		t.Fatalf("real runtime validate empty logo: %v", err)
	} else if len(issues) == 0 {
		t.Fatal("real runtime accepted an empty provider-logo object")
	}
}
