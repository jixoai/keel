// Desk CU event supervision wiring (change keel-cu-ownerbot-team, task 4.4).
//
// The supervisor is started even before Desk is configured: a background lazy
// source retries endpoint/token discovery (and health identity) until Desk is
// ready, so a Keel process that starts first begins listening as soon as Desk
// appears. A Desk outage, token rotation or auth/contract refusal is retried; it
// never fails `keel serve` or permanently stops supervision. Only an explicit
// invalid DESK_CU_ENDPOINT is treated as a definite configuration stop.

package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

const deskCUStopAuditAction = "cu.stop"

// deskSessionLineage resolves a child session's durable parent link. It keeps
// the pre-stop sweep on CU lineage: a Captain/Team root is cancelled when only
// a member called computer_use, without cancelling unrelated tenant work.
type deskSessionLineage struct {
	reader kernel.Reader
}

func (l deskSessionLineage) ParentSession(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error) {
	// DurableSubagentLink deliberately reports no link for a fork: a fork is a
	// ledger branch, not a Captain/Team delegation, so walking its parent would
	// over-cancel an unrelated branch.
	link, ok, err := harnessext.DurableSubagentLink(ctx, l.reader, tenantID, sessionID)
	if err != nil || !ok {
		return uuid.Nil, false, err
	}
	return link.ParentSessionID, true, nil
}

// deskEventStreamSource lazily constructs the event client. A deployment
// without an endpoint/token yet is not an error: it waits and retries, so
// starting Keel before Desk is supported.
type deskEventStreamSource struct {
	options deskcu.EventStreamOptions
	log     *slog.Logger
}

func (s *deskEventStreamSource) Run(ctx context.Context, lastEventID string, onEvent func(deskcu.Event)) error {
	backoff := time.Second
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		client, configured, err := deskcu.NewEnvironmentEventStream(s.options)
		if err == nil && configured {
			err = client.Run(ctx, lastEventID, onEvent)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if deskcu.IsPermanentEventStreamError(err) {
				// A rotated/revoked token or a transient contract/auth refusal must
				// not kill supervision forever: rediscover and retry. A truly
				// incompatible Desk keeps this loop fail-closed and logged.
				s.log.Warn("desk CU event stream refused; retrying discovery in case credentials rotate", "err", err)
			} else if err != nil {
				s.log.Warn("desk CU event stream unavailable; retrying discovery", "err", err)
			}
		} else if err != nil {
			// A half-written/rotating token file or a malformed endpoint file is
			// retryable: Desk or the user may finish the write. Only an explicit
			// DESK_CU_ENDPOINT that fails validation is a definite config stop.
			var discovery *deskcu.DiscoveryError
			if errors.As(err, &discovery) && strings.TrimSpace(os.Getenv(deskcu.EnvEndpoint)) != "" {
				s.log.Warn("desk CU explicit endpoint is invalid; stopping", "err", err)
				return err
			}
			s.log.Warn("desk CU events are not ready; retrying discovery", "err", err, "retry_in", backoff)
		} else {
			s.log.Info("desk CU events are not configured yet; retrying discovery", "retry_in", backoff)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

// startDeskCUEventSupervisor always starts the supervisor (when a controller is
// wired) and returns a closer suitable for productLayer.closeFns.
func startDeskCUEventSupervisor(
	ctx context.Context,
	tenantID uuid.UUID,
	controller *harnessext.CUStopController,
	control *harnessext.RunControl,
	subagents *harnessext.SubagentRunner,
	manager *harnessext.Manager,
	st *store.Store,
	lineage harnessext.SessionLineage,
	log *slog.Logger,
) func(context.Context) {
	if controller == nil {
		return nil
	}
	if log == nil {
		log = slog.Default()
	}
	source := &deskEventStreamSource{
		options: deskcu.EventStreamOptions{Logger: log},
		log:     log,
	}
	supervisor := harnessext.NewDeskEventSupervisor(harnessext.DeskEventSupervisorOptions{
		Source:     source,
		Controller: controller,
		Control:    control,
		Subagents:  subagents,
		TenantID:   tenantID,
		Log:        log,
		PendingRuns: func(runCtx context.Context) ([]harnessext.RunScope, error) {
			return pendingDeskRunScopes(runCtx, st, tenantID)
		},
		Lineage: lineage,
		OnStop: func(ctx context.Context, stop harnessext.CUStop, scopes []harnessext.RunScope, outcomes []harnessext.CUCancelOutcome) {
			if manager == nil {
				return
			}
			result, detail := deskCUStopAudit(stop, scopes, outcomes)
			// Redacted by construction: no token, no event payload, no input text.
			manager.RecordAudit(ctx,
				harnessext.AuditContext{TenantID: &tenantID, Actor: "system:desk-events"},
				"keel.computer-use", "", deskCUStopAuditAction, result, detail)
		},
		OnGap: func(event deskcu.Event) {
			log.Warn("desk CU event gap: the stream missed events; known CU tasks are stopped and act is gated until a verified re-subscribe",
				"session_id", event.SessionID)
		},
		OnStreamError: func(err error) {
			log.Warn("desk CU event stream error", "err", err)
		},
	})
	supervisor.Start(ctx)
	log.Info("desk CU event supervisor started")
	return func(context.Context) {
		status := supervisor.Status()
		supervisor.Close()
		log.Info("desk CU event supervisor stopped",
			"unstable", status.Unstable, "gap", status.Gap, "stops", status.Stops,
			"stop_generation", status.StopGeneration)
	}
}

// deskCUStopAudit projects one stop into the plugin-audit vocabulary. Idle
// sessions are not failures: only real FailedIDs/errors/not-wired outcomes make
// the row failed.
func deskCUStopAudit(stop harnessext.CUStop, scopes []harnessext.RunScope, outcomes []harnessext.CUCancelOutcome) (string, map[string]any) {
	cancelled, settled, failed, idle, cancelling, notWired := 0, 0, 0, 0, 0, 0
	failedSessionIDs := make([]string, 0, 8)
	for _, outcome := range outcomes {
		cancelled += len(outcome.CancelledIDs)
		if outcome.Cancelled && len(outcome.CancelledIDs) == 0 {
			cancelled++
		}
		settled += len(outcome.SettledIDs)
		outcomeFailed := outcome.Error != "" || len(outcome.FailedIDs) > 0
		if outcomeFailed {
			failed++
			if len(failedSessionIDs) < 64 {
				failedSessionIDs = append(failedSessionIDs, outcome.SessionID.String())
			}
		}
		switch outcome.Status {
		case "idle":
			idle++
		case "cancelling":
			cancelling++
		case "not_wired":
			notWired++
		}
	}
	result := store.PluginResultOK
	if failed > 0 || notWired > 0 {
		result = store.PluginResultFailed
	}
	detail := map[string]any{
		"reason":     stop.Reason,
		"code":       stop.Code,
		"provider":   stop.Provider,
		"scope":      stop.Scope,
		"epoch":      stop.Epoch,
		"sessions":   len(scopes),
		"cancelled":  cancelled,
		"settled":    settled,
		"failed":     failed,
		"idle":       idle,
		"cancelling": cancelling,
		"notWired":   notWired,
	}
	if stop.WindowID != nil {
		detail["windowId"] = *stop.WindowID
	}
	if len(failedSessionIDs) > 0 {
		detail["failedSessionIds"] = failedSessionIDs
	}
	if len(scopes) > 0 {
		limit := len(scopes)
		if limit > 64 {
			limit = 64
		}
		sessionIDs := make([]string, 0, limit)
		tenantIDs := make(map[string]bool, 4)
		for _, scope := range scopes[:limit] {
			sessionIDs = append(sessionIDs, scope.SessionID.String())
			tenantIDs[scope.TenantID.String()] = true
		}
		detail["sessionIds"] = sessionIDs
		tenants := make([]string, 0, len(tenantIDs))
		for id := range tenantIDs {
			tenants = append(tenants, id)
		}
		detail["tenantIds"] = tenants
	}
	return result, detail
}

// pendingDeskRunScopes lists durable queued/pending/running runs for the
// serving tenant. The supervisor narrows this to CU lineage, cancels each scope
// durably, and confirms termination by re-reading these rows.
func pendingDeskRunScopes(ctx context.Context, st *store.Store, tenantID uuid.UUID) ([]harnessext.RunScope, error) {
	if st == nil {
		return nil, nil
	}
	rows, err := st.ListNonTerminalRunScopes(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	scopes := make([]harnessext.RunScope, 0, len(rows))
	for _, row := range rows {
		scopes = append(scopes, harnessext.RunScope{
			TenantID:      row.TenantID,
			SessionID:     row.SessionID,
			AttemptID:     row.AttemptID,
			RunGeneration: row.RunGeneration,
			Automatic:     row.AttemptAutomatic,
			UpdatedAt:     row.UpdatedAt,
		})
	}
	return scopes, nil
}
