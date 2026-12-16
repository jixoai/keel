package harnessapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/sandbox"
)

func newSandboxRunTestServer(t *testing.T) (*httptest.Server, *fakeAccess, *sandbox.Service, uuid.UUID, uuid.UUID, string) {
	t.Helper()
	_, _, tenant, accountID, botID, fa := newWorkIATestAPIWithAccess(t)
	catalog, err := sandbox.NewCatalog(nil, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	service, err := sandbox.NewService(sandbox.ServiceOptions{Catalog: catalog, Logger: testLogger()})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	fa.principal = access.Principal{TenantID: tenant, AccountID: accountID, BotID: botID}
	fa.decisions = nil
	server := httptest.NewServer(New(Config{
		Access:        fa,
		Sandboxes:     service,
		SandboxRunner: service,
		Logger:        testLogger(),
	}))
	t.Cleanup(server.Close)
	return server, fa, service, tenant, accountID, botID
}

func TestSandboxRunRoutePermissionResultAndErrors(t *testing.T) {
	server, fa, service, tenant, accountID, botID := newSandboxRunTestServer(t)
	caller := sandbox.Caller{TenantID: tenant, AccountID: accountID, BotID: botID}
	created, err := service.Create(context.Background(), caller, sandbox.Definition{
		Name: "echo-box", Kind: sandbox.KindVirtual, Owner: sandbox.Owner{TenantID: tenant, BotID: botID},
		Commands: sandbox.CommandPolicy{Default: sandbox.ModeDeny, Rules: []sandbox.CommandRule{
			{Mode: sandbox.ModeAllow, Name: "echo"},
		}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	var runAnswer struct {
		Run sandbox.RunResult `json:"run"`
	}
	code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/sandboxes/"+created.ID.String()+"/runs",
		tenant, map[string]any{"command": "echo host-cap"}, &runAnswer)
	if code != http.StatusOK {
		t.Fatalf("run status = %d", code)
	}
	if runAnswer.Run.ExitCode != 0 || runAnswer.Run.Stdout != "host-cap\n" {
		t.Fatalf("run = %+v", runAnswer.Run)
	}

	// Missing sandbox.run is the accessgate's structured 403, not a handler error.
	fa.decisions = map[string]access.Decision{
		access.KeySandboxRun: {
			Allow: false, Key: access.KeySandboxRun,
			Reason: access.ReasonMissingKey, Detail: "no sandbox.run grant",
		},
	}
	var refusal struct {
		Error       string `json:"error"`
		Code        string `json:"code"`
		RequiredKey string `json:"requiredKey"`
	}
	code = doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/sandboxes/"+created.ID.String()+"/runs",
		tenant, map[string]any{"command": "echo nope"}, &refusal)
	if code != http.StatusForbidden || refusal.Code != "forbidden" || refusal.RequiredKey != access.KeySandboxRun {
		t.Fatalf("missing key = %d %+v", code, refusal)
	}

	// Body validation happens before any execution.
	fa.decisions = nil
	code = doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/sandboxes/"+created.ID.String()+"/runs",
		tenant, map[string]any{"command": 12}, &refusal)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid body status = %d body=%+v", code, refusal)
	}

	// A missing definition is a typed 404; the output is not fabricated.
	code = doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/sandboxes/missing/runs",
		tenant, map[string]any{"command": "echo x"}, &refusal)
	if code != http.StatusNotFound || refusal.Code != string(sandbox.CodeNotFound) {
		t.Fatalf("missing sandbox = %d %+v", code, refusal)
	}
}

func TestSandboxRunRouteUnwiredAndNotOwner(t *testing.T) {
	server, fa, service, tenant, accountID, botID := newSandboxRunTestServer(t)
	other := sandbox.Caller{TenantID: tenant, AccountID: uuid.New(), BotID: "bot-other"}
	created, err := service.Create(context.Background(), other, sandbox.Definition{
		Name: "owned-elsewhere", Kind: sandbox.KindVirtual,
		Commands: sandbox.CommandPolicy{Default: sandbox.ModeDeny, Rules: []sandbox.CommandRule{
			{Mode: sandbox.ModeAllow, Name: "echo"},
		}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// The HTTP principal is not the owner; the service refuses before execution.
	fa.principal = access.Principal{TenantID: tenant, AccountID: accountID, BotID: botID}
	var refusal struct {
		Code string `json:"code"`
	}
	code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/sandboxes/"+created.ID.String()+"/runs",
		tenant, map[string]any{"command": "echo x"}, &refusal)
	if code != http.StatusForbidden || refusal.Code != string(sandbox.CodeNotOwner) {
		t.Fatalf("not owner = %d %+v", code, refusal)
	}

	// A deployment without a runner answers 501, never an empty success.
	unwired := httptest.NewServer(New(Config{Access: fa, Sandboxes: service, Logger: testLogger()}))
	t.Cleanup(unwired.Close)
	code = doJSON(t, unwired.Client(), http.MethodPost, unwired.URL+"/v1/sandboxes/"+created.ID.String()+"/runs",
		tenant, map[string]any{"command": "echo x"}, &refusal)
	if code != http.StatusNotImplemented {
		t.Fatalf("unwired status = %d", code)
	}
}
