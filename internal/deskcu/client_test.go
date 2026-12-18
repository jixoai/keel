package deskcu

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateBaseURL(t *testing.T) {
	accepted := []string{
		"http://127.0.0.1:51342",
		"http://localhost:51342",
		"http://[::1]:51342",
		"http://127.0.0.1:51342/",
	}
	for _, raw := range accepted {
		if _, err := ValidateBaseURL(raw); err != nil {
			t.Fatalf("%s rejected: %v", raw, err)
		}
	}
	rejected := []string{
		"https://127.0.0.1:51342",
		"http://10.0.0.5:51342",
		"http://localhost.example.com:51342",
		"http://user:pass@127.0.0.1:51342",
		"http://127.0.0.1:51342/cu/v1",
		"http://127.0.0.1:51342?x=1",
		"http://127.0.0.1:51342#x",
		"http://127.0.0.1",
		"http://127.0.0.1:0",
	}
	for _, raw := range rejected {
		if _, err := ValidateBaseURL(raw); err == nil {
			t.Fatalf("%s was accepted", raw)
		}
	}
}

func TestClientProfilesPutAndAuthHeader(t *testing.T) {
	var sawAuth, sawContract, sawKey, sawMode bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cu/v1/health":
			writeTestJSON(t, w, map[string]any{"ok": true, "contract_version": 1})
		case "/cu/v1/profiles":
			if r.Header.Get("Authorization") != "Bearer dcu-test" {
				t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
			}
			sawAuth = true
			writeTestJSON(t, w, map[string]any{
				"ok": true,
				"document": map[string]any{
					"schemaVersion": 1, "revision": 3,
					"default": map[string]any{"observe": []string{"pixel"}, "act": []string{"desk_input"}, "version": 1},
					"apps":    []any{},
				},
			})
		case "/cu/v1/profiles/default":
			if r.Method != http.MethodPut {
				t.Errorf("method = %s", r.Method)
			}
			sawContract = r.Header.Get("Desk-CU-Contract") == "1"
			var body PutProfileRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			sawKey = body.IdempotencyKey == "configure_cu:run:default:3:r0"
			sawMode = body.Mode == "ensure" && body.ExpectedRevision == 3
			writeTestJSON(t, w, map[string]any{
				"ok": true, "changed": true, "revision": 4,
				"profile": map[string]any{"observe": []string{"pixel"}, "act": []string{"desk_input", "desk_macro"}, "version": 2},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := New(Options{BaseURL: server.URL, Token: StaticToken("dcu-test")})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Health(t.Context()); err != nil {
		t.Fatal(err)
	}
	document, err := client.Profiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if document.Revision != 3 {
		t.Fatalf("revision = %d", document.Revision)
	}
	result, err := client.PutProfile(t.Context(), "default", PutProfileRequest{
		ExpectedRevision: 3, UpdatedBy: "keel.ownerbot", Mode: "ensure",
		IdempotencyKey: "configure_cu:run:default:3:r0",
		Profile:        Profile{Observe: []string{"pixel"}, Act: []string{"desk_input", "desk_macro"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || result.Revision != 4 {
		t.Fatalf("result = %+v", result)
	}
	if !sawAuth || !sawContract || !sawKey || !sawMode {
		t.Fatalf("request shape: auth=%v contract=%v key=%v mode=%v", sawAuth, sawContract, sawKey, sawMode)
	}
}

func TestClient409Classification(t *testing.T) {
	for _, tc := range []struct {
		code           string
		retryAfter     string
		wantRevision   bool
		wantInFlight   bool
		wantConflict   bool
		wantUncertain  bool
		wantDefinitive bool
	}{
		{code: "revision_conflict", wantRevision: true},
		{code: "idempotency_in_progress", retryAfter: "2", wantInFlight: true},
		{code: "idempotency_conflict", wantConflict: true},
		{code: "profile_mismatch", wantDefinitive: true},
		{code: "idempotency_cache_lost", wantUncertain: true},
		{code: "delivery_uncertain", wantUncertain: true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.retryAfter != "" {
				w.Header().Set("Retry-After", tc.retryAfter)
			}
			w.WriteHeader(http.StatusConflict)
			writeTestJSON(t, w, map[string]any{"ok": false, "error": map[string]any{"code": tc.code}})
		}))
		client, err := New(Options{BaseURL: server.URL, Token: StaticToken("dcu-test")})
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.PutProfile(t.Context(), "default", PutProfileRequest{ExpectedRevision: 1})
		if got := IsRevisionConflict(err); got != tc.wantRevision {
			t.Fatalf("%s: IsRevisionConflict = %v", tc.code, got)
		}
		if got := IsIdempotencyInProgress(err); got != tc.wantInFlight {
			t.Fatalf("%s: IsIdempotencyInProgress = %v", tc.code, got)
		}
		if got := IsIdempotencyConflict(err); got != tc.wantConflict {
			t.Fatalf("%s: IsIdempotencyConflict = %v", tc.code, got)
		}
		if got := IsOutcomeUncertain(err); got != tc.wantUncertain {
			t.Fatalf("%s: IsOutcomeUncertain = %v", tc.code, got)
		}
		if got := IsDefinitiveRefusal(err); got != tc.wantDefinitive {
			t.Fatalf("%s: IsDefinitiveRefusal = %v", tc.code, got)
		}
		var apiErr *APIError
		if tc.retryAfter != "" && errors.As(err, &apiErr) && apiErr.RetryAfter != 2*time.Second {
			t.Fatalf("%s: RetryAfter = %v", tc.code, apiErr.RetryAfter)
		}
		server.Close()
	}
}

func TestSemanticEqualFallbackAndConstraints(t *testing.T) {
	left := Profile{
		Observe: []string{"pixel"}, Act: []string{"desk_input"},
		Constraints: json.RawMessage(`{"foregroundOnly":true,"pauseOnUserInput":true}`),
		Fallback:    json.RawMessage(`{"on":["timeout","verification_failed"],"observe":["uia"]}`),
	}
	right := Profile{
		Observe: []string{"pixel"}, Act: []string{"desk_input"},
		Constraints: json.RawMessage(`{"pauseOnUserInput":true,"foregroundOnly":true}`),
		Fallback:    json.RawMessage(`{"on":["verification_failed","timeout"],"observe":["uia"]}`),
	}
	if !SemanticEqual(left, right) {
		t.Fatal("constraints/fallback map or set order changed equality")
	}
	right.Fallback = json.RawMessage(`{"on":["timeout"],"observe":["uia"]}`)
	if SemanticEqual(left, right) {
		t.Fatal("a different fallback set must not compare equal")
	}
}

func TestClientRevisionConflictCarriesActualRevision(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		writeTestJSON(t, w, map[string]any{
			"ok": false,
			"error": map[string]any{
				"code": "revision_conflict", "message": "moved", "retryable": false,
				"details": map[string]any{"actual_revision": 9},
			},
		})
	}))
	defer server.Close()
	client, err := New(Options{BaseURL: server.URL, Token: StaticToken("dcu-test")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.PutProfile(t.Context(), "wechat", PutProfileRequest{ExpectedRevision: 3})
	if !IsRevisionConflict(err) {
		t.Fatalf("err = %v, want revision conflict", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatal("not an APIError")
	}
	if actual, ok := apiErr.ActualRevision(); !ok || actual != 9 {
		t.Fatalf("actual revision = %d, %v", actual, ok)
	}
}

func TestClientAuthMissingAndPermissionDenied(t *testing.T) {
	for _, tc := range []struct {
		status  int
		code    string
		wantErr func(error) bool
	}{
		{http.StatusUnauthorized, "unauthenticated", IsAuthMissing},
		{http.StatusForbidden, "permission_denied", IsPermissionDenied},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			writeTestJSON(t, w, map[string]any{"ok": false, "error": map[string]any{"code": tc.code}})
		}))
		client, err := New(Options{BaseURL: server.URL, Token: StaticToken("dcu-test")})
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Profiles(t.Context())
		if !tc.wantErr(err) {
			t.Fatalf("%s: err = %v", tc.code, err)
		}
		server.Close()
	}
}

func TestClientUnreachableIsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()
	client, err := New(Options{BaseURL: url, Token: StaticToken("dcu-test")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Profiles(t.Context()); !IsUnavailable(err) {
		t.Fatalf("err = %v, want unavailable", err)
	}
}

func TestNewFromEnvironmentFailsClosedWithoutToken(t *testing.T) {
	t.Setenv(EnvEndpoint, "http://127.0.0.1:51342")
	t.Setenv(EnvToken, "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := NewFromEnvironment(); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("err = %v, want ErrAuthMissing", err)
	}
}

func TestClientDoesNotLeakTokenInError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		writeTestJSON(t, w, map[string]any{"ok": false, "error": map[string]any{"code": "desk_unavailable"}})
	}))
	defer server.Close()
	client, err := New(Options{BaseURL: server.URL, Token: StaticToken("very-secret-token")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Profiles(t.Context())
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "very-secret-token") {
		t.Fatalf("error leaked the token: %v", err)
	}
}

func TestSemanticEqualIgnoresStampAndSetOrder(t *testing.T) {
	left := Profile{
		Observe: []string{"pixel"}, Act: []string{"desk_input", "desk_macro"},
		Match: json.RawMessage(`{"exe":["a.exe","b.exe"]}`), Version: 1, UpdatedBy: "x",
	}
	right := Profile{
		Observe: []string{"pixel"}, Act: []string{"desk_input", "desk_macro"},
		Match: json.RawMessage(`{"exe":["b.exe","a.exe"]}`), Version: 9, UpdatedBy: "y",
	}
	if !SemanticEqual(left, right) {
		t.Fatal("stamp or match order changed equality")
	}
	reordered := right
	reordered.Act = []string{"desk_macro", "desk_input"}
	if SemanticEqual(left, reordered) {
		t.Fatal("act chain order must be meaningful")
	}
}

func writeTestJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatal(err)
	}
}
