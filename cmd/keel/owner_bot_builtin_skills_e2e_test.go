package main

// Issue #762 OwnerBot acceptance: the Owner Bot discovers the built-in Keel
// manuals from its default assembly, loads them through the skills tool, and
// changes its own configuration through the owner tool following the manual,
// then reads the new value back and runs with the updated default model. The
// chat model is a scripted OpenAI-compatible SSE fixture; every other path is
// the real servicehost runtime, skill library, tool authorizer and SQLite store.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/builtinskills"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/servicehost"
	"github.com/jixoai/keel/internal/skilllib"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolauth"
	"github.com/jixoai/keel/internal/toolsurface"
)

type ownerBotScriptRequest struct {
	Model        string
	SystemPrompt string
	ToolMessages int
}

type ownerBotScriptUpstream struct {
	server *httptest.Server
	mu     sync.Mutex
	seen   []ownerBotScriptRequest
}

func newOwnerBotScriptUpstream(t *testing.T) *ownerBotScriptUpstream {
	t.Helper()
	upstream := &ownerBotScriptUpstream{}
	upstream.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &body)
		record := ownerBotScriptRequest{Model: body.Model}
		for _, message := range body.Messages {
			if message.Role == "system" {
				if text, ok := message.Content.(string); ok {
					record.SystemPrompt = text
				}
				continue
			}
			if message.Role == "tool" {
				record.ToolMessages++
			}
		}
		upstream.mu.Lock()
		upstream.seen = append(upstream.seen, record)
		upstream.mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case body.Model == "chat-2":
			_, _ = io.WriteString(w, ownerBotScriptTextSSE("configured with the built-in manuals"))
		case record.ToolMessages == 0:
			_, _ = io.WriteString(w, ownerBotScriptToolSSE("call-skills-ls", "skills", `{"action":"ls"}`))
		case record.ToolMessages == 1:
			_, _ = io.WriteString(w, ownerBotScriptToolSSE("call-skills-view", "skills", `{"action":"view","name":"keel-settings"}`))
		case record.ToolMessages == 2:
			_, _ = io.WriteString(w, ownerBotScriptToolSSE("call-owner-update", "owner",
				`{"action":"update_bot","botId":"owner","providerId":"chat","modelId":"chat-2","instruction":"OwnerBot self-configured instruction from keel-settings guidance."}`))
		case record.ToolMessages == 3:
			_, _ = io.WriteString(w, ownerBotScriptToolSSE("call-owner-list", "owner", `{"action":"list_bots"}`))
		default:
			_, _ = io.WriteString(w, ownerBotScriptTextSSE("changed my default model and instruction"))
		}
	}))
	t.Cleanup(upstream.server.Close)
	return upstream
}

func ownerBotScriptTextSSE(text string) string {
	return "data: {\"id\":\"c1\",\"choices\":[{\"delta\":{\"content\":\"" + text + "\"}}]}\n\n" +
		"data: {\"id\":\"c1\",\"choices\":[{\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1}}\n\n" +
		"data: [DONE]\n\n"
}

func ownerBotScriptToolSSE(callID, name, arguments string) string {
	argsJSON, _ := json.Marshal(arguments)
	chunks := []string{
		`{"id":"c1","choices":[{"delta":{"role":"assistant"}}]}`,
		`{"id":"c1","choices":[{"delta":{"tool_calls":[{"index":0,"id":"` + callID + `","function":{"name":"` + name + `","arguments":` + string(argsJSON) + `}}]}}]}`,
		`{"id":"c1","choices":[{"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":4,"completion_tokens":1}}`,
	}
	var builder strings.Builder
	for _, chunk := range chunks {
		builder.WriteString("data: ")
		builder.WriteString(chunk)
		builder.WriteString("\n\n")
	}
	builder.WriteString("data: [DONE]\n\n")
	return builder.String()
}

func (u *ownerBotScriptUpstream) requests() []ownerBotScriptRequest {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]ownerBotScriptRequest(nil), u.seen...)
}

type ownerBotBuiltinEnv struct {
	st      *store.Store
	tenant  uuid.UUID
	admin   store.AccountRecord
	kernel  *kernel.Kernel
	mem     *kernel.MemStore
	runtime *servicehost.Runtime
}

func newOwnerBotBuiltinEnv(t *testing.T, upstreamURL string) *ownerBotBuiltinEnv {
	t.Helper()
	ctx := context.Background()
	st := testStore(t)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "owner-builtin-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatalf("seed builtin groups: %v", err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	bridge, err := accesswire.NewBridge(st, discardLogger())
	if err != nil {
		t.Fatalf("access bridge: %v", err)
	}
	toolAccess, err := toolauth.New(bridge, discardLogger())
	if err != nil {
		t.Fatalf("tool access: %v", err)
	}
	builtins, err := builtinskills.Skills()
	if err != nil {
		t.Fatalf("builtinskills.Skills: %v", err)
	}
	library := skilllib.New(skilllib.Options{Root: t.TempDir(), Builtins: builtins})
	ownerBackend := newOwnerToolBackend(st, bridge, discardLogger())

	models := fmt.Sprintf(`{
	  "providers": [{"id": "chat",
	    "api": {"type": "openai-chat-completions", "baseUrl": %q},
	    "access": {"type": "api-key", "env": "AIWEB_KEY"},
	    "modelIds": ["chat-1", "chat-2"]}],
	  "selection": {"providerId": "chat", "modelId": "chat-1"}
	}`, upstreamURL)
	mem := kernel.NewMemStore()
	k := kernel.New(mem, kernel.Options{})
	rt, err := servicehost.Boot(ctx, servicehost.Config{
		Seams: servicehost.Seams{
			Committer: k, Reader: k, Leases: k, External: k, Runs: st, Logger: discardLogger(),
		},
		Tenant: host.TenantConfig{
			Agent:  host.AgentConfig{SystemPrompt: "You are the tenant's agent."},
			Models: json.RawMessage(models),
		},
		RuntimeID: "owner-bot-builtin-skills-e2e",
		LLM: servicehost.LLMOptions{
			LookupEnv: func(name string) (string, bool) {
				if name == "AIWEB_KEY" {
					return "aiweb-test-key", true
				}
				return "", false
			},
		},
		Bindings:   servicehost.BindingsOptions{Reader: st, TenantID: tenant},
		ToolAccess: toolAccess,
		Product: servicehost.ProductOptions{
			ExtraTools:   []agentcore.AgentTool{toolsurface.NewOwnerTool(ownerBackend)},
			ToolBackends: toolsurface.Backends{Skills: library},
		},
	})
	if err != nil {
		t.Fatalf("boot servicehost runtime: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	ownerBackend.setServedSource(func() []string { return ownerBotTools(rt) })
	ownerBackend.setModelViews(func() []modelcfg.ModelView {
		if rt.Models() == nil {
			return nil
		}
		return rt.Models().ModelViews()
	})
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, botteam.ModelRef{ProviderID: "chat", ModelID: "chat-1"},
		[]string{"owner", "skills"}, bridge, discardLogger()); err != nil {
		t.Fatalf("seed owner bot: %v", err)
	}
	return &ownerBotBuiltinEnv{st: st, tenant: tenant, admin: admin, kernel: k, mem: mem, runtime: rt}
}

func (e *ownerBotBuiltinEnv) runTurn(t *testing.T, session uuid.UUID, requestID, text string) []kernel.Event {
	t.Helper()
	ctx := context.Background()
	owner, err := e.st.GetBot(ctx, e.tenant, ownerBotID)
	if err != nil {
		t.Fatalf("read owner bot: %v", err)
	}
	profile, err := e.st.GetProfile(ctx, e.tenant, owner.ProfileID)
	if err != nil {
		t.Fatalf("read owner profile: %v", err)
	}
	if err := e.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: e.tenant, SessionID: session, BotID: ownerBotID,
		AccountID: profile.AccountID, CreatedByAccountID: e.admin.ID,
	}); err != nil {
		t.Fatalf("create owned session: %v", err)
	}
	e.mem.CreateSession(e.tenant, session)
	payload, _ := json.Marshal(map[string]any{"text": text, "requestId": requestID})
	if _, err := e.kernel.Commit(ctx, kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: e.tenant, SessionID: session},
		Kind:       kernel.KindUserMessage,
		RequestID:  requestID,
		Payload:    payload,
		NativeEdge: true,
	}); err != nil {
		t.Fatalf("commit input: %v", err)
	}
	lease, err := e.kernel.ClaimScope(ctx, kernel.Scope{TenantID: e.tenant, SessionID: session}, "owner-bot-builtin-e2e", time.Minute)
	if err != nil {
		t.Fatalf("claim scope: %v", err)
	}
	bound, err := e.runtime.Binding().Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire runtime binding: %v", err)
	}
	defer bound.Release(ctx)
	result, runErr := bound.Runner().RunAttempt(ctx, lease)
	if finishErr := e.kernel.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: result.Cursor, Err: runErr, MaxAttempts: 3}); finishErr != nil {
		t.Fatalf("finish run: %v", finishErr)
	}
	if runErr != nil {
		t.Fatalf("run attempt %s: %v", requestID, runErr)
	}
	events, err := e.mem.LoadEvents(ctx, e.tenant, session, 0, 500)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	return events
}

type ownerBotToolResult struct {
	ToolName string
	IsError  bool
	Text     string
}

func ownerBotToolResults(t *testing.T, events []kernel.Event) []ownerBotToolResult {
	t.Helper()
	var out []ownerBotToolResult
	for _, event := range events {
		if event.Kind != kernel.KindToolResult {
			continue
		}
		var payload struct {
			ToolName string `json:"toolName"`
			IsError  bool   `json:"isError"`
			Content  []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatalf("decode tool.result: %v (%s)", err, event.Payload)
		}
		var text strings.Builder
		for _, block := range payload.Content {
			text.WriteString(block.Text)
		}
		out = append(out, ownerBotToolResult{ToolName: payload.ToolName, IsError: payload.IsError, Text: text.String()})
	}
	return out
}

func TestOwnerBotUsesBuiltinSkillsAndSelfConfiguresE2E(t *testing.T) {
	upstream := newOwnerBotScriptUpstream(t)
	env := newOwnerBotBuiltinEnv(t, upstream.server.URL)

	// Turn 1: the Owner Bot reads the built-in manuals, changes its own default
	// model and instruction through the owner tool, and reads the new value back.
	firstSession := uuid.New()
	firstEvents := env.runTurn(t, firstSession, "owner-builtin-turn-1", "Change your own default model and instruction following the built-in manuals.")
	results := ownerBotToolResults(t, firstEvents)
	if len(results) != 4 {
		t.Fatalf("first turn tool results = %d, want 4: %+v", len(results), results)
	}
	for index, result := range results {
		if result.IsError {
			t.Fatalf("tool result %d (%s) is an error: %s", index, result.ToolName, result.Text)
		}
	}
	if results[0].ToolName != "skills" || !strings.Contains(results[0].Text, `"source":"builtin"`) ||
		!strings.Contains(results[0].Text, `"name":"keel-overview"`) {
		t.Fatalf("skills ls result = %+v", results[0])
	}
	if results[1].ToolName != "skills" || !strings.Contains(results[1].Text, "## What it is") ||
		!strings.Contains(results[1].Text, "Keel Settings") {
		t.Fatalf("skills view result = %+v", results[1])
	}
	if results[2].ToolName != "owner" || !strings.Contains(results[2].Text, `"defaultModel"`) ||
		!strings.Contains(results[2].Text, `"chat-2"`) || !strings.Contains(results[2].Text, "defaultModel") {
		t.Fatalf("owner update_bot result = %+v", results[2])
	}
	marker := "OwnerBot self-configured instruction from keel-settings guidance."
	if results[3].ToolName != "owner" || !strings.Contains(results[3].Text, `"modelId":"chat-2"`) ||
		!strings.Contains(results[3].Text, marker) {
		t.Fatalf("owner list_bots result = %+v", results[3])
	}

	ctx := context.Background()
	bot, err := env.st.GetBot(ctx, env.tenant, ownerBotID)
	if err != nil {
		t.Fatalf("read owner bot after update: %v", err)
	}
	var storedModel botteam.ModelRef
	if err := json.Unmarshal(bot.DefaultModel, &storedModel); err != nil {
		t.Fatalf("decode stored owner model: %v", err)
	}
	if storedModel != (botteam.ModelRef{ProviderID: "chat", ModelID: "chat-2"}) {
		t.Fatalf("stored owner model = %+v, want chat/chat-2", storedModel)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(bot.Harness, &harness); err != nil {
		t.Fatalf("decode stored owner harness: %v", err)
	}
	if harness.Context.Instruction != marker {
		t.Fatalf("stored owner instruction = %q, want %q", harness.Context.Instruction, marker)
	}

	firstRequests := upstream.requests()
	if len(firstRequests) != 5 {
		t.Fatalf("first turn model requests = %d, want 5: %+v", len(firstRequests), firstRequests)
	}
	for index, request := range firstRequests {
		if request.Model != "chat-1" {
			t.Fatalf("first turn request %d model = %q, want chat-1", index, request.Model)
		}
	}
	for _, name := range builtinskills.Names() {
		if !strings.Contains(firstRequests[0].SystemPrompt, "<name>"+name+"</name>") {
			t.Fatalf("OwnerBot system prompt missing built-in %q:\n%s", name, firstRequests[0].SystemPrompt)
		}
	}
	if !strings.Contains(firstRequests[0].SystemPrompt, "<source>builtin</source>") ||
		!strings.Contains(firstRequests[0].SystemPrompt, "load the built-in skill `keel-overview` first") {
		t.Fatalf("OwnerBot system prompt lacks built-in skill guidance:\n%s", firstRequests[0].SystemPrompt)
	}

	// Turn 2: without a restart the next Owner Bot session resolves the updated
	// default model and carries the new instruction plus the built-in index.
	secondSession := uuid.New()
	env.runTurn(t, secondSession, "owner-builtin-turn-2", "Confirm your configuration.")
	allRequests := upstream.requests()
	if len(allRequests) != len(firstRequests)+1 {
		t.Fatalf("total model requests = %d, want %d", len(allRequests), len(firstRequests)+1)
	}
	secondRequest := allRequests[len(allRequests)-1]
	if secondRequest.Model != "chat-2" {
		t.Fatalf("second turn model = %q, want chat-2 (the self-configured model)", secondRequest.Model)
	}
	if !strings.Contains(secondRequest.SystemPrompt, marker) ||
		!strings.Contains(secondRequest.SystemPrompt, "<name>keel-overview</name>") ||
		!strings.Contains(secondRequest.SystemPrompt, "<source>builtin</source>") {
		t.Fatalf("second turn system prompt missing updated instruction or built-in index:\n%s", secondRequest.SystemPrompt)
	}
}
