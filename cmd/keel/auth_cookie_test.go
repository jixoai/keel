package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

// cookieTestRequest builds a request with an explicit Host and transport peer.
// httptest.NewRequest sets a dummy TLS state for an https target, which is the
// signal cookieSecure uses.
func cookieTestRequest(t *testing.T, target, host, remoteAddr string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if host != "" {
		req.Host = host
	}
	req.RemoteAddr = remoteAddr
	return req
}

// TestCookieSecureDecision pins the Secure rule: HTTPS always, plain HTTP only
// when not loopback. Forwarding headers are not trusted.
func TestCookieSecureDecision(t *testing.T) {
	cases := []struct {
		name       string
		target     string
		host       string
		remoteAddr string
		want       bool
	}{
		{
			name:       "loopback ipv4 http",
			target:     "http://127.0.0.1:13750/v1/auth/session",
			remoteAddr: "127.0.0.1:41000",
			want:       false,
		},
		{
			name:       "loopback localhost http",
			target:     "http://localhost:13750/v1/auth/session",
			remoteAddr: "127.0.0.1:41000",
			want:       false,
		},
		{
			name:       "loopback ipv6 http",
			target:     "http://[::1]:13750/v1/auth/session",
			remoteAddr: "[::1]:41000",
			want:       false,
		},
		{
			name:       "loopback https",
			target:     "https://127.0.0.1:13750/v1/auth/session",
			remoteAddr: "127.0.0.1:41000",
			want:       true,
		},
		{
			name:       "non-loopback http keeps secure",
			target:     "http://keel.example.com/v1/auth/session",
			remoteAddr: "203.0.113.7:41000",
			want:       true,
		},
		{
			name:       "loopback host behind non-loopback peer keeps secure",
			target:     "http://127.0.0.1:13750/v1/auth/session",
			remoteAddr: "203.0.113.7:41000",
			want:       true,
		},
		{
			name:       "non-loopback host from loopback peer keeps secure",
			target:     "http://keel.example.com/v1/auth/session",
			remoteAddr: "127.0.0.1:41000",
			want:       true,
		},
		{
			name:       "unbracketed ipv6 host http",
			target:     "http://127.0.0.1:13750/v1/auth/session",
			host:       "::1",
			remoteAddr: "[::1]:41000",
			want:       false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := cookieTestRequest(t, tc.target, tc.host, tc.remoteAddr)
			if got := cookieSecure(req); got != tc.want {
				t.Fatalf("cookieSecure(%s, host=%s, remote=%s) = %v; want %v",
					tc.target, req.Host, tc.remoteAddr, got, tc.want)
			}
		})
	}
}

// TestCookieSecureIgnoresForwardedProto records that the edge has never trusted
// X-Forwarded-Proto: a loopback cleartext request stays non-Secure even when a
// client claims it arrived over HTTPS.
func TestCookieSecureIgnoresForwardedProto(t *testing.T) {
	req := cookieTestRequest(t, "http://127.0.0.1:13750/v1/auth/session", "", "127.0.0.1:41000")
	req.Header.Set("X-Forwarded-Proto", "https")
	if cookieSecure(req) {
		t.Fatal("X-Forwarded-Proto=https made a loopback HTTP cookie Secure")
	}
}

func newCookieUnitController(t *testing.T) *authController {
	t.Helper()
	key := testSecretKey()
	sessionCookie, err := auth.NewSessionCookie(key)
	if err != nil {
		t.Fatalf("session cookie key: %v", err)
	}
	csrf, err := auth.NewCSRF(key)
	if err != nil {
		t.Fatalf("csrf key: %v", err)
	}
	now := time.Unix(1_700_000_000, 0).UTC()
	return &authController{
		cfg:    authConfig{SessionTTL: time.Hour, Now: func() time.Time { return now }},
		cookie: sessionCookie,
		csrf:   csrf,
	}
}

func cookiesByName(t *testing.T, rec *httptest.ResponseRecorder) map[string]*http.Cookie {
	t.Helper()
	out := map[string]*http.Cookie{}
	for _, cookie := range rec.Result().Cookies() {
		out[cookie.Name] = cookie
	}
	return out
}

// assertAuthCookieAttributes checks the flags shared by both cookie kinds and
// the Secure expectation. Path, MaxAge, HttpOnly, SameSite must stay unchanged
// by the loopback rule.
func assertAuthCookieAttributes(t *testing.T, cookies map[string]*http.Cookie, secure bool) {
	t.Helper()
	session, ok := cookies[auth.SessionCookieName]
	if !ok {
		t.Fatalf("session cookie missing: %v", cookies)
	}
	csrf, ok := cookies[auth.CSRFCookieName]
	if !ok {
		t.Fatalf("csrf cookie missing: %v", cookies)
	}
	if session.Secure != secure {
		t.Errorf("session cookie Secure = %v; want %v", session.Secure, secure)
	}
	if csrf.Secure != secure {
		t.Errorf("csrf cookie Secure = %v; want %v", csrf.Secure, secure)
	}
	if !session.HttpOnly {
		t.Error("session cookie lost HttpOnly")
	}
	if csrf.HttpOnly {
		t.Error("csrf cookie must stay readable by the app (HttpOnly=false)")
	}
	for name, cookie := range map[string]*http.Cookie{"session": session, "csrf": csrf} {
		if cookie.Path != "/" {
			t.Errorf("%s cookie Path = %q; want /", name, cookie.Path)
		}
		if cookie.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s cookie SameSite = %v; want Lax", name, cookie.SameSite)
		}
		if cookie.MaxAge != int(time.Hour.Seconds()) {
			t.Errorf("%s cookie MaxAge = %d; want %d", name, cookie.MaxAge, int(time.Hour.Seconds()))
		}
	}
}

// TestAuthCookieSecureByTransport exercises the real cookie writers. The
// packaged native shell fetches http://127.0.0.1 and NSURLSession refuses to
// store a Secure cookie over cleartext, so the loopback HTTP response must omit
// Secure while every other transport keeps it.
func TestAuthCookieSecureByTransport(t *testing.T) {
	cases := []struct {
		name   string
		target string
		remote string
		secure bool
	}{
		{name: "loopback http", target: "http://127.0.0.1:13750/v1/auth/login", remote: "127.0.0.1:41000", secure: false},
		{name: "loopback localhost http", target: "http://localhost:13750/v1/auth/login", remote: "127.0.0.1:41000", secure: false},
		{name: "loopback https", target: "https://127.0.0.1:13750/v1/auth/login", remote: "127.0.0.1:41000", secure: true},
		{name: "non-loopback http", target: "http://keel.example.com/v1/auth/login", remote: "203.0.113.7:41000", secure: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctl := newCookieUnitController(t)
			req := cookieTestRequest(t, tc.target, "", tc.remote)
			rec := httptest.NewRecorder()
			session := store.AuthSession{SessionID: uuid.New(), ExpiresAt: ctl.cfg.Now().Add(time.Hour)}
			ctl.setSessionCookie(rec, req, session)
			if _, err := ctl.issueCSRF(rec, req, auth.AnonymousCSRFSubject); err != nil {
				t.Fatalf("issue csrf: %v", err)
			}
			assertAuthCookieAttributes(t, cookiesByName(t, rec), tc.secure)
		})
	}
}

// TestClearSessionCookiesUsesRequestSecurity verifies deletions match the
// cookie attributes the same request would have received.
func TestClearSessionCookiesUsesRequestSecurity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target string
		remote string
		secure bool
	}{
		{name: "loopback http", target: "http://127.0.0.1:13750/v1/auth/logout", remote: "127.0.0.1:41000", secure: false},
		{name: "loopback https", target: "https://127.0.0.1:13750/v1/auth/logout", remote: "127.0.0.1:41000", secure: true},
		{name: "non-loopback http", target: "http://keel.example.com/v1/auth/logout", remote: "203.0.113.7:41000", secure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := cookieTestRequest(t, tc.target, "", tc.remote)
			rec := httptest.NewRecorder()
			clearSessionCookies(rec, req)
			cookies := cookiesByName(t, rec)
			if len(cookies) != 2 {
				t.Fatalf("clear set %d cookies; want 2", len(cookies))
			}
			for name, cookie := range cookies {
				if cookie.Secure != tc.secure {
					t.Errorf("%s cookie Secure = %v; want %v", name, cookie.Secure, tc.secure)
				}
				if cookie.MaxAge != -1 {
					t.Errorf("%s cookie MaxAge = %d; want -1", name, cookie.MaxAge)
				}
				if cookie.Path != "/" {
					t.Errorf("%s cookie Path = %q; want /", name, cookie.Path)
				}
				if cookie.SameSite != http.SameSiteLaxMode {
					t.Errorf("%s cookie SameSite = %v; want Lax", name, cookie.SameSite)
				}
			}
		})
	}
}
