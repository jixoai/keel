package harnessapi

// Unit-level pins for the Bot default thinking level: the vocabulary is the
// domain's, and the model catalog adds the "this model declares it" check when
// the model is resolvable in this deployment.

import (
	"testing"

	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/modelcfg"
)

func TestValidateBotReasoningAgainstTheModelCatalog(t *testing.T) {
	server := &Server{cfg: Config{Models: stubCatalog{models: []modelcfg.ModelView{{
		ProviderID: "p",
		ModelID:    "m",
		Options: modelcfg.OptionSpecs{
			ReasoningLevel: modelcfg.EnumSpec{Values: []string{"off", "low", "high"}},
		},
	}}}}}
	bot := botteam.Bot{
		DefaultModel:     botteam.ModelRef{ProviderID: "p", ModelID: "m"},
		DefaultReasoning: botteam.ReasoningHigh,
	}
	if err := server.validateBotReasoning(bot); err != nil {
		t.Fatalf("declared level rejected: %v", err)
	}

	// A level the model does not declare is refused, naming the field.
	bot.DefaultReasoning = botteam.ReasoningXHigh
	err := server.validateBotReasoning(bot)
	fields := botteam.FieldErrors(err)
	if len(fields) != 1 || fields[0].Field != "defaultReasoning" ||
		fields[0].Code != botteam.CodeInvalidReasoningLevel {
		t.Fatalf("undeclared level error = %v", err)
	}

	// A model outside the executable projection keeps shape-only validation: the
	// run path still fails closed, and a save must not depend on a credential.
	bot.DefaultModel.ModelID = "not-in-the-catalog"
	if err := server.validateBotReasoning(bot); err != nil {
		t.Fatalf("unknown model must stay shape-only: %v", err)
	}

	// No catalog wired: shape-only too.
	server.cfg.Models = nil
	bot.DefaultModel.ModelID = "m"
	if err := server.validateBotReasoning(bot); err != nil {
		t.Fatalf("nil catalog: %v", err)
	}
}

func TestDecodeAvatarStrictRefusesUnknownKeys(t *testing.T) {
	if _, err := decodeAvatarStrict([]byte(`{"kind":"text","text":"K","bogus":1}`)); err == nil {
		t.Fatal("unknown avatar key was accepted")
	}
	if _, err := decodeAvatarStrict([]byte(`{"kind":"mascot"}{"kind":"text","text":"K"}`)); err == nil {
		t.Fatal("a trailing JSON value was accepted as the avatar")
	}
	avatar, err := decodeAvatarStrict([]byte(`{"kind":"mascot","nonce":0}`))
	if err != nil {
		t.Fatalf("valid avatar: %v", err)
	}
	if avatar.Kind != botteam.AvatarKindMascot || avatar.Nonce == nil || *avatar.Nonce != 0 {
		t.Fatalf("decoded avatar = %+v", avatar)
	}
}
