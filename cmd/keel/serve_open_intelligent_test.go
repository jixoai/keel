package main

// Issue #241 P3 acceptance: a real `keel serve` (SQLite, local-only, fake
// provider) publishes the Open Intelligent render tool on the model-facing
// surface, and a tool call with that name lands in a real session's log and is
// readable through the real HTTP event route. The browser-side render is proven
// by `scripts/open-intelligent-chat-evidence.mjs`; this test pins the transport
// half so a later change cannot silently unpublish the tool.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

const openIntelligentTenantID = "11111111-1111-1111-1111-111111111111"

func TestServePublishesOpenIntelligentRenderTool(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	// The tenant must be known before the browser/helper reads the session log:
	// the lite project leaves it to the runtime, and the kernel needs the same
	// tenant id the server bound.
	if err := os.WriteFile(filepath.Join(project.root, "keel.local.toml"),
		[]byte("[server]\ntenant = \""+openIntelligentTenantID+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	project = reloadLiteProject(t, project)
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	client := &http.Client{Timeout: 5 * time.Second}
	base := "http://" + run.addr

	// 1. GET /v1/plugins lists the tool on the model-facing surface.
	var inventory struct {
		Tools   []string `json:"tools"`
		Plugins []struct {
			ID    string   `json:"id"`
			State string   `json:"state"`
			Tools []string `json:"tools"`
		} `json:"plugins"`
	}
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/plugins", nil, "")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/plugins = %d %s", status, body)
	}
	if err := json.Unmarshal(body, &inventory); err != nil {
		t.Fatalf("decode inventory: %v", err)
	}
	toolFound := false
	for _, tool := range inventory.Tools {
		if tool == "open_intelligent_render" {
			toolFound = true
		}
	}
	if !toolFound {
		t.Fatalf("model-facing tools = %v, want open_intelligent_render", inventory.Tools)
	}
	rowFound := false
	for _, plugin := range inventory.Plugins {
		if plugin.ID != "keel.open-intelligent" {
			continue
		}
		rowFound = true
		if plugin.State != "enabled" {
			t.Fatalf("keel.open-intelligent state = %q, want enabled", plugin.State)
		}
		if len(plugin.Tools) != 1 || plugin.Tools[0] != "open_intelligent_render" {
			t.Fatalf("keel.open-intelligent tools = %v", plugin.Tools)
		}
	}
	if !rowFound {
		t.Fatal("keel.open-intelligent row is missing from GET /v1/plugins")
	}

	// 2. A real session's event log carries the tool call and its result.
	// The fake provider cannot call arbitrary tools (agent/fake.go emits only
	// its scripted directives), so the call is committed through the real
	// kernel while the session, log, HTTP route and renderer stay real. The
	// tool's own handler is exercised separately in internal/harnessext.
	sessionID := createOpenIntelligentSession(t, client, base)
	commitOpenIntelligentCall(t, dir, project, sessionID)

	status, body = liteDo(t, client, http.MethodGet,
		base+"/v1/sessions/"+sessionID+"/events", nil, "")
	if status != http.StatusOK {
		t.Fatalf("GET events = %d %s", status, body)
	}
	var events struct {
		Events []struct {
			Kind    string          `json:"kind"`
			Payload json.RawMessage `json:"payload"`
		} `json:"events"`
	}
	if err := json.Unmarshal(body, &events); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	var callSeen, resultSeen bool
	for _, event := range events.Events {
		switch event.Kind {
		case "assistant.message":
			if strings.Contains(string(event.Payload), `"name":"open_intelligent_render"`) {
				callSeen = true
			}
		case "tool.result":
			if strings.Contains(string(event.Payload), `"toolName":"open_intelligent_render"`) &&
				strings.Contains(string(event.Payload), `"component":"Stat"`) {
				resultSeen = true
			}
		}
	}
	if !callSeen || !resultSeen {
		t.Fatalf("call seen = %v, result seen = %v; events = %s", callSeen, resultSeen, body)
	}
}

func createOpenIntelligentSession(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	status, body := liteDo(t, client, http.MethodPost, base+"/v1/sessions",
		strings.NewReader(`{"botId":"owner"}`), "")
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create session = %d %s", status, body)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.SessionID == "" {
		t.Fatalf("create session body: %v: %s", err, body)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions/"+created.SessionID+"/events",
		strings.NewReader(`{"kind":"user.message","payload":{"text":"render a stat card"}}`), "")
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("append user message = %d %s", status, body)
	}
	return created.SessionID
}

// commitOpenIntelligentCall writes the model's call and its result through the
// real kernel: the same validation the runner's own commits go through.
func commitOpenIntelligentCall(t *testing.T, dir string, project liteProject, sessionID string) {
	t.Helper()
	ctx := context.Background()
	tenant, err := uuid.Parse(openIntelligentTenantID)
	if err != nil {
		t.Fatal(err)
	}
	session, err := uuid.Parse(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	// A second store handle on the same files, closed before the server stops:
	// the kernel commit path needs one writer, and the test's handle is the
	// only one this helper owns.
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             "sqlite:" + filepath.Join(dir, "project", "data", "control.db"),
		SQLiteTenantDir: filepath.Join(dir, "project", "data", "tenants"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	log, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("kernel log: %v", err)
	}
	kern := kernel.New(log, kernel.Options{})
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	// The worker may already hold this session; wait for its lease to lapse.
	var lease kernel.Lease
	deadline := time.Now().Add(10 * time.Second)
	for {
		lease, err = kern.ClaimScope(ctx, scope, "oi-241-p3-acceptance", time.Minute)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("claim scope: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer func() { _ = kern.Release(ctx, lease) }()

	callID := "acceptance-241-p3-stat"
	now := time.Now().UnixMilli()
	props := map[string]any{"label": "Deploys", "value": "128", "delta": "+12%", "trend": "up", "icon": "activity"}
	document := map[string]any{"component": "Stat", "props": props}
	args, _ := json.Marshal(map[string]any{"component": "Stat", "props": props})
	assistant, _ := json.Marshal(map[string]any{
		"role":       "assistant",
		"content":    []any{agentcore.NewToolCallContent(callID, "open_intelligent_render", args)},
		"stopReason": agentcore.StopReasonToolUse,
		"inputSeqs":  []int64{1},
		"timestamp":  now,
	})
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindAssistantMessage, Token: lease.Token,
		GenerationID: callID + "-gen", Payload: assistant,
	}); err != nil {
		t.Fatalf("commit assistant: %v", err)
	}
	resultJSON, _ := json.Marshal(document)
	payload, _ := json.Marshal(agentcore.ToolResultMessage{
		RoleField:  agentcore.RoleToolResult,
		ToolCallID: callID,
		ToolName:   "open_intelligent_render",
		Content:    agentcore.ContentList{agentcore.NewTextContent(string(resultJSON))},
		Details:    document,
		Timestamp:  now,
	})
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindToolResult, Token: lease.Token,
		ToolCallID: callID, Payload: payload,
	}); err != nil {
		t.Fatalf("commit tool result: %v", err)
	}
}
