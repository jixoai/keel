// Bots HTTP surface (change keel-bot-identity-access, A4.1).
//
// A Bot is a runnable AI employee: Profile + ModelKind + default model +
// Harness. It belongs to the Profile's Account. This surface creates, reads,
// updates (CAS), archives, invokes and issues bot-bound credentials.
//
// Lists go through the engine's VisibleResources filter: a bot's owner gets it
// from the owner relation, an explicitly shared account from viewer/editor, and
// nothing else. There is no "scope tenant means list every bot" branch.
package harnessapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/captain"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
)

type botView struct {
	BotID        string           `json:"botId"`
	Name         string           `json:"name"`
	ProfileID    string           `json:"profileId"`
	AccountID    string           `json:"accountId,omitempty"`
	ModelKind    string           `json:"modelKind"`
	DefaultModel botteam.ModelRef `json:"defaultModel"`
	// DefaultReasoning is the Bot's default thinking level (omitted when unset).
	DefaultReasoning botteam.ReasoningLevel `json:"defaultReasoning,omitempty"`
	// Avatar is the Bot's identity mark (omitted when unset).
	Avatar *botteam.Avatar `json:"avatar,omitempty"`
	// MediaModels is the Bot's optional per-family image/video model. Unset
	// serializes away (omitzero), so a pre-media Bot keeps the old response.
	MediaModels botteam.MediaModels `json:"media,omitzero"`
	Harness     botteam.Harness     `json:"harness"`
	Archived    bool                `json:"archived"`
	CreatedAt   time.Time           `json:"createdAt"`
	UpdatedAt   time.Time           `json:"updatedAt"`
	// SharedCount is the number of viewer/editor tuples (accounts, groups and
	// team bots). The list badge reads it; the share dialog is the detail.
	SharedCount int `json:"sharedCount"`
}

// botViewOf projects a stored row. Account resolution is best effort: a dangling
// profile is a data problem the read should not hide behind a 500.
func (s *Server) botViewOf(r *http.Request, tenantID uuid.UUID, record store.BotRecord) botView {
	var model botteam.ModelRef
	_ = json.Unmarshal(record.DefaultModel, &model)
	var media botteam.MediaModels
	_ = json.Unmarshal(record.MediaModels, &media)
	var harness botteam.Harness
	_ = json.Unmarshal(record.Harness, &harness)
	view := botView{
		BotID: record.ID, Name: record.Name, ProfileID: record.ProfileID.String(),
		ModelKind: record.ModelKind, DefaultModel: model,
		DefaultReasoning: botteam.ReasoningLevel(record.DefaultReasoning),
		MediaModels:      media.Normalized(), Harness: harness,
		Archived: record.Archived, CreatedAt: record.CreatedAt.UTC(), UpdatedAt: record.UpdatedAt.UTC(),
	}
	if len(record.Avatar) > 0 {
		var avatar botteam.Avatar
		// A stored document that does not decode to a kind is not projected: the
		// read never invents an avatar the Bot does not have.
		if json.Unmarshal(record.Avatar, &avatar) == nil && avatar.Kind != "" {
			view.Avatar = &avatar
		}
	}
	if profile, err := s.cfg.Identity.GetProfile(r.Context(), tenantID, record.ProfileID); err == nil {
		view.AccountID = profile.AccountID.String()
	}
	return view
}

// botViewWithSharedCount is the single-bot detail projection: the same view as
// the list, with the share badge resolved in one bounded query.
func (s *Server) botViewWithSharedCount(r *http.Request, tenantID uuid.UUID, record store.BotRecord) botView {
	view := s.botViewOf(r, tenantID, record)
	if counts, err := s.cfg.Identity.ResourceRelationCounts(r.Context(), tenantID, "bot",
		[]string{record.ID}, []string{store.RelationViewer, store.RelationEditor}); err == nil {
		view.SharedCount = counts[record.ID]
	}
	return view
}

// validateHarnessPermissions rejects a Harness narrowing that names a key the
// registry does not know. Storage would accept the string, but the Bot could
// never authenticate (NarrowToHarness fails closed), so the write is refused
// at the edge with the offending key.
func validateHarnessPermissions(permissions []string) error {
	for _, raw := range permissions {
		key := strings.TrimSpace(raw)
		if err := access.ValidateKey(key); err != nil {
			return fmt.Errorf("harness permission: %w", err)
		}
	}
	return nil
}

// validateHarnessCoherence applies the shared tool↔permission rule (change
// keel-bot-grant-coherence, T6): a declared tool whose required key the
// Harness narrowing does not hold would be visible but unusable. The same
// helper backs the owner tool, so every creation/repair surface refuses the
// same way. A POST that omits the Harness keeps today's shape (an empty Harness
// is an empty surface, not a coherence error); a PATCH validates the merged
// stored document, so repairing a legacy incoherent Bot requires fixing or
// clearing its Harness.
func validateHarnessCoherence(harness botteam.Harness) error {
	unusable, missing, err := botteam.CheckToolPermissionCoherence(harness.Tools, harness.Context.Permissions)
	if err != nil {
		return err
	}
	if len(unusable) == 0 {
		return nil
	}
	return &botteam.ValidationError{Errors: []botteam.FieldError{{
		Field: "harness.context.permissions",
		Code:  botteam.CodeIncoherentHarness,
		Message: fmt.Sprintf("tools %s require permissions the Bot does not hold: %s",
			strings.Join(unusable, ", "), strings.Join(missing, ", ")),
	}}}
}

// validateHarnessTools refuses a tool id the deployment does not serve. The
// Harness is an effective whitelist (registry ∩ whitelist), so an entry the
// registry cannot honour would silently disappear at run time; the save is the
// honest place to name it. A deployment without the seam keeps shape-only
// validation (the run path still logs the unavailable entry).
func (s *Server) validateHarnessTools(tools []string) error {
	if s.cfg.ToolExists == nil {
		return nil
	}
	fields := make([]botteam.FieldError, 0)
	for index, raw := range tools {
		id := strings.TrimSpace(raw)
		if id == "" || s.cfg.ToolExists(id) {
			continue
		}
		fields = append(fields, botteam.FieldError{
			Field:   fmt.Sprintf("harness.tools[%d]", index),
			Code:    botteam.CodeMissingTool,
			Message: fmt.Sprintf("tool %q is not served by this deployment", id),
		})
	}
	if len(fields) == 0 {
		return nil
	}
	return &botteam.ValidationError{Errors: fields}
}

// writeBotRecordError reports a botRecordFrom refusal: a field-level domain
// validation failure keeps its fields/codes (the same shape every other
// validation refusal uses); any other shape error is the plain invalid_request.
func writeBotRecordError(w http.ResponseWriter, err error) {
	if fields := botteam.FieldErrors(err); fields != nil {
		writeValidationError(w, err)
		return
	}
	writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
}

// decodeAvatarStrict decodes one avatar document and refuses unknown keys: the
// kind decides the legal fields, so a typo must not be silently ignored and
// then stored as a different avatar.
func decodeAvatarStrict(raw json.RawMessage) (botteam.Avatar, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var avatar botteam.Avatar
	if err := dec.Decode(&avatar); err != nil {
		return botteam.Avatar{}, err
	}
	// A second JSON value after the avatar document is malformed, not a
	// second spelling of the same avatar.
	if err := dec.Decode(new(struct{})); err != io.EOF {
		return botteam.Avatar{}, errors.New("avatar must be one JSON object")
	}
	return avatar, nil
}

// botDomainOf maps a stored row onto the domain value the write edge validates.
// An absent avatar document stays nil (the only "not set" spelling). A present
// document is carried verbatim, even when it does not decode to a known shape:
// the domain validation is what refuses such a row, and hiding it here would
// make the write edge silently accept (and keep) a corrupt document.
func botDomainOf(record store.BotRecord) botteam.Bot {
	bot := botteam.Bot{
		ID: record.ID, Name: record.Name, ProfileID: record.ProfileID,
		ModelKind:        botteam.ModelKind(record.ModelKind),
		DefaultReasoning: botteam.ReasoningLevel(record.DefaultReasoning),
	}
	_ = json.Unmarshal(record.DefaultModel, &bot.DefaultModel)
	_ = json.Unmarshal(record.MediaModels, &bot.MediaModels)
	_ = json.Unmarshal(record.Harness, &bot.Harness)
	if len(record.Avatar) > 0 {
		var avatar botteam.Avatar
		// A document that does not decode at all still yields a non-nil zero
		// value, so the domain validation names the malformed field instead of
		// letting the write through.
		_ = json.Unmarshal(record.Avatar, &avatar)
		bot.Avatar = &avatar
	}
	return bot
}

// validateBotReasoning refuses a default thinking level the Bot's own default
// model does not declare. It only checks a model this deployment can resolve:
// a model outside the executable projection (a missing credential, a disabled
// model) keeps shape-only validation, and the run path stays fail-closed.
func (s *Server) validateBotReasoning(bot botteam.Bot) error {
	if bot.DefaultReasoning == "" || !bot.DefaultModel.Complete() {
		return nil
	}
	catalog := s.catalog()
	if catalog == nil {
		return nil
	}
	for _, view := range catalog.ModelViews() {
		if view.ProviderID != bot.DefaultModel.ProviderID || view.ModelID != bot.DefaultModel.ModelID {
			continue
		}
		values := view.Options.ReasoningLevel.Values
		for _, value := range values {
			if value == string(bot.DefaultReasoning) {
				return nil
			}
		}
		return &botteam.ValidationError{Errors: []botteam.FieldError{{
			Field: "defaultReasoning", Code: botteam.CodeInvalidReasoningLevel,
			Message: fmt.Sprintf("model %s/%s declares reasoning levels %s",
				view.ProviderID, view.ModelID, strings.Join(values, "|")),
		}}}
	}
	return nil
}

// validateCaptain is the captain gate of the configuration edges (roster
// write) and start. It applies the no-thinking template to a Bot that names no
// level, then checks the shared captain contract: a text model whose default
// model is an enabled, executable llm model declaring the configured level.
// It reads only the captain facts: a roster member's stale media document must
// not block a team, which is why the loader ignores it too.
func (s *Server) validateCaptain(bot botteam.Bot) error {
	var catalog *captain.Catalog
	if current := s.catalog(); current != nil {
		catalog = &captain.Catalog{Views: current.ModelViews()}
	}
	return captain.Validate(captain.ApplyDefaults(bot), catalog)
}

// validateBotAvatar proves an image avatar references a real file of this
// tenant: an existing, complete, image upload. The kind-specific shape is the
// domain's check; this one is the store fact the domain cannot see.
func (s *Server) validateBotAvatar(ctx context.Context, tenantID uuid.UUID, avatar *botteam.Avatar) error {
	if avatar == nil || avatar.Kind != botteam.AvatarKindImage {
		return nil
	}
	fileID, err := uuid.Parse(avatar.FileID)
	if err != nil || fileID == uuid.Nil {
		// The domain already refuses this; keep the helper total.
		return nil
	}
	meta, err := s.cfg.Identity.BlobMetaOf(ctx, tenantID, fileID)
	fieldError := func(message string) error {
		return &botteam.ValidationError{Errors: []botteam.FieldError{{
			Field: "avatar.fileId", Code: botteam.CodeInvalidAvatarValue, Message: message,
		}}}
	}
	if errors.Is(err, store.ErrNoBlob) {
		return fieldError(identityImageRefRefusal)
	}
	if err != nil {
		return err
	}
	if !meta.Complete || !identityRasterMime(meta.Mime) {
		return fieldError(identityImageRefRefusal)
	}
	return nil
}

// botDefaultChecks names the store-backed checks a write actually changes. A
// PATCH runs these only for the fields it carries: a historical avatar whose
// blob was reaped (or a model whose catalog entry moved) must not block an
// unrelated rename. Shape and vocabulary are a different gate — the domain
// Validate always judges the merged whole row.
type botDefaultChecks struct {
	// reasoning re-checks the default thinking level against the Bot's model.
	// It is set when the request carries a level OR a model: changing the model
	// changes the pair, so the stored level must still be declared by it.
	reasoning bool
	// avatar re-checks the image blob reference. Set only when the request
	// carries an avatar document.
	avatar bool
}

// validateBotDefaults checks the Bot's optional identity facts (the default
// thinking level and the avatar) and writes the refusal itself. It returns
// false when the handler must stop.
func (s *Server) validateBotDefaults(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID, bot botteam.Bot, checks botDefaultChecks) bool {
	if checks.reasoning {
		if err := s.validateBotReasoning(bot); err != nil {
			writeValidationError(w, err)
			return false
		}
	}
	if checks.avatar {
		if err := s.validateBotAvatar(r.Context(), tenantID, bot.Avatar); err != nil {
			var validation *botteam.ValidationError
			if errors.As(err, &validation) {
				writeValidationError(w, err)
			} else {
				writeErr(w, http.StatusInternalServerError, err)
			}
			return false
		}
	}
	return true
}

// mediaModelFamilies names the two media references with the model family each
// may name. The wire field is the error path; the family is the resolved
// modelcfg provider type the reference has to match.
var mediaModelFamilies = []struct {
	field  string
	family string
}{
	{"media.image", modelcfg.ProviderTypeImage},
	{"media.video", modelcfg.ProviderTypeVideo},
}

// validateBotMediaModels refuses a media reference the current tenant catalog
// cannot execute: the provider must be visible, executable and selectable (the
// credential resolved and the provider would be offered by the picker), and the
// model must exist in it, belong to the family the field names, and be enabled
// and executable.
//
// Only the families the request supplies are checked (nil means the request
// did not name media at all). A PATCH that leaves media untouched is not
// re-validated against a catalog that settings may have changed since the
// write: a stored reference is an execution fact that fails closed at run
// time, not a reason to refuse a rename or a Harness edit.
//
// The selectable gate is provider-level. It deliberately does not require the
// target model's own session-selectable flag: a decision model is a capability
// endpoint that is not session-selectable, and a media reference targets a
// capability, not a chat picker entry. It is the same missing-seam policy as
// validateHarnessTools — a deployment without the catalog seam keeps shape-only
// validation (the domain layer already refused a half reference), and the run
// path fails closed if the configuration disappears later.
func (s *Server) validateBotMediaModels(media *botteam.MediaModels) error {
	if media == nil {
		return nil
	}
	catalog := s.catalog()
	if catalog == nil {
		return nil
	}
	normalized := media.Normalized()
	references := []botteam.ModelRef{normalized.Image, normalized.Video}
	fields := make([]botteam.FieldError, 0, len(mediaModelFamilies))
	for index, entry := range mediaModelFamilies {
		reference := references[index]
		if !reference.Complete() {
			continue
		}
		provider, model, found := findCatalogModel(catalog.ProviderViews(), reference.ProviderID, reference.ModelID)
		switch {
		case !found:
			fields = append(fields, botteam.FieldError{
				Field: entry.field,
				Code:  botteam.CodeMissingModel,
				Message: fmt.Sprintf("model %s/%s does not exist in this tenant's model catalog",
					reference.ProviderID, reference.ModelID),
			})
		case model.ProviderType != entry.family:
			fields = append(fields, botteam.FieldError{
				Field: entry.field,
				Code:  botteam.CodeInvalidModelFamily,
				Message: fmt.Sprintf("model %s/%s is of family %q; the %s model must be a %q model",
					reference.ProviderID, reference.ModelID, model.ProviderType, entry.field, entry.family),
			})
		case !provider.Executable || !provider.Selectable:
			fields = append(fields, botteam.FieldError{
				Field: entry.field,
				Code:  botteam.CodeModelNotExecutable,
				Message: fmt.Sprintf("provider %s is not executable/selectable; model %s/%s cannot run",
					reference.ProviderID, reference.ProviderID, reference.ModelID),
			})
		case !model.Enabled || !model.Executable:
			fields = append(fields, botteam.FieldError{
				Field: entry.field,
				Code:  botteam.CodeModelNotExecutable,
				Message: fmt.Sprintf("model %s/%s is not executable (enabled=%t, executable=%t)",
					reference.ProviderID, reference.ModelID, model.Enabled, model.Executable),
			})
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return &botteam.ValidationError{Errors: fields}
}

// findCatalogModel resolves one (provider, model) pair in the settings
// projection. It walks the provider views rather than ModelViews so a model of
// a hidden provider answers "not found" (a hidden provider is not part of the
// API surface at all), exactly like the settings list. The provider is returned
// so the caller can apply the provider-level executable gate.
func findCatalogModel(providers []modelcfg.ProviderView, providerID, modelID string) (modelcfg.ProviderView, modelcfg.ModelView, bool) {
	if providerID == "" || modelID == "" {
		return modelcfg.ProviderView{}, modelcfg.ModelView{}, false
	}
	for _, provider := range providers {
		if provider.ProviderID != providerID || provider.Visibility == modelcfg.VisibilityHidden {
			continue
		}
		for _, model := range provider.Models {
			if model.ModelID == modelID {
				return provider, model, true
			}
		}
	}
	return modelcfg.ProviderView{}, modelcfg.ModelView{}, false
}

func (s *Server) listBots(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeIdentityError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	// Read the bounded candidate window, filter by relation, then apply the page
	// limit: limiting before the filter could return an empty page while a later
	// candidate in the same window is visible.
	records, err := s.cfg.Identity.ListBots(r.Context(), tenantID, identityFlag(r, "includeArchived"), maxIdentityPageLimit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	candidates := make([]string, 0, len(records))
	for _, record := range records {
		candidates = append(candidates, record.ID)
	}
	visible, err := s.cfg.Access.Visible(r.Context(), principal, access.KeyBotRead, "bot", candidates)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !visible.Allowed() {
		writeDenied(w, visible.Decision)
		return
	}
	allowed := make(map[string]bool, len(visible.IDs))
	for _, id := range visible.IDs {
		allowed[id] = true
	}
	views := make([]botView, 0, len(visible.IDs))
	viewIDs := make([]string, 0, len(visible.IDs))
	for _, record := range records {
		if allowed[record.ID] {
			views = append(views, s.botViewOf(r, tenantID, record))
			viewIDs = append(viewIDs, record.ID)
		}
	}
	s.setBotSharedCounts(r.Context(), tenantID, views, viewIDs)
	if len(views) > limit {
		views = views[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"bots": views})
}

// setBotSharedCounts fills the list badge in one query. A count failure is not
// a list failure: the badge is additive, the rows are the server's truth.
func (s *Server) setBotSharedCounts(ctx context.Context, tenantID uuid.UUID, views []botView, ids []string) {
	counts, err := s.cfg.Identity.ResourceRelationCounts(ctx, tenantID, "bot", ids,
		[]string{store.RelationViewer, store.RelationEditor})
	if err != nil {
		return
	}
	for index := range views {
		views[index].SharedCount = counts[views[index].BotID]
	}
}

type botAccountRequest struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

type botPersonaRequest struct {
	Name        string `json:"name"`
	Instruction string `json:"instruction"`
}

// CodeTextAvatarRetired is the field code for a write that still sends a text
// avatar document. Change keel-icon-image-storage replaced the stored kind with
// a rendered image; the error names the replacement instead of accepting a row
// no new consumer may draw from a recipe.
const CodeTextAvatarRetired = "text_avatar_retired"

type botWriteRequest struct {
	BotID        string            `json:"botId"`
	Name         string            `json:"name"`
	ProfileID    string            `json:"profileId"`
	ModelKind    string            `json:"modelKind"`
	DefaultModel *botteam.ModelRef `json:"defaultModel"`
	// DefaultReasoning is the Bot's default thinking level. A nil pointer means
	// "unchanged"; an explicit "" clears it.
	DefaultReasoning *string `json:"defaultReasoning"`
	// Avatar is the Bot's identity mark. RawMessage distinguishes an absent key
	// (nil = unchanged) from an explicit null (clear).
	Avatar json.RawMessage `json:"avatar"`
	// Media is the optional media model document. Omitted (or null, which the
	// pointer cannot distinguish) keeps the stored document; a supplied object
	// replaces it, and a family whose reference is empty clears that family.
	Media            *botteam.MediaModels `json:"media"`
	Harness          *botteam.Harness     `json:"harness"`
	Archived         *bool                `json:"archived"`
	ExpectedArchived *bool                `json:"expectedArchived"`
	// Account and Persona are create-only: they make the Bot's identity in the
	// same request instead of requiring a pre-existing Profile.
	Account *botAccountRequest `json:"account"`
	Persona *botPersonaRequest `json:"persona"`
}

// botRecordFrom validates a create/update request into a store record.
func botRecordFrom(tenantID uuid.UUID, request botWriteRequest, existing *store.BotRecord) (store.BotRecord, error) {
	record := store.BotRecord{TenantID: tenantID}
	if existing != nil {
		record = *existing
		// A bot handle is its stable identity; a PATCH may repeat it but never
		// change it (the path is the authority).
		if id := strings.TrimSpace(request.BotID); id != "" && id != existing.ID {
			return store.BotRecord{}, errors.New("botId cannot be changed")
		}
	} else if id := strings.TrimSpace(request.BotID); id != "" {
		record.ID = id
	}
	if record.ID == "" {
		record.ID = botteam.GenerateBotID()
	}
	if name := strings.TrimSpace(request.Name); name != "" {
		record.Name = name
	}
	if raw := strings.TrimSpace(request.ProfileID); raw != "" {
		profileID, err := uuid.Parse(raw)
		if err != nil {
			return store.BotRecord{}, errors.New("profileId must be a UUID")
		}
		record.ProfileID = profileID
	}
	if kind := strings.TrimSpace(request.ModelKind); kind != "" {
		// Persist the canonical token. botteam.Validate accepts mixed case by
		// normalizing internally, so storing "Decision" would keep a second
		// spelling in the row and an exact-match guard could miss it.
		record.ModelKind = strings.ToLower(kind)
	}
	if request.DefaultModel != nil {
		// Normalize before persisting: the level-declaration check and the run
		// path both read the stored halves, and " demo " vs "demo" would let a
		// padded id dodge that check while still resolving at run time.
		model := botteam.ModelRef{
			ProviderID: strings.TrimSpace(request.DefaultModel.ProviderID),
			ModelID:    strings.TrimSpace(request.DefaultModel.ModelID),
		}
		raw, err := json.Marshal(model)
		if err != nil {
			return store.BotRecord{}, err
		}
		record.DefaultModel = raw
	}
	if request.DefaultReasoning != nil {
		record.DefaultReasoning = strings.ToLower(strings.TrimSpace(*request.DefaultReasoning))
	}
	if len(request.Avatar) > 0 {
		// The key is present: null clears, an object replaces. A bare JSON null
		// is the only clear spelling, so an empty object is never a second one.
		if strings.TrimSpace(string(request.Avatar)) == "null" {
			record.Avatar = nil
		} else {
			avatar, err := decodeAvatarStrict(request.Avatar)
			if err != nil {
				return store.BotRecord{}, fmt.Errorf("avatar: %w", err)
			}
			// Validate here, not only on the merged domain value: a document
			// without a kind ({} or {"kind":"   "}) is not "no avatar", it is a
			// malformed write that would overwrite a real avatar with a row the
			// read cannot project. Refuse it at the edge with the field error the
			// domain already defines.
			if err := avatar.Validate(); err != nil {
				return store.BotRecord{}, err
			}
			avatar = avatar.Normalized()
			// Change keel-icon-image-storage: a text avatar is an input, not a
			// stored kind. The client renders the glyph to an image and sends
			// kind:"image"; a text document here is a retired write shape. Legacy
			// rows stay readable (botViewOf projects them unchanged) and an
			// unrelated PATCH never rewrites them.
			if avatar.Kind == botteam.AvatarKindText {
				return store.BotRecord{}, &botteam.ValidationError{Errors: []botteam.FieldError{{
					Field: "avatar.kind", Code: CodeTextAvatarRetired,
					Message: "text avatars are no longer stored; render the glyph to an image and send avatar.kind=image",
				}}}
			}
			// Canonicalize an image file id that parses; a malformed id is left
			// for the domain validation to refuse with its field error.
			if avatar.Kind == botteam.AvatarKindImage && avatar.FileID != "" {
				if id, parseErr := uuid.Parse(avatar.FileID); parseErr == nil && id != uuid.Nil {
					avatar.FileID = id.String()
				}
			}
			raw, err := json.Marshal(avatar)
			if err != nil {
				return store.BotRecord{}, err
			}
			record.Avatar = raw
		}
	}
	if request.Media != nil {
		// A supplied object replaces the whole media document; a family whose
		// reference is zero ("" / null in the wire body) is the clear for that
		// family. An omitted field keeps the stored document, exactly like
		// defaultModel.
		raw, err := json.Marshal(request.Media.Normalized())
		if err != nil {
			return store.BotRecord{}, err
		}
		record.MediaModels = raw
	}
	if request.Harness != nil {
		raw, err := json.Marshal(request.Harness)
		if err != nil {
			return store.BotRecord{}, err
		}
		record.Harness = raw
	}
	if request.Archived != nil {
		if existing != nil && *request.Archived && !existing.Archived {
			// Archiving through the update write is allowed exactly once and never
			// reversed here; the audit still names it.
			record.Archived = true
		}
		if existing != nil && !*request.Archived && existing.Archived {
			return store.BotRecord{}, errors.New("an archived bot cannot be unarchived by update")
		}
	}
	if existing == nil && request.Archived != nil {
		record.Archived = *request.Archived
	}
	return record, nil
}

func (s *Server) createBot(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyBotCreate)
	if !ok {
		return
	}
	var body botWriteRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	record, err := botRecordFrom(tenantID, body, nil)
	if err != nil {
		writeBotRecordError(w, err)
		return
	}
	// A create that omits the Harness means "nothing allowed yet", not a
	// malformed document. The store still refuses an empty/invalid Harness, so
	// the default is set once here for every create path (profileId and inline).
	if len(record.Harness) == 0 {
		record.Harness = json.RawMessage(`{}`)
	}
	if record.Archived {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "a bot cannot be created archived")
		return
	}
	inlineIdentity := body.Account != nil || body.Persona != nil
	if inlineIdentity && strings.TrimSpace(body.ProfileID) != "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request",
			"send either profileId or account+persona, not both")
		return
	}
	if inlineIdentity && (body.Account == nil || body.Persona == nil) {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request",
			"account and persona are required together")
		return
	}
	validationProfileID := record.ProfileID
	if validationProfileID == uuid.Nil && inlineIdentity {
		// The inline flow assigns the real Profile in the transaction; a
		// throwaway id lets the shared domain validation check every other
		// field (name, handle, model, harness) before any row is written.
		validationProfileID = uuid.New()
	}
	domain := botDomainOf(record)
	if inlineIdentity {
		domain.ProfileID = validationProfileID
	}
	if err := domain.Validate(); err != nil {
		writeValidationError(w, err)
		return
	}
	if err := s.validateHarnessTools(domain.Harness.Tools); err != nil {
		writeValidationError(w, err)
		return
	}
	if err := s.validateBotMediaModels(body.Media); err != nil {
		writeValidationError(w, err)
		return
	}
	if err := validateHarnessPermissions(domain.Harness.Context.Permissions); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := validateHarnessCoherence(domain.Harness); err != nil {
		writeValidationError(w, err)
		return
	}
	if !s.validateBotDefaults(w, r, tenantID, domain, botDefaultChecks{reasoning: true, avatar: true}) {
		return
	}
	if inlineIdentity {
		// The inline branch writes an Account, Role and Profile. `bot.create`
		// alone is not enough: the caller must also hold the document keys the
		// three writes need. The legacy profileId path stays bot.create-only.
		for _, key := range []string{access.KeyAccountManage, access.KeyRoleManage, access.KeyProfileManage} {
			decision, err := s.cfg.Access.Authorize(r.Context(), principal, key,
				access.Resource{TenantID: tenantID})
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err)
				return
			}
			if decision.Denied() {
				writeDenied(w, decision)
				return
			}
		}
		s.createBotWithInlineIdentity(w, r, principal, tenantID, record, body)
		return
	}
	profile, err := s.cfg.Identity.GetProfile(r.Context(), tenantID, record.ProfileID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "profileId does not exist in this tenant", "code": "invalid_request",
			"fields": []botteam.FieldError{{
				Field: "profileId", Code: botteam.CodeMissingProfile,
				Message: "profile " + record.ProfileID.String() + " does not exist in this tenant",
			}},
		})
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// The Bot and its owner relation are one transaction: the owner is the
	// Profile's Account (the account that will run it), not necessarily the
	// creator. No Bot can exist without the relation the resource gate needs.
	created, err := s.cfg.Identity.CreateBotWithOwner(r.Context(), record, profile.AccountID, principal.AccountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.cfg.Access.AuditRelation(r.Context(), tenantID, principal.AccountID, "create", "bot", created.ID,
		store.RelationOwner, store.RelationSubjectAccount, profile.AccountID.String()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "bot.create", map[string]any{
			"bot_id": created.ID, "account_id": profile.AccountID.String(),
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventBots)
	writeJSON(w, http.StatusCreated, map[string]any{
		"bot":            s.botViewWithSharedCount(r, tenantID, created),
		"ownerAccountId": profile.AccountID.String(),
	})
}

// createBotWithInlineIdentity finishes a create whose identity is part of the
// request: the Bot account, persona Role, Profile, Bot and owner relation are
// written by one store transaction. The caller has already validated the Bot
// document (name, handle, model, harness).
func (s *Server) createBotWithInlineIdentity(
	w http.ResponseWriter,
	r *http.Request,
	principal access.Principal,
	tenantID uuid.UUID,
	record store.BotRecord,
	body botWriteRequest,
) {
	accountID, roleID, profileID := uuid.New(), uuid.New(), uuid.New()
	username := strings.TrimSpace(body.Account.Username)
	displayName := strings.TrimSpace(body.Account.DisplayName)
	if displayName == "" {
		displayName = record.Name
	}
	accountRecord := store.AccountRecord{
		TenantID: tenantID, ID: accountID, Username: username,
		DisplayName: displayName, Kind: string(botteam.AccountKindBot),
	}
	accountDomain := botteam.Account{
		ID: accountID, Username: username, DisplayName: displayName,
		Kind: botteam.AccountKindBot,
	}
	if err := accountDomain.Validate(); err != nil {
		writeValidationError(w, err)
		return
	}
	personaName := strings.TrimSpace(body.Persona.Name)
	if personaName == "" {
		personaName = record.Name
	}
	instruction := strings.TrimSpace(body.Persona.Instruction)
	roleRecord := store.RoleRecord{
		TenantID: tenantID, ID: roleID, Name: personaName, Instruction: instruction,
	}
	roleDomain := botteam.Role{ID: roleID, Name: personaName, Instruction: instruction}
	if err := roleDomain.Validate(); err != nil {
		writeValidationError(w, err)
		return
	}
	if instruction == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "a persona is required when the Bot brings its own identity", "code": "invalid_request",
			"fields": []botteam.FieldError{{
				Field: "persona.instruction", Code: botteam.CodeMissingName,
				Message: "persona instruction must not be empty",
			}},
		})
		return
	}
	profileRecord := store.ProfileRecord{
		TenantID: tenantID, ID: profileID, AccountID: accountID, RoleID: roleID,
	}
	profileDomain := botteam.Profile{ID: profileID, AccountID: accountID, RoleID: roleID}
	if err := profileDomain.Validate(); err != nil {
		writeValidationError(w, err)
		return
	}
	record.ProfileID = profileID
	created, err := s.cfg.Identity.CreateBotWithAccountProfile(
		r.Context(), accountRecord, roleRecord, profileRecord, record, principal.AccountID)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			// The transaction rolled back, so there is no half-created account.
			// Name the field that actually collided: an existing account means
			// the username; otherwise the generated Bot handle lost its race.
			field, code, message := "username", "username_taken",
				"username "+username+" is already taken in this tenant"
			if _, lookupErr := s.cfg.Identity.GetAccountByUsername(r.Context(), tenantID, username); lookupErr != nil {
				field, code = "botId", "bot_id_taken"
				message = "bot id " + record.ID + " is already taken in this tenant"
			}
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": message, "code": code,
				"fields": []botteam.FieldError{{
					Field: field, Code: code, Message: message,
				}},
			})
			return
		}
		writeStoreError(w, err)
		return
	}
	if err := s.cfg.Access.AuditRelation(r.Context(), tenantID, principal.AccountID, "create", "bot", created.ID,
		store.RelationOwner, store.RelationSubjectAccount, accountID.String()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if principal.AccountID != accountID {
		if err := s.cfg.Access.AuditRelation(r.Context(), tenantID, principal.AccountID, "create", "bot", created.ID,
			store.RelationOwner, store.RelationSubjectAccount, principal.AccountID.String()); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "bot.create", map[string]any{
			"bot_id": created.ID, "account_id": accountID.String(), "inline_identity": true,
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventAccounts, IdentityEventPermissions, IdentityEventBots)
	writeJSON(w, http.StatusCreated, map[string]any{
		"bot":            s.botViewWithSharedCount(r, tenantID, created),
		"ownerAccountId": accountID.String(),
		"accountId":      accountID.String(),
		"profileId":      profileID.String(),
		"roleId":         roleID.String(),
	})
}

func (s *Server) getBot(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	if _, _, ok := s.requireResource(w, r, access.KeyBotRead, "bot", botID); !ok {
		return
	}
	tenantID, _ := tenantFrom(w, r)
	record, err := s.cfg.Identity.GetBot(r.Context(), tenantID, botID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bot": s.botViewWithSharedCount(r, tenantID, record)})
}

func (s *Server) updateBot(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	principal, tenantID, ok := s.requireResource(w, r, access.KeyBotManage, "bot", botID)
	if !ok {
		return
	}
	var body botWriteRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if body.Account != nil || body.Persona != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request",
			"account and persona are create-only; a PATCH cannot change a Bot's identity")
		return
	}
	current, err := s.cfg.Identity.GetBot(r.Context(), tenantID, botID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// Rebinding the Profile changes which Account owns the Bot; that is the
	// bot.bind authority, not ordinary manage.
	profileChanged := strings.TrimSpace(body.ProfileID) != "" &&
		strings.TrimSpace(body.ProfileID) != current.ProfileID.String()
	if profileChanged {
		if _, _, ok := s.requireResource(w, r, access.KeyBotBind, "bot", botID); !ok {
			return
		}
	}
	record, err := botRecordFrom(tenantID, body, &current)
	if err != nil {
		writeBotRecordError(w, err)
		return
	}
	domain := botDomainOf(record)
	// A media object replaces the whole document, so only a touched document
	// takes part in shape validation. Omitting media (or sending null) must not
	// re-validate stored references: a stored half reference or a model
	// settings has since broken is an execution fact that fails closed at run
	// time, not a reason to refuse a rename or a Harness edit.
	if body.Media == nil {
		domain.MediaModels = botteam.MediaModels{}
	}
	if err := domain.Validate(); err != nil {
		writeValidationError(w, err)
		return
	}
	if err := s.validateHarnessTools(domain.Harness.Tools); err != nil {
		writeValidationError(w, err)
		return
	}
	if err := s.validateBotMediaModels(body.Media); err != nil {
		writeValidationError(w, err)
		return
	}
	if err := validateHarnessPermissions(domain.Harness.Context.Permissions); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := validateHarnessCoherence(domain.Harness); err != nil {
		writeValidationError(w, err)
		return
	}
	// The PATCH gates TWO different things:
	//   - shape and vocabulary are always judged on the merged whole row (the
	//     domain Validate above): a stored row that cannot be represented is a
	//     data problem, and an edit must not keep writing it as if it were fine;
	//   - the store-backed checks are judged per carried field: a historical
	//     image avatar whose blob was reaped, or a stored level this deployment's
	//     catalog no longer declares, must not block an unrelated rename. A
	//     request that carries a model re-checks the level pair because the
	//     stored level must still be declared by the new model.
	checks := botDefaultChecks{
		reasoning: body.DefaultModel != nil || body.DefaultReasoning != nil,
		avatar:    len(body.Avatar) > 0,
	}
	if !s.validateBotDefaults(w, r, tenantID, domain, checks) {
		return
	}
	var newOwner, oldOwner uuid.UUID
	if profileChanged {
		profile, err := s.cfg.Identity.GetProfile(r.Context(), tenantID, record.ProfileID)
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusBadRequest, "invalid_profile", "profileId does not exist in this tenant")
			return
		}
		if err != nil {
			writeStoreError(w, err)
			return
		}
		oldProfile, err := s.cfg.Identity.GetProfile(r.Context(), tenantID, current.ProfileID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		newOwner, oldOwner = profile.AccountID, oldProfile.AccountID
	}
	expectedArchived := current.Archived
	if body.ExpectedArchived != nil {
		expectedArchived = *body.ExpectedArchived
	}
	// A Profile rebind moves ownership; the content CAS and the relation move are
	// one transaction, so a stale update can never hand the Bot to another
	// account or leave two owners.
	var updated store.BotRecord
	if profileChanged {
		updated, err = s.cfg.Identity.UpdateBotWithOwner(r.Context(), record, expectedArchived,
			newOwner, oldOwner, principal.AccountID)
	} else {
		updated, err = s.cfg.Identity.UpdateBot(r.Context(), record, expectedArchived)
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if profileChanged && newOwner != oldOwner {
		if err := s.cfg.Access.AuditRelation(r.Context(), tenantID, principal.AccountID, "update", "bot", botID,
			store.RelationOwner, store.RelationSubjectAccount, newOwner.String()); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "bot.update", map[string]any{"bot_id": botID}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventBots)
	writeJSON(w, http.StatusOK, map[string]any{"bot": s.botViewWithSharedCount(r, tenantID, updated)})
}

func (s *Server) archiveBot(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	principal, tenantID, ok := s.requireResource(w, r, access.KeyBotManage, "bot", botID)
	if !ok {
		return
	}
	if err := s.cfg.Identity.ArchiveBot(r.Context(), tenantID, botID); err != nil {
		writeStoreError(w, err)
		return
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "bot.archive", map[string]any{"bot_id": botID}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventBots)
	writeJSON(w, http.StatusOK, map[string]any{"botId": botID, "archived": true})
}

// deleteBot is the explicit hard delete (change keel-bot-delete): a Bot row is
// removed while its sessions stay as history and its Profile/Role remain so
// they can then be deleted. The store refuses while the Bot owns sandboxes or a
// TeamBot roster still names it; both answers are 409 with a stable code and
// write nothing.
func (s *Server) deleteBot(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	principal, tenantID, ok := s.requireResource(w, r, access.KeyBotManage, "bot", botID)
	if !ok {
		return
	}
	if err := s.cfg.Identity.DeleteBot(r.Context(), tenantID, botID); err != nil {
		switch {
		case errors.Is(err, store.ErrBotOwnsSandboxes):
			writeIdentityError(w, http.StatusConflict, "bot_owns_sandboxes", err.Error())
		case errors.Is(err, store.ErrBotInTeamRoster):
			writeIdentityError(w, http.StatusConflict, "bot_in_team_roster", err.Error())
		default:
			writeStoreError(w, err)
		}
		return
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "bot.delete", map[string]any{"bot_id": botID}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventBots)
	writeJSON(w, http.StatusOK, map[string]any{"botId": botID, "deleted": true})
}

type botInvokeRequest struct {
	Text      string `json:"text"`
	SessionID string `json:"sessionId"`
	RequestID string `json:"requestId"`
}

func (s *Server) invokeBot(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	principal, tenantID, ok := s.requireResource(w, r, access.KeyBotInvoke, "bot", botID)
	if !ok {
		return
	}
	if s.cfg.StartBotSession == nil {
		writeErr(w, http.StatusNotImplemented, errors.New("bot invocation is not wired in this deployment"))
		return
	}
	var body botInvokeRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "text is required")
		return
	}
	record, err := s.cfg.Identity.GetBot(r.Context(), tenantID, botID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if record.Archived {
		writeIdentityError(w, http.StatusConflict, "bot_archived", "an archived bot refuses new sessions")
		return
	}
	// A decision model is a capability endpoint, not a conversation: it is
	// called through the decision_ask tool (POST /v1/decisions/ask), never as
	// the subject of a session (change keel-cu-ownerbot-team, design D4).
	// Refusing here keeps a decision Bot out of session ownership instead of
	// leaving a half-started session whose run could never answer a turn. The
	// comparison is case-insensitive because rows written before the write path
	// normalized modelKind may still carry "Decision".
	if strings.EqualFold(strings.TrimSpace(record.ModelKind), string(botteam.ModelKindDecision)) {
		writeIdentityError(w, http.StatusBadRequest, "decision_model_not_session_subject",
			"bot "+record.ID+" is a decision model and cannot own a session; call it through the decision_ask tool")
		return
	}
	profile, err := s.cfg.Identity.GetProfile(r.Context(), tenantID, record.ProfileID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	sessionID := uuid.Nil
	if raw := strings.TrimSpace(body.SessionID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_session_id", "sessionId must be a UUID")
			return
		}
		if s.reservedSessionID(tenantID, parsed) {
			writeIdentityError(w, http.StatusBadRequest, "invalid_session_id", "sessionId is reserved for a server-owned namespace")
			return
		}
		sessionID = parsed
	}
	if !s.guardSuppliedSessionWrite(w, r, tenantID, sessionID) {
		return
	}
	result, err := s.cfg.StartBotSession(r.Context(), BotSessionRequest{
		TenantID: tenantID, SessionID: sessionID, BotID: record.ID,
		AccountID: profile.AccountID, ActorAccountID: principal.AccountID,
		Text: text, RequestID: strings.TrimSpace(body.RequestID),
	})
	if err != nil {
		// The invocation failed; the audit is still required. A failure to write
		// it is reported (500) instead of being hidden behind the original error.
		if auditErr := s.cfg.Access.AuditInvoke(r.Context(), tenantID, principal, record.ID, sessionID, "failed"); auditErr != nil {
			writeErr(w, http.StatusInternalServerError, auditErr)
			return
		}
		writeStoreError(w, err)
		return
	}
	if err := s.cfg.Access.AuditInvoke(r.Context(), tenantID, principal, record.ID, result.SessionID, "ok"); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusCreated, map[string]any{
		"botId": record.ID, "sessionId": result.SessionID.String(), "seq": result.Seq,
		"requestId": result.RequestID, "deduped": result.Deduped,
	})
}

type botKeyView struct {
	KeyID      string     `json:"keyId"`
	Prefix     string     `json:"prefix"`
	AccountID  string     `json:"accountId"`
	BotID      string     `json:"botId"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"createdAt"`
	RevokedAt  *time.Time `json:"revokedAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func botKeyViewOf(key store.BotAPIKey) botKeyView {
	return botKeyView{
		KeyID: key.KeyID.String(), Prefix: key.Prefix, AccountID: key.AccountID.String(),
		BotID: key.BotID, Label: key.Label, CreatedAt: key.CreatedAt.UTC(),
		RevokedAt: key.RevokedAt, LastUsedAt: key.LastUsedAt,
	}
}

func (s *Server) listBotKeys(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	_, tenantID, ok := s.requireResource(w, r, access.KeyBotManage, "bot", botID)
	if !ok {
		return
	}
	if _, err := s.cfg.Identity.GetBot(r.Context(), tenantID, botID); err != nil {
		writeStoreError(w, err)
		return
	}
	keys, err := s.cfg.Identity.ListBotAPIKeys(r.Context(), tenantID, botID, maxIdentityPageLimit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	views := make([]botKeyView, 0, len(keys))
	for _, key := range keys {
		views = append(views, botKeyViewOf(key))
	}
	writeJSON(w, http.StatusOK, map[string]any{"botId": botID, "keys": views})
}

type issueBotKeyRequest struct {
	AccountID string `json:"accountId"`
	Label     string `json:"label"`
}

func (s *Server) issueBotKey(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	principal, tenantID, ok := s.requireResource(w, r, access.KeyBotManage, "bot", botID)
	if !ok {
		return
	}
	var body issueBotKeyRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	owner, archived, err := s.cfg.Access.BotOwnerAccount(r.Context(), tenantID, botID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if archived {
		writeIdentityError(w, http.StatusConflict, "bot_archived", "an archived bot cannot receive a credential")
		return
	}
	// A disabled account must not collect new credentials: the account-level
	// key path already refuses with this code (accounts.go), and the Bot path
	// reaching the same state would be a hole in the same rule. Checked here,
	// before minting, so a refusal costs no random draw and writes no audit row.
	ownerAccount, err := s.cfg.Identity.GetAccount(r.Context(), tenantID, owner)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if ownerAccount.DisabledAt != nil {
		writeIdentityError(w, http.StatusConflict, "account_disabled",
			"a disabled account cannot receive a credential")
		return
	}
	accountID := owner
	if raw := strings.TrimSpace(body.AccountID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_account_id", "accountId must be a UUID")
			return
		}
		if parsed != owner {
			s.cfg.Access.Denied(r.Context(), principal, access.Decision{
				Allow: false, Reason: access.ReasonMissingRelation, Key: access.KeyBotManage,
				Detail: "the key's account must be the bot's owner account",
			}, access.Resource{TenantID: tenantID, Type: "bot", ID: botID})
			writeIdentityError(w, http.StatusForbidden, "key_account_mismatch",
				"a bot key must bind to the bot's owner account")
			return
		}
		accountID = parsed
	}
	minted, err := auth.MintBotKey()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	key, err := s.cfg.Identity.CreateBotAPIKey(r.Context(), tenantID, uuid.New(), minted.Hash,
		minted.Prefix, accountID, botID, strings.TrimSpace(body.Label))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.cfg.Access.AuditBotKey(r.Context(), tenantID, principal.AccountID, accountID, botID,
		"issue", key.KeyID.String(), key.Prefix, key.Label); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventBots)
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":       botKeyViewOf(key),
		"plaintext": minted.Plaintext,
		"notice":    "this key is shown once; it cannot be read again",
	})
}

func (s *Server) revokeBotKey(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	botID := strings.TrimSpace(r.PathValue("id"))
	if botID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_bot_id", "bot id is required")
		return
	}
	principal, tenantID, ok := s.requireResource(w, r, access.KeyBotManage, "bot", botID)
	if !ok {
		return
	}
	keyID, ok := pathUUID(w, r, "keyId", "invalid_key_id")
	if !ok {
		return
	}
	key, err := s.cfg.Identity.GetBotAPIKey(r.Context(), tenantID, keyID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// A key of another bot answers exactly like a missing one.
	if key.BotID != botID {
		writeIdentityError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	// Revocation and its bot_key.revoked audit row commit in one transaction
	// (see store.RevokeBotAPIKeyAudited). The handler no longer pre-reads
	// RevokedAt: an already-revoked key is a no-op in the store, while a
	// revoke whose audit failed rolls back and is redone by the retried DELETE.
	if _, err := s.cfg.Identity.RevokeBotAPIKeyAudited(r.Context(), tenantID, keyID, principal.AccountID); err != nil {
		writeStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventBots)
	writeJSON(w, http.StatusOK, map[string]any{"botId": botID, "keyId": keyID.String(), "revoked": true})
}
