package botteam

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Validation codes. Every FieldError carries one, so an HTTP handler, CLI or UI
// form can react without matching prose. The codes are part of the contract:
// do not rename them.
const (
	// CodeInvalidJSON marks a persisted value that is not decodable at all.
	CodeInvalidJSON = "invalid_json"
	// CodeMissingID marks an empty stable identity.
	CodeMissingID = "missing_id"
	// CodeInvalidID marks an identity that is not a legal handle or uuid.
	CodeInvalidID = "invalid_id"
	// CodeMissingName marks an empty display name.
	CodeMissingName = "missing_name"

	// CodeMissingUsername marks an empty login name.
	CodeMissingUsername = "missing_username"
	// CodeInvalidUsername marks a login name with whitespace, control characters
	// or excessive length.
	CodeInvalidUsername = "invalid_username"
	// CodeMissingDisplayName marks an empty account display name.
	CodeMissingDisplayName = "missing_display_name"
	// CodeInvalidAccountKind marks an account kind outside human|bot|service.
	CodeInvalidAccountKind = "invalid_account_kind"

	// CodeMissingAccount marks a profile without an account reference.
	CodeMissingAccount = "missing_account"
	// CodeMissingRole marks a profile without a role reference.
	CodeMissingRole = "missing_role"
	// CodeMissingProfile marks a bot without a profile reference.
	CodeMissingProfile = "missing_profile"

	// CodeMissingModelKind marks a bot without a model kind.
	CodeMissingModelKind = "missing_model_kind"
	// CodeInvalidModelKind marks a model kind outside the known vocabulary.
	CodeInvalidModelKind = "invalid_model_kind"
	// CodeIncompleteModel marks a default model that is missing provider or
	// model.
	CodeIncompleteModel = "incomplete_model"
	// CodeInvalidReasoningLevel marks a default reasoning level outside the
	// unified thinking-level vocabulary, or one the default model does not
	// declare.
	CodeInvalidReasoningLevel = "invalid_reasoning_level"

	// CodeMissingAvatarKind marks an avatar document without a kind.
	CodeMissingAvatarKind = "missing_avatar_kind"
	// CodeInvalidAvatarKind marks an avatar kind outside text|image|mascot.
	CodeInvalidAvatarKind = "invalid_avatar_kind"
	// CodeInvalidAvatarValue marks an avatar field with the wrong shape or a
	// value that does not belong to the declared kind.
	CodeInvalidAvatarValue = "invalid_avatar_value"

	// CodeMissingModel marks a media model reference the tenant catalog does not
	// resolve. The store would accept the document; the edge refuses it because
	// the run path must never send a model it cannot execute.
	CodeMissingModel = "missing_model"
	// CodeInvalidModelFamily marks a media reference whose target is of another
	// family (an image slot naming a video model, and so on).
	CodeInvalidModelFamily = "invalid_model_family"
	// CodeModelNotExecutable marks a media reference whose target exists but is
	// disabled or incomplete.
	CodeModelNotExecutable = "model_not_executable"

	// CodeMissingTool marks an empty tool id in the Harness whitelist.
	CodeMissingTool = "missing_tool"
	// CodeDuplicateTool marks a tool id listed twice.
	CodeDuplicateTool = "duplicate_tool"
	// CodeInvalidPermissionKey marks a permission string that is not
	// dot-separated lowercase segments.
	CodeInvalidPermissionKey = "invalid_permission_key"
	// CodeDuplicatePermission marks a permission listed twice.
	CodeDuplicatePermission = "duplicate_permission"
	// CodeIncoherentHarness marks a Bot whose declared tools need a permission
	// key its Harness narrowing does not hold: the Bot would be able to see the
	// tool but never invoke it.
	CodeIncoherentHarness = "incoherent_harness"

	// CodeMissingMission marks a TeamBot without a mission.
	CodeMissingMission = "missing_mission"
	// CodeEmptyRoster marks a TeamBot roster with no Bot.
	CodeEmptyRoster = "empty_roster"
	// CodeInvalidRosterRole marks a roster seat whose role is not
	// captain|member.
	CodeInvalidRosterRole = "invalid_roster_role"
	// CodeDuplicateRosterBot marks the same Bot seated twice.
	CodeDuplicateRosterBot = "duplicate_roster_bot"
	// CodeMissingCaptain marks a roster with no captain.
	CodeMissingCaptain = "missing_captain"
	// CodeCaptainRequiresTextModel marks a captain seat whose Bot is not a text
	// model. Realtime stays an optional voice surface, never a captain.
	CodeCaptainRequiresTextModel = "captain_requires_text_model"
	// CodeBotNotFound marks a roster reference the caller's lookup cannot
	// resolve.
	CodeBotNotFound = "bot_not_found"

	// CodeRevisionInconsistent marks a revision/hash pair that cannot coexist.
	CodeRevisionInconsistent = "revision_inconsistent"
	// CodeHashMismatch marks a stored hash that does not match the content.
	CodeHashMismatch = "hash_mismatch"
)

// FieldError is one field-level validation failure.
type FieldError struct {
	// Field is the config path ("username", "roster[1].botId").
	Field string `json:"field"`
	// Code is the stable machine-readable reason.
	Code string `json:"code"`
	// Message is the human-readable reason.
	Message string `json:"message"`
}

// String renders the error for logs and CLI output, keeping the code visible.
func (e FieldError) String() string {
	switch {
	case e.Field == "" && e.Code == "":
		return e.Message
	case e.Field == "":
		return e.Code + ": " + e.Message
	case e.Code == "":
		return e.Field + ": " + e.Message
	default:
		return e.Field + " (" + e.Code + "): " + e.Message
	}
}

// ValidationError aggregates field-level failures.
type ValidationError struct {
	// Errors are the failures, in field order.
	Errors []FieldError `json:"errors"`
}

// Error renders every failure, so one round of feedback can fix them all.
func (e *ValidationError) Error() string {
	switch len(e.Errors) {
	case 0:
		return "configuration is invalid"
	case 1:
		return e.Errors[0].String()
	default:
		parts := make([]string, 0, len(e.Errors))
		for _, field := range e.Errors {
			parts = append(parts, field.String())
		}
		return fmt.Sprintf("%d invalid fields: %s", len(e.Errors), strings.Join(parts, "; "))
	}
}

// HasCode reports whether any failure carries code.
func (e *ValidationError) HasCode(code string) bool {
	for _, field := range e.Errors {
		if field.Code == code {
			return true
		}
	}
	return false
}

// FieldErrors extracts the field-level errors of err, when it carries any.
func FieldErrors(err error) []FieldError {
	var validation *ValidationError
	if !errors.As(err, &validation) {
		return nil
	}
	return validation.Errors
}

// HasCode reports whether err is a validation failure carrying code.
func HasCode(err error, code string) bool {
	var validation *ValidationError
	if !errors.As(err, &validation) {
		return false
	}
	return validation.HasCode(code)
}

// fieldSet collects field failures while validating one value.
type fieldSet struct {
	list []FieldError
}

func (s *fieldSet) add(field, code, format string, args ...any) {
	s.list = append(s.list, FieldError{Field: field, Code: code, Message: fmt.Sprintf(format, args...)})
}

func (s *fieldSet) err() error {
	if len(s.list) == 0 {
		return nil
	}
	return &ValidationError{Errors: s.list}
}

// Validate checks the account and returns a *ValidationError carrying one
// FieldError per problem, or nil.
func (a Account) Validate() error {
	set := &fieldSet{}
	normalized := a.Normalized()
	if normalized.ID == uuid.Nil {
		set.add("accountId", CodeMissingID, "account id must not be empty")
	}
	switch {
	case normalized.Username == "":
		set.add("username", CodeMissingUsername, "username must not be empty")
	case len(normalized.Username) > 128:
		set.add("username", CodeInvalidUsername, "username must be at most 128 characters")
	case hasControlOrSpace(normalized.Username):
		set.add("username", CodeInvalidUsername, "username must not contain whitespace or control characters")
	}
	if normalized.DisplayName == "" {
		set.add("displayName", CodeMissingDisplayName, "display name must not be empty")
	}
	if !ValidAccountKind(normalized.Kind) {
		set.add("kind", CodeInvalidAccountKind, "unknown account kind %q (want human, bot or service)", a.Kind)
	}
	return set.err()
}

// Validate checks the role and returns a *ValidationError carrying one
// FieldError per problem, or nil. The instruction may be empty (a role can be
// named before its soul is written); it is never a permission source.
func (r Role) Validate() error {
	set := &fieldSet{}
	normalized := r.Normalized()
	if normalized.ID == uuid.Nil {
		set.add("roleId", CodeMissingID, "role id must not be empty")
	}
	if normalized.Name == "" {
		set.add("name", CodeMissingName, "role name must not be empty")
	}
	return set.err()
}

// Validate checks the profile's two references.
func (p Profile) Validate() error {
	set := &fieldSet{}
	if p.ID == uuid.Nil {
		set.add("profileId", CodeMissingID, "profile id must not be empty")
	}
	if p.AccountID == uuid.Nil {
		set.add("accountId", CodeMissingAccount, "profile requires an account")
	}
	if p.RoleID == uuid.Nil {
		set.add("roleId", CodeMissingRole, "profile requires a role")
	}
	return set.err()
}

// Validate checks the bot's own fields: identity, profile reference, model kind,
// default model completeness and Harness shape. Whether the Profile, the tools
// or the permission keys exist is the caller's registry check.
func (b Bot) Validate() error {
	set := &fieldSet{}
	validateBot(set, "", b.Normalized())
	return set.err()
}

// ValidateWithProfile additionally requires the referenced Profile to exist.
// A nil exists function behaves like Validate. Existence is injected because
// this package cannot reach the store.
func (b Bot) ValidateWithProfile(exists func(profileID uuid.UUID) bool) error {
	set := &fieldSet{}
	normalized := b.Normalized()
	validateBot(set, "", normalized)
	if exists != nil && normalized.ProfileID != uuid.Nil && !exists(normalized.ProfileID) {
		set.add("profileId", CodeMissingProfile, "profile %s does not exist in this tenant", normalized.ProfileID)
	}
	return set.err()
}

// validateBot checks a normalized bot under the field prefix prefix.
func validateBot(set *fieldSet, prefix string, bot Bot) {
	validateHandle(set, prefix+"botId", bot.ID)
	if bot.Name == "" {
		set.add(prefix+"name", CodeMissingName, "bot name must not be empty")
	}
	if bot.ProfileID == uuid.Nil {
		set.add(prefix+"profileId", CodeMissingProfile, "bot requires a profile")
	}
	switch {
	case bot.ModelKind == "":
		set.add(prefix+"modelKind", CodeMissingModelKind, "model kind is required (text, image, decision or realtime)")
	case !ValidModelKind(bot.ModelKind):
		set.add(prefix+"modelKind", CodeInvalidModelKind,
			"unknown model kind %q (want text, image, decision or realtime)", bot.ModelKind)
	}
	if !bot.DefaultModel.Complete() {
		set.add(prefix+"defaultModel", CodeIncompleteModel,
			"providerId and modelId must be set together; a bot always has a default model")
	}
	if bot.DefaultReasoning != "" && !ValidReasoningLevel(bot.DefaultReasoning) {
		set.add(prefix+"defaultReasoning", CodeInvalidReasoningLevel,
			"unknown reasoning level %q (want one of %s)", bot.DefaultReasoning, reasoningLevelList())
	}
	if bot.Avatar != nil {
		validateAvatar(set, prefix+"avatar", *bot.Avatar)
	}
	validateMediaModels(set, prefix, bot.MediaModels)
	validateTools(set, prefix+"harness.tools", bot.Harness.Tools)
	validatePermissions(set, prefix+"harness.context.permissions", bot.Harness.Context.Permissions)
}

// Validate checks the avatar's kind-specific shape. Whether an image fileId
// names a real, complete, image blob is the caller's store check.
func (a Avatar) Validate() error {
	set := &fieldSet{}
	validateAvatar(set, "avatar", a)
	return set.err()
}

// validateAvatar checks one avatar under the field prefix prefix. The kind
// decides which fields may be present; a field that belongs to another kind is
// refused instead of silently dropped, so an avatar cannot be read two ways.
func validateAvatar(set *fieldSet, prefix string, avatar Avatar) {
	normalized := avatar.Normalized()
	switch {
	case normalized.Kind == "":
		set.add(prefix+".kind", CodeMissingAvatarKind,
			"avatar kind is required (text, image or mascot)")
		return
	case !ValidAvatarKind(normalized.Kind):
		set.add(prefix+".kind", CodeInvalidAvatarKind,
			"unknown avatar kind %q (want text, image or mascot)", avatar.Kind)
		return
	}
	switch normalized.Kind {
	case AvatarKindText:
		if normalized.FileID != "" {
			set.add(prefix+".fileId", CodeInvalidAvatarValue, "fileId is only valid for an image avatar")
		}
		if normalized.Nonce != nil {
			set.add(prefix+".nonce", CodeInvalidAvatarValue, "nonce is only valid for a mascot avatar")
		}
		switch {
		case normalized.Text == "":
			set.add(prefix+".text", CodeInvalidAvatarValue, "a text avatar requires text")
		case utf8.RuneCountInString(normalized.Text) > 8:
			set.add(prefix+".text", CodeInvalidAvatarValue, "text must be at most 8 characters")
		}
		if normalized.Preset != nil && *normalized.Preset < 0 {
			set.add(prefix+".preset", CodeInvalidAvatarValue, "preset must not be negative")
		}
	case AvatarKindImage:
		if normalized.Text != "" {
			set.add(prefix+".text", CodeInvalidAvatarValue, "text is only valid for a text avatar")
		}
		if normalized.Preset != nil {
			set.add(prefix+".preset", CodeInvalidAvatarValue, "preset is only valid for a text avatar")
		}
		if normalized.Nonce != nil {
			set.add(prefix+".nonce", CodeInvalidAvatarValue, "nonce is only valid for a mascot avatar")
		}
		switch {
		case normalized.FileID == "":
			set.add(prefix+".fileId", CodeInvalidAvatarValue, "an image avatar requires fileId")
		default:
			if id, err := uuid.Parse(normalized.FileID); err != nil || id == uuid.Nil {
				set.add(prefix+".fileId", CodeInvalidAvatarValue, "fileId must be a UUID")
			}
		}
	case AvatarKindMascot:
		if normalized.FileID != "" {
			set.add(prefix+".fileId", CodeInvalidAvatarValue, "fileId is only valid for an image avatar")
		}
		if normalized.Text != "" {
			set.add(prefix+".text", CodeInvalidAvatarValue, "text is only valid for a text avatar")
		}
		if normalized.Preset != nil {
			set.add(prefix+".preset", CodeInvalidAvatarValue, "preset is only valid for a text avatar")
		}
		if normalized.Nonce != nil && *normalized.Nonce < 0 {
			set.add(prefix+".nonce", CodeInvalidAvatarValue, "nonce must not be negative")
		}
	}
}

// reasoningLevelList renders the closed vocabulary for diagnostics.
func reasoningLevelList() string {
	levels := KnownReasoningLevels()
	parts := make([]string, 0, len(levels))
	for _, level := range levels {
		parts = append(parts, string(level))
	}
	return strings.Join(parts, "|")
}

// validateMediaModelFamily checks one family's optional media reference. A
// complete pair is the only non-empty shape: half a reference would resolve
// nowhere at run time, so it is refused here rather than deferred. Whether the
// model exists, is of the right family and is executable is the model catalog's
// check (the HTTP edge), not this package's.
func validateMediaModelFamily(set *fieldSet, field string, reference ModelRef) {
	if reference.IsZero() || reference.Complete() {
		return
	}
	set.add(field, CodeIncompleteModel,
		"providerId and modelId must be set together (or both be empty to clear the %s model)", field)
}

// validateMediaModels checks the two media families under the field prefix.
func validateMediaModels(set *fieldSet, prefix string, media MediaModels) {
	validateMediaModelFamily(set, prefix+"media.image", media.Image)
	validateMediaModelFamily(set, prefix+"media.video", media.Video)
}

// ValidateHarnessCoherence additionally requires every declared tool to be
// usable: each tool action's required permission key must be present in the
// Harness permission narrowing. It is the T3 "declared capability ⊆ granted
// capability" rule and is used by every creation/repair surface (HTTP
// POST/PATCH /v1/bots and the owner tool), never by the plain Validate, so
// reading an already-stored bot stays shape-only.
func (b Bot) ValidateHarnessCoherence() error {
	set := &fieldSet{}
	validateBot(set, "", b.Normalized())
	if err := set.err(); err != nil {
		return err
	}
	normalized := b.Normalized()
	unusable, missing, err := CheckToolPermissionCoherence(normalized.Harness.Tools, normalized.Harness.Context.Permissions)
	if err != nil {
		set.add("harness.context.permissions", CodeIncoherentHarness, "check tool/permission coherence: %v", err)
	} else if len(unusable) > 0 {
		set.add("harness.context.permissions", CodeIncoherentHarness,
			"tools %s require permissions the Bot does not hold: %s",
			strings.Join(unusable, ", "), strings.Join(missing, ", "))
	}
	return set.err()
}

// validateHandle checks a text identity against the shared handle grammar.
func validateHandle(set *fieldSet, field, id string) {
	if id == "" {
		set.add(field, CodeMissingID, "id must not be empty")
		return
	}
	if !idPattern.MatchString(id) {
		set.add(field, CodeInvalidID,
			"id %q must start with a letter or digit and contain only letters, digits, '.', '_', ':' or '-'", id)
	}
}

// validateTools checks the Harness whitelist: non-empty and unique. Whether a
// tool exists is the tool registry's check.
func validateTools(set *fieldSet, field string, tools []string) {
	seen := make(map[string]int, len(tools))
	for index, raw := range tools {
		path := fmt.Sprintf("%s[%d]", field, index)
		id := strings.TrimSpace(raw)
		if id == "" {
			set.add(path, CodeMissingTool, "tool id must not be empty")
			continue
		}
		if previous, duplicate := seen[id]; duplicate {
			set.add(path, CodeDuplicateTool, "tool %q is already listed at tools[%d]", id, previous)
			continue
		}
		seen[id] = index
	}
}

// validatePermissions checks the Bot's permission narrowing: every entry is a
// structurally valid permission key and no key is listed twice. The authoritative
// known-key catalog is the A3 registry.
func validatePermissions(set *fieldSet, field string, permissions []string) {
	seen := make(map[string]int, len(permissions))
	for index, raw := range permissions {
		path := fmt.Sprintf("%s[%d]", field, index)
		key := strings.TrimSpace(raw)
		if key == "" {
			set.add(path, CodeInvalidPermissionKey, "permission key must not be empty")
			continue
		}
		if !permissionKeyPattern.MatchString(key) {
			set.add(path, CodeInvalidPermissionKey,
				"permission key %q must be lowercase dot-separated segments (domain.action)", raw)
			continue
		}
		if previous, duplicate := seen[key]; duplicate {
			set.add(path, CodeDuplicatePermission, "permission %q is already listed at permissions[%d]", key, previous)
			continue
		}
		seen[key] = index
	}
}

// decodeInvalidJSON wraps a JSON decoding failure as a ValidationError so the
// caller sees the same shape as every other validation failure.
func decodeInvalidJSON(err error) error {
	return &ValidationError{Errors: []FieldError{{
		Field:   "",
		Code:    CodeInvalidJSON,
		Message: "not a valid JSON document: " + err.Error(),
	}}}
}
