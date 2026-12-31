package store

// sqliteSubset is the Store surface the SQLite implementation provides. It is
// an interface rather than the concrete backend so the PostgreSQL path never
// links the SQLite adapter's methods; sqlite_backend.go supplies the
// implementation and sqlite_open.go the adapter-backed Open, both compiled
// unconditionally.
//
// The method set is exactly the supported subset documented in
// sqlite_backend.go. Store methods dispatch to it only when sqlite is non-nil;
// everything else reaches the failClosedDB and returns ErrUnsupported.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessionfork"
	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteStore is the complete SQLite backend surface: the core subset plus the
// identity/auth methods. A *sqliteBackend satisfies it.
type sqliteStore interface {
	sqliteSubset
	sqliteIdentityStore
}

type sqliteSubset interface {
	migrate(context.Context) error
	// probeReady reports the control database's readiness (open, schema version,
	// tables) and names the step a failure happened at, so /v1/ready reports
	// ready_state for the SQLite profile too. It is the only readiness seam on
	// the backend: Store.CheckReady delegates to Store.ProbeReady.
	probeReady(context.Context) ReadyReport
	close() error
	// controlDB is the control-file contract handle. It never returns a
	// tenant-file handle; only control-level tables (tenants, catalog, the
	// handoff audit) may be served from it.
	controlDB() storage.DB

	createTenantReport(context.Context, uuid.UUID, string) (bool, error)
	getTenant(context.Context, uuid.UUID) (TenantRecord, bool, error)
	listTenants(context.Context) ([]TenantRecord, error)
	tenantExists(context.Context, uuid.UUID) (bool, error)
	upsertPlugin(context.Context, PluginRecord) error
	getPlugin(context.Context, uuid.UUID, string) (PluginRecord, bool, error)
	listPlugins(context.Context, uuid.UUID) ([]PluginRecord, error)
	deletePlugin(context.Context, uuid.UUID, string) (bool, error)
	appendPluginAudit(context.Context, PluginAuditEntry) (PluginAuditEntry, error)
	listPluginAudit(context.Context, uuid.UUID, string, int64, int) ([]PluginAuditEntry, error)
	// MCP app audit trail on the control file (sqlite_mcp_app_audit.go,
	// control schema v5): explicit tenant predicate plus NULL-tenant rows.
	appendMCPAppAudit(context.Context, MCPAppAuditEntry) (MCPAppAuditEntry, error)
	listMCPAppAudit(context.Context, *uuid.UUID, string, string, int64, int) ([]MCPAppAuditEntry, error)
	// initializedTenantIDs names the tenants whose file has been opened and
	// pinned (sqlite_runs.go). Global kernel claims fan out over this catalog
	// instead of opening every tenant, which would initialize files as a side
	// effect of a read.
	initializedTenantIDs(context.Context) ([]uuid.UUID, error)

	// tenantScoped runs fn inside one BEGIN IMMEDIATE transaction on exactly
	// one tenant file (sqlite_backend.go). There is no tenant setting: the
	// file is the boundary, and the caller keeps its explicit tenant_id
	// predicates exactly as on PostgreSQL.
	tenantScoped(context.Context, uuid.UUID, func(TenantTx) error) error
	// beginTenantTransaction returns a handle to one live BEGIN IMMEDIATE
	// transaction on exactly one tenant file (tenant_transaction.go). It is
	// the multi-call form of tenantScoped, for a caller that must hold the
	// transaction while it reads, appends and commits.
	beginTenantTransaction(context.Context, uuid.UUID) (*TenantTransaction, error)
	// tenantRead runs a read against one tenant file without a transaction, so
	// a lookup does not take the writer lock.
	tenantRead(context.Context, uuid.UUID, func(TenantQuerier) error) error
	// watchTenantSessionCDC starts one liustack cdc/queue Follow watcher on the
	// tenant's events table (cdc_watch.go). It holds a tenant-pool reference
	// until stop/done cleanup runs; onWake is the per-session/coarse refractory
	// callback invoked from the Follow goroutine.
	watchTenantSessionCDC(ctx context.Context, tenantID uuid.UUID, onWake func(all bool, sessions []uuid.UUID)) (stop func(), done <-chan struct{}, err error)
	// watchTenantIdentityCDC starts one liustack cdc/queue Follow watcher over
	// the tenant's identity tables (tenant_watch.go). It holds a tenant-pool
	// reference until stop/done cleanup runs; onWakes is the coarse identity
	// invalidation callback invoked from the Follow goroutine.
	watchTenantIdentityCDC(ctx context.Context, tenantID uuid.UUID, onWakes func()) (stop func(), done <-chan struct{}, err error)

	createSession(context.Context, uuid.UUID, uuid.UUID) error
	getSessionOwnership(context.Context, uuid.UUID, uuid.UUID) (SessionOwnership, error)
	sessionOwner(context.Context, uuid.UUID, uuid.UUID) (string, bool, error)
	// Per-session access mode (sqlite_session_access_mode.go, tenant schema v35,
	// change keel-composer-model-context-access, #745).
	getSessionAccessMode(context.Context, uuid.UUID, uuid.UUID) (string, error)
	transitionSessionAccessMode(context.Context, uuid.UUID, uuid.UUID, string) (string, string, bool, error)
	transitionSessionAccessModeWithAudit(context.Context, uuid.UUID, uuid.UUID, string, AuthEvent) (string, string, bool, error)
	// Session fork fact (sqlite_session_fork.go, tenant schema v19). The
	// PostgreSQL semantics are preserved: found=false is a non-fork session and
	// ErrNoSession is a missing row.
	sessionFork(context.Context, uuid.UUID, uuid.UUID) (sessionfork.Fact, bool, error)
	recordSessionFork(context.Context, uuid.UUID, uuid.UUID, sessionfork.Fact) error
	clearSessionFork(context.Context, uuid.UUID, uuid.UUID) error
	ensureSessionActive(context.Context, uuid.UUID, uuid.UUID) error
	deleteSessionIfEmpty(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	// Per-session checkpoint policy override (sqlite_session_checkpoint_policy.go,
	// tenant schema v19). Get keeps the two-hop semantics: override, then a
	// session-existence probe.
	getSessionCheckpointPolicy(context.Context, uuid.UUID, uuid.UUID) (SessionCheckpointPolicy, bool, error)
	setSessionCheckpointPolicy(context.Context, uuid.UUID, uuid.UUID, json.RawMessage) (int64, error)
	deleteSessionCheckpointPolicy(context.Context, uuid.UUID, uuid.UUID) error

	appendEvent(context.Context, uuid.UUID, uuid.UUID, string, []byte, string) (int64, bool, error)
	loadEvents(context.Context, uuid.UUID, uuid.UUID, int64, int) ([]Event, error)
	latestEventSeq(context.Context, uuid.UUID, uuid.UUID) (int64, error)

	saveCheckpoint(context.Context, uuid.UUID, uuid.UUID, CheckpointRecord) error
	loadCheckpoint(context.Context, uuid.UUID, uuid.UUID) (Checkpoint, bool, error)
	checkpointByRequest(context.Context, uuid.UUID, uuid.UUID, string) (Checkpoint, bool, error)
	// pruneCheckpoints deletes projection rows only; events are never touched
	// (sqlite_checkpoints.go).
	pruneCheckpoints(context.Context, uuid.UUID, uuid.UUID, int, int64) (int64, error)

	upsertTaskCardRow(context.Context, TaskCardRow) error
	getTaskCardRow(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (TaskCardRow, error)
	getTaskCardRowByID(context.Context, uuid.UUID, uuid.UUID) (TaskCardRow, error)
	listTaskCardRows(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID, string) ([]TaskCardRow, error)
	listTaskCardRowsInCreationOrder(context.Context, uuid.UUID, uuid.UUID, int) ([]TaskCardRow, error)
	listChildTaskCardRows(context.Context, uuid.UUID, uuid.UUID, int, *time.Time, *uuid.UUID) ([]TaskCardRow, error)

	// Durable task rows and the task-event projection (sqlite_tasks.go).
	createTask(context.Context, TaskRow) (TaskRow, error)
	getTask(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (TaskRow, error)
	saveTask(context.Context, TaskRow) error
	listTasks(context.Context, uuid.UUID, uuid.UUID, bool) ([]TaskRow, error)
	listTasksByKindStatusAfter(context.Context, uuid.UUID, string, string, time.Time, uuid.UUID, int) ([]TaskRow, error)
	insertTaskEventRow(context.Context, TaskEventRow) error
	listSessionTaskEventRows(context.Context, uuid.UUID, uuid.UUID, string, int) ([]TaskEventRow, error)
	listTaskEventRows(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]TaskEventRow, error)
	replaceTaskSessionProjection(context.Context, uuid.UUID, uuid.UUID, []TaskCardRow, []TaskEventRow) error
	countTaskEvents(context.Context, uuid.UUID, uuid.UUID) (int, error)
	// applyTaskProjection writes one event row and its card row in one tenant
	// write transaction (jixoai/keel#137): the pair is one fact, so a crash
	// cannot leave a card row behind its event.
	applyTaskProjection(context.Context, uuid.UUID, uuid.UUID, TaskEventRow, *TaskCardRow) error
	// Projection staleness (jixoai/keel#137): the ledger's newest task.* seq and
	// the projection's own newest seq. A projection behind the ledger is rebuilt
	// from the ledger; neither number is a second truth.
	taskLedgerSeq(context.Context, uuid.UUID, uuid.UUID, int64) (int64, error)
	taskProjectionSeq(context.Context, uuid.UUID, uuid.UUID) (int64, error)

	// Durable command invocation state machine (sqlite_command_invocations.go,
	// tenant schema v17). The lease is a row deadline plus the tenant write
	// slot, never a cross-process primitive.
	claimCommandInvocation(context.Context, CommandInvocation, time.Duration) (CommandInvocation, bool, error)
	claimCommandDecisionResult(context.Context, uuid.UUID, uuid.UUID, string, time.Duration) (CommandInvocation, bool, error)
	renewCommandInvocation(context.Context, uuid.UUID, uuid.UUID, string, time.Duration) (bool, error)
	transitionCommandInvocation(context.Context, CommandInvocation, string) (bool, error)
	getCommandInvocation(context.Context, uuid.UUID, uuid.UUID, string) (CommandInvocation, bool, error)

	// Durable plugin action tasks (sqlite_plugin_actions.go, tenant schema v15).
	enqueuePluginAction(context.Context, PluginActionTaskRow) (PluginActionTaskRow, bool, error)
	getPluginAction(context.Context, uuid.UUID, uuid.UUID) (PluginActionTaskRow, error)
	claimPluginAction(context.Context, uuid.UUID, string, time.Duration) (PluginActionTaskRow, bool, error)
	renewPluginAction(context.Context, uuid.UUID, uuid.UUID, string, time.Duration) (bool, error)
	settlePluginAction(context.Context, uuid.UUID, uuid.UUID, string, string, json.RawMessage, string, string) (bool, error)
	markPluginActionUnknown(context.Context, uuid.UUID, uuid.UUID, string, string) (bool, error)
	retryPluginAction(context.Context, uuid.UUID, uuid.UUID, string, int) (PluginActionTaskRow, error)
	requeueUnknownPluginAction(context.Context, uuid.UUID, uuid.UUID, int) (PluginActionTaskRow, error)
	resolvePluginAction(context.Context, uuid.UUID, uuid.UUID, string, json.RawMessage, string, string) (PluginActionTaskRow, error)
	failPluginAction(context.Context, uuid.UUID, uuid.UUID, string, string) (PluginActionTaskRow, error)
	expirePluginActionLeases(context.Context, uuid.UUID, time.Time) ([]PluginActionTaskRow, error)
	recoverRunningPluginActions(context.Context, uuid.UUID, string) ([]PluginActionTaskRow, error)
	listPluginActionsByState(context.Context, uuid.UUID, string, int) ([]PluginActionTaskRow, error)
	listPluginActions(context.Context, uuid.UUID, int) ([]PluginActionTaskRow, error)

	// BrowserPort unknown-outcome journal (sqlite_browser_port_journal.go,
	// tenant schema v16). Only unknown_outcome rows are inserted; reconciliation
	// updates the same row.
	recordBrowserPortJournal(context.Context, BrowserPortJournalRow) error
	getBrowserPortJournal(context.Context, uuid.UUID, string) (BrowserPortJournalRow, error)
	getBrowserPortJournalForCaller(context.Context, uuid.UUID, string, string, uuid.UUID, uuid.UUID, string) (BrowserPortJournalRow, error)
	listBrowserPortJournal(context.Context, uuid.UUID, time.Time, time.Time, int) ([]BrowserPortJournalRow, error)
	reconcileBrowserPortJournal(context.Context, uuid.UUID, string, string, time.Time) (BrowserPortJournalRow, error)
	purgeBrowserPortJournal(context.Context, uuid.UUID, time.Time) (int64, error)

	// Board channel display/archive metadata (sqlite_board_channel_meta.go,
	// tenant schema v22, issue #187).
	getBoardChannelMeta(context.Context, uuid.UUID, string) (BoardChannelMeta, error)
	listBoardChannelMeta(context.Context, uuid.UUID) ([]BoardChannelMeta, error)
	upsertBoardChannelMeta(context.Context, BoardChannelMeta) (BoardChannelMeta, error)

	// Blob store and byte usage (sqlite_blobs.go). addRef stays tenant-scoped;
	// casBlobExists, pendingThumbnails and releaseExpired are operator scans
	// over initialized tenant files because their PostgreSQL SQL is global.
	createBlob(context.Context, uuid.UUID, uuid.UUID, []byte, int64, string, int16) (uuid.UUID, bool, error)
	appendChunk(context.Context, uuid.UUID, uuid.UUID, int32, []byte) error
	completeBlob(context.Context, uuid.UUID, uuid.UUID, int32) error
	abortIncompleteBlob(context.Context, uuid.UUID, uuid.UUID) (AbortedBlob, bool, error)
	blobMetaOf(context.Context, uuid.UUID, uuid.UUID) (BlobMeta, error)
	readChunkBatch(context.Context, uuid.UUID, uuid.UUID, int32, int, []byte) (ChunkBatch, error)
	readChunkAt(context.Context, uuid.UUID, uuid.UUID, int32) ([]byte, error)
	addRef(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, int64) error
	setBlobExpiry(context.Context, uuid.UUID, uuid.UUID, *time.Time) (bool, error)
	casBlobExists(context.Context, []byte) (bool, error)
	markThumbPending(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	pendingThumbnails(context.Context, int) ([]ThumbJob, error)
	setThumbReady(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error)
	setThumbFailed(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	releaseExpired(context.Context, int) ([]ExpiredBlob, error)
	appendByteUsage(context.Context, ByteUsageRecord) (bool, error)
	sumByteUsage(context.Context, ByteUsageQuery) ([]ByteUsageTotals, error)
	tenantStoredBytes(context.Context, uuid.UUID) (int64, error)
	// Provider token usage ledger (sqlite_usage.go, tenant schema v34). The
	// same key/upgrade semantics as PostgreSQL's usage_ledger.
	appendUsage(context.Context, UsageRecord) (bool, error)
	sumUsage(context.Context, UsageQuery) ([]UsageTotals, error)

	createSubmission(context.Context, SubmissionRow) (SubmissionRow, bool, error)
	getSubmission(context.Context, uuid.UUID, uuid.UUID) (SubmissionRow, error)
	saveSubmission(context.Context, SubmissionRow) error
	getSubmissionByRequest(context.Context, uuid.UUID, uuid.UUID, string) (SubmissionRow, error)
	listSubmissions(context.Context, uuid.UUID, uuid.UUID) ([]SubmissionRow, error)

	// Scheduled-trigger catch-up cursor (sqlite_triggers.go, tenant schema v10).
	loadTriggerState(context.Context, uuid.UUID, string) (TriggerState, bool, error)
	saveTriggerState(context.Context, TriggerState, time.Time) error

	// Sub-agent spawn-link projection and session info (sqlite_subagent_links.go,
	// tenant schema v17). The projection columns live on the tenant sessions row,
	// exactly like PostgreSQL; forks never write them.
	recordSubagentLink(context.Context, SubagentLinkRow) error
	subagentLink(context.Context, uuid.UUID, uuid.UUID) (SubagentLinkRow, bool, error)
	subagentChildren(context.Context, uuid.UUID, uuid.UUID) ([]SubagentLinkRow, error)
	deleteSubagentLink(context.Context, uuid.UUID, uuid.UUID) error
	countActiveSubagent(context.Context, uuid.UUID, string, any) (int, error)
	subagentTree(context.Context, uuid.UUID, uuid.UUID) ([]SubagentTreeRow, error)
	getSessionInfo(context.Context, uuid.UUID, uuid.UUID) (SessionInfo, error)
	setSessionState(context.Context, uuid.UUID, uuid.UUID, string) error

	// External-session projection (sqlite_subagent_links.go, tenant schema v17):
	// the marks that gate the native queue and the OAR projection route.
	getExternalSession(context.Context, uuid.UUID, uuid.UUID) (ExternalSession, bool, error)
	listExternalSessions(context.Context, uuid.UUID) ([]ExternalSession, error)
	createExternalSession(context.Context, uuid.UUID, uuid.UUID, ExternalMarks) (ExternalSession, error)
	setExternalStatus(context.Context, uuid.UUID, uuid.UUID, string) error
	markBackendUnavailable(context.Context, uuid.UUID, string) (int64, error)

	// Stored tenant model settings and encrypted tenant secrets, plus the MCP
	// OAuth/app-context tables (tenant schema v13). The settings API is the same
	// one internal/store/model_settings.go serves on PostgreSQL.
	getModelSettings(context.Context, uuid.UUID) (json.RawMessage, int64, time.Time, bool, error)
	setModelSettings(context.Context, uuid.UUID, int64, json.RawMessage) (int64, error)
	deleteModelSettings(context.Context, uuid.UUID, int64) (int64, error)
	listTenantSecrets(context.Context, uuid.UUID) ([]TenantSecretMeta, error)
	getTenantSecret(context.Context, uuid.UUID, string, *SecretBox) ([]byte, bool, error)
	putTenantSecret(context.Context, uuid.UUID, string, []byte, *SecretBox) (time.Time, error)
	deleteTenantSecret(context.Context, uuid.UUID, string) (bool, error)
	loadMCPOAuthCredentials(context.Context, uuid.UUID, string, *SecretBox) (MCPOAuthCredentials, error)
	saveMCPOAuthCredentials(context.Context, MCPOAuthCredentials, *SecretBox) error
	deleteMCPOAuthCredentials(context.Context, uuid.UUID, string) error
	startMCPOAuthPending(context.Context, MCPOAuthPending) error
	getMCPOAuthPending(context.Context, uuid.UUID, string, string) (MCPOAuthPending, error)
	findMCPOAuthPendingByState(context.Context, string) (MCPOAuthPending, error)
	consumeMCPOAuthPending(context.Context, uuid.UUID, string, string) (MCPOAuthPending, error)
	pruneMCPOAuthPending(context.Context, time.Time) (int64, error)
	withMCPOAuthRefreshLock(context.Context, uuid.UUID, string, time.Duration, func(context.Context) error) error
	upsertMCPAppContext(context.Context, MCPAppContext) error
	listMCPAppContexts(context.Context, uuid.UUID, uuid.UUID) ([]MCPAppContext, error)

	// Plugin platform state/config/dependency (sqlite_plugin_platform.go).
	getPluginState(context.Context, uuid.UUID, string, string) (string, bool, error)
	putPluginState(context.Context, uuid.UUID, string, string, string) error
	deletePluginState(context.Context, uuid.UUID, string, string) (bool, error)
	listPluginState(context.Context, uuid.UUID, string) ([]PluginStateRow, error)
	getPluginConfig(context.Context, uuid.UUID, string) (PluginConfigRow, bool, error)
	putPluginConfig(context.Context, uuid.UUID, string, json.RawMessage) (PluginConfigRow, error)
	putPluginDependency(context.Context, uuid.UUID, PluginDependencyRow) (PluginDependencyRow, error)
	listPluginDependencies(context.Context, uuid.UUID) ([]PluginDependencyRow, error)

	// File plugin path → hash manifest and per-session tree snapshots
	// (sqlite_file_manifest.go, tenant schema v5).
	getFileManifestEntry(context.Context, uuid.UUID, uuid.UUID, string) (FileManifestRow, bool, error)
	listFileManifestEntries(context.Context, uuid.UUID, uuid.UUID) ([]FileManifestRow, error)
	upsertFileManifestEntries(context.Context, uuid.UUID, uuid.UUID, []FileManifestRow) error
	deleteFileManifestEntry(context.Context, uuid.UUID, uuid.UUID, string) error
	deleteStaleFileManifestEntries(context.Context, uuid.UUID, uuid.UUID, []string, int64) error
	putSessionSnapshot(context.Context, uuid.UUID, uuid.UUID, int64, string) error
	getSessionSnapshot(context.Context, uuid.UUID, uuid.UUID, int64) (string, bool, error)
	getSessionSnapshotAtOrBefore(context.Context, uuid.UUID, uuid.UUID, int64) (SessionSnapshotRow, bool, error)

	// Approval provenance and durable notifications (sqlite_approval_provenance.go,
	// sqlite_notifications.go, tenant schema v6). getNotificationAny and
	// listDueNotifications are operator reads whose PostgreSQL SQL is global, so
	// their SQLite implementations scan the initialized tenant files one at a
	// time; every per-file statement still filters tenant_id.
	createApprovalProvenance(context.Context, ApprovalProvenanceRow) (ApprovalProvenanceRow, bool, error)
	getApprovalProvenance(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (ApprovalProvenanceRow, error)
	listApprovalProvenance(context.Context, uuid.UUID, uuid.UUID) ([]ApprovalProvenanceRow, error)
	saveApprovalProvenance(context.Context, ApprovalProvenanceRow) error
	createNotification(context.Context, NotificationRow) (NotificationRow, bool, error)
	getNotification(context.Context, uuid.UUID, uuid.UUID) (NotificationRow, error)
	getNotificationAny(context.Context, uuid.UUID) (NotificationRow, error)
	listNotifications(context.Context, uuid.UUID, *uuid.UUID, int) ([]NotificationRow, error)
	listDueNotifications(context.Context, time.Time, int) ([]NotificationRow, error)
	saveNotification(context.Context, NotificationRow) error
	claimNotificationPush(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error)
	// Notification delivery devices (sqlite_notification_devices.go, tenant
	// schema v28). The upsert is one BEGIN IMMEDIATE transaction applying the
	// four design branches; the list and disable methods keep the same account
	// predicate as PostgreSQL (uuid.Nil means all accounts of the tenant).
	upsertNotificationDevice(context.Context, NotificationDeviceRecord) (NotificationDeviceRecord, error)
	listNotificationDevices(context.Context, uuid.UUID, uuid.UUID, bool, *NotificationDeviceCursor, int) ([]NotificationDeviceRecord, string, error)
	// listActiveNotificationDevices and markNotificationDeviceGone are the
	// delivery-target read and the 404/410 auto-disable (stage 3). The read
	// requires a real account; the write is tenant+device scoped because the
	// push service answer names the physical channel, not an account scope.
	listActiveNotificationDevices(context.Context, uuid.UUID, uuid.UUID) ([]NotificationDeviceRecord, error)
	disableNotificationDevice(context.Context, uuid.UUID, uuid.UUID, string, time.Time, string) (NotificationDeviceRecord, error)
	markNotificationDeviceGone(context.Context, uuid.UUID, string, time.Time) error
	touchNotificationDeviceLastSeen(context.Context, uuid.UUID, uuid.UUID, string, time.Time, time.Time) (bool, error)
	// Global run operator scans over every initialized tenant file. Tenant
	// scoped lifecycle mutations (create/stop/attempt/head/queue) are implemented
	// once in lifecycle_engine.go over tenant transactions.
	claimRun(context.Context, time.Duration) (Run, error)
	countPendingRuns(context.Context) (int64, error)
	listSupervisorRuns(context.Context, int, *SupervisorCursor) ([]SupervisorRun, error)

	// Supervisor event-JSON counters (sqlite_supervision.go). The event ledger
	// stays the recovery truth; json_extract evaluates the same predicates the
	// PostgreSQL jsonb operators do.
	resumeAttemptCount(context.Context, uuid.UUID, uuid.UUID) (int, error)
	autoResumeCount(context.Context, uuid.UUID, uuid.UUID) (int, error)
	lastAutoResume(context.Context, uuid.UUID, uuid.UUID) (time.Time, bool, error)
	escalationCount(context.Context, uuid.UUID, uuid.UUID) (int, error)
	escalationsSince(context.Context, uuid.UUID, uuid.UUID, time.Time) (int, error)
	latestSelection(context.Context, uuid.UUID, uuid.UUID) (json.RawMessage, error)

	// Durable bash-job facts (sqlite_jobs.go, tenant schema v12). The tenant
	// file owns the rows; convergeRunningBashJobs with a nil tenant is the
	// explicit operator scan over every initialized tenant file.
	createBashJob(context.Context, BashJob, int, int) error
	finishBashJob(context.Context, uuid.UUID, uuid.UUID, BashJobFinish) (bool, error)
	updateBashJobProgress(context.Context, uuid.UUID, uuid.UUID, string, string, string, string, int64, int64, bool) (bool, error)
	getBashJob(context.Context, uuid.UUID, uuid.UUID) (BashJob, error)
	listBashJobs(context.Context, uuid.UUID, string, int) ([]BashJob, error)
	runningBashJobsBySession(context.Context, uuid.UUID, uuid.UUID) ([]BashJob, error)
	convergeRunningBashJobs(context.Context, *uuid.UUID, string, string) ([]BashJob, error)
	sessionActive(context.Context, uuid.UUID, uuid.UUID) (bool, error)
}
