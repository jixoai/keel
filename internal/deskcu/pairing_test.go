package deskcu

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPairingClaimStoresNothingAndReturnsSecret(t *testing.T) {
	var mu sync.Mutex
	var claims int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cu/v1/pair/claim" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("claim carried Authorization = %q", got)
		}
		if got := r.Header.Get("Desk-CU-Contract"); got != "1" {
			t.Errorf("Desk-CU-Contract = %q", got)
		}
		var body struct {
			Code   string `json:"code"`
			Client struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"client"`
			Scopes []string `json:"scopes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode claim body: %v", err)
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		mu.Lock()
		claims++
		mu.Unlock()
		if body.Code != "7Q3M-9WKD" || body.Client.Name != "keel" || body.Client.Version != "test" {
			t.Errorf("claim body = %+v", body)
		}
		if len(body.Scopes) != 2 || body.Scopes[0] != "cu.observe" || body.Scopes[1] != "cu.act" {
			t.Errorf("scopes = %v", body.Scopes)
		}
		writeTestJSON(t, w, map[string]any{
			"ok": true,
			"token": map[string]any{
				"id": "tok_7f3a1c", "secret": "dcu1_7f3a1c_s3cret",
				"scopes": body.Scopes, "created_at": "2026-12-19T00:00:00Z",
			},
			"base_url": serverURL(r),
		})
	}))
	defer server.Close()

	client, err := NewPairingClient(PairingOptions{BaseURL: server.URL, ClientVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	// Lowercase, letter aliases and no hyphen normalize to the canonical code.
	token, err := client.Claim(context.Background(), "7q3m9wkd", []string{"cu.observe", "cu.act"})
	if err != nil {
		t.Fatal(err)
	}
	if token.Secret != "dcu1_7f3a1c_s3cret" || token.ID != "tok_7f3a1c" {
		t.Fatalf("token = %+v", token)
	}
	if token.BaseURL != server.URL {
		t.Fatalf("base_url = %q", token.BaseURL)
	}
	mu.Lock()
	defer mu.Unlock()
	if claims != 1 {
		t.Fatalf("claims = %d", claims)
	}
}

func TestPairingClaimServerFailureIsTypedAndDetailFree(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		check  func(error) bool
	}{
		{http.StatusBadRequest, "invalid_pairing_code", func(err error) bool {
			var apiErr *APIError
			return errors.As(err, &apiErr) && apiErr.Code == "invalid_pairing_code"
		}},
		{http.StatusTooManyRequests, "too_many_attempts", func(err error) bool {
			var apiErr *APIError
			return errors.As(err, &apiErr) && apiErr.Code == "too_many_attempts" && apiErr.Status == 429
		}},
		{http.StatusForbidden, "permission_denied", func(err error) bool {
			return IsPermissionDenied(err)
		}},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			writeTestJSON(t, w, map[string]any{
				"ok": false,
				"error": map[string]any{
					"code": tc.code, "message": "refused", "retryable": false,
				},
			})
		}))
		client, err := NewPairingClient(PairingOptions{BaseURL: server.URL})
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		_, err = client.Claim(context.Background(), "7Q3M-9WKD", nil)
		server.Close()
		if err == nil || !tc.check(err) {
			t.Fatalf("%d: err = %v", tc.status, err)
		}
		if strings.Contains(err.Error(), "dcu1_") {
			t.Fatalf("error leaked a token-shaped value: %v", err)
		}
	}
}

func TestPairingRotateAndRevokeUseCurrentBearer(t *testing.T) {
	var mu sync.Mutex
	var sawRotate, sawRevoke bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer old-secret" {
			t.Errorf("%s Authorization = %q", r.URL.Path, got)
		}
		switch r.URL.Path {
		case "/cu/v1/auth/rotate":
			mu.Lock()
			sawRotate = true
			mu.Unlock()
			writeTestJSON(t, w, map[string]any{
				"ok": true,
				"token": map[string]any{
					"id": "tok_new", "secret": "new-secret",
					"scopes": []string{"cu.observe"}, "created_at": "2026-12-19T00:00:01Z",
				},
			})
		case "/cu/v1/auth/revoke":
			mu.Lock()
			sawRevoke = true
			mu.Unlock()
			writeTestJSON(t, w, map[string]any{"ok": true, "revoked": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewPairingClient(PairingOptions{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	token, err := client.Rotate(context.Background(), "old-secret")
	if err != nil {
		t.Fatal(err)
	}
	if token.Secret != "new-secret" || token.ID != "tok_new" {
		t.Fatalf("rotated token = %+v", token)
	}
	if err := client.Revoke(context.Background(), "old-secret"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !sawRotate || !sawRevoke {
		t.Fatalf("rotate=%v revoke=%v", sawRotate, sawRevoke)
	}
}

func TestPairingRevokeRequiresConfirmation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTestJSON(t, w, map[string]any{"ok": true, "revoked": false})
	}))
	defer server.Close()
	client, err := NewPairingClient(PairingOptions{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Revoke(context.Background(), "secret"); err == nil {
		t.Fatal("an unconfirmed revoke was accepted")
	}
}

func TestNormalizePairingCode(t *testing.T) {
	for input, want := range map[string]string{
		"7Q3M-9WKD": "7Q3M-9WKD",
		"7q3m9wkd":  "7Q3M-9WKD",
		"7Q3M 9WKD": "7Q3M-9WKD",
		"7Q3M-9WKO": "7Q3M-9WK0",
		"7Q3M-9WKI": "7Q3M-9WK1",
		"7Q3M-9WKL": "7Q3M-9WK1",
	} {
		got, err := NormalizePairingCode(input)
		if err != nil || got != want {
			t.Fatalf("%q -> %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "1234-567", "1234-56789", "7Q3M-9WKU", "7Q3M_9WKD"} {
		if got, err := NormalizePairingCode(input); err == nil {
			t.Fatalf("%q was accepted as %q", input, got)
		}
	}
}

func TestNormalizeScopes(t *testing.T) {
	scopes, err := NormalizeScopes(nil)
	if err != nil || len(scopes) != len(DefaultKeelScopes) {
		t.Fatalf("default scopes = %v, err = %v", scopes, err)
	}
	scopes, err = NormalizeScopes([]string{" cu.act ", "cu.act", "cu.observe"})
	if err != nil || len(scopes) != 2 || scopes[0] != "cu.act" || scopes[1] != "cu.observe" {
		t.Fatalf("normalized scopes = %v, err = %v", scopes, err)
	}
	if _, err := NormalizeScopes([]string{"cu.control"}); err == nil {
		t.Fatal("an out-of-contract scope was accepted")
	}
}

func TestPairingClientRefusesRedirectsAndKeepsRetryAfter(t *testing.T) {
	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/cu/v1/pair/claim", http.StatusTemporaryRedirect)
	}))
	defer redirectServer.Close()
	client, err := NewPairingClient(PairingOptions{BaseURL: redirectServer.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Claim(context.Background(), "7Q3M-9WKD", nil); err == nil || !IsUnavailable(err) {
		t.Fatalf("redirect err = %v, want a fail-closed unavailable error", err)
	}

	retryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
		writeTestJSON(t, w, map[string]any{
			"ok": false, "error": map[string]any{"code": "too_many_attempts", "message": "slow down"},
		})
	}))
	defer retryServer.Close()
	client, err = NewPairingClient(PairingOptions{BaseURL: retryServer.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Claim(context.Background(), "7Q3M-9WKD", nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "too_many_attempts" || apiErr.RetryAfter != 2*time.Second {
		t.Fatalf("429 err = %#v", err)
	}
}

func serverURL(r *http.Request) string {
	scheme := "http"
	return scheme + "://" + r.Host
}
