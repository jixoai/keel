package botteam

// CaptainPolicy is the first-phase captain contract: a text model and, by
// default, no-thinking. The reasoning level is a template default, not a
// constraint on the user: an explicit Bot level (or an input reasoningLevel)
// still wins, and the policy only fills the fact a Bot leaves unset.
type CaptainPolicy struct {
	// ModelKind is the only model kind a captain may use.
	ModelKind ModelKind
	// DefaultReasoning is filled into a captain Bot that names no level.
	DefaultReasoning ReasoningLevel
}

// DefaultCaptainPolicy returns the first-phase captain policy: a text model
// with no-thinking. It is the single source the captain start gate and the
// provisioning templates read, so the default cannot drift between them.
func DefaultCaptainPolicy() CaptainPolicy {
	return CaptainPolicy{ModelKind: ModelKindText, DefaultReasoning: ReasoningOff}
}

// Apply returns a normalized captain Bot with the template defaults filled in
// for the facts it leaves unset. An explicit model kind or thinking level is
// never overridden: a non-text kind stays as written and Validate refuses it,
// and a user-chosen level is kept.
func (p CaptainPolicy) Apply(bot Bot) Bot {
	bot = bot.Normalized()
	if bot.ModelKind == "" {
		bot.ModelKind = p.ModelKind
	}
	if bot.DefaultReasoning == "" {
		bot.DefaultReasoning = p.DefaultReasoning
	}
	return bot
}

// ApplyReasoning returns a normalized Bot with the policy's default thinking
// level filled only when the Bot names none. The model kind is left untouched:
// a provisioning template may fill it with Apply, but a stored Bot's kind is a
// fact the start/resolution gate validates instead of inventing.
func (p CaptainPolicy) ApplyReasoning(bot Bot) Bot {
	bot = bot.Normalized()
	if bot.DefaultReasoning == "" {
		bot.DefaultReasoning = p.DefaultReasoning
	}
	return bot
}

// Validate refuses a Bot that cannot captain under this policy. It owns only
// the model-kind fact; whether the default model declares the configured
// thinking level is the caller's catalog check (the domain cannot see the
// model registry).
func (p CaptainPolicy) Validate(bot Bot) error {
	set := &fieldSet{}
	normalized := bot.Normalized()
	if normalized.ModelKind != p.ModelKind {
		set.add("modelKind", CodeCaptainRequiresTextModel,
			"a captain must be a text model bot (model kind %q cannot captain; realtime is an optional voice surface)",
			normalized.ModelKind)
	}
	return set.err()
}
