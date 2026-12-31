package accessmode

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type stubReader struct {
	mode string
	err  error
	seen bool
}

func (r *stubReader) GetSessionAccessMode(_ context.Context, tenantID, sessionID uuid.UUID) (string, error) {
	r.seen = true
	if r.err != nil {
		return "", r.err
	}
	return r.mode, nil
}

func TestValidVocabulary(t *testing.T) {
	for _, mode := range []string{Ask, Auto, Full} {
		if !Valid(mode) {
			t.Fatalf("Valid(%q) = false, want true", mode)
		}
	}
	for _, mode := range []string{"", "ASK", "bogus", " ask"} {
		if Valid(mode) {
			t.Fatalf("Valid(%q) = true, want false", mode)
		}
	}
}

func TestNormalizeDefaultsAndPassesUnknownThrough(t *testing.T) {
	if got := Normalize(""); got != Ask {
		t.Fatalf("Normalize(\"\") = %q, want ask", got)
	}
	if got := Normalize("   "); got != Ask {
		t.Fatalf("Normalize(blank) = %q, want ask", got)
	}
	if got := Normalize(" auto "); got != Auto {
		t.Fatalf("Normalize(trimmed auto) = %q, want auto", got)
	}
	// An unknown non-empty value stays as-is so the caller fails closed.
	if got := Normalize("bogus"); got != "bogus" {
		t.Fatalf("Normalize(bogus) = %q, want bogus", got)
	}
}

func TestModeOfFailsClosedToAsk(t *testing.T) {
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()

	if got := ModeOf(ctx, nil, tenant, session); got != Ask {
		t.Fatalf("nil reader = %q, want ask", got)
	}
	// Missing ids are never consulted and resolve to ask.
	r := &stubReader{mode: Full}
	if got := ModeOf(ctx, r, uuid.Nil, session); got != Ask || r.seen {
		t.Fatalf("nil tenant = %q (consulted=%v), want ask without read", got, r.seen)
	}
	if got := ModeOf(ctx, r, tenant, uuid.Nil); got != Ask || r.seen {
		t.Fatalf("nil session = %q (consulted=%v), want ask without read", got, r.seen)
	}
	// A read error is ask.
	if got := ModeOf(ctx, &stubReader{err: errors.New("down")}, tenant, session); got != Ask {
		t.Fatalf("read error = %q, want ask", got)
	}
	// An unknown stored value is ask (fail closed).
	if got := ModeOf(ctx, &stubReader{mode: "bogus"}, tenant, session); got != Ask {
		t.Fatalf("unknown stored value = %q, want ask", got)
	}
	if got := ModeOf(ctx, &stubReader{mode: ""}, tenant, session); got != Ask {
		t.Fatalf("empty stored value = %q, want ask", got)
	}
	// Each closed value is returned as stored.
	for _, mode := range []string{Ask, Auto, Full} {
		if got := ModeOf(ctx, &stubReader{mode: mode}, tenant, session); got != mode {
			t.Fatalf("ModeOf(%q) = %q", mode, got)
		}
	}
}
