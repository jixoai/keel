package storeadapter

// Audit persistence for BrowserPort (change keel-browser-port, task 3.5).
//
// The binding is the same shape as the journal adapter: internal/browserport
// owns the audit vocabulary and validation, this file maps one AuditEvent to
// one auth_events row, and neither the business layer nor the wire builds SQL.
//
// The row carries identifiers, typed outcomes, durations, counts and evidence
// SHA-256 digests only. AuditEvent has no page-body/form-value field and this
// adapter copies a fixed key whitelist, so a future caller cannot smuggle
// evidence bytes or credentials into auth_events by adding a struct field.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/store"
)

// AuthEventRecorder is the narrow core-store seam the audit adapter needs.
// *store.Store implements it on PostgreSQL and SQLite; a test can implement the
// same one method.
type AuthEventRecorder interface {
	RecordAuthEvent(ctx context.Context, event store.AuthEvent) (int64, error)
}

// Audit adapts AuthEventRecorder to browserport.AuditStore.
type Audit struct {
	core AuthEventRecorder
}

var _ browserport.AuditStore = (*Audit)(nil)

// NewAuditor builds the audit adapter. A nil core is a wiring bug and returns a
// nil adapter; the caller must treat that as an unarmed audit surface.
func NewAuditor(core AuthEventRecorder) *Audit {
	if core == nil {
		return nil
	}
	return &Audit{core: core}
}

// RecordAudit implements browserport.AuditStore.
func (a *Audit) RecordAudit(ctx context.Context, event browserport.AuditEvent) error {
	if a == nil || a.core == nil {
		return browserport.ErrAuditUnavailable
	}
	tenant, err := parseID(event.TenantID, "tenantId")
	if err != nil {
		return fmt.Errorf("%w: %v", browserport.ErrAuditInvalid, err)
	}
	account, err := optionalID(event.AccountID, "accountId")
	if err != nil {
		return fmt.Errorf("%w: %v", browserport.ErrAuditInvalid, err)
	}
	detail := auditDetail(event)
	if _, err := a.core.RecordAuthEvent(ctx, store.AuthEvent{
		TenantID:  tenant,
		AccountID: account,
		Kind:      string(event.Kind),
		Result:    auditResult(event),
		Detail:    detail,
	}); err != nil {
		return fmt.Errorf("store: record browser port audit: %w", err)
	}
	return nil
}

// auditResult maps the BrowserPort outcome onto the ledger's ok/denied/failed
// vocabulary. needs_human is a successful report, not a failure; an operator
// filter that asks for errors still finds the timeout/cancel/unknown classes.
func auditResult(event browserport.AuditEvent) string {
	switch event.Outcome {
	case browserport.OutcomeOK, browserport.OutcomeNeedsHuman:
		return store.AuthResultOK
	case browserport.OutcomeFailed:
		if event.ErrorCode == browserport.CodePolicyDenied {
			return store.AuthResultDenied
		}
		return store.AuthResultFailed
	case browserport.OutcomeTimeout, browserport.OutcomeCancelled,
		browserport.OutcomeUnknownOutcome:
		return store.AuthResultFailed
	}
	if event.ErrorCode == browserport.CodePolicyDenied {
		return store.AuthResultDenied
	}
	if event.ErrorCode != "" {
		return store.AuthResultFailed
	}
	return store.AuthResultOK
}

// auditDetail builds the fixed, identifier-only detail map. Every key is
// explicitly listed; there is no generic copy of the event or its arguments.
func auditDetail(event browserport.AuditEvent) map[string]any {
	detail := map[string]any{
		"operation":    string(event.Operation),
		"bot_id":       event.BotID,
		"account_id":   event.AccountID,
		"session_id":   event.SessionID,
		"tool_call_id": event.ToolCallID,
	}
	add := func(key, value string) {
		if strings.TrimSpace(value) != "" {
			detail[key] = value
		}
	}
	add("scope", string(event.Scope))
	add("adapter", event.Adapter)
	add("plugin_id", event.PluginID)
	add("account_ref", string(event.AccountRef))
	add("profile_ref", string(event.ProfileRef))
	add("lease_id", event.LeaseID)
	add("lease_reason", string(event.LeaseReason))
	add("journal_id", event.JournalID)
	add("request_id", event.RequestID)
	add("command", string(event.Command))
	add("outcome", string(event.Outcome))
	add("error_code", string(event.ErrorCode))
	add("phase", string(event.Phase))
	add("reconciliation", string(event.Reconciliation))
	add("html_sha256", event.HTMLSHA256)
	add("text_sha256", event.TextSHA256)
	add("snapshot_sha256", event.SnapshotSHA256)
	add("screenshot_sha256", event.ScreenshotSHA256)
	add("download_sha256", event.DownloadSHA256)
	if event.Attempted {
		detail["attempted"] = true
	}
	if event.Duration > 0 {
		detail["duration_ms"] = event.Duration.Milliseconds()
	}
	if event.Operation == browserport.AuditOperationPurge {
		detail["purged"] = event.Purged
	}
	if event.List {
		detail["list"] = true
	}
	if event.Limit > 0 {
		detail["limit"] = event.Limit
	}
	if !event.At.IsZero() {
		detail["observed_at"] = event.At.UTC().Format(time.RFC3339Nano)
	}
	return detail
}

// optionalID parses a non-empty account id; an empty value means the row has no
// account subject (operator/system journal operations).
func optionalID(value, field string) (*uuid.UUID, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("%s is not a UUID", field)
	}
	return &parsed, nil
}
