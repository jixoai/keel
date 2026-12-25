package botteam

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAccountValidateAndNormalize(t *testing.T) {
	valid := Account{
		ID:          uuid.New(),
		Username:    "  alice  ",
		DisplayName: "  Alice  ",
		Kind:        AccountKindHuman,
	}
	normalized := valid.Normalized()
	if normalized.Username != "alice" || normalized.DisplayName != "Alice" {
		t.Fatalf("normalized account = %+v", normalized)
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid account rejected: %v", err)
	}
	for _, kind := range KnownAccountKinds() {
		account := valid
		account.Kind = kind
		if err := account.Validate(); err != nil {
			t.Fatalf("kind %q rejected: %v", kind, err)
		}
	}

	invalid := []struct {
		name  string
		edit  func(*Account)
		code  string
		field string
	}{
		{"missing id", func(a *Account) { a.ID = uuid.Nil }, CodeMissingID, "accountId"},
		{"missing username", func(a *Account) { a.Username = "   " }, CodeMissingUsername, "username"},
		{"username with space", func(a *Account) { a.Username = "al ice" }, CodeInvalidUsername, "username"},
		{"missing display name", func(a *Account) { a.DisplayName = "" }, CodeMissingDisplayName, "displayName"},
		{"unknown kind", func(a *Account) { a.Kind = "robot" }, CodeInvalidAccountKind, "kind"},
	}
	for _, test := range invalid {
		account := valid
		test.edit(&account)
		err := account.Validate()
		if !HasCode(err, test.code) {
			t.Fatalf("%s: err = %v, want code %s", test.name, err, test.code)
		}
		if errors := FieldErrors(err); len(errors) == 0 || errors[0].Field != test.field {
			t.Fatalf("%s: fields = %+v, want first %s", test.name, errors, test.field)
		}
	}
}

func TestRoleAndProfileValidate(t *testing.T) {
	role := Role{ID: uuid.New(), Name: "  Support  ", Instruction: "  be kind  "}
	normalized := role.Normalized()
	if normalized.Name != "Support" || normalized.Instruction != "be kind" {
		t.Fatalf("normalized role = %+v", normalized)
	}
	if err := role.Validate(); err != nil {
		t.Fatalf("valid role rejected: %v", err)
	}
	if err := (Role{Name: "x"}).Validate(); !HasCode(err, CodeMissingID) {
		t.Fatalf("role without id: %v", err)
	}
	if err := (Role{ID: uuid.New()}).Validate(); !HasCode(err, CodeMissingName) {
		t.Fatalf("role without name: %v", err)
	}

	profile := Profile{ID: uuid.New(), AccountID: uuid.New(), RoleID: uuid.New()}
	if err := profile.Validate(); err != nil {
		t.Fatalf("valid profile rejected: %v", err)
	}
	if err := (Profile{RoleID: uuid.New()}).Validate(); !HasCode(err, CodeMissingID) {
		t.Fatalf("profile without id: %v", err)
	}
	if err := (Profile{ID: uuid.New(), RoleID: uuid.New()}).Validate(); !HasCode(err, CodeMissingAccount) {
		t.Fatalf("profile without account: %v", err)
	}
	if err := (Profile{ID: uuid.New(), AccountID: uuid.New()}).Validate(); !HasCode(err, CodeMissingRole) {
		t.Fatalf("profile without role: %v", err)
	}
}

func validBot() Bot {
	return Bot{
		ID:           "support-1",
		Name:         "Support One",
		ProfileID:    uuid.New(),
		ModelKind:    ModelKindText,
		DefaultModel: ModelRef{ProviderID: "magpie", ModelID: "qwen"},
		Harness: Harness{
			Tools: []string{"bash", "mcp", "tasks"},
			Context: HarnessContext{
				Instruction: "Help customers.",
				Permissions: []string{"session.read", "session.write"},
			},
		},
	}
}

func TestBotValidate(t *testing.T) {
	bot := validBot()
	if err := bot.Validate(); err != nil {
		t.Fatalf("valid bot rejected: %v", err)
	}
	normalized := bot.Normalized()
	if normalized.ModelKind != ModelKindText {
		t.Fatalf("model kind = %q", normalized.ModelKind)
	}
	caseFolded := bot
	caseFolded.ModelKind = "  TEXT  "
	if err := caseFolded.Validate(); err != nil {
		t.Fatalf("case-folded model kind rejected: %v", err)
	}
	for _, kind := range KnownModelKinds() {
		candidate := bot
		candidate.ModelKind = kind
		if err := candidate.Validate(); err != nil {
			t.Fatalf("model kind %q rejected: %v", kind, err)
		}
	}
	for _, level := range KnownReasoningLevels() {
		candidate := bot
		candidate.DefaultReasoning = level
		if err := candidate.Validate(); err != nil {
			t.Fatalf("reasoning level %q rejected: %v", level, err)
		}
	}
	padded := bot
	padded.DefaultReasoning = "  HIGH  "
	if normalized := padded.Normalized(); normalized.DefaultReasoning != ReasoningHigh {
		t.Fatalf("normalized reasoning = %q, want high", normalized.DefaultReasoning)
	}

	invalid := []struct {
		name string
		edit func(*Bot)
		code string
	}{
		{"missing id", func(b *Bot) { b.ID = "" }, CodeMissingID},
		{"invalid id", func(b *Bot) { b.ID = "has space" }, CodeInvalidID},
		{"missing name", func(b *Bot) { b.Name = " " }, CodeMissingName},
		{"missing profile", func(b *Bot) { b.ProfileID = uuid.Nil }, CodeMissingProfile},
		{"missing model kind", func(b *Bot) { b.ModelKind = "" }, CodeMissingModelKind},
		{"unknown model kind", func(b *Bot) { b.ModelKind = "video" }, CodeInvalidModelKind},
		{"missing provider", func(b *Bot) { b.DefaultModel.ProviderID = "" }, CodeIncompleteModel},
		{"missing model", func(b *Bot) { b.DefaultModel.ModelID = " " }, CodeIncompleteModel},
		{"empty tool", func(b *Bot) { b.Harness.Tools = []string{"bash", " "} }, CodeMissingTool},
		{"duplicate tool", func(b *Bot) { b.Harness.Tools = []string{"bash", "bash"} }, CodeDuplicateTool},
		{"empty permission", func(b *Bot) { b.Harness.Context.Permissions = []string{""} }, CodeInvalidPermissionKey},
		{"bad permission", func(b *Bot) { b.Harness.Context.Permissions = []string{"Session.Read"} }, CodeInvalidPermissionKey},
		{"bare permission", func(b *Bot) { b.Harness.Context.Permissions = []string{"session"} }, CodeInvalidPermissionKey},
		{"duplicate permission", func(b *Bot) {
			b.Harness.Context.Permissions = []string{"session.read", "session.read"}
		}, CodeDuplicatePermission},
		{"unknown reasoning level", func(b *Bot) { b.DefaultReasoning = "extreme" }, CodeInvalidReasoningLevel},
		{"avatar without kind", func(b *Bot) { b.Avatar = &Avatar{} }, CodeMissingAvatarKind},
		{"unknown avatar kind", func(b *Bot) { b.Avatar = &Avatar{Kind: "sticker"} }, CodeInvalidAvatarKind},
		{"text avatar without text", func(b *Bot) { b.Avatar = &Avatar{Kind: AvatarKindText} }, CodeInvalidAvatarValue},
		{"text avatar too long", func(b *Bot) {
			b.Avatar = &Avatar{Kind: AvatarKindText, Text: "123456789"}
		}, CodeInvalidAvatarValue},
		{"text avatar with fileId", func(b *Bot) {
			b.Avatar = &Avatar{Kind: AvatarKindText, Text: "K", FileID: uuid.NewString()}
		}, CodeInvalidAvatarValue},
		{"image avatar without fileId", func(b *Bot) {
			b.Avatar = &Avatar{Kind: AvatarKindImage}
		}, CodeInvalidAvatarValue},
		{"image avatar with bad fileId", func(b *Bot) {
			b.Avatar = &Avatar{Kind: AvatarKindImage, FileID: "not-a-uuid"}
		}, CodeInvalidAvatarValue},
		{"image avatar with text", func(b *Bot) {
			b.Avatar = &Avatar{Kind: AvatarKindImage, FileID: uuid.NewString(), Text: "K"}
		}, CodeInvalidAvatarValue},
		{"mascot avatar with negative nonce", func(b *Bot) {
			negative := -1
			b.Avatar = &Avatar{Kind: AvatarKindMascot, Nonce: &negative}
		}, CodeInvalidAvatarValue},
		{"text avatar with nonce", func(b *Bot) {
			nonce := 1
			b.Avatar = &Avatar{Kind: AvatarKindText, Text: "K", Nonce: &nonce}
		}, CodeInvalidAvatarValue},
	}
	for _, test := range invalid {
		candidate := bot
		test.edit(&candidate)
		if err := candidate.Validate(); !HasCode(err, test.code) {
			t.Fatalf("%s: err = %v, want code %s", test.name, err, test.code)
		}
	}
}

func TestAvatarRoundTripKeepsExplicitZero(t *testing.T) {
	zero, two, three := 0, 2, 3
	valid := []Avatar{
		{Kind: AvatarKindText, Text: "  K  ", Preset: &zero},
		{Kind: AvatarKindText, Text: "K", Preset: &two},
		{Kind: AvatarKindImage, FileID: uuid.NewString()},
		{Kind: AvatarKindMascot},
		{Kind: AvatarKindMascot, Nonce: &three},
	}
	for _, avatar := range valid {
		normalized := avatar.Normalized()
		if err := normalized.Validate(); err != nil {
			t.Fatalf("valid avatar %+v rejected: %v", avatar, err)
		}
		raw, err := json.Marshal(normalized)
		if err != nil {
			t.Fatalf("marshal %+v: %v", avatar, err)
		}
		var decoded Avatar
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", raw, err)
		}
		if decoded.Kind != normalized.Kind || decoded.FileID != normalized.FileID || decoded.Text != normalized.Text {
			t.Fatalf("avatar round trip = %+v, want %+v", decoded, normalized)
		}
		if (decoded.Preset == nil) != (normalized.Preset == nil) ||
			(decoded.Preset != nil && *decoded.Preset != *normalized.Preset) ||
			(decoded.Nonce == nil) != (normalized.Nonce == nil) ||
			(decoded.Nonce != nil && *decoded.Nonce != *normalized.Nonce) {
			t.Fatalf("avatar optional values round trip = %s", raw)
		}
	}
	if normalized := (Avatar{Kind: "  TEXT ", Text: " k "}).Normalized(); normalized.Kind != AvatarKindText || normalized.Text != "k" {
		t.Fatalf("normalized avatar = %+v", normalized)
	}
}

func TestBotMediaModelsShape(t *testing.T) {
	// The zero value serializes away: a Bot that never declared a media model
	// keeps the pre-media response shape byte for byte.
	uneset, err := json.Marshal(Bot{ID: "b", Name: "B", ModelKind: ModelKindText,
		DefaultModel: ModelRef{ProviderID: "p", ModelID: "m"}, Harness: Harness{}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(uneset), `"media"`) {
		t.Fatalf("unset media leaked into the JSON: %s", uneset)
	}
	var decoded Bot
	if err := json.Unmarshal(uneset, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.MediaModels.IsZero() {
		t.Fatalf("round trip invented a media declaration: %+v", decoded.MediaModels)
	}

	// One family set serializes only that family.
	imageOnly, err := json.Marshal(Bot{MediaModels: MediaModels{
		Image: ModelRef{ProviderID: "img", ModelID: "img-1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(imageOnly), `"media":{"image":{"providerId":"img","modelId":"img-1"}}`) {
		t.Fatalf("image-only media = %s", imageOnly)
	}

	// An explicitly empty family decodes as unset (the clear semantics the
	// PATCH surface relies on) and is therefore also normalized away.
	var cleared Bot
	if err := json.Unmarshal([]byte(`{"media":{"image":{"providerId":"","modelId":""},"video":{"providerId":"v","modelId":"v-1"}}}`), &cleared); err != nil {
		t.Fatal(err)
	}
	if !cleared.MediaModels.Image.IsZero() || cleared.MediaModels.Video.Complete() != true {
		t.Fatalf("decoded media = %+v", cleared.MediaModels)
	}
}

func TestBotMediaModelsValidation(t *testing.T) {
	bot := validBot()
	for _, media := range []MediaModels{
		{},
		{Image: ModelRef{ProviderID: "img", ModelID: "img-1"}},
		{Video: ModelRef{ProviderID: "vid", ModelID: "vid-1"}},
		{Image: ModelRef{ProviderID: "img", ModelID: "img-1"}, Video: ModelRef{ProviderID: "vid", ModelID: "vid-1"}},
	} {
		candidate := bot
		candidate.MediaModels = media
		if err := candidate.Validate(); err != nil {
			t.Fatalf("valid media %+v rejected: %v", media, err)
		}
	}

	// Half a reference is refused under the family's own field path: it would
	// resolve nowhere at run time, so it must not be persisted.
	for _, test := range []struct {
		name  string
		media MediaModels
		field string
	}{
		{"image without model", MediaModels{Image: ModelRef{ProviderID: "img"}}, "media.image"},
		{"image without provider", MediaModels{Image: ModelRef{ModelID: "img-1"}}, "media.image"},
		{"video without model", MediaModels{Video: ModelRef{ProviderID: "vid"}}, "media.video"},
	} {
		candidate := bot
		candidate.MediaModels = test.media
		err := candidate.Validate()
		if !HasCode(err, CodeIncompleteModel) {
			t.Fatalf("%s: err = %v, want %s", test.name, err, CodeIncompleteModel)
		}
		var sawField bool
		for _, field := range FieldErrors(err) {
			if field.Field == test.field {
				sawField = true
			}
		}
		if !sawField {
			t.Fatalf("%s: fields = %+v, want %s", test.name, FieldErrors(err), test.field)
		}
	}

	// Normalized trims each half; a whitespace-only half is then empty, which
	// makes the pair incomplete rather than silently "set".
	normalized := MediaModels{
		Image: ModelRef{ProviderID: "  img  ", ModelID: " img-1 "},
		Video: ModelRef{ProviderID: "  ", ModelID: "  "},
	}.Normalized()
	if normalized.Image.ProviderID != "img" || normalized.Image.ModelID != "img-1" {
		t.Fatalf("normalized image = %+v", normalized.Image)
	}
	if !normalized.Video.IsZero() {
		t.Fatalf("whitespace video normalized to %+v", normalized.Video)
	}
	candidate := bot
	candidate.MediaModels = MediaModels{Video: ModelRef{ProviderID: "  ", ModelID: "vid-1"}}
	if err := candidate.Validate(); !HasCode(err, CodeIncompleteModel) {
		t.Fatalf("whitespace provider accepted: %v", err)
	}
}

func TestBotValidateWithProfile(t *testing.T) {
	bot := validBot()
	if err := bot.ValidateWithProfile(func(id uuid.UUID) bool { return id == bot.ProfileID }); err != nil {
		t.Fatalf("existing profile rejected: %v", err)
	}
	if err := bot.ValidateWithProfile(func(uuid.UUID) bool { return false }); !HasCode(err, CodeMissingProfile) {
		t.Fatalf("missing profile: %v", err)
	}
	// A nil lookup is shape validation only.
	if err := bot.ValidateWithProfile(nil); err != nil {
		t.Fatalf("nil lookup rejected: %v", err)
	}
}

func TestGenerateIDsUseTheHandleGrammar(t *testing.T) {
	for _, generated := range []string{GenerateBotID(), GenerateTeamBotID()} {
		if !idPattern.MatchString(generated) {
			t.Fatalf("generated id %q does not satisfy the handle grammar", generated)
		}
	}
	if got := GenerateBotID(); len(got) <= len("bot_") || got[:4] != "bot_" {
		t.Fatalf("GenerateBotID = %q", got)
	}
	if got := GenerateTeamBotID(); len(got) <= len("team_") || got[:5] != "team_" {
		t.Fatalf("GenerateTeamBotID = %q", got)
	}
}
