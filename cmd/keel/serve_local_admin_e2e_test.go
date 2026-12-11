package main

// The local product's first-screen state (change keel-local-admin, issue
// #148): boot the real serve assembly over SQLite in auth=local-only mode and
// assert what the web client keys on — an authenticated local administrator
// with the full super-admin permission set, and a real session minted over
// loopback. The browser first screen itself is covered by the UI tests and the
// evidence note; this is the server-side truth that screen consumes.

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLiteLocalAdminFirstScreenE2E(t *testing.T) {
	project := newLiteProjectWithModules(t, t.TempDir(), "")
	project.opts.AuthMode = authModeLocalOnly
	project.opts.Insecure = false
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	base := "http://" + run.addr

	// Fresh boot: the session document is the local administrator, with the
	// explicit entry offered and no credential form implied.
	status, raw := liteDo(t, &http.Client{}, http.MethodGet, base+"/v1/auth/session", nil, "")
	if status != http.StatusOK {
		t.Fatalf("local session = %d %s", status, raw)
	}
	var session map[string]any
	if err := json.Unmarshal(raw, &session); err != nil {
		t.Fatalf("session body: %v: %s", err, raw)
	}
	if session["authenticated"] != true || session["localAdmin"] != true || session["mode"] != "local-only" {
		t.Fatalf("local session document = %v", session)
	}

	// The explicit bootstrap mints the session the client stores. The web
	// client sends the preflight header; the route refuses a simple POST.
	request, err := http.NewRequest(http.MethodPost, base+"/v1/auth/local-session", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Keel-Local-Session", "1")
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	status = response.StatusCode
	if status != http.StatusOK {
		t.Fatalf("local session bootstrap = %d %s", status, raw)
	}
	var claimed map[string]any
	if err := json.Unmarshal(raw, &claimed); err != nil {
		t.Fatalf("claim body: %v: %s", err, raw)
	}
	token, _ := claimed["token"].(string)
	if token == "" || claimed["sessionId"] == nil || claimed["localAdmin"] != true {
		t.Fatalf("local session claim = %v", claimed)
	}

	// whoami is the server-side basis of the UI's can(): super admin with the
	// full permission set.
	req, err := http.NewRequest(http.MethodGet, base+"/v1/auth/whoami", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("whoami = %d %s", res.StatusCode, body)
	}
	var who struct {
		Account struct {
			ID           string `json:"id"`
			Username     string `json:"username"`
			IsSuperAdmin bool   `json:"isSuperAdmin"`
		} `json:"account"`
		Permissions map[string]string `json:"permissions"`
	}
	if err := json.Unmarshal(body, &who); err != nil {
		t.Fatalf("whoami body: %v: %s", err, body)
	}
	if !who.Account.IsSuperAdmin || who.Account.Username != localAdminUsername ||
		who.Account.ID != localAdminIDString {
		t.Fatalf("local admin identity = %+v", who.Account)
	}
	if len(who.Permissions) < 10 {
		t.Fatalf("local admin permissions = %v", who.Permissions)
	}
	for _, key := range []string{"app.read", "session.read", "board.read", "account.manage"} {
		if who.Permissions[key] != "all" {
			t.Fatalf("permission %q = %q, want all", key, who.Permissions[key])
		}
	}

	// A passwordless local admin cannot be logged into: the browser form can
	// never mint the local identity, only the loopback bootstrap can.
	status, raw = liteDo(t, &http.Client{}, http.MethodPost, base+"/v1/auth/login",
		strings.NewReader(`{"username":"local-admin","password":"anything"}`), "")
	if status != http.StatusUnauthorized {
		t.Fatalf("password login as local-admin = %d %s, want 401", status, raw)
	}
}
