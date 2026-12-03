package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testWebTicket(t *testing.T) *WebTicket {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(0x40 + i)
	}
	ticket, err := NewWebTicket(key)
	if err != nil {
		t.Fatalf("NewWebTicket: %v", err)
	}
	return ticket
}

func TestWebTicketRoundTrip(t *testing.T) {
	ticket := testWebTicket(t)
	sessionID := uuid.New()
	now := time.Unix(1_700_000_000, 0)
	audience := "mcpapp:mcpapp_0123456789abcdef"
	value := ticket.Sign(sessionID, audience, now.Add(5*time.Minute))
	if !strings.HasPrefix(value, WebTicketScheme) {
		t.Fatalf("ticket = %q, want the %s scheme", value, WebTicketScheme)
	}
	got, err := ticket.Verify(value, audience, now)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got != sessionID {
		t.Fatalf("session = %s, want %s", got, sessionID)
	}
}

func TestWebTicketRejectsOtherAudience(t *testing.T) {
	ticket := testWebTicket(t)
	now := time.Unix(1_700_000_000, 0)
	value := ticket.Sign(uuid.New(), "plugin:vendor.panel", now.Add(time.Minute))
	if _, err := ticket.Verify(value, "plugin:other.panel", now); err == nil {
		t.Fatal("a plugin ticket verified for another plugin")
	}
	if _, err := ticket.Verify(value, "file:"+uuid.NewString(), now); err == nil {
		t.Fatal("a plugin ticket verified for a file")
	}
}

func TestWebTicketRejectsExpired(t *testing.T) {
	ticket := testWebTicket(t)
	now := time.Unix(1_700_000_000, 0)
	audience := "realtime:" + uuid.NewString()
	value := ticket.Sign(uuid.New(), audience, now)
	if _, err := ticket.Verify(value, audience, now); err == nil {
		t.Fatal("a ticket expiring exactly now verified")
	}
	if _, err := ticket.Verify(value, audience, now.Add(-time.Second)); err != nil {
		t.Fatalf("ticket did not verify before expiry: %v", err)
	}
}

func TestWebTicketRejectsTampering(t *testing.T) {
	ticket := testWebTicket(t)
	now := time.Unix(1_700_000_000, 0)
	audience := "mcpapp:mcpapp_0123456789abcdef"
	value := ticket.Sign(uuid.New(), audience, now.Add(time.Minute))
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		t.Fatalf("ticket parts = %d", len(parts))
	}
	flipped := []byte(parts[2])
	if flipped[0] == 'A' {
		flipped[0] = 'B'
	} else {
		flipped[0] = 'A'
	}
	tampered := parts[0] + "." + parts[1] + "." + string(flipped)
	if _, err := ticket.Verify(tampered, audience, now); err == nil {
		t.Fatal("a tampered signature verified")
	}
	if _, err := ticket.Verify("v1.garbage.garbage", audience, now); err == nil {
		t.Fatal("a malformed ticket verified")
	}
	if _, err := ticket.Verify("keel_wvt_v2.abc.def", audience, now); err == nil {
		t.Fatal("an unknown ticket version verified")
	}
}

func TestNewWebTicketRequires32ByteKey(t *testing.T) {
	if _, err := NewWebTicket([]byte("short")); err == nil {
		t.Fatal("short secret accepted")
	}
}
