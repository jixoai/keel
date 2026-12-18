// configure_cu: the Owner Bot's one idempotent workspace initialization.
//
// The action validates authority and the text-model baseline first (owner_tool.go),
// discovers the local Desk CU API, then:
//
//  1. reconciles the seeded Owner Bot's model-facing tool surface (no CU tools);
//  2. ensures the default CU TeamBot exists, reusing the same roster/captain
//     rules create_team/update_team apply;
//  3. inspects the existing local ASR/TTS configuration (speech_tts/speech_stt
//     and the tts/stt model views) without inventing a second speech surface;
//  4. ensures Desk App Profiles through PUT /cu/v1/profiles/{id} with
//     mode:"ensure" and a deterministic revision-bearing idempotency key.
//
// A Desk failure compensates in contract order: restore each Desk profile this
// run changed (or delete one this run created), then roll the Keel writes back.
// Every write and every rollback records before/after/actor in the audit stream;
// credentials and tokens are never part of an argument, result or audit detail.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

const (
	cuDefaultTeamBotID   = "cu-workspace"
	cuDefaultTeamName    = "CU Workspace"
	cuDefaultTeamMission = "Operate the local computer-use workspace: understand the goal, route work to the right Bot or tool, verify the result, and stop when the user takes over."
	cuDeskUpdatedBy      = "keel.ownerbot"
	cuMaxRevisionRetries = 3
)

var cuProfileIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

var cuReservedProfileIDs = map[string]bool{
	"history":  true,
	"examples": true,
	"rollback": true,
}

type ownerConfigureCUInput struct {
	IdempotencyKey   string                 `json:"idempotencyKey"`
	RunID            string                 `json:"runId"`
	ExpectedRevision *int64                 `json:"expectedRevision"`
	DeskProfiles     *[]string              `json:"deskProfiles"`
	TeamBotID        string                 `json:"teamBotId"`
	Name             string                 `json:"name"`
	Mission          string                 `json:"mission"`
	Roster           *[]botteam.RosterEntry `json:"roster"`
}

// cuKeelStep is one Keel configuration mutation. Before/After are audit-safe
// summaries (no credentials); Rollback is nil for inspect-only steps.
type cuKeelStep struct {
	Name     string
	Status   string
	Changed  bool
	Before   map[string]any
	After    map[string]any
	Apply    func(context.Context) error
	Rollback func(context.Context) (string, error)
}

// cuDeskWrite is one Desk profile this run may have changed. Before nil means
// the profile did not exist. AfterVersion 0 with Uncertain set means the PUT
// outcome is unknown and compensation must compare content before acting.
type cuDeskWrite struct {
	ID               string
	Before           *deskcu.Profile
	Desired          deskcu.Profile
	Key              string
	ExpectedRevision int64
	AfterVersion     int64
	AfterRevision    int64
	Uncertain        bool
	// MaybeApplied is true when the error cannot prove the write did not land
	// (in flight, lost receipt, delivery uncertain, transport/5xx). Compensation
	// must not report "not_applied" for such an entry when content differs.
	MaybeApplied bool
}

type cuDesiredProfile struct {
	ID      string
	Profile deskcu.Profile
}

type cuConfigureRun struct {
	backend   *ownerToolBackend
	ctx       context.Context
	tenantID  uuid.UUID
	principal access.Principal
	runID     string
	model     botteam.ModelRef
	views     []modelcfg.ModelView
	viewsSet  bool
	client    deskcu.Client

	document deskcu.Document
	desired  []cuDesiredProfile

	keel       []*cuKeelStep
	desk       []*cuDeskWrite
	auditCount int
	speech     map[string]any
}

// configureCU is the owner.configure_cu action. Permission is checked before
// the request body is decoded; the text-model baseline is checked before Desk or
// Keel is touched.
func (b *ownerToolBackend) configureCU(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	if result, allowed := b.authorizeTenantWithContext(ctx, principal, access.KeyCUConfigure,
		map[string]any{"permission": access.KeyCUConfigure}); !allowed {
		return result, nil
	}
	var input ownerConfigureCUInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	input.RunID = strings.TrimSpace(input.RunID)
	if input.ExpectedRevision != nil && *input.ExpectedRevision < 0 {
		return ownerRefusal(toolsurface.CodeInvalidArguments,
			"expectedRevision must not be negative", map[string]any{"expectedRevision": *input.ExpectedRevision})
	}
	if principal.BotID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments,
			"configure_cu must run as a Bot session: the Owner Bot is the CU configuration baseline", nil)
	}
	if principal.BotID != ownerBotID {
		return ownerRefusal(toolsurface.CodePermissionDenied,
			fmt.Sprintf("configure_cu is reserved for the Owner Bot (%q); caller %q is not the CU configuration baseline",
				ownerBotID, principal.BotID),
			map[string]any{"permission": access.KeyCUConfigure, "reason": "owner_bot_reserved"})
	}
	record, err := b.store.GetBot(ctx, tenantID, principal.BotID)
	if err != nil {
		return ownerStoreResultExtra("read caller bot", err, map[string]any{"botId": principal.BotID})
	}
	if record.Archived {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("bot %q is archived; an archived Bot cannot be the CU configuration baseline", principal.BotID),
			map[string]any{"botId": principal.BotID})
	}
	bot := botDomainOfRecord(record)
	extra := map[string]any{
		"botId": record.ID, "modelKind": string(bot.ModelKind), "permission": access.KeyCUConfigure,
	}
	if input.IdempotencyKey != "" {
		extra["idempotencyKey"] = input.IdempotencyKey
	}
	runID, err := cuRunID(input, tenantID)
	if err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, err.Error(), extra)
	}
	extra["runId"] = runID
	if input.ExpectedRevision != nil {
		extra["expectedRevision"] = *input.ExpectedRevision
	}
	if bot.ModelKind != botteam.ModelKindText {
		return ownerRefusal(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("CU configuration initialization requires a text model Bot, but %q has modelKind %q; set modelKind to %q and retry",
				record.ID, bot.ModelKind, botteam.ModelKindText), extra)
	}
	model := bot.DefaultModel
	extra["defaultModel"] = model
	if !model.Complete() {
		return ownerRefusal(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("CU configuration initialization requires a real text model, but %q has no complete default model", record.ID), extra)
	}
	if isPlaceholderModel(model) {
		extra["status"] = "real_text_model_required"
		return ownerRefusal(toolsurface.CodeNotImplemented,
			fmt.Sprintf("CU configuration initialization requires a real text model; %q still uses the zero-config fake/fake placeholder. Configure a text provider/model (provider family %q), let the Owner Bot reconcile, then retry. No Keel or Desk configuration was written.",
				record.ID, modelcfg.ProviderTypeLLM), extra)
	}
	views, available := b.modelViewSnapshot()
	if !available {
		extra["status"] = "model_catalog_unavailable"
		return ownerRefusal(toolsurface.CodeNotWired,
			"the live model catalog is not wired, so the CU text-model baseline cannot be verified; no configuration was written", extra)
	}
	view, found := findOwnerModelView(views, model)
	if !found {
		extra["status"] = "real_text_model_required"
		return ownerRefusal(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("CU configuration initialization requires an executable text model, but %s/%s does not exist in the tenant's model catalog", model.ProviderID, model.ModelID), extra)
	}
	family := strings.ToLower(strings.TrimSpace(view.ProviderType))
	if family == "" {
		family = modelcfg.ProviderTypeLLM
	}
	if family != modelcfg.ProviderTypeLLM {
		extra["status"] = "real_text_model_required"
		extra["providerType"] = family
		return ownerRefusal(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("CU configuration initialization requires a text model (provider family %q), but %s/%s is %q", modelcfg.ProviderTypeLLM, model.ProviderID, model.ModelID, family), extra)
	}
	if !view.Enabled || !view.Executable {
		extra["status"] = "real_text_model_required"
		extra["enabled"] = view.Enabled
		extra["executable"] = view.Executable
		return ownerRefusal(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("CU configuration initialization requires an enabled, executable text model; %s/%s is not usable (enabled=%t, executable=%t)",
				model.ProviderID, model.ModelID, view.Enabled, view.Executable), extra)
	}

	// Desk must be reachable and paired before any Keel write: a later failure
	// must not be able to claim a half-initialized success.
	client, err := b.configureCUDeskClient(ctx)
	if err != nil {
		return cuDeskFailure(extra, runID, cuDeskStatus(err), err, nil, nil), nil
	}
	if err := client.Health(ctx); err != nil {
		return cuDeskFailure(extra, runID, cuDeskStatus(err), err, nil, nil), nil
	}
	document, err := client.Profiles(ctx)
	if err != nil {
		return cuDeskFailure(extra, runID, cuDeskStatus(err), err, nil, nil), nil
	}
	if input.ExpectedRevision != nil && *input.ExpectedRevision > 0 && document.Revision != *input.ExpectedRevision {
		extra["status"] = "desk_revision_conflict"
		extra["expectedRevision"] = *input.ExpectedRevision
		extra["actualRevision"] = document.Revision
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("Desk profiles revision moved from %d to %d; re-read the document and retry configure_cu with the current revision or omit expectedRevision",
				*input.ExpectedRevision, document.Revision), extra)
	}
	run := &cuConfigureRun{
		backend: b, ctx: ctx, tenantID: tenantID, principal: principal,
		runID: runID, model: model, views: views, viewsSet: available, client: client, document: document,
	}
	if err := run.loadDesiredProfiles(input.DeskProfiles); err != nil {
		if deskStatus := cuDeskStatus(err); deskStatus != "desk_error" {
			return cuDeskFailure(extra, runID, deskStatus, err, nil, nil), nil
		}
		return ownerRefusal(toolsurface.CodeInvalidArguments, err.Error(), extra)
	}
	if err := run.planAndApplyKeel(input); err != nil {
		rollback := run.rollbackKeel()
		var stepErr *cuStepError
		if errors.As(err, &stepErr) {
			document := cuMergeExtra(extra, stepErr.Extra)
			document["status"] = "keel_preflight_refused"
			document["runId"] = runID
			document["changed"] = false
			if rollback != nil {
				document["keelRollback"] = rollback
			}
			return ownerRefusal(stepErr.Code, stepErr.Message, document)
		}
		status := "keel_configuration_failed"
		if deskStatus := cuDeskStatus(err); deskStatus != "desk_error" {
			status = deskStatus
		}
		return cuDeskFailure(extra, runID, status, err, nil, rollback), nil
	}
	if err := run.ensureDeskProfiles(); err != nil {
		compensation := run.compensateDesk()
		rollback := run.rollbackKeel()
		return cuDeskFailure(extra, runID, cuDeskStatus(err), err, compensation, rollback), nil
	}
	return run.success()
}

// configureCUDeskClient uses the injected test seam when present, else the
// production discovery (DESK_CU_ENDPOINT/endpoint.json + DESK_CU_TOKEN).
func (b *ownerToolBackend) configureCUDeskClient(ctx context.Context) (deskcu.Client, error) {
	if b == nil {
		return nil, deskcu.ErrUnavailable
	}
	b.mu.RLock()
	factory := b.deskFactory
	b.mu.RUnlock()
	if factory != nil {
		return factory(ctx)
	}
	return deskcu.NewFromEnvironment()
}

// cuRunID resolves the stable run identity. A caller-supplied runId wins; the
// idempotencyKey is the next fallback; otherwise the identity is deterministic
// per tenant + Owner Bot, so a retry without arguments is still the same run.
func cuRunID(input ownerConfigureCUInput, tenantID uuid.UUID) (string, error) {
	runID := input.RunID
	if runID == "" {
		runID = input.IdempotencyKey
	}
	if runID == "" {
		sum := uuid.NewSHA1(uuid.NameSpaceOID, []byte("configure_cu/"+tenantID.String()+"/"+ownerBotID))
		runID = "cu-" + strings.ReplaceAll(sum.String(), "-", "")[:16]
	}
	if len(runID) > 24 {
		return "", fmt.Errorf("runId must be at most 24 characters so the Desk idempotency key stays within the 128-character contract limit")
	}
	for _, r := range runID {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') &&
			r != '-' && r != '_' && r != '.' {
			return "", fmt.Errorf("runId may contain only letters, digits, '.', '-' and '_'")
		}
	}
	return runID, nil
}

// cuDeskStatus classifies a Desk error without collapsing distinct contract
// codes (revision conflict vs idempotency in-flight/conflict vs uncertain).
func cuDeskStatus(err error) string {
	switch {
	case deskcu.IsAuthMissing(err):
		return "desk_auth_missing"
	case deskcu.IsPermissionDenied(err):
		return "desk_permission_denied"
	case deskcu.IsRevisionConflict(err):
		return "desk_revision_conflict"
	case deskcu.IsIdempotencyInProgress(err):
		return "desk_idempotency_in_progress"
	case deskcu.IsIdempotencyConflict(err):
		return "desk_idempotency_conflict"
	case deskcu.IsOutcomeUncertain(err):
		return "desk_outcome_uncertain"
	case deskcu.IsUnavailable(err):
		return "desk_unavailable"
	default:
		var apiErr *deskcu.APIError
		if errors.As(err, &apiErr) && apiErr.Code == "profile_mismatch" {
			return "desk_profile_mismatch"
		}
		return "desk_error"
	}
}

func cuMergeExtra(base, extra map[string]any) map[string]any {
	document := make(map[string]any, len(base)+len(extra)+4)
	for key, value := range base {
		document[key] = value
	}
	for key, value := range extra {
		document[key] = value
	}
	return document
}

// cuDeskFailure renders the readable failure envelope. It never echoes a token:
// Desk APIError text contains a contract code and message only. changed is false
// only when every Desk and Keel change was restored or verified absent; an
// incomplete compensation reports changed:true plus the residual entries.
func cuDeskFailure(extra map[string]any, runID, status string, cause error, compensation, rollback []map[string]any) agentcore.AgentToolResult {
	document := make(map[string]any, len(extra)+10)
	for key, value := range extra {
		document[key] = value
	}
	// A Desk scope refusal is not a missing Keel cu.configure grant; keeping the
	// Keel permission key here would make the feedback point at the wrong repair.
	if strings.HasPrefix(status, "desk_") {
		delete(document, "permission")
	}
	document["status"] = status
	document["runId"] = runID
	if compensation != nil {
		document["compensation"] = compensation
	}
	if rollback != nil {
		document["keelRollback"] = rollback
	}
	residual := cuResidualEntries(compensation, rollback)
	incomplete := len(residual) > 0
	document["compensationIncomplete"] = incomplete
	document["changed"] = incomplete
	if incomplete {
		document["residual"] = residual
	}
	var apiErr *deskcu.APIError
	if errors.As(cause, &apiErr) {
		if apiErr.Code != "" {
			document["errorCode"] = apiErr.Code
		}
		if apiErr.Status != 0 {
			document["errorStatus"] = apiErr.Status
		}
		if apiErr.RetryAfter > 0 {
			document["retryAfterMs"] = apiErr.RetryAfter.Milliseconds()
		}
	}
	code := toolsurface.CodeBackendFailed
	message := "CU configuration initialization failed"
	switch {
	case status == "desk_auth_missing":
		message = "Desk CU is not paired for Keel, so no token is available. Complete the local Desk pairing (POST /cu/v1/pair/claim with a user-issued one-time code) and retry."
	case status == "desk_permission_denied":
		code = toolsurface.CodePermissionDenied
		message = "the Desk CU token lacks the profile read/write scope required to initialize App Profiles; issue/rotate a Keel pairing token with cu.profile.read and cu.profile.write, then retry."
	case status == "desk_revision_conflict":
		code = toolsurface.CodeConflict
		message = "Desk profiles changed concurrently while configure_cu was writing; the run compensated and did not overwrite the concurrent edit. Re-read GET /cu/v1/profiles and retry."
	case status == "desk_idempotency_in_progress":
		code = toolsurface.CodeConflict
		message = "Desk reports the same idempotency key is still in flight; this run did not resend it. Wait for the Retry-After window and re-read GET /cu/v1/profiles before retrying."
	case status == "desk_idempotency_conflict":
		code = toolsurface.CodeConflict
		message = "Desk refused the idempotency key because it was already used with a different request body. Re-read the current profile revision and retry with a newly computed key."
	case status == "desk_outcome_uncertain":
		message = "Desk could not confirm whether the profile write was delivered. Treat the entry as uncertain; re-read GET /cu/v1/profiles before retrying, and do not resend blindly."
	case status == "desk_profile_mismatch":
		code = toolsurface.CodeInvalidArguments
		message = "Desk refused the profile because its id/match does not match the write target. Re-read GET /cu/v1/profiles and correct the profile body before retrying."
	case status == "desk_unavailable":
		message = "the local Desk CU service is not reachable at its loopback endpoint. Start Desk (desk-cu serve) or fix DESK_CU_ENDPOINT/endpoint.json, then retry."
	case status == "keel_configuration_failed":
		message = "the Keel side of CU configuration initialization failed; this run's Keel writes were rolled back where possible. Fix the named Keel configuration and retry."
	}
	if !incomplete {
		message += " The run did not report success; all confirmed changes were rolled back."
	} else {
		message += " Compensation is INCOMPLETE: residual Desk/Keel entries are listed in the result and may still be in effect. Re-read GET /cu/v1/profiles and verify before retrying."
	}
	if cause != nil {
		message = message + " (" + cause.Error() + ")"
	}
	result, _ := ownerRefusal(code, message, document)
	return result
}

// cuResidualEntries returns the compensation/rollback outcomes that could not
// be confirmed restored. Drift is not residual: a concurrent edit replaced our
// value. A failed/pending restore is.
func cuResidualEntries(compensation, rollback []map[string]any) []map[string]any {
	out := make([]map[string]any, 0)
	for _, entry := range compensation {
		if entry == nil {
			continue
		}
		if outcome, _ := entry["outcome"].(string); outcome == "failed" || outcome == "pending" {
			out = append(out, entry)
		}
	}
	for _, entry := range rollback {
		if entry == nil {
			continue
		}
		if outcome, _ := entry["outcome"].(string); outcome == "failed" || outcome == "pending" {
			out = append(out, entry)
		}
	}
	return out
}

// --- Keel steps -----------------------------------------------------------

func (r *cuConfigureRun) inspectSpeech() map[string]any {
	status := map[string]any{"status": "unconfigured", "tts": []any{}, "stt": []any{}, "tools": []string{}}
	tts := make([]map[string]any, 0)
	stt := make([]map[string]any, 0)
	for _, view := range r.views {
		family := strings.ToLower(strings.TrimSpace(view.ProviderType))
		if family == "" {
			family = modelcfg.ProviderTypeLLM
		}
		if !view.Enabled || !view.Executable {
			continue
		}
		entry := map[string]any{"providerId": view.ProviderID, "modelId": view.ModelID}
		switch family {
		case modelcfg.ProviderTypeTTS:
			tts = append(tts, entry)
		case modelcfg.ProviderTypeSTT:
			stt = append(stt, entry)
		}
	}
	tools := []string{}
	if served, ok := r.backend.servedTools(); ok {
		for _, name := range served {
			if name == "speech_tts" || name == "speech_stt" {
				tools = append(tools, name)
			}
		}
	}
	sort.Strings(tools)
	hasTTS := cuHas(tools, "speech_tts")
	hasSTT := cuHas(tools, "speech_stt")
	status["tts"] = tts
	status["stt"] = stt
	status["tools"] = tools
	// Model views do not declare local vs remote, so this surface must not claim
	// local readiness. The label is intentionally unverified.
	status["local"] = "unverified"
	switch {
	case !r.speechSourceAvailable():
		status["status"] = "model_catalog_unavailable"
	case len(tts) > 0 && len(stt) > 0 && hasTTS && hasSTT:
		status["status"] = "configured_unverified"
	case len(tts) > 0 || len(stt) > 0 || hasTTS || hasSTT:
		status["status"] = "partial"
	}
	if status["status"] != "configured_unverified" {
		status["note"] = "text captain remains available; configure an existing tts/stt model view and the speech tools for local voice (voice-io task 5.1)"
	} else {
		status["note"] = "tts/stt model views and speech tools are present, but the model views do not prove a local backend; local ASR/TTS readiness is unverified until the voice-io backend lands"
	}
	return status
}

func (r *cuConfigureRun) speechSourceAvailable() bool {
	return r.viewsSet
}

// --- Desk profiles --------------------------------------------------------

func (r *cuConfigureRun) loadDesiredProfiles(requested *[]string) error {
	ids := []string{"default"}
	if requested != nil {
		ids = nil
		for _, raw := range *requested {
			id := strings.TrimSpace(raw)
			if id == "" {
				return fmt.Errorf("deskProfiles must not contain an empty id")
			}
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			return fmt.Errorf("deskProfiles must contain at least one profile id; omit it to ensure the default profile")
		}
	}
	seen := make(map[string]bool, len(ids))
	examples := []deskcu.Example(nil)
	examplesLoaded := false
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if id != "default" {
			if cuReservedProfileIDs[id] || !cuProfileIDPattern.MatchString(id) {
				return fmt.Errorf("deskProfiles id %q is not a valid app profile id", id)
			}
			if !examplesLoaded {
				fetched, err := r.client.Examples(r.ctx)
				if err != nil {
					return fmt.Errorf("read Desk profile examples: %w", err)
				}
				examples = fetched
				examplesLoaded = true
			}
			if example, ok := findExample(examples, id); ok {
				draft := stripProfileStamp(example.Profile)
				draft.ID = id
				r.desired = append(r.desired, cuDesiredProfile{ID: id, Profile: draft})
				continue
			}
			if existing, ok := r.document.Profile(id); ok {
				draft := stripProfileStamp(existing)
				draft.ID = id
				r.desired = append(r.desired, cuDesiredProfile{ID: id, Profile: draft})
				continue
			}
			available := make([]string, 0, len(examples))
			for _, example := range examples {
				available = append(available, example.ID)
			}
			return fmt.Errorf("deskProfiles id %q is neither a stored profile nor a built-in example (available examples: %s)",
				id, strings.Join(available, ", "))
		}
		desired := deskcu.Profile{
			Observe: []string{"pixel"},
			Act:     []string{"desk_input", "desk_macro"},
		}
		if existing, ok := r.document.Profile("default"); ok {
			// Keep operator constraints/fallback; the contract fixes only the
			// default observe/act chains.
			retained := stripProfileStamp(existing)
			retained.Observe = desired.Observe
			retained.Act = desired.Act
			desired = retained
		}
		r.desired = append(r.desired, cuDesiredProfile{ID: "default", Profile: desired})
	}
	return nil
}

func findExample(examples []deskcu.Example, id string) (deskcu.Example, bool) {
	for _, example := range examples {
		if example.ID == id {
			return example, true
		}
	}
	return deskcu.Example{}, false
}

func stripProfileStamp(profile deskcu.Profile) deskcu.Profile {
	profile.Version = 0
	profile.UpdatedAt = 0
	profile.UpdatedBy = ""
	return profile
}

func (r *cuConfigureRun) ensureDeskProfiles() error {
	for _, desired := range r.desired {
		if err := r.ensureDeskProfile(desired); err != nil {
			return err
		}
	}
	return nil
}

func (r *cuConfigureRun) ensureDeskProfile(desired cuDesiredProfile) error {
	for attempt := 0; ; attempt++ {
		existing, found := r.document.Profile(desired.ID)
		if found && deskcu.SemanticEqual(existing, desired.Profile) {
			return nil
		}
		expected := r.document.Revision
		key := cuProfileKey(r.runID, desired.ID, expected, attempt)
		request := deskcu.PutProfileRequest{
			ExpectedRevision: expected,
			UpdatedBy:        cuDeskUpdatedBy,
			Note:             "configure_cu:" + r.runID,
			Mode:             "ensure",
			IdempotencyKey:   key,
			Profile:          desired.Profile,
		}
		tentative := &cuDeskWrite{
			ID: desired.ID, Desired: desired.Profile, Key: key, ExpectedRevision: expected,
		}
		if found {
			draft := stripProfileStamp(existing)
			tentative.Before = &draft
		}
		r.desk = append(r.desk, tentative)
		result, err := r.client.PutProfile(r.ctx, desired.ID, request)
		if err != nil {
			if deskcu.IsRevisionConflict(err) {
				// No terminal write happened (the contract does not cache a
				// conflict). Re-read, recapture the before snapshot and retry with
				// a new revision-bearing key.
				r.desk = r.desk[:len(r.desk)-1]
				if attempt >= cuMaxRevisionRetries {
					return err
				}
				document, readErr := r.client.Profiles(r.ctx)
				if readErr != nil {
					return readErr
				}
				r.document = document
				continue
			}
			if deskcu.IsIdempotencyInProgress(err) || deskcu.IsOutcomeUncertain(err) || deskcu.IsUnavailable(err) {
				// The write may still land (in flight / lost receipt / transport).
				// Keep the tentative entry so compensation inspects the stored
				// content instead of declaring it was never applied.
				tentative.Uncertain = true
				tentative.MaybeApplied = true
				return err
			}
			// A definitive refusal did not write, but it still deserves the same
			// before/after/actor audit shape as a successful attempt.
			r.auditDeskRefusal(tentative, err)
			r.desk = r.desk[:len(r.desk)-1]
			return err
		}
		if !result.Changed {
			r.desk = r.desk[:len(r.desk)-1]
			r.document.Revision = result.Revision
			r.setDocumentProfile(desired.ID, result.Profile)
			return nil
		}
		tentative.AfterVersion = result.Profile.Version
		tentative.AfterRevision = result.Revision
		r.document.Revision = result.Revision
		r.setDocumentProfile(desired.ID, result.Profile)
		r.auditDeskWrite(tentative, "written")
		return nil
	}
}

func (r *cuConfigureRun) setDocumentProfile(id string, profile deskcu.Profile) {
	if id == "default" {
		profile.ID = ""
		r.document.Default = profile
		return
	}
	profile.ID = id
	for index := range r.document.Apps {
		if r.document.Apps[index].ID == id {
			r.document.Apps[index] = profile
			return
		}
	}
	r.document.Apps = append(r.document.Apps, profile)
	sort.SliceStable(r.document.Apps, func(i, j int) bool { return r.document.Apps[i].ID < r.document.Apps[j].ID })
}

func cuProfileKey(runID, id string, revision int64, attempt int) string {
	return fmt.Sprintf("configure_cu:%s:%s:%d:r%d", runID, id, revision, attempt)
}

func cuCompensationKey(runID, id string, revision int64, suffix string) string {
	return fmt.Sprintf("configure_cu:%s:%s:%d:%s", runID, id, revision, suffix)
}

// compensateDesk restores this run's Desk changes in reverse order. Every
// iteration re-reads the document (contract section 12.1): a concurrent edit
// drifts and is never overwritten, a deleted entry is skipped, and an uncertain
// PUT is only restored when its desired content is what is now stored.
func (r *cuConfigureRun) compensateDesk() []map[string]any {
	outcomes := make([]map[string]any, 0, len(r.desk))
	for index := len(r.desk) - 1; index >= 0; index-- {
		write := r.desk[index]
		outcome := r.compensateDeskWrite(write)
		outcomes = append(outcomes, outcome)
		r.auditDeskCompensation(write, outcome)
	}
	return outcomes
}

func (r *cuConfigureRun) compensateDeskWrite(write *cuDeskWrite) map[string]any {
	outcome := map[string]any{"profileId": write.ID, "outcome": "pending"}
	for attempt := 0; ; attempt++ {
		document, err := r.client.Profiles(r.ctx)
		if err != nil {
			outcome["error"] = "re-read profiles: " + err.Error()
			outcome["note"] = "compensation could not read Desk; the entry may remain"
			cuCopyRetryAfter(outcome, err)
			return outcome
		}
		current, found := document.Profile(write.ID)
		if !found {
			if write.AfterVersion == 0 && write.Uncertain {
				outcome["note"] = "entry is absent but an in-flight/lost-receipt write may still land; verify before retrying"
				return outcome
			}
			outcome["outcome"] = "deleted"
			outcome["note"] = "entry was concurrently deleted; restore skipped"
			return outcome
		}
		if write.AfterVersion != 0 && current.Version != write.AfterVersion {
			outcome["outcome"] = "drift"
			outcome["note"] = "entry changed concurrently; not overwritten"
			outcome["actualVersion"] = current.Version
			return outcome
		}
		if write.AfterVersion == 0 && !deskcu.SemanticEqual(current, write.Desired) {
			if write.MaybeApplied {
				outcome["note"] = "the write outcome is uncertain and the stored content differs; it may still land"
				return outcome
			}
			outcome["outcome"] = "not_applied"
			outcome["note"] = "the uncertain write did not land; nothing to restore"
			return outcome
		}
		if write.Before == nil {
			key := cuCompensationKey(r.runID, write.ID, document.Revision, "cd")
			_, err := r.client.DeleteProfile(r.ctx, write.ID, deskcu.DeleteProfileRequest{
				ExpectedRevision: document.Revision,
				UpdatedBy:        cuDeskUpdatedBy,
				Note:             "configure_cu compensation: delete created profile",
				IdempotencyKey:   key,
			})
			if err != nil {
				if deskcu.IsRevisionConflict(err) && attempt < cuMaxRevisionRetries {
					continue
				}
				outcome["error"] = err.Error()
				outcome["note"] = "compensation delete did not complete; the created profile may remain"
				cuCopyRetryAfter(outcome, err)
				return outcome
			}
			outcome["outcome"] = "deleted"
			outcome["revision"] = document.Revision + 1
			return outcome
		}
		key := cuCompensationKey(r.runID, write.ID, document.Revision, "cp")
		result, err := r.client.PutProfile(r.ctx, write.ID, deskcu.PutProfileRequest{
			ExpectedRevision: document.Revision,
			UpdatedBy:        cuDeskUpdatedBy,
			Note:             "configure_cu compensation: restore previous content as a new revision",
			Mode:             "apply",
			IdempotencyKey:   key,
			Profile:          *write.Before,
		})
		if err != nil {
			if deskcu.IsRevisionConflict(err) && attempt < cuMaxRevisionRetries {
				continue
			}
			outcome["error"] = err.Error()
			outcome["note"] = "compensation restore did not complete; the run's content may remain"
			cuCopyRetryAfter(outcome, err)
			return outcome
		}
		outcome["outcome"] = "restored"
		outcome["revision"] = result.Revision
		outcome["version"] = result.Profile.Version
		return outcome
	}
}

// cuCopyRetryAfter carries a Desk Retry-After hint into a compensation outcome.
func cuCopyRetryAfter(outcome map[string]any, err error) {
	var apiErr *deskcu.APIError
	if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
		outcome["retryAfterMs"] = apiErr.RetryAfter.Milliseconds()
	}
}

// --- Keel rollback --------------------------------------------------------

func (r *cuConfigureRun) rollbackKeel() []map[string]any {
	outcomes := make([]map[string]any, 0, len(r.keel))
	for index := len(r.keel) - 1; index >= 0; index-- {
		step := r.keel[index]
		if step.Rollback == nil {
			continue
		}
		outcome, err := step.Rollback(r.ctx)
		entry := map[string]any{"step": step.Name, "outcome": outcome}
		if err != nil {
			entry["outcome"] = "failed"
			entry["error"] = err.Error()
		}
		outcomes = append(outcomes, entry)
		result := store.AuthResultOK
		if outcome == "failed" {
			result = store.AuthResultRefused
		}
		r.recordAudit(step.Name, outcome, result, map[string]any{
			"before": step.Before, "after": step.After, "rollback": entry,
		})
	}
	return outcomes
}

// --- audit ----------------------------------------------------------------

func (r *cuConfigureRun) auditStep(step *cuKeelStep) {
	result := store.AuthResultOK
	if step.Status == "drift" || step.Status == "failed" {
		result = store.AuthResultRefused
	}
	r.recordAudit(step.Name, step.Status, result, map[string]any{
		"before": step.Before, "after": step.After, "changed": step.Changed,
	})
}

func (r *cuConfigureRun) auditDeskWrite(write *cuDeskWrite, outcome string) {
	before := any(nil)
	if write.Before != nil {
		before = profileAuditView(*write.Before)
	}
	r.recordAudit("desk.profile."+write.ID, outcome, store.AuthResultOK, map[string]any{
		"profile_id":      write.ID,
		"before":          before,
		"after":           profileAuditView(write.Desired),
		"version":         write.AfterVersion,
		"revision":        write.AfterRevision,
		"idempotency_key": write.Key,
	})
}

func (r *cuConfigureRun) auditDeskCompensation(write *cuDeskWrite, outcome map[string]any) {
	result := store.AuthResultRefused
	switch outcome["outcome"] {
	case "restored", "deleted", "not_applied":
		result = store.AuthResultOK
	}
	r.recordAudit("desk.profile."+write.ID+".compensation", fmt.Sprint(outcome["outcome"]), result, map[string]any{
		"profile_id": write.ID, "outcome": outcome, "idempotency_key": write.Key,
	})
}

// auditDeskRefusal records a deterministic Desk refusal (auth/scope/profile
// validation) with the same before/after/actor shape as a write. The entry was
// not applied, but the attempt is part of the configuration audit trail.
func (r *cuConfigureRun) auditDeskRefusal(write *cuDeskWrite, cause error) {
	before := any(nil)
	if write.Before != nil {
		before = profileAuditView(*write.Before)
	}
	detail := map[string]any{
		"profile_id": write.ID, "before": before, "after": profileAuditView(write.Desired),
		"idempotency_key": write.Key, "error": cause.Error(),
	}
	var apiErr *deskcu.APIError
	if errors.As(cause, &apiErr) {
		detail["error_code"] = apiErr.Code
		detail["error_status"] = apiErr.Status
		if apiErr.RetryAfter > 0 {
			detail["retryAfterMs"] = apiErr.RetryAfter.Milliseconds()
		}
	}
	r.recordAudit("desk.profile."+write.ID, "refused", store.AuthResultRefused, detail)
}

func (r *cuConfigureRun) recordAudit(step, outcome, result string, detail map[string]any) {
	if detail == nil {
		detail = map[string]any{}
	}
	detail["source"] = "owner.configure_cu"
	detail["run_id"] = r.runID
	detail["step"] = step
	detail["outcome"] = outcome
	detail["actor_bot"] = r.principal.BotID
	detail["actor_account"] = r.principal.AccountID.String()
	if _, err := r.backend.store.RecordAuthEvent(r.ctx, store.AuthEvent{
		TenantID:  r.tenantID,
		AccountID: cuUUIDPtr(r.principal.AccountID), ActorAccountID: cuUUIDPtr(r.principal.AccountID),
		Kind: store.AuthEventConfigurationChanged, Result: result, Detail: detail,
	}); err != nil {
		r.backend.log.Warn("configure_cu: audit write failed", "step", step, "err", err)
		return
	}
	r.auditCount++
}

// --- result ---------------------------------------------------------------

func (r *cuConfigureRun) success() (agentcore.AgentToolResult, error) {
	changed := make([]string, 0)
	keel := make([]map[string]any, 0, len(r.keel))
	for _, step := range r.keel {
		keel = append(keel, map[string]any{
			"step": step.Name, "status": step.Status, "changed": step.Changed,
			"before": step.Before, "after": step.After,
		})
		if step.Changed {
			changed = append(changed, step.Name+"."+step.Status)
		}
	}
	desk := make([]map[string]any, 0, len(r.desk))
	for _, write := range r.desk {
		desk = append(desk, map[string]any{
			"profileId": write.ID, "changed": true,
			"revision": write.AfterRevision, "version": write.AfterVersion,
			"idempotencyKey": write.Key,
		})
		changed = append(changed, "desk.profile."+write.ID)
	}
	team := r.teamCapability()
	document := map[string]any{
		"runId":   r.runID,
		"changed": changed,
		"keel":    keel,
		"desk": map[string]any{
			"revision": r.document.Revision,
			"profiles": desk,
		},
		"speech": r.speech,
		"team":   team,
		"audit":  r.auditCount,
	}
	if r.auditCount == 0 {
		r.recordAudit("configure_cu", "unchanged", store.AuthResultOK, map[string]any{"changed": false})
		document["audit"] = r.auditCount
	}
	hint := fmt.Sprintf("CU workspace initialization finished (run %s); changed: %d item(s).", r.runID, len(changed))
	if capable, _ := team["cuCapable"].(bool); !capable {
		hint += " This team has no CU-capable captain or member: the seeded Owner Bot excludes CU execution tools, so configure_cu initialized configuration only and cannot execute screen/input actions. Seat a CU-capable Captain/member before expecting computer-use execution."
	}
	if speechStatus, _ := r.speech["status"].(string); speechStatus == "configured_unverified" {
		hint += " Local ASR/TTS readiness is unverified: the model views do not prove a local backend."
	}
	return ownerJSONResult(document, ownerSuccessFeedback(
		hint,
		changed,
		map[string]any{
			"runId": r.runID, "changed": changed, "deskRevision": r.document.Revision,
			"speech": r.speech, "team": team, "audit": r.auditCount,
		}))
}

// teamCapability reports whether the ensured default team has any seat (active
// captain or member) whose Harness carries a CU execution tool. A plain
// configure_cu on the seeded Owner Bot is configuration-only: the Owner Bot
// excludes CU tools, so its captain seat cannot execute computer-use.
func (r *cuConfigureRun) teamCapability() map[string]any {
	view := map[string]any{
		"cuCapable": false,
		"note":      "the default team seats the seeded Owner Bot as captain; the Owner Bot excludes CU execution tools, so this team cannot execute computer-use until a CU-capable captain or member is seated",
	}
	var teamID string
	for _, step := range r.keel {
		if step.Name != "keel.team" {
			continue
		}
		if id, ok := step.After["teamBotId"].(string); ok {
			teamID = id
		}
	}
	if teamID == "" {
		if inputTeam, ok := r.teamBotID(); ok {
			teamID = inputTeam
		}
	}
	if teamID == "" {
		view["available"] = false
		return view
	}
	team, err := r.backend.store.GetTeamBot(r.ctx, r.tenantID, teamID)
	if err != nil {
		view["available"] = false
		view["teamBotId"] = teamID
		return view
	}
	var roster []botteam.RosterEntry
	_ = json.Unmarshal(team.Roster, &roster)
	seats := make([]string, 0, len(roster))
	captain := ""
	cuSeats := make([]string, 0)
	for _, seat := range roster {
		if captain == "" && seat.Role == botteam.RosterRoleCaptain {
			captain = seat.BotID
		}
		seats = append(seats, seat.BotID)
	}
	for _, seatID := range seats {
		bot, err := r.backend.store.GetBot(r.ctx, r.tenantID, seatID)
		if err != nil {
			continue
		}
		for _, tool := range botHarness(bot).Tools {
			if isOwnerBotCUTool(tool) {
				cuSeats = append(cuSeats, seatID)
				break
			}
		}
	}
	view["available"] = true
	view["teamBotId"] = teamID
	view["captainId"] = captain
	view["members"] = seats
	view["cuCapable"] = len(cuSeats) > 0
	view["cuSeats"] = cuSeats
	if len(cuSeats) > 0 {
		view["note"] = "at least one team seat declares a CU execution tool"
	}
	return view
}

func (r *cuConfigureRun) teamBotID() (string, bool) {
	for _, step := range r.keel {
		if step.Name == "keel.team" {
			if id, ok := step.After["teamBotId"].(string); ok && id != "" {
				return id, true
			}
		}
	}
	return "", false
}

// --- small helpers --------------------------------------------------------

func decodeModelRef(raw json.RawMessage) botteam.ModelRef {
	var model botteam.ModelRef
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &model)
	}
	return model
}

func cuUUIDPtr(id uuid.UUID) *uuid.UUID { return &id }

func cuHas(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func profileAuditView(profile deskcu.Profile) map[string]any {
	view := map[string]any{
		"id": profile.ID, "observe": profile.Observe, "act": profile.Act,
	}
	if len(bytes.TrimSpace(profile.Match)) > 0 {
		view["match"] = json.RawMessage(profile.Match)
	}
	if len(bytes.TrimSpace(profile.Constraints)) > 0 {
		view["constraints"] = json.RawMessage(profile.Constraints)
	}
	if len(bytes.TrimSpace(profile.Fallback)) > 0 {
		view["fallback"] = json.RawMessage(profile.Fallback)
	}
	return view
}

// formatOwnerRefusal surfaces a nested owner-tool refusal as an error so the
// configure_cu caller can compensate and render the same actionable message.
func formatOwnerRefusal(result agentcore.AgentToolResult) error {
	if document, ok := result.StructuredContent.(map[string]any); ok {
		if nested, ok := document["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
				return errors.New(message)
			}
		}
	}
	return errors.New("preflight refused the team roster")
}
