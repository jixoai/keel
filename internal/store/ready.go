// Readiness, queue-depth, and event-observer seams. Readiness is a deployment
// contract: the instance must only receive traffic when the database is
// reachable and the schema it expects has been applied.

package store

import (
	"context"
	"fmt"

	"time"
)

// EventObserver receives the kind of every successfully committed event. It is
// called after the transaction commits, from the appending goroutine. The
// observer must be cheap and must not block (metrics counters only).
type EventObserver func(kind string)

// SetObserver installs the event observer. It is expected at boot; nil disables
// notifications.
func (s *Store) SetObserver(o EventObserver) {
	if o == nil {
		s.observer.Store(nil)
		return
	}
	s.observer.Store(&o)
}

func (s *Store) notifyEvent(kind string) {
	if o := s.observer.Load(); o != nil {
		(*o)(kind)
	}
}

// ReadyState names the step a readiness probe stopped at. It is the bounded
// vocabulary the HTTP layer reports as `ready_state`, so an operator can tell a
// dead database from a stale schema without reading logs.
type ReadyState string

const (
	// ReadyPing means the connectivity probe failed.
	ReadyPing ReadyState = "ping"
	// ReadySchema means a required table is missing (the base schema was never
	// applied) or the schema catalog could not be read.
	ReadySchema ReadyState = "schema"
	// ReadyMigration means a migrated column is missing (the schema is older
	// than this binary) or the schema version does not match.
	ReadyMigration ReadyState = "migration"
	// ReadyOK means every probe passed.
	ReadyOK ReadyState = "ok"
	// ReadyStarting means a request could not wait for the one in-flight probe
	// and no probe has completed yet (a cold process). It is a retryable answer,
	// not a failed step: naming ping here would blame a step that never ran.
	ReadyStarting ReadyState = "starting"
	// ReadyDraining means the process is shutting down and no longer wants
	// traffic. The store was not probed for this answer.
	ReadyDraining ReadyState = "draining"
	// ReadyInternal means the probe itself panicked. It is a bug in the checker,
	// not an infrastructure failure, so it gets its own state instead of
	// blaming ping/schema/migration.
	ReadyInternal ReadyState = "internal"
)

// ReadyDurations is the per-probe wall-clock cost. The HTTP layer reports it
// alongside the state; a probe that never ran (because an earlier one failed)
// is the zero duration.
//
// Migration is only populated by a backend that times it as its own step
// (SQLite reads the version ledger with a separate PRAGMA). PostgreSQL's merged
// catalog query checks tables and migrated columns in one round trip, so it
// reports that time as Schema and leaves Migration zero: it is never
// synthesized from another step's duration.
type ReadyDurations struct {
	Ping      time.Duration
	Schema    time.Duration
	Migration time.Duration
	// Total is the whole ProbeReady call: the slowest probe's cost, not the
	// sum, because ping and the merged catalog probe run concurrently.
	Total time.Duration
}

// ReadyStep names one timed readiness step.
type ReadyStep string

const (
	ReadyStepPing      ReadyStep = "ping"
	ReadyStepSchema    ReadyStep = "schema"
	ReadyStepMigration ReadyStep = "migration"
	// ReadyStepTotal is the whole-call duration. It is always measured, so it
	// is always published; the three step series are conditional.
	ReadyStepTotal ReadyStep = "total"
)

// ReadyReport is the outcome of one readiness probe. State is the first failed
// step in dependency order (ping, then schema, then migration) or ReadyOK. Err
// keeps the internal detail (host names, table names) for the log only; the
// HTTP response never serializes it.
//
// Measured lists the steps this probe actually timed. A step absent from the
// list has no duration to report and MUST NOT be published as a zero-valued
// observation: a metric series for a step that did not run is indistinguishable
// from a real fast probe.
type ReadyReport struct {
	State     ReadyState
	Durations ReadyDurations
	Measured  []ReadyStep
	Err       error
}

// Ready returns nil exactly when the instance can serve.
func (r ReadyReport) Ready() bool { return r.State == ReadyOK }

// DurationOf returns the duration recorded for step and whether this probe timed
// it. Membership in Measured, not the value, decides: a measured step can still
// be sub-millisecond.
func (r ReadyReport) DurationOf(step ReadyStep) (time.Duration, bool) {
	for _, measured := range r.Measured {
		if measured != step {
			continue
		}
		switch step {
		case ReadyStepPing:
			return r.Durations.Ping, true
		case ReadyStepSchema:
			return r.Durations.Schema, true
		case ReadyStepMigration:
			return r.Durations.Migration, true
		case ReadyStepTotal:
			return r.Durations.Total, true
		}
		return 0, false
	}
	return 0, false
}

// requiredTables is the schema contract checked by ProbeReady. It covers every
// table the HTTP/worker paths touch, including the migration-added columns and
// the handoff audit tables (internal/handoff schema 0001). The plugin platform
// (plugin_state/config/dependency) is part of the same boot schema: a missing
// one means the assembly could report Active for a plugin whose platform state
// cannot answer. Board and superagent domain tables are not here: they live in
// their own storage namespaces and are checked by those modules.
var requiredTables = []string{
	"tenants", "sessions", "events", "checkpoints", "checkpoint_requests", "compaction_tasks", "session_checkpoint_policies", "submissions",
	"tasks", "blobs", "blob_chunks", "blob_refs", "resource_blobs", "runs",
	"run_attempts", "session_run_queue", "tenant_stop_epochs", "stop_batches",
	"run_cancels", "cu_action_ledger",
	"usage_ledger", "mcp_oauth_pending", "mcp_oauth_credentials",
	"runtime_instances", "handoffs",
	"plugin_state", "plugin_config", "plugin_dependency", "plugin_action_tasks",
	"browser_port_journal",
	"assistant_drafts",
	"trigger_state",
}

// requiredColumns is the migrated-column contract: columns added after the base
// schema (kernel migrations 0001/0003/0004/0005 and the external-session marks on
// sessions). A database missing any of them must not report ready, because an
// edge or mirror read would silently see pre-fencing, pre-lease or
// pre-external rows. The list is anchored on (table, column) pairs and checked
// by the same catalog query as the tables, so the whole schema contract costs
// one round trip.
var requiredColumns = []struct{ table, column string }{
	{"events", "dedupe_key"},
	{"runs", "session_id"},
	{"runs", "status"},
	{"tasks", "status"},
	{"sessions", "owner"},
	{"sessions", "owner_epoch"},
	{"sessions", "lease_until"},
	{"sessions", "state_owner"},
	{"sessions", "external_backend"},
	{"sessions", "external_ref"},
	{"sessions", "external_status"},
	{"sessions", "external_recovery"},
	{"sessions", "external_updated_at"},
	{"sessions", "metering"},
	{"sessions", "access_mode"},
	{"runs", "run_id"},
	{"runs", "task_id"},
	{"runs", "kind"},
	{"runs", "queue_reason"},
	{"runs", "queue_block_reason"},
	{"runs", "root_run_id"},
	{"runs", "created_epoch"},
	{"runs", "start_seq"},
	{"runs", "pending_input"},
	{"runs", "read_watermark"},
	{"runs", "attempt_count"},
	{"runs", "parent_run_id"},
	{"runs", "cursor_seq"},
	{"runs", "group_id"},
	{"runs", "queue_seq"},
	{"runs", "memory_bytes"},
	{"runs", "last_error"},
	{"runs", "created_at"},
	{"runs", "updated_at"},
	{"run_attempts", "attempt_id"},
	{"run_attempts", "run_id"},
	{"run_attempts", "owner"},
	{"run_attempts", "lease_epoch"},
	{"run_attempts", "status"},
	{"run_attempts", "lease_until"},
	{"run_attempts", "loadout_id"},
	{"run_attempts", "loadout_revision"},
	{"run_attempts", "loadout_generation"},
	{"run_attempts", "outcome"},
	{"run_attempts", "started_at"},
	{"run_attempts", "ended_at"},
	{"session_run_queue", "session_id"},
	{"session_run_queue", "seq"},
	{"session_run_queue", "run_id"},
	{"session_run_queue", "status"},
	{"session_run_queue", "created_epoch"},
	{"session_run_queue", "enqueued_at"},
	{"session_run_queue", "promoted_at"},
	{"tenant_stop_epochs", "epoch"},
	{"stop_batches", "stop_id"},
	{"stop_batches", "request_id"},
	{"stop_batches", "scope_hash"},
	{"stop_batches", "scope_kind"},
	{"stop_batches", "scope_run_id"},
	{"stop_batches", "scope_session_id"},
	{"stop_batches", "epoch"},
	{"stop_batches", "reason"},
	{"stop_batches", "created_at"},
	{"run_cancels", "stop_id"},
	{"run_cancels", "run_id"},
	{"run_cancels", "attempt_id"},
	{"run_cancels", "epoch"},
	{"run_cancels", "status_before"},
	{"run_cancels", "status_after"},
	{"run_cancels", "reason"},
	{"run_cancels", "requested_at"},
	{"cu_action_ledger", "task_id"},
	{"cu_action_ledger", "logical_action_id"},
	{"cu_action_ledger", "idempotency_key"},
	{"cu_action_ledger", "state"},
	{"cu_action_ledger", "run_id"},
	{"cu_action_ledger", "attempt_id"},
	{"cu_action_ledger", "owner"},
	{"cu_action_ledger", "owner_epoch"},
	{"cu_action_ledger", "owner_lease_until"},
	{"cu_action_ledger", "command_fingerprint"},
	{"cu_action_ledger", "result_payload"},
	{"cu_action_ledger", "failure_payload"},
	{"cu_action_ledger", "resend_count"},
	{"cu_action_ledger", "created_at"},
	{"cu_action_ledger", "updated_at"},
	{"sessions", "active_task_id"},
	{"sessions", "head_run_id"},
	{"sessions", "last_run_id"},
	{"sessions", "next_run_queue_seq"},
	{"sessions", "lineage_root_run_id"},
	{"sessions", "spawn_parent_session_id"},
	{"sessions", "spawn_parent_run_id"},
	{"sessions", "spawn_root_run_id"},
	{"sessions", "spawn_state"},
	{"task_cards", "idempotency_key"},
	{"approval_provenance", "run_id"},
	{"approval_provenance", "attempt_id"},
	{"approval_provenance", "closed_reason"},
	{"checkpoints", "tokens_before"},
	{"checkpoints", "tokens_after"},
	{"checkpoints", "policy_version"},
	{"checkpoints", "summary_hash"},
	{"checkpoints", "request_id"},
}

// CheckReady verifies that the selected backend is reachable and the runtime
// schema is present. It is the pre-existing seam (ReadyChecker) and now a thin
// projection of ProbeReady: same acceptance semantics, same internal error text
// for the callers that only need a yes/no.
func (s *Store) CheckReady(ctx context.Context) error {
	report := s.ProbeReady(ctx)
	if report.Ready() {
		return nil
	}
	return report.Err
}

// ProbeReady runs the readiness probe and reports which step failed and how
// long each step took. SQLite probes its control database (ping, schema
// version, tables) through the adapter.
//
// Failure semantics: an unreachable database is a ping failure, a missing
// required table is a schema failure, a missing migrated column (or an older
// schema) is a migration failure. The ordering of the reports is dependency
// order, not completion order, so the state is deterministic when more than
// one probe fails.
func (s *Store) ProbeReady(ctx context.Context) ReadyReport {
	started := time.Now()
	if s == nil || s.sqlite == nil {
		return ReadyReport{
			State: ReadyPing,
			Err:   fmt.Errorf("store: ready: ping: no database handle"),
		}
	}
	report := s.sqlite.probeReady(ctx)
	if _, ok := report.DurationOf(ReadyStepTotal); !ok {
		report.Durations.Total = time.Since(started)
		report.Measured = append(report.Measured, ReadyStepTotal)
	}
	return report
}

// CountPendingRuns reports the durable run queue depth. Pending means
// "claimable now"; a run whose lease expired is still running from the table's
// point of view until a worker reclaims it, and shows up under
// keel_leases_expired_total instead.
func (s *Store) CountPendingRuns(ctx context.Context) (int64, error) {

	return s.sqlite.countPendingRuns(ctx)

}
