package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jixoai/keel/internal/deskcu"
)

// deskPairServer is the fake Desk pairing surface the CLI tests drive. It keeps
// the one credential the real Desk would keep (the current secret) so rotate
// and revoke can assert their Bearer.
type deskPairServer struct {
	mu      sync.Mutex
	secret  string
	scopes  []string
	claims  int
	rotates int
	revokes int
}

func (s *deskPairServer) serve(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write := func(document map[string]any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(document)
		}
		switch r.URL.Path {
		case "/cu/v1/pair/claim":
			var body struct {
				Code   string `json:"code"`
				Client struct {
					Name string `json:"name"`
				} `json:"client"`
				Scopes []string `json:"scopes"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				http.Error(w, "bad body", 400)
				return
			}
			s.mu.Lock()
			s.claims++
			s.secret = "dcu1_pair_secret"
			s.scopes = body.Scopes
			secret := s.secret
			s.mu.Unlock()
			if body.Code != "7Q3M-9WKD" || body.Client.Name != "keel" {
				t.Errorf("claim body = %+v", body)
			}
			write(map[string]any{
				"ok": true,
				"token": map[string]any{
					"id": "tok_pair", "secret": secret, "scopes": body.Scopes,
					"created_at": "2026-12-19T00:00:00Z",
				},
				"base_url": "http://" + r.Host,
			})
		case "/cu/v1/auth/rotate":
			if got := r.Header.Get("Authorization"); got != "Bearer dcu1_pair_secret" {
				t.Errorf("rotate Authorization = %q", got)
			}
			s.mu.Lock()
			s.rotates++
			s.secret = "dcu1_rotated_secret"
			secret := s.secret
			scopes := append([]string(nil), s.scopes...)
			s.mu.Unlock()
			write(map[string]any{
				"ok": true,
				"token": map[string]any{
					"id": "tok_rotated", "secret": secret, "scopes": scopes,
					"created_at": "2026-12-19T00:00:01Z",
				},
			})
		case "/cu/v1/auth/revoke":
			if got := r.Header.Get("Authorization"); got != "Bearer dcu1_rotated_secret" {
				t.Errorf("revoke Authorization = %q", got)
			}
			s.mu.Lock()
			s.revokes++
			s.mu.Unlock()
			write(map[string]any{"ok": true, "revoked": true})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestDeskCLIPairStatusRotateRevoke(t *testing.T) {
	server := &deskPairServer{}
	httpServer := server.serve(t)
	defer httpServer.Close()
	tokenPath := filepath.Join(t.TempDir(), "cu", "keel-token")
	t.Setenv(deskcu.EnvEndpoint, httpServer.URL)
	t.Setenv(deskcu.EnvTokenFile, tokenPath)
	t.Setenv(deskcu.EnvToken, "")

	var stdout, stderr bytes.Buffer
	if code := runDeskCmd([]string{"pair", "--code", "7q3m9wkd", "--scopes", "cu.observe,cu.act"}, &stdout, &stderr); code != 0 {
		t.Fatalf("pair exit = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "dcu1_") || strings.Contains(stderr.String(), "dcu1_") {
		t.Fatalf("the CLI printed the token secret: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "tok_pair") {
		t.Fatalf("pair output = %q", stdout.String())
	}
	raw, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "dcu1_pair_secret" {
		t.Fatalf("token file = %q, want the raw bearer secret", raw)
	}
	if strings.Contains(string(raw), "{") {
		t.Fatalf("token file carries JSON instead of a raw secret: %q", raw)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runDeskCmd([]string{"status", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("status exit = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "dcu1_") {
		t.Fatalf("status printed the secret: %q", stdout.String())
	}
	var status map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &status); err != nil {
		t.Fatalf("status JSON: %v (%q)", err, stdout.String())
	}
	if status["paired"] != true || status["token_id"] != "tok_pair" || status["local_only"] != true {
		t.Fatalf("status = %v", status)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runDeskCmd([]string{"rotate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("rotate exit = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "dcu1_") {
		t.Fatalf("rotate printed the secret: %q", stdout.String())
	}
	raw, err = os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "dcu1_rotated_secret" {
		t.Fatalf("token file was not replaced with the raw rotated secret: %q", raw)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runDeskCmd([]string{"revoke"}, &stdout, &stderr); code != 0 {
		t.Fatalf("revoke exit = %d, stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("token file still exists after revoke: %v", err)
	}
	if server.claims != 1 || server.rotates != 1 || server.revokes != 1 {
		t.Fatalf("server calls claim=%d rotate=%d revoke=%d", server.claims, server.rotates, server.revokes)
	}
}

func TestDeskCLIRevokeAlreadyInvalidClearsLocal(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(deskcu.EnvTokenFile, tokenPath)
	t.Setenv(deskcu.EnvToken, "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": false, "error": map[string]any{"code": "unauthenticated", "message": "token revoked"},
		})
	}))
	defer server.Close()
	if err := deskcu.SaveToken(deskcu.Token{ID: "tok_dead", Secret: "dcu1_dead", BaseURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runDeskCmd([]string{"revoke"}, &stdout, &stderr); code != 0 {
		t.Fatalf("revoke exit = %d, stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("an invalid token was left on disk: %v", err)
	}
	if !strings.Contains(stdout.String(), "already invalid") {
		t.Fatalf("revoke output = %q", stdout.String())
	}
}

func TestDeskCLIJSONFailureAndEndpointFallback(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	t.Setenv(deskcu.EnvEndpoint, closed.URL)
	t.Setenv(deskcu.EnvTokenFile, filepath.Join(t.TempDir(), "keel-token"))
	t.Setenv(deskcu.EnvToken, "")

	var stdout, stderr bytes.Buffer
	if code := runDeskCmd([]string{"pair", "--code", "7Q3M-9WKD", "--json"}, &stdout, &stderr); code == 0 {
		t.Fatalf("pair against a closed endpoint succeeded: %q", stdout.String())
	}
	var failure map[string]any
	if err := json.Unmarshal(stderr.Bytes(), &failure); err != nil {
		t.Fatalf("--json error is not JSON: %v (%q)", err, stderr.String())
	}
	if failure["ok"] != false || failure["status"] != "desk_unavailable" {
		t.Fatalf("failure = %v", failure)
	}

	// A stored endpoint that is no longer a loopback origin falls back to
	// discovery instead of blocking rotate/revoke.
	got, err := deskEndpointForToken("", "http://10.0.0.5:1")
	if err != nil || got != closed.URL {
		t.Fatalf("fallback endpoint = %q, err = %v", got, err)
	}
}

func TestDeskCLIStatusUnpairedAndFailureIsReadable(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(deskcu.EnvTokenFile, tokenPath)
	t.Setenv(deskcu.EnvToken, "")
	// A closed listener gives a fast "desk_unavailable" rather than a timeout.
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	t.Setenv(deskcu.EnvEndpoint, closed.URL)

	var stdout, stderr bytes.Buffer
	if code := runDeskCmd([]string{"status"}, &stdout, &stderr); code != 0 {
		t.Fatalf("unpaired status exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "unpaired") {
		t.Fatalf("status output = %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	// Claim reaches a dead port: the CLI must report a readable failure and
	// write nothing.
	if code := runDeskCmd([]string{"pair", "--code", "7Q3M-9WKD"}, &stdout, &stderr); code == 0 {
		t.Fatalf("pair against a dead endpoint succeeded: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "desk pair") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("a failed pair wrote a token file: %v", err)
	}
}
