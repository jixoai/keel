package main

// Issue #187 HTTP acceptance: the owner's four failing journeys through the
// real `keel serve --project` assembly and its real SQLite storage. No handler
// is mocked: each assertion is an HTTP status/body from the product binary's
// serve graph.
//
// Covered:
//   - create task (the UI's fixed ordinary body) => 201
//   - the old UI body (lease without claim) => 400 lease/claim contract proof
//   - automation write: schedule + watcher create => 201, then a toggle
//   - channel create, list, rename, archive, owner add/remove guard
//   - sync disabled => 404 sync_disabled; enabling the tenant switch => 200

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLiteBoardActionsHTTP(t *testing.T) {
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

	// The tenant and local-admin account come from the board's own identity
	// read; no test constant is assumed.
	status, payload := get("/v1/board/me")
	if status != http.StatusOK {
		t.Fatalf("board me = %d %s", status, payload)
	}
	var me struct {
		Tenant  string `json:"tenant"`
		Account struct {
			ID string `json:"id"`
		} `json:"account"`
	}
	if err := json.Unmarshal(payload, &me); err != nil || me.Tenant == "" || me.Account.ID == "" {
		t.Fatalf("board me body = %s (%v)", payload, err)
	}

	// Channel bootstrap: the creator becomes owner.
	if status, payload := post("/v1/board/channels", `{"path":"room/tasks"}`); status != http.StatusCreated {
		t.Fatalf("create channel = %d %s", status, payload)
	}

	// The bug: an ordinary new task used to carry lease=900 without claim and
	// the board answered 400 "lease: `lease` goes with `claim`".
	status, payload = post("/v1/board/tasks",
		`{"channel":"room/tasks","text":"整理今天的客房清洁清单","labels":{},"for":null,"lease":900,"id":"ui-old-lease"}`)
	if status != http.StatusBadRequest || !strings.Contains(string(payload), "lease") || !strings.Contains(string(payload), "claim") {
		t.Fatalf("old UI body should reproduce the 400 lease/claim refusal, got %d %s", status, payload)
	}
	// After the fix the UI omits the lease unless claiming.
	status, payload = post("/v1/board/tasks",
		`{"channel":"room/tasks","text":"整理今天的客房清洁清单","labels":{},"for":null,"id":"ui-fixed-no-lease"}`)
	if status != http.StatusCreated {
		t.Fatalf("create task (fixed UI body) = %d %s", status, payload)
	}
	var created struct {
		Task struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
		} `json:"task"`
		Claim json.RawMessage `json:"claim"`
	}
	if err := json.Unmarshal(payload, &created); err != nil || created.Task.ID == "" || created.Task.Channel != "room/tasks" {
		t.Fatalf("created task = %s (%v)", payload, err)
	}
	if len(created.Claim) != 0 && string(created.Claim) != "null" {
		t.Fatalf("an ordinary task must not be claimed: %s", created.Claim)
	}

	// Automation writes: both routes the UI now exposes.
	status, payload = post("/v1/board/schedules", `{"channel":"room/tasks","text":"每天提醒交接班","everySeconds":86400}`)
	if status != http.StatusCreated {
		t.Fatalf("create schedule = %d %s", status, payload)
	}
	status, payload = post("/v1/board/watchers",
		`{"channel":"room/tasks","action":{"name":"post","params":{"text":"收到新任务"}},"filter":{"types":["message.posted"],"labels":{}}}`)
	if status != http.StatusCreated {
		t.Fatalf("create watcher = %d %s", status, payload)
	}
	var watcher struct {
		Watcher struct {
			ID string `json:"id"`
		} `json:"watcher"`
	}
	if err := json.Unmarshal(payload, &watcher); err != nil || watcher.Watcher.ID == "" {
		t.Fatalf("watcher body = %s (%v)", payload, err)
	}
	status, payload = post("/v1/board/watchers/"+watcher.Watcher.ID+"/disable", `{}`)
	if status != http.StatusOK {
		t.Fatalf("disable watcher = %d %s", status, payload)
	}
	status, payload = get("/v1/board/schedules")
	// The read intentionally omits the text; assert the plan exists.
	if status != http.StatusOK || !strings.Contains(string(payload), `"channel":"room/tasks"`) {
		t.Fatalf("list schedules = %d %s", status, payload)
	}

	// Channel administration: list, rename, archive, owner guard.
	status, payload = get("/v1/board/channels/manage")
	if status != http.StatusOK || !strings.Contains(string(payload), `"path":"room/tasks"`) ||
		!strings.Contains(string(payload), me.Account.ID) {
		t.Fatalf("channel manage list = %d %s", status, payload)
	}
	status, payload = post("/v1/board/channels/manage", `{"path":"room/tasks","displayName":"客房任务"}`)
	if status != http.StatusOK || !strings.Contains(string(payload), "客房任务") {
		t.Fatalf("rename channel = %d %s", status, payload)
	}
	status, payload = post("/v1/board/channels/manage", `{"path":"room/tasks","archived":true}`)
	if status != http.StatusOK || !strings.Contains(string(payload), `"archived":true`) {
		t.Fatalf("archive channel = %d %s", status, payload)
	}
	// The public channel list carries the alias/archive mark, so a reader can
	// render the header correctly without board.manage.
	status, payload = get("/v1/board/channels")
	if status != http.StatusOK || !strings.Contains(string(payload), `"displayName":"客房任务"`) ||
		!strings.Contains(string(payload), `"archived":true`) {
		t.Fatalf("enriched public channel list = %d %s", status, payload)
	}
	status, payload = post("/v1/board/channels/manage", `{"path":"room/tasks","archived":false}`)
	if status != http.StatusOK || !strings.Contains(string(payload), `"archived":false`) {
		t.Fatalf("restore channel = %d %s", status, payload)
	}
	// Add an account that is not already an owner, then remove it: the count
	// must move in both directions before the last-owner guard is exercised.
	status, payload = post("/v1/accounts", `{"username":"frontdesk-owner","displayName":"前台主管","kind":"service"}`)
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("create second account = %d %s", status, payload)
	}
	var second struct {
		Account struct {
			AccountID string `json:"accountId"`
		} `json:"account"`
	}
	if err := json.Unmarshal(payload, &second); err != nil || second.Account.AccountID == "" {
		t.Fatalf("second account body = %s (%v)", payload, err)
	}
	ownersOf := func(path string) []map[string]any {
		t.Helper()
		status, payload := get("/v1/board/channels/manage")
		if status != http.StatusOK {
			t.Fatalf("manage list = %d %s", status, payload)
		}
		var page struct {
			Channels []struct {
				Path   string           `json:"path"`
				Owners []map[string]any `json:"owners"`
			} `json:"channels"`
		}
		if err := json.Unmarshal(payload, &page); err != nil {
			t.Fatalf("manage list body = %s (%v)", payload, err)
		}
		for _, channel := range page.Channels {
			if channel.Path == path {
				return channel.Owners
			}
		}
		t.Fatalf("%s missing from manage list: %s", path, payload)
		return nil
	}
	if got := len(ownersOf("room/tasks")); got != 1 {
		t.Fatalf("owners before add = %d, want 1", got)
	}
	status, payload = post("/v1/board/channels/manage/owners",
		`{"path":"room/tasks","accountId":"`+second.Account.AccountID+`","action":"add"}`)
	if status != http.StatusOK {
		t.Fatalf("add second owner = %d %s", status, payload)
	}
	if got := len(ownersOf("room/tasks")); got != 2 {
		t.Fatalf("owners after add = %d, want 2", got)
	}
	status, payload = post("/v1/board/channels/manage/owners",
		`{"path":"room/tasks","accountId":"`+second.Account.AccountID+`","action":"remove"}`)
	if status != http.StatusOK {
		t.Fatalf("remove second owner = %d %s", status, payload)
	}
	if got := len(ownersOf("room/tasks")); got != 1 {
		t.Fatalf("owners after remove = %d, want 1", got)
	}
	status, payload = post("/v1/board/channels/manage/owners",
		`{"path":"room/tasks","accountId":"`+me.Account.ID+`","action":"remove"}`)
	if status != http.StatusBadRequest || !strings.Contains(string(payload), "last_owner") {
		t.Fatalf("remove last owner = %d %s", status, payload)
	}

	// Issue #203: a child channel inherits the parent's owner. The management
	// view labels the inherited row, and removing the last direct owner is
	// allowed while the inherited owner remains.
	if status, payload := post("/v1/board/channels", `{"path":"room/tasks/night"}`); status != http.StatusCreated {
		t.Fatalf("create child channel = %d %s", status, payload)
	}
	childOwner := func(accountID string) map[string]any {
		t.Helper()
		for _, owner := range ownersOf("room/tasks/night") {
			if owner["accountId"] == accountID {
				return owner
			}
		}
		t.Fatalf("owner %s missing from child: %+v", accountID, ownersOf("room/tasks/night"))
		return nil
	}
	if got := childOwner(me.Account.ID)["inheritedFrom"]; got != nil {
		t.Fatalf("creator's direct child grant marked inherited: %v", got)
	}
	status, payload = post("/v1/board/channels/manage/owners",
		`{"path":"room/tasks/night","accountId":"`+second.Account.AccountID+`","action":"add"}`)
	if status != http.StatusOK {
		t.Fatalf("add direct child owner = %d %s", status, payload)
	}
	status, payload = post("/v1/board/channels/manage/owners",
		`{"path":"room/tasks/night","accountId":"`+me.Account.ID+`","action":"remove"}`)
	if status != http.StatusOK {
		t.Fatalf("remove last direct child owner with inherited owner = %d %s", status, payload)
	}
	if got := childOwner(me.Account.ID)["inheritedFrom"]; got != "room/tasks" {
		t.Fatalf("child owner inheritedFrom = %v, want room/tasks", got)
	}
	if got := childOwner(second.Account.AccountID)["inheritedFrom"]; got != nil {
		t.Fatalf("remaining direct child owner marked inherited: %v", got)
	}
	status, payload = post("/v1/board/channels/manage/owners",
		`{"path":"room/tasks/night","accountId":"`+second.Account.AccountID+`","action":"remove"}`)
	if status != http.StatusOK {
		t.Fatalf("remove direct child owner = %d %s", status, payload)
	}
	if got := len(ownersOf("room/tasks/night")); got != 1 {
		t.Fatalf("child owners after remove = %d, want inherited only", got)
	}
	status, payload = post("/v1/board/channels/manage/owners",
		`{"path":"room/tasks/night","accountId":"`+me.Account.ID+`","action":"remove"}`)
	if status != http.StatusBadRequest || !strings.Contains(string(payload), "last_owner") {
		t.Fatalf("remove sole effective child owner = %d %s", status, payload)
	}

	// #204: two removals race on the SQLite store. The guarded delete is one
	// BEGIN IMMEDIATE transaction; exactly one succeeds, one gets last_owner,
	// and one owner remains. Repeat to make the race deterministic.
	if status, payload := post("/v1/board/channels", `{"path":"race"}`); status != http.StatusCreated {
		t.Fatalf("create race channel = %d %s", status, payload)
	}
	raceRemove := func(accountID string) (int, []byte, error) {
		request, err := http.NewRequest(http.MethodPost, base+"/v1/board/channels/manage/owners",
			strings.NewReader(`{"path":"race","accountId":"`+accountID+`","action":"remove"}`))
		if err != nil {
			return 0, nil, err
		}
		request.Header.Set("content-type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			return 0, nil, err
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		return response.StatusCode, raw, err
	}
	const raceIterations = 20
	for iteration := 0; iteration < raceIterations; iteration++ {
		for _, accountID := range []string{me.Account.ID, second.Account.AccountID} {
			status, payload := post("/v1/board/channels/manage/owners",
				`{"path":"race","accountId":"`+accountID+`","action":"add"}`)
			if status != http.StatusOK {
				t.Fatalf("race iteration %d: restore owner = %d %s", iteration, status, payload)
			}
		}
		if got := len(ownersOf("race")); got != 2 {
			t.Fatalf("race iteration %d: owners before = %d, want 2", iteration, got)
		}
		type result struct {
			status int
			body   []byte
			err    error
		}
		results := make(chan result, 2)
		start := make(chan struct{})
		var wait sync.WaitGroup
		for _, accountID := range []string{me.Account.ID, second.Account.AccountID} {
			wait.Add(1)
			go func(id string) {
				defer wait.Done()
				<-start
				status, body, err := raceRemove(id)
				results <- result{status: status, body: body, err: err}
			}(accountID)
		}
		close(start)
		wait.Wait()
		close(results)
		success, lastOwner := 0, 0
		for outcome := range results {
			if outcome.err != nil {
				t.Fatalf("race iteration %d: %v", iteration, outcome.err)
			}
			switch outcome.status {
			case http.StatusOK:
				success++
			case http.StatusBadRequest:
				if strings.Contains(string(outcome.body), "last_owner") {
					lastOwner++
				}
			}
		}
		if success != 1 || lastOwner != 1 {
			t.Fatalf("race iteration %d: success=%d last_owner=%d, want 1/1", iteration, success, lastOwner)
		}
		if got := len(ownersOf("race")); got != 1 {
			t.Fatalf("race iteration %d: owners after = %d, want 1", iteration, got)
		}
	}
	t.Logf("SQLite concurrent removals: %d iterations, each exactly one 200 + one 400 last_owner, one owner remained", raceIterations)

	// Sync starts off on a fresh tenant. The panel must receive the explicit
	// sync_disabled code (not a bare 404 that reads as "task not found").
	status, payload = get("/v1/board/sync/status")
	if status != http.StatusNotFound || !strings.Contains(string(payload), `"code":"sync_disabled"`) {
		t.Fatalf("sync disabled = %d %s", status, payload)
	}

	// Turn the tenant switch on through the operator API and re-read: the same
	// URL now answers a real sync status.
	adminKey := "issue-187-test-admin"
	t.Setenv("KEEL_ADMIN_KEY", adminKey)
	put := func(path, body string) (int, []byte) {
		t.Helper()
		request, err := http.NewRequest(http.MethodPut, base+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("content-type", "application/json")
		request.Header.Set("Authorization", "Bearer "+adminKey)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, raw
	}
	status, payload = put("/v1/tenants/"+me.Tenant+"/config", `{"board":{"sync":{"enabled":true}}}`)
	if status != http.StatusOK {
		t.Fatalf("enable sync = %d %s", status, payload)
	}
	// The board flags cache is five seconds; poll briefly rather than sleep a
	// fixed interval.
	deadline := time.Now().Add(8 * time.Second)
	for {
		status, payload = get("/v1/board/sync/status")
		if status == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sync status after enable = %d %s", status, payload)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
