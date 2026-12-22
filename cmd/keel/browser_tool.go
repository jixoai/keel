package main

// Model-facing `browser` tool backend (change keel-model-browser-tool S2.5).
//
// The backend is the product-layer adapter between the harness-owned `browser`
// aggregate tool and the shared BrowserPort host executor:
//
//   - identity (tenant, Bot, account, session, tool-call id) comes only from
//     the trusted run scope and session principal, never from model arguments;
//   - the default account/profile binding is resolved through the host
//     browserPortRuntime's BrowserBindingResolver;
//   - requestId is host-derived (tool call id when valid, else
//     browser-req-<32 hex>) and never model-supplied;
//   - the closed per-action argument matrix is enforced before dispatch;
//   - the model projection is a strict fixed tuple that never echoes refs or
//     identity fields;
//   - every absence (runtime, audit, journal, adapter) fails closed with a
//     typed refusal and never fabricates success.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/toolsurface"
)

// browserPrincipalResolver is the narrow principal seam the backend needs. The
// production bridge (*accesswire.Bridge) satisfies it; tests substitute a fake.
type browserPrincipalResolver interface {
	SessionPrincipal(ctx context.Context, tenantID, sessionID uuid.UUID) (access.Principal, error)
}

// browserRuntimeProvider resolves the host BrowserPort runtime lazily. The
// ExtraTools slice is assembled before newPluginSurface builds browserPortHost, so
// the backend holds a provider (reading the live runtime holder) and never a
// runtime snapshot.
type browserRuntimeProvider interface {
	browserPortRuntime() *browserPortRuntime
}

type browserRuntimeProviderFunc func() *browserPortRuntime

func (f browserRuntimeProviderFunc) browserPortRuntime() *browserPortRuntime { return f() }

// browserRuntimeHolder is the process-lifetime indirection between the
// registered `browser` tool and the plugin surface runtime built later.
type browserRuntimeHolder struct {
	mu      sync.RWMutex
	runtime *browserPortRuntime
}

func (h *browserRuntimeHolder) browserPortRuntime() *browserPortRuntime {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.runtime
}

func (h *browserRuntimeHolder) set(runtime *browserPortRuntime) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.runtime = runtime
	h.mu.Unlock()
}

type browserToolBackend struct {
	runtime  browserRuntimeProvider
	access   browserPrincipalResolver
	log      *slog.Logger
	randRead func([]byte) (int, error)
}

var _ toolsurface.BrowserBackend = (*browserToolBackend)(nil)

func newBrowserToolBackend(runtime browserRuntimeProvider, access browserPrincipalResolver, log *slog.Logger) *browserToolBackend {
	if log == nil {
		log = slog.Default()
	}
	return &browserToolBackend{
		runtime:  runtime,
		access:   access,
		log:      log,
		randRead: rand.Read,
	}
}

func (b *browserToolBackend) Invoke(ctx context.Context, action string, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	if b == nil {
		return browserRefusal(toolsurface.CodeNotWired, "the browser tool backend is not configured", nil)
	}
	// 1. Closed action set. The harness actionTool already refuses out-of-set
	// actions; this check keeps a direct backend call fail-closed too.
	if !toolsurface.IsBrowserAction(action) {
		return browserRefusal(toolsurface.CodeUnknownAction,
			"unknown action "+action,
			map[string]any{"availableActions": toolsurface.BrowserActions()})
	}
	// 2. Closed argument matrix before anything else: identity/ref keys,
	// out-of-matrix fields, type errors, bounds and path-shaped fileRef values
	// are refused before a runtime, principal or adapter is touched.
	args, err := toolsurface.ParseBrowserArgs(action, raw)
	if err != nil {
		var argsErr *toolsurface.BrowserArgsError
		if errors.As(err, &argsErr) {
			extra := map[string]any{}
			if argsErr.Field != "" {
				extra["field"] = argsErr.Field
			}
			return browserRefusal(toolsurface.CodeInvalidArguments, argsErr.Message, extra)
		}
		return browserRefusal(toolsurface.CodeInvalidArguments, err.Error(), nil)
	}
	// 3. Runtime must be wired. Its executor always carries a mandatory audit
	// writer and the selected adapter; a nil runtime means the deployment has no
	// BrowserPort surface and the call fails closed as not_wired. A nil journal
	// refuses unknown_outcome inside the executor.
	if b.runtime == nil {
		return browserRefusal(toolsurface.CodeNotWired, "the browser port runtime is not wired in this deployment", nil)
	}
	runtime := b.runtime.browserPortRuntime()
	if runtime == nil || runtime.executor == nil {
		return browserRefusal(toolsurface.CodeNotWired, "the browser port runtime is not wired in this deployment", nil)
	}
	// 4. Trusted run scope and session principal.
	scope, ok := agentcore.ToolRunScopeFromContext(ctx)
	if !ok {
		return browserRefusal(toolsurface.CodeRunScopeMissing, "the browser tool needs the run's tenant and session scope", nil)
	}
	tenantID, err := uuid.Parse(strings.TrimSpace(scope.TenantID))
	if err != nil || tenantID == uuid.Nil {
		return browserRefusal(toolsurface.CodeRunScopeMissing, "the run scope has an invalid tenant id", nil)
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(scope.SessionID))
	if err != nil || sessionID == uuid.Nil {
		return browserRefusal(toolsurface.CodeRunScopeMissing, "the run scope has an invalid session id", nil)
	}
	if b.access == nil {
		return browserRefusal(toolsurface.CodePermissionDenied, "the session has no usable Bot/account identity", nil)
	}
	principal, err := b.access.SessionPrincipal(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, accesswire.ErrNoPrincipal) {
			return browserRefusal(toolsurface.CodePermissionDenied, "the session has no usable Bot/account identity", nil)
		}
		return browserRefusal(toolsurface.CodeBackendFailed, "resolve the session principal: "+err.Error(), nil)
	}
	if principal.AccountID == uuid.Nil {
		return browserRefusal(toolsurface.CodePermissionDenied, "the session has no usable Bot/account identity", nil)
	}
	// BrowserPort requires a Bot-owned invocation. A human-only session has no
	// browser profile binding, so it fails closed.
	if strings.TrimSpace(principal.BotID) == "" {
		return browserRefusal(toolsurface.CodePermissionDenied,
			"the browser tool needs a Bot-owned session principal; a human-only session has no browser profile binding", nil)
	}
	// 5. Host-derived tool call id and requestId. A valid provider call id is
	// reused; otherwise one browser-req-<32 hex> value is generated per call and
	// used as both the invocation toolCallId and requestId (audit + journal).
	requestID, callID, err := b.deriveRequestID(agentcore.ToolCallIDFromContext(ctx))
	if err != nil {
		return browserRefusal(toolsurface.CodeBackendFailed, "generate the browser request id: "+err.Error(), nil)
	}
	// 6. Trusted binding from the principal only.
	binding, err := runtime.ResolveBinding(ctx, browserport.BindingPrincipal{
		TenantID:  tenantID.String(),
		BotID:     principal.BotID,
		AccountID: principal.AccountID.String(),
		SessionID: sessionID.String(),
	})
	if err != nil {
		return browserRefusal(toolsurface.CodeBackendFailed, "resolve the browser binding: "+err.Error(), nil)
	}
	// 7. Build the trusted Invocation and Request. PluginID is empty for the
	// model path.
	invocation := browserport.Invocation{
		TenantID:   tenantID.String(),
		BotID:      principal.BotID,
		AccountID:  principal.AccountID.String(),
		SessionID:  sessionID.String(),
		ToolCallID: callID,
	}
	if failure := invocation.Validate(); failure != nil {
		return browserRefusal(toolsurface.CodeNotWired,
			"the trusted browser invocation is incomplete: "+failure.Message, nil)
	}
	// Model timeoutMs is bounded 1000..300000 ms and further clamped to the
	// host deadline (the request context's remaining time, else the 30 s
	// default). The same host deadline bounds the adapter call.
	deadline := browserHostDeadline(ctx)
	if args.TimeoutMs == 0 || args.TimeoutMs > int(deadline/time.Millisecond) {
		args.TimeoutMs = int(deadline / time.Millisecond)
	}
	request := browserport.Request{
		Invocation: invocation,
		AccountRef: binding.AccountRef,
		ProfileRef: binding.ProfileRef,
		Command:    browserport.Command(action),
		LeaseID:    args.LeaseID,
		Args:       browserportArgs(args),
	}
	// 8. Execute through the shared host pipeline.
	execCtx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	execution := runtime.ExecuteModel(execCtx, request, requestID)
	return b.projectResult(request, execution, args)
}

// browserHostDeadline is the host-side request deadline: the smaller of the
// context's remaining deadline and the wire-equivalent 30 s default.
func browserHostDeadline(ctx context.Context) time.Duration {
	deadline := browserport.DefaultWireDeadline
	if ctxDeadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(ctxDeadline); remaining < deadline {
			deadline = remaining
		}
	}
	if deadline <= 0 {
		deadline = time.Millisecond
	}
	return deadline
}

// deriveRequestID returns the host-derived requestId and the ToolCallID used
// for the invocation. The tool call id is reused when it is a valid journal
// token (non-empty, at most 128 bytes, no whitespace and no control characters
// 0x00–0x1f or 0x7f); otherwise a fresh browser-req-<32 lowercase hex> is
// generated and used for both.
func (b *browserToolBackend) deriveRequestID(toolCallID string) (requestID, callID string, err error) {
	if validBrowserCallToken(toolCallID) {
		return toolCallID, toolCallID, nil
	}
	var raw [16]byte
	read := b.randRead
	if read == nil {
		read = rand.Read
	}
	if _, err := read(raw[:]); err != nil {
		return "", "", err
	}
	generated := "browser-req-" + hex.EncodeToString(raw[:])
	return generated, generated, nil
}

// validBrowserCallToken mirrors browserport's audit token rule (validAuditToken
// in internal/browserport/audit.go): non-empty, at most 128 bytes, no control
// characters and no whitespace. A tool call id with a control character is not
// a valid requestId, so deriveRequestID falls back to browser-req-<32 hex>
// before dispatch instead of letting the audit write withhold the result.
func validBrowserCallToken(value string) bool {
	if value == "" || len(value) > 128 || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// browserportArgs maps the validated closed argument document onto the
// BrowserPort Args struct. authMethod stays empty (not model-selectable) and no
// identity/ref field is ever read from model input.
func browserportArgs(args toolsurface.BrowserArgs) browserport.Args {
	return browserport.Args{
		URL:       args.URL,
		Selector:  args.Selector,
		Ref:       args.Ref,
		Value:     args.Value,
		Format:    browserport.ReadFormat(args.Format),
		Key:       args.Key,
		DX:        args.DX,
		DY:        args.DY,
		Text:      args.Text,
		TimeoutMs: args.TimeoutMs,
		FileRef:   args.FileRef,
		FullPage:  args.FullPage,
	}
}

// projectResult turns the host execution into the fixed model-facing result.
// The model projection never contains accountRef, profileRef, tenantId, botId,
// accountId, sessionId or pluginId, and never carries screenshot/download bytes.
func (b *browserToolBackend) projectResult(request browserport.Request, execution browserport.Execution, args toolsurface.BrowserArgs) (agentcore.AgentToolResult, error) {
	// A withheld result (audit/journal failure) is a non-retryable
	// adapter_unavailable error envelope with no evidence or success.
	if execution.Err != nil {
		message := execution.Err.Message
		if message == "" {
			message = "the browser port audit trail is unavailable; the command result was not released"
		}
		return browserErrorResult(execution.Err, browserport.OutcomeFailed, request.Command, message, nil, args)
	}
	result := execution.Result
	projected := browserProjection(result)
	// needs_human is a non-error result: the model relays the human instructions
	// and calls resume afterwards.
	if result.Outcome == browserport.OutcomeNeedsHuman && !execution.InvalidOutcome {
		document := toolsurface.WithFeedback(projected, browserHumanFeedback(result, args.LeaseID))
		return browserJSONResult(document)
	}
	if result.Outcome == browserport.OutcomeOK && !execution.InvalidOutcome {
		return browserJSONResult(projected)
	}
	// failed / timeout / cancelled / unknown_outcome / invalid outcome map to
	// the toolsurface error envelope: the outer error.code is mapped while the
	// closed BrowserPort error stays in the projected nested error object.
	typed := result.Error
	if typed == nil {
		typed = &browserport.Error{Code: browserport.CodeAdapterUnavailable, Retryable: false}
	}
	return browserErrorResult(typed, result.Outcome, request.Command, browserOutcomeMessage(result), projected, args)
}

// browserProjection is the strict fixed model-visible projection of a
// BrowserPort Result. Fields are omitted when absent; identity and refs are
// stripped everywhere, including state.lease.
func browserProjection(result browserport.Result) map[string]any {
	document := map[string]any{
		"outcome": string(result.Outcome),
	}
	if result.LeaseID != "" {
		document["leaseId"] = result.LeaseID
	}
	if result.PageID != "" {
		document["pageId"] = result.PageID
	}
	if result.URL != "" {
		document["url"] = result.URL
	}
	if result.Title != "" {
		document["title"] = result.Title
	}
	if evidence := browserEvidenceProjection(result.Evidence); evidence != nil {
		document["evidence"] = evidence
	}
	if len(result.SnapshotRefs) > 0 {
		document["snapshotRefs"] = result.SnapshotRefs
	}
	if result.State != nil {
		state := map[string]any{}
		if result.State.URL != "" {
			state["url"] = result.State.URL
		}
		if result.State.Title != "" {
			state["title"] = result.State.Title
		}
		if result.State.PageID != "" {
			state["pageId"] = result.State.PageID
		}
		state["lease"] = browserLeaseProjection(result.State.Lease)
		if result.State.Human != nil {
			state["human"] = browserHumanProjection(*result.State.Human)
		}
		document["state"] = state
	}
	if result.Human != nil {
		document["human"] = browserHumanProjection(*result.Human)
	}
	if result.Timeout != nil {
		document["timeout"] = map[string]any{
			"phase":     string(result.Timeout.Phase),
			"attempted": result.Timeout.Attempted,
		}
	}
	if result.Attempted {
		document["attempted"] = true
	}
	if result.JournalID != "" {
		document["journalId"] = result.JournalID
	}
	if result.Error != nil && result.Failed() {
		document["error"] = browserErrorProjection(*result.Error)
	}
	return document
}

// browserEvidenceProjection keeps the contract bounds and only the redacted
// inline evidence, hashes and content-addressed refs; screenshot/download bytes
// are never carried.
func browserEvidenceProjection(evidence browserport.Evidence) map[string]any {
	out := map[string]any{}
	setString := func(key, value string) {
		if value != "" {
			out[key] = value
		}
	}
	setString("url", evidence.URL)
	setString("title", evidence.Title)
	if !evidence.CapturedAt.IsZero() {
		out["capturedAt"] = evidence.CapturedAt
	}
	setString("html", evidence.HTML)
	if evidence.HTMLTruncated {
		out["htmlTruncated"] = true
	}
	setString("htmlSha256", evidence.HTMLSha256)
	setString("htmlRef", evidence.HTMLRef)
	setString("text", evidence.Text)
	if evidence.TextTruncated {
		out["textTruncated"] = true
	}
	setString("textSha256", evidence.TextSha256)
	setString("textRef", evidence.TextRef)
	setString("snapshot", evidence.Snapshot)
	if evidence.SnapshotTruncated {
		out["snapshotTruncated"] = true
	}
	setString("snapshotSha256", evidence.SnapshotSha256)
	setString("snapshotRef", evidence.SnapshotRef)
	setString("screenshotSha256", evidence.ScreenshotSha256)
	setString("screenshotRef", evidence.ScreenshotRef)
	if evidence.ScreenshotWidth > 0 {
		out["screenshotWidth"] = evidence.ScreenshotWidth
	}
	if evidence.ScreenshotHeight > 0 {
		out["screenshotHeight"] = evidence.ScreenshotHeight
	}
	setString("downloadSha256", evidence.DownloadSha256)
	setString("downloadRef", evidence.DownloadRef)
	setString("downloadFilename", evidence.DownloadFilename)
	if evidence.DownloadBytes > 0 {
		out["downloadBytes"] = evidence.DownloadBytes
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// browserLeaseProjection limits a lease to {leaseId, state, expiresAt}; identity
// and refs (tenantId, botId, accountId, sessionId, pluginId, accountRef,
// profileRef) are never echoed to the model.
func browserLeaseProjection(info browserport.LeaseInfo) map[string]any {
	out := map[string]any{}
	if info.LeaseID != "" {
		out["leaseId"] = info.LeaseID
	}
	if info.State != "" {
		out["state"] = string(info.State)
	}
	if !info.ExpiresAt.IsZero() {
		out["expiresAt"] = info.ExpiresAt
	}
	return out
}

func browserHumanProjection(human browserport.HumanRequest) map[string]any {
	out := map[string]any{
		"reason":        string(human.Reason),
		"windowVisible": human.WindowVisible,
	}
	if human.Instructions != "" {
		out["instructions"] = human.Instructions
	}
	if !human.ExpiresAt.IsZero() {
		out["expiresAt"] = human.ExpiresAt
	}
	return out
}

func browserErrorProjection(typed browserport.Error) map[string]any {
	out := map[string]any{
		"code":      string(typed.Code),
		"retryable": typed.Retryable,
	}
	if typed.Message != "" {
		out["message"] = typed.Message
	}
	if typed.RetryAfterMs > 0 {
		out["retryAfterMs"] = typed.RetryAfterMs
	}
	return out
}

// browserToolErrorCode maps a BrowserPort error code onto the toolsurface
// envelope code. The closed BrowserPort code stays in the projected
// browserError.code / browserCode fields.
func browserToolErrorCode(code browserport.ErrorCode) string {
	switch code {
	case browserport.CodeInvalidRequest:
		return toolsurface.CodeInvalidArguments
	case browserport.CodeNotFound:
		return toolsurface.CodeNotFound
	case browserport.CodeProfileBusy, browserport.CodeLeaseLost:
		return toolsurface.CodeConflict
	case browserport.CodePolicyDenied:
		return toolsurface.CodePermissionDenied
	default:
		return toolsurface.CodeBackendFailed
	}
}

func browserOutcomeMessage(result browserport.Result) string {
	if result.Error != nil && result.Error.Message != "" {
		return result.Error.Message
	}
	if result.Outcome != "" {
		return "browser action ended with outcome " + string(result.Outcome)
	}
	return "the browser action failed"
}

// browserHumanFeedback builds the needs_human hint and next_action: relay the
// instructions, never enter credentials via fill, then resume with the leaseId.
func browserHumanFeedback(result browserport.Result, leaseID string) toolsurface.ToolFeedback {
	if leaseID == "" {
		leaseID = result.LeaseID
	}
	hint := "A human must act in the visible browser window. Relay `instructions` to the user; " +
		"do not type credentials or one-time codes into `fill`. After the user confirms the step is complete, " +
		"call `browser {action:\"resume\", leaseId:\"" + leaseID + "\"}`."
	if result.Human != nil && !result.Human.WindowVisible {
		hint += " The adapter reports windowVisible:false, so a human step cannot be satisfied; report that limitation."
	}
	return toolsurface.ToolFeedback{
		Hint: hint,
		NextAction: toolsurface.NextAction(toolsurface.Browser, toolsurface.BrowserActionResume,
			map[string]any{"action": toolsurface.BrowserActionResume, "leaseId": leaseID}),
	}
}

// browserOutcomeFeedback names the model's next step for each non-ok outcome.
func browserOutcomeFeedback(outcome browserport.Outcome, code browserport.ErrorCode, command browserport.Command, leaseID string) toolsurface.ToolFeedback {
	switch outcome {
	case browserport.OutcomeUnknownOutcome:
		return toolsurface.ToolFeedback{
			Hint: "Do not retry this side-effecting action. Call `browser {action:\"getState\", leaseId:\"" + leaseID + "\"}` " +
				"to observe the current page, report the outcome and journalId; an operator can reconcile the journal.",
			NextAction: toolsurface.NextAction(toolsurface.Browser, toolsurface.BrowserActionGetState,
				map[string]any{"action": toolsurface.BrowserActionGetState, "leaseId": leaseID}),
		}
	case browserport.OutcomeTimeout, browserport.OutcomeCancelled:
		return toolsurface.ToolFeedback{
			Hint: "The browser action did not complete (" + string(outcome) + "). " +
				"Do not automatically retry a side-effecting action; call `browser {action:\"getState\", leaseId:\"" + leaseID + "\"}` to observe the current page.",
		}
	}
	switch code {
	case browserport.CodeProfileBusy:
		return toolsurface.ToolFeedback{
			Hint: "This account's default browser profile already has an active lease; wait retryAfterMs and retry, or release the existing lease first.",
		}
	case browserport.CodeLeaseLost:
		return toolsurface.ToolFeedback{
			Hint: "The lease is no longer active. Do not retry a side-effecting action; call `browser {action:\"open\", url}` to start a new lease.",
		}
	case browserport.CodePolicyDenied:
		return toolsurface.ToolFeedback{
			Hint: "The browser port denied this request for this trusted binding; do not retry.",
		}
	case browserport.CodeAdapterUnavailable:
		return toolsurface.ToolFeedback{
			Hint: "The browser capability is not configured in this deployment (no browser adapter is bound); no success was fabricated.",
		}
	case browserport.CodeUnsupported:
		return toolsurface.ToolFeedback{
			Hint: "The bound browser adapter does not support this action or flow (for example a headless adapter cannot satisfy a human step).",
		}
	case browserport.CodeNotFound:
		return toolsurface.ToolFeedback{
			Hint: "The target selector/page was not found; inspect the current page with `browser {action:\"getState\", leaseId}` or `read`.",
		}
	case browserport.CodeInvalidRequest:
		return toolsurface.ToolFeedback{
			Hint: "The browser port refused the request shape; check the closed per-action arguments in the tool description.",
		}
	}
	if command == browserport.CommandOpen {
		return toolsurface.ToolFeedback{
			Hint: "open failed; check the url is an absolute http(s) url reachable by the bound adapter.",
		}
	}
	return toolsurface.ToolFeedback{
		Hint: "The browser action failed with a typed error; read error.code and do not retry a side-effecting action blindly.",
	}
}

// browserRefusal is a pre-dispatch refusal (invalid_arguments, run_scope_missing,
// permission_denied, not_wired, unknown_action). It carries no browser evidence.
func browserRefusal(code, message string, extra map[string]any) (agentcore.AgentToolResult, error) {
	return toolsurface.ErrorResultWithFeedback(code, toolsurface.Browser, message, extra,
		browserRefusalFeedback(code))
}

func browserRefusalFeedback(code string) toolsurface.ToolFeedback {
	switch code {
	case toolsurface.CodeInvalidArguments:
		return toolsurface.ToolFeedback{
			Hint: "Browser arguments are closed per action and identity/refs are never model arguments. Use one of the 15 actions with only its allowed fields; see the tool description.",
		}
	case toolsurface.CodeUnknownAction:
		return toolsurface.ToolFeedback{
			Hint: "browser accepts only its closed action set: " + strings.Join(toolsurface.BrowserActions(), ", ") + ".",
		}
	case toolsurface.CodeRunScopeMissing:
		return toolsurface.ToolFeedback{
			Hint: "The browser tool needs the trusted run tenant/session scope; it is only callable from a model run.",
		}
	case toolsurface.CodeNotWired:
		return toolsurface.ToolFeedback{
			Hint: "The browser capability is not configured in this deployment; do not retry.",
		}
	}
	return toolsurface.ToolFeedback{}
}

// browserErrorResult renders a non-ok BrowserPort result (or withheld execution)
// as the toolsurface error envelope. The envelope `error.code` is mapped from
// the BrowserPort code; the closed BrowserPort code stays in the nested
// `error.browserError.code` and `error.browserCode`, and the projected fields
// (outcome, leaseId, journalId, evidence, ...) are flattened into the error
// document.
func browserErrorResult(typed *browserport.Error, outcome browserport.Outcome, command browserport.Command, message string, projected map[string]any, args toolsurface.BrowserArgs) (agentcore.AgentToolResult, error) {
	outcomeName := string(outcome)
	if outcomeName == "" {
		outcomeName = string(browserport.OutcomeFailed)
	}
	if typed == nil {
		typed = &browserport.Error{Code: browserport.CodeAdapterUnavailable, Retryable: false}
	}
	browserCode := typed.Code
	if browserCode == "" {
		browserCode = browserport.CodeAdapterUnavailable
	}
	document := map[string]any{}
	for key, value := range projected {
		if key == "error" || key == "browserError" || key == "browserCode" || key == "retryable" || key == "retryAfterMs" {
			continue
		}
		document[key] = value
	}
	document["outcome"] = outcomeName
	document["browserError"] = browserErrorProjection(*typed)
	document["browserCode"] = string(browserCode)
	document["retryable"] = typed.Retryable
	if typed.RetryAfterMs > 0 {
		document["retryAfterMs"] = typed.RetryAfterMs
	}
	leaseID := args.LeaseID
	if current, ok := document["leaseId"].(string); ok && current != "" {
		leaseID = current
	}
	document = toolsurface.WithFeedback(document, browserOutcomeFeedback(outcome, browserCode, command, leaseID))
	mappedCode := browserToolErrorCode(browserCode)
	envelope := map[string]any{
		"code":    mappedCode,
		"tool":    toolsurface.Browser,
		"message": strings.TrimSpace(message),
	}
	for key, value := range document {
		if key == "code" || key == "tool" || key == "message" {
			continue
		}
		envelope[key] = value
	}
	encoded, err := json.Marshal(map[string]any{"error": envelope})
	if err != nil {
		return browserRefusal(toolsurface.CodeBackendFailed, "encode browser error: "+err.Error(), nil)
	}
	isError := true
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(encoded))},
		StructuredContent: map[string]any{"error": envelope},
		IsError:           &isError,
	}, nil
}

func browserJSONResult(document map[string]any) (agentcore.AgentToolResult, error) {
	encoded, err := json.Marshal(document)
	if err != nil {
		return browserRefusal(toolsurface.CodeBackendFailed, "encode browser result: "+err.Error(), nil)
	}
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(encoded))},
		StructuredContent: document,
	}, nil
}
