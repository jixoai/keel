package main

// The full lite acceptance: one project with SQLite core + identity + placement
// + board + superagent (fixture), driven through the real serve assembly. The
// board mount links the board SQLite adapter; the superagent namespace is its
// own SQLite file beside the core control database.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/demo"
	"github.com/jixoai/keel/internal/store"
)

// The modules document is behaviour only; storage follows the bindings, which
// default to the local SQLite mount the helper declares.
const liteModulesDocument = `
[modules.board]
enabled = true

[modules.superagent]
enabled = true
source = "fixture"
orchestrator_bot = "lite-orchestrator"
worker_bot = "lite-worker"
interval = "1s"
slots = 1
human_slots = 1
`

// seedLiteModules provisions the tenant document and the two role Bots the
// super-agent queue validates at boot. It writes through the same SQLite store
// serve will open, then closes before serve starts.
func seedLiteModules(t *testing.T, project liteProject) {
	t.Helper()
	ctx := context.Background()
	// opts.DSN already carries the "sqlite:" scheme the mount bridge builds.
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             project.opts.DSN,
		SQLiteTenantDir: project.opts.SQLiteTenantDir,
	})
	if err != nil {
		t.Fatalf("open seed store: %v", err)
	}
	defer st.Close()
	tenant := localTenantID
	if _, err := st.CreateTenantReport(ctx, tenant, "lite-modules"); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	if _, err := st.SetTenantConfig(ctx, tenant, json.RawMessage(`{"board":{"enabled":true}}`)); err != nil {
		t.Fatalf("seed tenant config: %v", err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "lite-owner", DisplayName: "Lite Owner",
		Kind: "human", IsSuperAdmin: true,
	})
	if err != nil {
		t.Fatalf("seed account: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Lite Role",
	})
	if err != nil {
		t.Fatalf("seed role: %v", err)
	}
	seedBot := func(id, name string, tools []string) {
		t.Helper()
		profile, err := st.CreateProfile(ctx, store.ProfileRecord{
			TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
		})
		if err != nil {
			t.Fatalf("seed profile %s: %v", id, err)
		}
		harness, _ := json.Marshal(map[string]any{
			"tools": tools,
			"context": map[string]any{
				"permissions": []string{"task.write", "bot.invoke"},
			},
		})
		if _, err := st.CreateBotWithOwner(ctx, store.BotRecord{
			TenantID: tenant, ID: id, Name: name, ProfileID: profile.ID,
			ModelKind:    "text",
			DefaultModel: json.RawMessage(`{"providerId":"` + demo.ProviderID + `","modelId":"` + demo.ModelLLM + `"}`),
			Harness:      harness,
		}, account.ID, account.ID); err != nil {
			t.Fatalf("seed bot %s: %v", id, err)
		}
	}
	seedBot("lite-orchestrator", "Lite Orchestrator", []string{"report", "ask"})
	seedBot("lite-worker", "Lite Worker", []string{"report", "ask"})
}

func TestLiteServeFullGraphSQLite(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProjectWithModules(t, dir, liteModulesDocument)
	// A resolvable model document is part of the selection-binding path: the
	// input's selection is vetted against the live model service before commit.
	t.Setenv(demo.Env, "1")
	modelsPath := filepath.Join(dir, "models.json")
	if err := os.WriteFile(modelsPath, []byte(`{"schemaVersion":1,"selection":{"providerId":"`+demo.ProviderID+`","modelId":"`+demo.ModelLLM+`"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	project.opts.ModelsConfig = modelsPath
	seedLiteModules(t, project)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}

	first := startLiteServe(t, project.opts)
	base := "http://" + first.addr
	waitLiteReady(t, first)
	csrf := liteCSRF(t, client, base)

	// Identity surface and the super-agent queue are assembled from the project
	// document; the fixture source keeps the queue idle but the supervisor is
	// live (superagent.board).
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/accounts", nil, "")
	if status != http.StatusOK {
		t.Fatalf("identity surface = %d %s", status, body)
	}
	features := liteCapabilities(t, client, base)
	if !features["superagent.board"] {
		t.Fatalf("superagent.board = false; features = %v", features)
	}

	// Core readiness, session + event, and the SSE wake from the cdc/queue watcher.
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/ready", nil, "")
	if status != http.StatusOK {
		t.Fatalf("ready = %d %s", status, body)
	}
	// A Bot-owned session: the input's selection is projected against the
	// ownership columns (SetSessionBinding) rather than a raw event append.
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions",
		strings.NewReader(`{"botId":"lite-worker"}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create session = %d %s", status, body)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.SessionID == "" {
		t.Fatalf("create session body: %v: %s", err, body)
	}
	streamCtx, stopStream := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopStream()
	streamRequest, err := http.NewRequestWithContext(streamCtx, http.MethodGet,
		base+"/v1/sessions/"+created.SessionID+"/events/stream?after=0", nil)
	if err != nil {
		t.Fatal(err)
	}
	streamResponse, err := client.Do(streamRequest)
	if err != nil {
		t.Fatalf("open SSE: %v", err)
	}
	defer streamResponse.Body.Close()
	if streamResponse.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", streamResponse.StatusCode)
	}
	streamLines := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(streamResponse.Body)
		for scanner.Scan() {
			streamLines <- scanner.Text()
		}
		close(streamLines)
	}()
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/sessions/"+created.SessionID+"/input",
		strings.NewReader(`{"text":"full lite","requestId":"lite-full-input-1","selection":{"botId":"lite-worker"}}`), csrf)
	if status != http.StatusOK && status != http.StatusCreated && status != http.StatusAccepted {
		t.Fatalf("input = %d %s", status, body)
	}
	waitSSEEvent(t, streamLines, "user.message", "full lite")

	// Board task through the mounted surface: the channel is created first (the
	// creator becomes its owner), then a task root is posted into it.
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/board/channels",
		strings.NewReader(`{"path":"lite"}`), csrf)
	if status != http.StatusCreated {
		t.Fatalf("board channel = %d %s", status, body)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/board/tasks",
		strings.NewReader(`{"channel":"lite","text":"board task survives restart"}`), csrf)
	if status != http.StatusCreated {
		t.Fatalf("board task = %d %s", status, body)
	}

	// The module namespaces are derived from the core SQLite mount
	// (control.db): <stem>.superagent.db and <stem>.board.db. They are distinct
	// files from the core control database.
	for _, name := range []string{"control.superagent.db", "control.board.db"} {
		if _, err := os.Stat(filepath.Join(project.root, "data", name)); err != nil {
			t.Fatalf("module namespace %s: %v", name, err)
		}
	}

	// Restart the same project: core event, board task and the supervisor
	// survive.
	first.stop(t)
	second := startLiteServe(t, project.opts)
	base = "http://" + second.addr
	waitLiteReady(t, second)
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/sessions/"+created.SessionID+"/events", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), "full lite") {
		t.Fatalf("events after restart = %d %s", status, body)
	}
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/board/tasks?state=all", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), "board task survives restart") {
		t.Fatalf("board tasks after restart = %d %s", status, body)
	}
	if features := liteCapabilities(t, client, base); !features["superagent.board"] {
		t.Fatalf("superagent.board after restart = false; features = %v", features)
	}
	second.stop(t)

	// The input's selection was projected onto the session's ownership columns.
	st, err := store.Open(context.Background(), store.Config{
		Backend:         store.BackendSQLite,
		DSN:             project.opts.DSN,
		SQLiteTenantDir: project.opts.SQLiteTenantDir,
	})
	if err != nil {
		t.Fatalf("open store after restart: %v", err)
	}
	defer st.Close()
	binding, found, err := st.GetSessionBinding(context.Background(), localTenantID, uuid.MustParse(created.SessionID))
	if err != nil || !found || binding.BotID != "lite-worker" {
		t.Fatalf("session binding = %+v found=%v err=%v, want lite-worker", binding, found, err)
	}
}

// TestLiteServeCoreWithoutModulesLeavesNoModuleStorage proves an explicitly
// disabled module opens no namespace file. The board must opt out since issue
// #146 made it on by default; superagent is opt-in already.
func TestLiteServeCoreWithoutModulesLeavesNoModuleStorage(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProjectWithModules(t, dir, "\n[modules.board]\nenabled = false\n")
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	features := liteCapabilities(t, client, "http://"+run.addr)
	if features["superagent.board"] || features["board"] {
		t.Fatalf("explicitly disabled modules reported wired: %v", features)
	}
	if status, body := liteDo(t, client, http.MethodGet, "http://"+run.addr+"/v1/board/channels", nil, ""); status != http.StatusNotFound || !strings.Contains(string(body), "board_disabled") {
		t.Fatalf("explicitly disabled board = %d %s", status, body)
	}
	run.stop(t)
	for _, name := range []string{"superagent.db", "board.db", "control.superagent.db", "control.board.db"} {
		if _, err := os.Stat(filepath.Join(project.root, "data", name)); !os.IsNotExist(err) {
			t.Fatalf("disabled module created %s (err=%v)", name, err)
		}
	}
}

// TestLiteServeBoardDefaultOn is issue #146's acceptance at the serve
// boundary: a project with no [modules.board] table and a tenant with no board
// document still serves the board, advertises the capability, shows an empty
// (not hidden) board, and supports create/claim/complete with no setup.
func TestLiteServeBoardDefaultOn(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	run := startLiteServe(t, project.opts)
	base := "http://" + run.addr
	waitLiteReady(t, run)

	// The client's deployment half is on without any configuration step.
	if features := liteCapabilities(t, client, base); !features["board"] {
		t.Fatalf("board capability = false; features = %v", features)
	}

	// No board data yet: the read is a normal empty page, not 404.
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/board/channels", nil, "")
	if status != http.StatusOK {
		t.Fatalf("default board channels = %d %s", status, body)
	}
	var empty struct {
		Channels []json.RawMessage `json:"channels"`
	}
	if err := json.Unmarshal(body, &empty); err != nil || len(empty.Channels) != 0 {
		t.Fatalf("fresh board channels = %s (err=%v)", body, err)
	}

	// The fresh-install journey: create the first channel, then a task in it.
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/board/channels",
		strings.NewReader(`{"path":"fresh"}`), "")
	if status != http.StatusCreated {
		t.Fatalf("create first channel = %d %s", status, body)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/board/tasks",
		strings.NewReader(`{"channel":"fresh","text":"fresh install task"}`), "")
	if status != http.StatusCreated {
		t.Fatalf("create first task = %d %s", status, body)
	}
	var created struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.Task.ID == "" {
		t.Fatalf("created task body: %v: %s", err, body)
	}

	// Update the task through the normal claim/complete path.
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/board/tasks/"+created.Task.ID+"/claim",
		strings.NewReader(`{}`), "")
	if status != http.StatusOK {
		t.Fatalf("claim default-on task = %d %s", status, body)
	}
	var claim struct {
		Claim struct {
			Epoch int    `json:"epoch"`
			Token string `json:"token"`
		} `json:"claim"`
	}
	if err := json.Unmarshal(body, &claim); err != nil || claim.Claim.Token == "" || claim.Claim.Epoch == 0 {
		t.Fatalf("claim body: %v: %s", err, body)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/board/tasks/"+created.Task.ID+"/complete",
		strings.NewReader(fmt.Sprintf(`{"epoch":%d,"token":%q,"result":"done"}`, claim.Claim.Epoch, claim.Claim.Token)), "")
	if status != http.StatusOK || !strings.Contains(string(body), `"state":"completed"`) {
		t.Fatalf("complete default-on task = %d %s", status, body)
	}
}
