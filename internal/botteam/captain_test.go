package botteam

import (
	"testing"

	"github.com/google/uuid"
)

func TestCaptainPolicyDefaults(t *testing.T) {
	policy := DefaultCaptainPolicy()
	if policy.ModelKind != ModelKindText || policy.DefaultReasoning != ReasoningOff {
		t.Fatalf("default captain policy = %+v, want text + off", policy)
	}

	// A Bot that names neither fact gains the template defaults.
	bot := policy.Apply(Bot{
		ID: "captain", Name: "Captain", ProfileID: uuid.New(),
		DefaultModel: ModelRef{ProviderID: "p", ModelID: "m"},
	})
	if bot.ModelKind != ModelKindText || bot.DefaultReasoning != ReasoningOff {
		t.Fatalf("applied captain defaults = %+v", bot)
	}
	if err := policy.Validate(bot); err != nil {
		t.Fatalf("a text captain with off rejected: %v", err)
	}

	// An explicit level and model kind are user choices, never overridden.
	overridden := policy.Apply(Bot{
		ModelKind: ModelKindRealtime, DefaultReasoning: ReasoningHigh,
	})
	if overridden.ModelKind != ModelKindRealtime || overridden.DefaultReasoning != ReasoningHigh {
		t.Fatalf("explicit choices were overwritten: %+v", overridden)
	}
	// Apply normalizes the kind before deciding whether it is unset.
	spaced := policy.Apply(Bot{ModelKind: " TEXT "})
	if spaced.ModelKind != ModelKindText {
		t.Fatalf("normalized kind = %q, want text", spaced.ModelKind)
	}

	// ApplyReasoning fills only the level; a stored kind is never invented.
	reasoned := policy.ApplyReasoning(Bot{ModelKind: ModelKindRealtime})
	if reasoned.ModelKind != ModelKindRealtime || reasoned.DefaultReasoning != ReasoningOff {
		t.Fatalf("ApplyReasoning = %+v, want realtime kind kept and off filled", reasoned)
	}
	explicit := policy.ApplyReasoning(Bot{ModelKind: ModelKindText, DefaultReasoning: ReasoningHigh})
	if explicit.DefaultReasoning != ReasoningHigh {
		t.Fatalf("ApplyReasoning overrode an explicit level: %+v", explicit)
	}
}

func TestCaptainPolicyValidateRefusesNonText(t *testing.T) {
	policy := DefaultCaptainPolicy()
	text := Bot{ModelKind: ModelKindText}
	if err := policy.Validate(text); err != nil {
		t.Fatalf("text captain rejected: %v", err)
	}
	for _, kind := range []ModelKind{ModelKindRealtime, ModelKindImage, ModelKindDecision, ""} {
		err := policy.Validate(Bot{ModelKind: kind})
		if !HasCode(err, CodeCaptainRequiresTextModel) {
			t.Fatalf("kind %q: err = %v, want code %s", kind, err, CodeCaptainRequiresTextModel)
		}
		fields := FieldErrors(err)
		if len(fields) == 0 || fields[0].Field != "modelKind" {
			t.Fatalf("kind %q: fields = %+v, want first modelKind", kind, fields)
		}
	}
}
