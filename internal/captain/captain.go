// Package captain holds the first-phase captain contract shared by every
// entry point that can seat or run a team captain: the HTTP identity surface,
// the execution-binding resolver, the owner tool and the model registry gates.
//
// The domain policy (text model, no-thinking default) lives in botteam; this
// package adds the one fact the domain cannot see — whether the Bot's default
// model really is an executable llm model in the current catalog — and reports
// every refusal as botteam field errors so each edge renders the same shape.
package captain

import (
	"fmt"
	"strings"

	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/modelcfg"
)

// Catalog is the model projection the captain gate reads. A nil Catalog means
// the caller has no model registry seam (an embedded host or a test), so only
// the domain facts are checked. A non-nil Catalog MUST resolve the captain's
// default model: a missing, disabled or non-llm model is a refusal, never a
// deferred run error.
type Catalog struct {
	// Views is the current executable model projection (the same views the
	// settings surface serves).
	Views []modelcfg.ModelView
}

// ModelViews returns the resolved views the gate searches.
func (c *Catalog) ModelViews() []modelcfg.ModelView {
	if c == nil {
		return nil
	}
	return c.Views
}

// ApplyDefaults fills the captain template's no-thinking level into a Bot that
// names none. An explicit level and the model kind are left exactly as stored:
// the template is a default, not an override.
func ApplyDefaults(bot botteam.Bot) botteam.Bot {
	return botteam.DefaultCaptainPolicy().ApplyReasoning(bot)
}

// Validate checks the captain contract. It always checks the domain facts
// (text model kind and a known thinking-level token). With a catalog it also
// resolves the default model and requires an enabled, executable llm model
// that declares the configured level.
func Validate(bot botteam.Bot, catalog *Catalog) error {
	policy := botteam.DefaultCaptainPolicy()
	normalized := bot.Normalized()
	fields := make([]botteam.FieldError, 0, 3)
	add := func(field, code, format string, args ...any) {
		fields = append(fields, botteam.FieldError{
			Field:   field,
			Code:    code,
			Message: message(normalized.ID, format, args...),
		})
	}

	if normalized.ModelKind != policy.ModelKind {
		add("modelKind", botteam.CodeCaptainRequiresTextModel,
			"model kind %q is not %q; a captain must be a text model bot (realtime is an optional voice surface)",
			normalized.ModelKind, policy.ModelKind)
	}
	if normalized.DefaultReasoning != "" && !botteam.ValidReasoningLevel(normalized.DefaultReasoning) {
		add("defaultReasoning", botteam.CodeInvalidReasoningLevel,
			"unknown reasoning level %q (want one of %s)",
			normalized.DefaultReasoning, reasoningLevelList())
	}
	if catalog != nil {
		fields = append(fields, modelErrors(normalized, catalog)...)
	}
	if len(fields) == 0 {
		return nil
	}
	return &botteam.ValidationError{Errors: fields}
}

// modelErrors resolves the default model in the catalog projection.
func modelErrors(bot botteam.Bot, catalog *Catalog) []botteam.FieldError {
	reference := bot.DefaultModel
	if !reference.Complete() {
		return []botteam.FieldError{{
			Field: "defaultModel", Code: botteam.CodeIncompleteModel,
			Message: message(bot.ID,
				"providerId and modelId must be set together; a captain always has a default model"),
		}}
	}
	view, found := findModel(catalog.ModelViews(), reference)
	if !found {
		return []botteam.FieldError{{
			Field: "defaultModel", Code: botteam.CodeModelNotExecutable,
			Message: message(bot.ID,
				"model %s/%s does not exist in the tenant's executable model catalog",
				reference.ProviderID, reference.ModelID),
		}}
	}
	if family := providerFamily(view); family != modelcfg.ProviderTypeLLM {
		return []botteam.FieldError{{
			Field: "defaultModel", Code: botteam.CodeCaptainRequiresTextModel,
			Message: message(bot.ID,
				"model %s/%s is of family %q; a captain requires a %q model",
				reference.ProviderID, reference.ModelID, family, modelcfg.ProviderTypeLLM),
		}}
	}
	if !view.Enabled || !view.Executable {
		return []botteam.FieldError{{
			Field: "defaultModel", Code: botteam.CodeModelNotExecutable,
			Message: message(bot.ID,
				"model %s/%s is not executable (enabled=%t, executable=%t)",
				reference.ProviderID, reference.ModelID, view.Enabled, view.Executable),
		}}
	}
	if bot.DefaultReasoning == "" {
		return nil
	}
	for _, level := range view.Options.ReasoningLevel.Values {
		if level == string(bot.DefaultReasoning) {
			return nil
		}
	}
	return []botteam.FieldError{{
		Field: "defaultReasoning", Code: botteam.CodeInvalidReasoningLevel,
		Message: message(bot.ID,
			"model %s/%s declares reasoning levels %s",
			reference.ProviderID, reference.ModelID,
			strings.Join(view.Options.ReasoningLevel.Values, "|")),
	}}
}

// findModel searches the flat executable projection.
func findModel(views []modelcfg.ModelView, reference botteam.ModelRef) (modelcfg.ModelView, bool) {
	for _, view := range views {
		if view.ProviderID == reference.ProviderID && view.ModelID == reference.ModelID {
			return view, true
		}
	}
	return modelcfg.ModelView{}, false
}

// providerFamily normalizes the model's effective family. The resolver defaults
// an absent type to llm, so a hand-built view keeps the same reading.
func providerFamily(view modelcfg.ModelView) string {
	family := strings.ToLower(strings.TrimSpace(view.ProviderType))
	if family == "" {
		return modelcfg.ProviderTypeLLM
	}
	return family
}

func reasoningLevelList() string {
	levels := botteam.KnownReasoningLevels()
	names := make([]string, len(levels))
	for index, level := range levels {
		names[index] = string(level)
	}
	return strings.Join(names, "|")
}

// message prefixes a field failure with the Bot id when one is present, so a
// roster/catalog refusal names the captain it is about.
func message(botID, format string, args ...any) string {
	detail := fmt.Sprintf(format, args...)
	if strings.TrimSpace(botID) == "" {
		return "captain: " + detail
	}
	return fmt.Sprintf("captain %q: %s", botID, detail)
}
