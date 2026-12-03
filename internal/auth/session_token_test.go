package auth

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func testSecret() []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = byte(i + 1)
	}
	return out
}

func TestSessionTokenRoundTrip(t *testing.T) {
	token, err := NewSessionToken(testSecret())
	if err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	value := token.Sign(sessionID)
	if !LooksLikeSessionToken(value) || !strings.HasPrefix(value, SessionTokenScheme+"v1.") {
		t.Fatalf("token = %q", value)
	}
	got, err := token.Verify(value)
	if err != nil || got != sessionID {
		t.Fatalf("verify = %s err=%v", got, err)
	}

	if _, err := token.Verify("v1.AAAA.BBBB"); err != ErrBadSessionToken {
		t.Fatalf("old format err = %v", err)
	}
	if _, err := token.Verify(strings.TrimPrefix(value, SessionTokenScheme) + ".x"); err != ErrBadSessionToken {
		t.Fatalf("missing scheme err = %v", err)
	}
	body := strings.TrimPrefix(value, SessionTokenScheme)
	parts := strings.Split(body, ".")
	if _, err := token.Verify(SessionTokenScheme + "v1." + parts[1] + ".AAAA"); err != ErrBadSessionToken {
		t.Fatalf("bad signature err = %v", err)
	}
	tamperedPayload := "B" + parts[1][1:]
	if parts[1][0] == 'B' {
		tamperedPayload = "A" + parts[1][1:]
	}
	if _, err := token.Verify(SessionTokenScheme + "v1." + tamperedPayload + "." + parts[2]); err != ErrBadSessionToken {
		t.Fatalf("tampered payload err = %v", err)
	}
	other, _ := NewSessionToken([]byte(strings.Repeat("x", 32)))
	if _, err := other.Verify(value); err != ErrBadSessionToken {
		t.Fatalf("foreign key err = %v", err)
	}
	if _, err := NewSessionToken([]byte("short")); err == nil {
		t.Fatal("short secret accepted")
	}
}

func TestSessionCookieRoundTrip(t *testing.T) {
	cookie, err := NewSessionCookie(testSecret())
	if err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	value := cookie.Sign(sessionID)
	if !strings.HasPrefix(value, "v1.") {
		t.Fatalf("cookie = %q", value)
	}
	got, err := cookie.Verify(value)
	if err != nil || got != sessionID {
		t.Fatalf("verify = %s err=%v", got, err)
	}
	if _, err := cookie.Verify("AAAA.BBBB"); err != ErrBadCookie {
		t.Fatalf("old format err = %v", err)
	}
	parts := strings.Split(value, ".")
	if _, err := cookie.Verify("v1." + parts[1] + ".AAAA"); err != ErrBadCookie {
		t.Fatalf("bad signature err = %v", err)
	}
	other, _ := NewSessionCookie([]byte(strings.Repeat("x", 32)))
	if _, err := other.Verify(value); err != ErrBadCookie {
		t.Fatalf("foreign key err = %v", err)
	}
}

func TestTokenAndPluginCookieKeysAreIndependent(t *testing.T) {
	token, _ := NewSessionToken(testSecret())
	cookie, _ := NewSessionCookie(testSecret())
	sessionID := uuid.New()
	cookieValue := cookie.Sign(sessionID)
	if _, err := token.Verify(cookieValue); err != ErrBadSessionToken {
		t.Fatal("a plugin cookie verified as an API token")
	}
	tokenValue := token.Sign(sessionID)
	if _, err := cookie.Verify(tokenValue); err != ErrBadCookie {
		t.Fatal("an API token verified as a plugin cookie")
	}
}
