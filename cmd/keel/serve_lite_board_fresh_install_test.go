package main

// Issue #747: the fresh-install create path through the real `keel serve`
// graph and its real SQLite storage.
//
// The owner's complaint ("我连创建都创建不了") was reproduced in a real browser
// in two layers that this test pins on the server side:
//
//  1. A fresh board has no channel. `POST /v1/board/channels` is the
//     bootstrap (the creator becomes owner), then `POST /v1/board/tasks`
//     succeeds in that channel — the exact request sequence the New-task
//     sheet sends.
//  2. "Claim immediately after creating" sends a 32-byte base64url claim
//     token (43 chars). The old UI generator emitted 32 chars of per-byte
//     modulo alphabet, so the real server answered 400 `invalid_request`
//     ("token: a claim token is 32 bytes in base64url: 43 characters") and a
//     claimed create was impossible. The contract test pins the round trip:
//     the issue-time token form is accepted, and the claimed task is held by
//     the caller with a live lease.
//
// No handler is mocked: every assertion is an HTTP status/body from the
// product binary's serve graph.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"testing"
	"time"
)

// base64urlToken is a 32-byte token in the board's exact wire form
// (unpadded base64url, 43 characters).
func base64urlToken(t *testing.T, seed byte) string {
	t.Helper()
	raw := make([]byte, 32)
	for index := range raw {
		raw[index] = seed + byte(index*7)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if len(token) != 43 {
		t.Fatalf("token length = %d, want 43 (%q)", len(token), token)
	}
	return token
}

func TestLiteBoardFreshInstallCreatePath(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second, Jar: jar}
	run := startLiteServe(t, project.opts)
	base := "http://" + run.addr
	waitLiteReady(t, run)
	defer run.stop(t)

	post := func(path, body string) (int, []byte) {
		t.Helper()
		status, payload := liteDo(t, client, http.MethodPost, base+path, strings.NewReader(body), "")
		return status, payload
	}
	get := func(path string) (int, []byte) {
		t.Helper()
		return liteDo(t, client, http.MethodGet, base+path, nil, "")
	}

	// A fresh local install: the board answers ready with zero channels and
	// zero tasks, and the local admin holds board.read/write/manage.
	status, payload := get("/v1/board/channels?limit=100")
	if status != http.StatusOK || !strings.Contains(string(payload), `"channels":[]`) {
		t.Fatalf("fresh channels = %d %s", status, payload)
	}
	status, payload = get("/v1/board/tasks?state=open&limit=50")
	if status != http.StatusOK || !strings.Contains(string(payload), `"tasks":[]`) {
		t.Fatalf("fresh tasks = %d %s", status, payload)
	}
	status, payload = get("/v1/board/me")
	if status != http.StatusOK {
		t.Fatalf("board me = %d %s", status, payload)
	}
	var me struct {
		Tenant string `json:"tenant"`
		Can    struct {
			Board struct {
				Read   bool `json:"read"`
				Write  bool `json:"write"`
				Manage bool `json:"manage"`
			} `json:"board"`
		} `json:"can"`
	}
	if err := json.Unmarshal(payload, &me); err != nil || !me.Can.Board.Read || !me.Can.Board.Write || !me.Can.Board.Manage {
		t.Fatalf("fresh local admin board keys = %s (%v)", payload, err)
	}

	// Step 1 — the New-task sheet's zero-channel onboarding: it cannot create
	// a task in a channel that does not exist.
	status, payload = post("/v1/board/tasks", `{"channel":"inbox","text":"没有频道","labels":{},"for":null,"id":"issue-747-nochannel"}`)
	if status != http.StatusNotFound {
		t.Fatalf("task in a missing channel = %d %s, want 404", status, payload)
	}

	// Step 2 — create the first channel (POST /v1/board/channels); the creator
	// becomes its owner, so the next create needs no extra grant.
	if status, payload := post("/v1/board/channels", `{"path":"inbox"}`); status != http.StatusCreated {
		t.Fatalf("create first channel = %d %s", status, payload)
	}
	status, payload = get("/v1/board/channels?limit=100")
	if status != http.StatusOK || !strings.Contains(string(payload), `"path":"inbox"`) {
		t.Fatalf("channels after bootstrap = %d %s", status, payload)
	}
	status, payload = get("/v1/board/channels/manage")
	if status != http.StatusOK {
		t.Fatalf("channel manage = %d %s", status, payload)
	}
	var managed struct {
		Channels []struct {
			Path   string `json:"path"`
			Owners []struct {
				AccountID string `json:"accountId"`
			} `json:"owners"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(payload, &managed); err != nil || len(managed.Channels) != 1 || managed.Channels[0].Path != "inbox" || len(managed.Channels[0].Owners) != 1 {
		t.Fatalf("first channel owners = %s (%v)", payload, err)
	}

	// Step 3 — the ordinary create body the sheet sends (no lease, no claim).
	status, payload = post("/v1/board/tasks",
		`{"channel":"inbox","text":"普通新建任务","labels":{},"for":null,"id":"issue-747-plain"}`)
	if status != http.StatusCreated {
		t.Fatalf("ordinary create task = %d %s", status, payload)
	}
	var plain struct {
		Task struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
			Task    struct {
				State string `json:"state"`
			} `json:"task"`
		} `json:"task"`
		Claim json.RawMessage `json:"claim"`
	}
	if err := json.Unmarshal(payload, &plain); err != nil || plain.Task.ID == "" || plain.Task.Channel != "inbox" ||
		plain.Task.Task.State != "ready" {
		t.Fatalf("ordinary created task = %s (%v)", payload, err)
	}
	if len(plain.Claim) != 0 && string(plain.Claim) != "null" {
		t.Fatalf("an ordinary task must not be claimed: %s", plain.Claim)
	}

	// Step 4 — the UI's broken claim-token form: 32 characters (the old
	// genClaimToken output) is refused with the exact validator message. This
	// is the wire proof that the client generator was wrong.
	status, payload = post("/v1/board/tasks",
		`{"channel":"inbox","text":"立即认领","labels":{},"for":null,"claim":true,"lease":900,"token":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","id":"issue-747-badtoken"}`)
	if status != http.StatusBadRequest || !strings.Contains(string(payload), "43 characters") {
		t.Fatalf("32-char claim token should be refused with the 43-character rule, got %d %s", status, payload)
	}

	// Step 5 — the fixed token form (32 bytes in base64url, 43 chars) makes
	// claim-on-create succeed and holds the task for this caller.
	token := base64urlToken(t, 0x41)
	status, payload = post("/v1/board/tasks",
		`{"channel":"inbox","text":"认领新建任务","labels":{},"for":null,"claim":true,"lease":900,"token":"`+token+`","id":"issue-747-claimed"}`)
	if status != http.StatusCreated {
		t.Fatalf("claim-on-create with a 43-char token = %d %s", status, payload)
	}
	var claimed struct {
		Task struct {
			ID   string `json:"id"`
			Task struct {
				State string `json:"state"`
			} `json:"task"`
		} `json:"task"`
		Claim struct {
			Epoch int    `json:"epoch"`
			Token string `json:"token"`
			Until string `json:"until"`
		} `json:"claim"`
	}
	if err := json.Unmarshal(payload, &claimed); err != nil || claimed.Task.ID == "" || claimed.Task.Task.State != "claimed" ||
		claimed.Claim.Token != token || claimed.Claim.Epoch < 1 || claimed.Claim.Until == "" {
		t.Fatalf("claimed-on-create task = %s (%v)", payload, err)
	}

	// Step 6 — the ordinary create then a claim from the task card carries a
	// fresh valid token; completing with it ends the claim.
	status, payload = post("/v1/board/tasks/"+plain.Task.ID+"/claim", `{"lease":900,"token":"`+base64urlToken(t, 0x71)+`"}`)
	if status != http.StatusOK {
		t.Fatalf("claim task from card = %d %s", status, payload)
	}
	var cardClaim struct {
		Task struct {
			Task struct {
				State string `json:"state"`
			} `json:"task"`
		} `json:"task"`
		Claim struct {
			Epoch int `json:"epoch"`
		} `json:"claim"`
	}
	if err := json.Unmarshal(payload, &cardClaim); err != nil || cardClaim.Task.Task.State != "claimed" || cardClaim.Claim.Epoch < 1 {
		t.Fatalf("claimed from card = %s (%v)", payload, err)
	}
	status, payload = post("/v1/board/tasks/"+plain.Task.ID+"/complete",
		`{"epoch":`+strconv.Itoa(cardClaim.Claim.Epoch)+`,"token":"`+base64urlToken(t, 0x71)+`","result":"已完成"}`)
	if status != http.StatusOK {
		t.Fatalf("complete claimed task = %d %s", status, payload)
	}
}
