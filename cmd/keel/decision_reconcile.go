package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

// decisionReconcileLimit is the page size of one tenant's recovery scan. The
// broker walks keyset pages up to its own per-sweep bound, so the scan does not
// starve behind long-lived open questions.
const decisionReconcileLimit = 256

// runDecisionCancelReconcile is the production consumer of the run.canceled
// decision fallback. The normal stop path cancels decisions by target inside
// the stop request; this sweep covers the crash window between the durable Run
// transition and that cancellation. It runs once at startup and then on a
// bounded interval, and only cancels decisions whose own Run row is currently
// terminal-canceled. Decisions without a RunID (idle-only commands, session
// questions) are never touched.
func runDecisionCancelReconcile(ctx context.Context, st *store.Store, decisions *harnessext.DecisionBroker, log *slog.Logger) {
	if st == nil || decisions == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	interval := envDuration("KEEL_DECISION_RECONCILE_INTERVAL", 30*time.Second)
	if interval <= 0 {
		interval = 30 * time.Second
	}
	sweep := func() {
		tenants, err := st.ListTenants(ctx)
		if err != nil {
			log.Warn("decision reconcile: list tenants", "err", err)
			return
		}
		for _, tenant := range tenants {
			tenantID := tenant.TenantID
			cancelled, err := decisions.ReconcileCanceledRunDecisions(ctx, tenantID, decisionReconcileLimit,
				func(ctx context.Context, runID uuid.UUID) (bool, error) {
					run, err := st.GetRunRecord(ctx, tenantID, runID)
					if errors.Is(err, store.ErrRunNotFound) {
						// A retention sweep may have removed a very old Run. Its
						// decision then expires on its own deadline; it is not proof
						// of a stop.
						return false, nil
					}
					if err != nil {
						return false, err
					}
					return run.Status == store.RunStatusCanceled, nil
				})
			if err != nil {
				log.Warn("decision reconcile", "tenant_id", tenantID, "err", err)
				continue
			}
			if cancelled > 0 {
				log.Info("decision reconcile canceled decisions", "tenant_id", tenantID, "decisions", cancelled)
			}
		}
	}
	sweep()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}
