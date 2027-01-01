// Package httpapi is the runtime's HTTP surface: sessions, events (JSON + SSE),
// file upload/download, and health/metrics. It is intentionally thin — all
// durable facts live in PostgreSQL, and the only in-memory structures are the
// SSE wakeup hub and the bounded caches in the stream package.
package httpapi

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/blob"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/placement"
	"github.com/jixoai/keel/internal/quota"
	"github.com/jixoai/keel/internal/routemux"
	"github.com/jixoai/keel/internal/sessionbinding"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

// multipartEnvelopeAllowance is the multipart framing budget above MaxUpload:
// a file exactly at the limit still fits its boundary headers. The file itself
// is checked against MaxUpload after parsing.
const multipartEnvelopeAllowance int64 = 1 << 20

// Config wires the server's dependencies.
type Config struct {
	Store     *store.Store
	Hub       *Hub
	Blobs     *blob.Reader
	Uploader  *blob.Uploader
	Scheduler *stream.Scheduler
	Admitter  *stream.Admitter
	Limiter   *stream.Limiter
	Metrics   *stream.Metrics
	Logger    *slog.Logger
	CASDir    string
	// Edge is the contract kernel's commit seam for client input (edge-scoped,
	// idempotent). It is satisfied by *kernel.Kernel; the server never holds a
	// raw event-table write handle. POST /v1/sessions/{id}/events and
	// /v1/sessions/{id}/input answer 503 when it is not wired.
	Edge kernel.Committer
	// Events is the contract kernel's read seam. It carries the tenant
	// boundary, so GET /v1/sessions/{id}/events answers 404 for a foreign or
	// missing session instead of 200 + an empty list.
	Events kernel.Reader
	// ValidateSelection, when set, validates a selection object before it is
	// persisted with the input. The core shell stores the fact; the product layer
	// owns the vocabulary, so an unwired validator accepts nothing but absent
	// fields. `keel serve` binds the seam to the model service of the CURRENT
	// generation (resolved per call, never captured at boot), so a settings write
	// changes what the edge accepts without a restart.
	ValidateSelection func(json.RawMessage) error
	// ValidateSessionSelection, when set, is the session-aware form of
	// ValidateSelection: the product layer resolves the selection against the
	// session's own binding exactly as the next attempt will, so a team
	// session's owner captain cannot be bypassed by a selection that validates
	// against a different captain. The edge prefers it when the session is known
	// and falls back to ValidateSelection when it is nil.
	ValidateSessionSelection func(ctx context.Context, tenantID, sessionID uuid.UUID, selection json.RawMessage) error
	// Loadouts is the read-only run-loadout query (the loadout revision and
	// fencing epoch a run finished under). It is a separate endpoint on
	// purpose: adding fields to the run-status body would change an existing
	// response shape. Nil answers 503.
	Loadouts LoadoutReader
	// AdminKey authenticates the tenant admin API. Empty falls back to
	// KEEL_ADMIN_KEY at request time; when neither is set the admin API is
	// disabled (503) rather than open.
	AdminKey string
	// TenantCreated, when set, runs after POST /v1/tenants writes the tenant
	// row. The host binds it to the deployment's per-tenant seed (built-in
	// permission groups), so a tenant created through the operator API is not
	// born without presets. It is idempotent and runs on repeat creates too.
	TenantCreated func(ctx context.Context, tenantID uuid.UUID) error
	// MetricsExporter backs GET /metrics (Prometheus text). Nil returns 503.
	MetricsExporter MetricsExporter
	// Ready backs GET /v1/ready. Nil means the process is ready as soon as it
	// is listening.
	Ready ReadyChecker
	// ReadyMetrics observes the readiness probe: keel_ready_probe_seconds{probe}
	// and keel_ready_cached_total{result}. Nil disables reporting.
	ReadyMetrics ReadyMetrics
	// Drain coordinates SIGTERM drainage. Nil disables drain behavior. A
	// *ModeDrainer additionally distinguishes shutdown from handoff drains
	// (see runtime.go).
	Drain Drainer
	// Control backs the runtime admin routes (GET /v1/runtime/status,
	// POST /v1/runtime/drain, POST /v1/runtime/stop). Nil answers 503 on those
	// routes.
	Control RuntimeControl
	// DesktopExit backs POST /v1/runtime/shutdown, the tray client's explicit
	// product-exit request. Nil answers 503: only the desktop launcher wires it,
	// so serve/daemon builds cannot be ended over HTTP.
	DesktopExit *DesktopExit
	// MCPOAuth enables the MCP sign-in endpoints; nil answers 503.
	MCPOAuth *MCPOAuth
	// External is the external-gateway surface (AgentBackend sessions). Nil
	// answers 503 on every /v1/external route; a tenant document that declares
	// no external backend also leaves it nil.
	External ExternalSessions
	// Product is the product-layer HarnessAPI (keel-agent, internal/harnessapi)
	// mounted under /v1/. Specific routes registered here keep precedence; the
	// subtree handler only sees paths this server does not own. Nil disables it.
	Product http.Handler
	// SessionOwner writes the Bot ownership of a session created with a botId
	// (POST /v1/sessions {"botId": ...}). The serve layer authorizes bot.invoke
	// and persists (bot_id, account_id, created_by_account_id) plus the owner
	// relation. Nil answers 501 for a bot-scoped create; a create without botId
	// goes through SessionCreator below.
	SessionOwner SessionOwnerFunc
	// SessionCreator creates a session with no Bot (the pre-A4 create shape) and
	// writes the owner relation to the caller's account in the same transaction.
	// It closes the "no botId" bypass: the session is private to its creator even
	// though it has no Bot owner. Nil keeps the legacy unowned row, which the
	// relation gate then makes unreachable (fail closed).
	SessionCreator SessionCreatorFunc
	// ReservedSessionID rejects a client-supplied sessionId that belongs to a
	// server-owned namespace. Plugin approvals live in a per-tenant derived
	// session; letting a client create that row would let it mint questions in
	// the approval namespace. Nil allows every id.
	ReservedSessionID func(tenantID, sessionID uuid.UUID) bool
	// Access is the route authorization seam. When set, every /v1 request is
	// gated by the accessgate matrix before the mux; nil keeps the pre-A4.2a
	// behavior for unit tests only (cmd/keel refuses to start without it).
	Access accessgate.Access
	// AuditRelation records a relation write made by a route that creates a
	// session outside the Bot path (the external gateway). Nil skips the audit.
	// A non-nil error means the relation is committed but unaudited, and the
	// route reports 500 rather than pretending success.
	AuditRelation func(ctx context.Context, tenantID, actor uuid.UUID, action, resourceType, resourceID, relation, subjectType, subjectID string) error
	// Partials is the token-level bypass seam for the SSE handler. Nil keeps
	// ?partials=1 a no-op.
	Partials PartialSource
	// WatermarkRead, if set, replaces the store's LatestEventSeq when the SSE
	// handler pins its watermark. It exists so a test can inject a transient
	// read failure and assert the handler does not subscribe with an
	// unversioned snapshot.
	WatermarkRead func(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)
	// Placement is the placement preflight/queue surface (no pre-input Run
	// reservation). Input paths ensure a placement row before commit and let
	// kernel Claim perform the authoritative admission in the claim transaction.
	// Nil keeps the ungrouped kernel path.
	Placement *placement.Gate
	// MaxBody caps JSON request bodies (uploads use MaxUpload).
	MaxBody   int64
	MaxUpload int64
	// Quota is the per-tenant storage enforcer the input commit path re-checks
	// before accepting an attachment reference. Nil keeps the upload-time gate
	// alone (the runtime package has no tenant rows).
	Quota *quota.Edge
	// URLFetch backs POST /v1/files/fetch (issue #391). Nil answers 501.
	URLFetch URLFetcher
	// InstanceHome and InstanceVersion name the install this process serves.
	// /v1/health reports them so a newly downloaded binary can tell whether the
	// listener it found serves its own KEEL_HOME (and which version) before it
	// touches the runtime directory. Empty omits the field, which keeps older
	// peers and embedding configs answering the same shape.
	InstanceHome    string
	InstanceVersion string
	// LocallyOwned marks a single-user desktop instance: a loopback request may
	// call the runtime control surface without KEEL_ADMIN_KEY, because the same
	// user who can open the port already owns every bit of the data behind it.
	// It is false for a multi-tenant/daemon deployment.
	LocallyOwned bool
	// Stop, when non-nil, is the runtime's graceful stop request. POST
	// /v1/runtime/stop begins a shutdown drain and then calls it, which is how
	// `keel start` hands the stop to its own drain/shutdown path. Nil keeps the
	// route answering 501.
	Stop func(context.Context, string) error
	// MediaJobs is the external media job surface (POST /v1/media/jobs and the
	// status/cancel reads). Nil answers 503: the deployment has no durable job
	// journal wired, and an in-memory fallback would lose queued work.
	MediaJobs MediaJobService
	// MediaJobArtifacts is the owner-checked layerfs reader behind
	// GET/HEAD /v1/media/jobs/{id}/artifacts/{ref}. Nil answers 501 there.
	MediaJobArtifacts MediaJobArtifactReader
}

// errKernelUnwired is the explicit failure of an edge write endpoint when the
// contract kernel was not injected. The legacy store write path is not a
// fallback: events must be committed through the kernel (contract-kernel).
var errKernelUnwired = errors.New("contract kernel is not wired for the edge endpoints")

// LoadoutReader answers which service loadout a run pinned. It is the kernel's
// read-only run-pin query (satisfied by *kernel.Kernel).
type LoadoutReader interface {
	RunPin(ctx context.Context, scope kernel.Scope) (kernel.RunPin, error)
}

// Server is the HTTP handler.
type Server struct {
	cfg Config
	mux *routemux.Mux
	// handler is the mux, optionally wrapped by the route permission gate.
	handler http.Handler
	// readyProbe caches successful readiness probes and collapses concurrent
	// misses into one in-flight probe (ready.go).
	readyProbe *readyProbe
}

// New builds the server and its routes.
func New(cfg Config) *Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Metrics == nil {
		cfg.Metrics = &stream.Metrics{}
	}
	if cfg.MaxBody == 0 {
		cfg.MaxBody = 1 << 20
	}
	if cfg.MaxUpload == 0 {
		cfg.MaxUpload = DefaultMaxUpload
	}
	// One bound for the whole path: the uploader's own limit (which blob.Put
	// also enforces) and the HTTP body reader both use Config.MaxUpload, so a
	// deployment cannot store a blob larger than the input path accepts.
	if cfg.Uploader != nil {
		cfg.Uploader.MaxBytes = cfg.MaxUpload
	}
	if cfg.Edge == nil || cfg.Events == nil {
		cfg.Logger.Warn("httpapi: contract kernel is not wired",
			"detail", "POST /v1/sessions/{id}/events and /input answer 503; GET /v1/sessions/{id}/events answers 503")
	}
	// Placement admission is claim-time only (design 4.6). The edge committer
	// stays the raw kernel: a user.message commit creates the Run and its
	// triggering input in one transaction, and the first claim reserves the
	// placement slot. The server only uses Placement for the placement
	// preflight (EnsurePlacement), never to pre-write a Run.
	if cfg.CASDir != "" && cfg.Blobs != nil {
		cfg.Blobs.CASDir = cfg.CASDir
	}
	s := &Server{cfg: cfg, mux: routemux.New()}
	s.readyProbe = newReadyProbe(cfg.Ready, cfg.ReadyMetrics, nil)
	s.routes()
	s.handler = s.mux
	if cfg.Access != nil {
		s.handler = accessgate.New(cfg.Access, s.mux, cfg.Logger)
	}
	return s
}

// Routes returns every pattern registered on this server's mux (including the
// product subtree mount). It feeds the startup permission-coverage check.
func (s *Server) Routes() []string { return s.mux.Patterns() }

// AccessWired reports whether the route permission gate is active. cmd/keel
// refuses to start when it is false.
func (s *Server) AccessWired() bool { return s.cfg.Access != nil }

// ServeHTTP implements http.Handler. While draining, new API requests receive
// 503 + Retry-After; probes and /metrics stay reachable so the orchestrator can
// observe the drain.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.serveLogged(w, r) }

var sseExitLogs int64

func (s *Server) routes() {
	s.mux.HandleFunc("GET /v1/health", s.health)
	s.mux.HandleFunc("GET /v1/live", s.live)
	s.mux.HandleFunc("GET /v1/ready", s.ready)
	s.mux.HandleFunc("GET /v1/metrics", s.metrics)
	s.mux.HandleFunc("GET /metrics", s.prometheusMetrics)
	s.mux.HandleFunc("POST /v1/tenants", s.createTenant)
	s.registerAdminRoutes()
	s.registerRuntimeRoutes()
	s.registerDesktopExit()
	s.registerExternalRoutes()
	s.mux.HandleFunc("POST /v1/sessions", s.createSession)
	s.mux.HandleFunc("POST /v1/sessions/{id}/input", s.input)
	// Pending-input cards (change keel-message-cards): the session read carries
	// the unconsumed card stack, and the two mutations edit/withdraw one card.
	s.registerPendingInputRoutes()
	s.mux.HandleFunc("POST /v1/sessions/{id}/retry", s.retryTurn)
	s.mux.HandleFunc("POST /v1/sessions/{id}/run", s.triggerRun)
	s.mux.HandleFunc("GET /v1/sessions/{id}/run", s.runStatus)
	s.mux.HandleFunc("GET /v1/sessions/{id}/run/loadout", s.runLoadout)
	s.mux.HandleFunc("POST /v1/sessions/{id}/events", s.appendEvent)
	s.mux.HandleFunc("GET /v1/sessions/{id}/events", s.listEvents)
	s.registerEventStreamRoutes()
	// Tenant-wide multiplexed stream (jixoai/keel#523): one SSE connection for
	// many sessions of the same tenant, with a per-session cursor map.
	s.mux.HandleFunc("GET /v1/events/stream", s.streamMultiplexedEvents)
	s.mux.HandleFunc("GET /v1/realtime/status", s.realtimeStatus)
	s.mux.HandleFunc("GET /v1/realtime", s.realtime)
	// Media gateway: the provider credential stays server-side and the client
	// only reaches capability endpoints (503 until the provider is configured).
	s.registerMediaRoutes()
	s.registerMediaAudioRoutes()
	s.registerMediaJobRoutes()
	s.registerDemoAssetRoutes()
	s.registerDecisionRoutes()
	s.mux.HandleFunc("POST /v1/files", s.upload)
	s.mux.HandleFunc("POST /v1/files/fetch", s.fetchURL)
	s.mux.HandleFunc("GET /v1/files/{id}/meta", s.fileMeta)
	s.mux.HandleFunc("GET /v1/files/{id}/thumbnail", s.fileThumbnail)
	s.mux.HandleFunc("GET /v1/files/{id}", s.file)
	s.mux.HandleFunc("GET /v1/sessions/{id}/attachments/{fileId}/part", s.attachmentPart)
	s.mux.HandleFunc("POST /v1/mcp/servers/{name}/signin", s.mcpSignIn)
	s.mux.HandleFunc("/v1/mcp/callback", s.mcpCallback)
	// Product-layer HarnessAPI (keel-agent): its own mux owns the remaining /v1
	// patterns. The more specific patterns above win, so the existing edge
	// contract is unchanged.
	if s.cfg.Product != nil {
		s.mux.Handle("/v1/", s.cfg.Product)
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	body := map[string]any{
		"ok":        true,
		"pid":       pid,
		"bootId":    bootID,
		"goroutine": runtime.NumGoroutine(),
		"heapMB":    float64(m.HeapAlloc) / 1e6,
		"rssMB":     float64(m.Sys) / 1e6,
	}
	// The install identity is how a newly downloaded binary decides whether
	// the listener it found already serves the same KEEL_HOME (change
	// keel-upgrade-in-place): same home + same version is a healthy instance
	// to reuse, same home + older version is an instance to stop first. Both
	// fields are optional so a older peer that predates them still answers.
	if s.cfg.InstanceHome != "" {
		body["homeId"] = s.cfg.InstanceHome
	}
	if s.cfg.InstanceVersion != "" {
		body["version"] = s.cfg.InstanceVersion
	}
	// A desktop instance in its ordered teardown still answers health (probes
	// are drain-exempt), but it is not a reusable instance: a launch that saw
	// it as healthy would reuse a host that is about to exit and hand the new
	// window to a client that is already quitting (issue #774).
	if s.cfg.Drain != nil && s.cfg.Drain.Draining() {
		body["draining"] = true
	}
	writeJSON(w, 200, body)
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	// The route matrix declares this endpoint operator-only. The auth edge keeps
	// /v1/metrics behind a session (unlike /metrics), so a browser session that
	// lacks the deployment operator credential must not read process internals.
	// The check is the same Bearer contract the admin API uses.
	if !s.requireAdmin(w, r) {
		return
	}
	inflight, control, classes, rejected := s.cfg.Scheduler.Snapshot()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	writeJSON(w, 200, map[string]any{
		"stream":    s.cfg.Metrics.Snapshot(),
		"inflight":  inflight,
		"control":   control,
		"classes":   map[string]int{"small": classes[0], "medium": classes[1], "large": classes[2]},
		"rejected":  rejected,
		"goroutine": runtime.NumGoroutine(),
		"heapMB":    float64(m.HeapAlloc) / 1e6,
		"sysMB":     float64(m.Sys) / 1e6,
	})
}

// tenantFrom reads the X-Tenant-ID header.
func tenantFrom(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.Header.Get("X-Tenant-ID"))
	return id, err == nil
}

// createTenant provisions a tenant. It is an operator action, not a tenant
// self-service endpoint: an unauthenticated caller must not be able to mint a
// tenant id that later owns credentials and events. Authentication reuses the
// admin API semantics (503 when KEEL_ADMIN_KEY is unset, 401 otherwise).
func (s *Server) createTenant(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, 400, err)
		return
	}
	id := uuid.New()
	if raw := r.Header.Get("X-Tenant-ID"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, 400, fmt.Errorf("bad tenant id: %w", err))
			return
		}
		id = parsed
	}
	if err := s.cfg.Store.CreateTenant(r.Context(), id, body.Name); err != nil {
		writeErr(w, 500, err)
		return
	}
	if s.cfg.TenantCreated != nil {
		if err := s.cfg.TenantCreated(r.Context(), id); err != nil {
			// The row exists; report both facts instead of pretending the whole
			// call failed (a retry converges the seed).
			writeJSON(w, 500, map[string]any{
				"tenantId": id, "name": body.Name,
				"error": "tenant created, seeding failed",
			})
			return
		}
	}
	writeJSON(w, 201, map[string]any{"tenantId": id, "name": body.Name})
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	var body struct {
		SessionID string `json:"sessionId"`
		// BotID, when set, makes this a Bot-owned session: the callback
		// authorizes bot.invoke and writes bot/account/created-by + the owner
		// relation. Absent keeps the pre-A4 unowned session.
		BotID string `json:"botId"`
	}
	_ = decodeBody(w, r, s.cfg.MaxBody, &body)
	id := uuid.New()
	if body.SessionID != "" {
		parsed, err := uuid.Parse(body.SessionID)
		if err != nil {
			writeErr(w, 400, fmt.Errorf("bad sessionId: %w", err))
			return
		}
		if s.cfg.ReservedSessionID != nil && s.cfg.ReservedSessionID(tenantID, parsed) {
			writeErr(w, 400, errors.New("sessionId is reserved for a server-owned namespace"))
			return
		}
		id = parsed
	}
	if botID := strings.TrimSpace(body.BotID); botID != "" {
		if s.cfg.SessionOwner == nil {
			writeErr(w, http.StatusNotImplemented, errors.New("bot-owned session creation is not wired in this deployment"))
			return
		}
		if err := s.cfg.SessionOwner(r.Context(), tenantID, id, botID); err != nil {
			var ownership *SessionOwnerError
			switch {
			case errors.As(err, &ownership):
				status := ownership.Status
				if status == 0 {
					status = http.StatusForbidden
				}
				body := map[string]any{"error": ownership.Message}
				if ownership.Code != "" {
					body["code"] = ownership.Code
				}
				if ownership.Reason != "" {
					body["reason"] = ownership.Reason
				}
				writeJSON(w, status, body)
			case errors.Is(err, store.ErrNotFound):
				writeErr(w, http.StatusNotFound, errors.New("bot not found"))
			case errors.Is(err, store.ErrDecisionModelSessionSubject):
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": "a decision model cannot own a session; call it through the decision_ask tool",
					"code":  "decision_model_not_session_subject",
				})
			case errors.Is(err, store.ErrConflict):
				writeErr(w, http.StatusConflict, errors.New("the bot refuses a new session"))
			default:
				writeErr(w, 500, err)
			}
			return
		}
		writeJSON(w, 201, map[string]any{"sessionId": id, "botId": botID})
		return
	}
	// No botId: create the pre-A4 session shape, but attribute it to the caller
	// and write the owner relation in the same transaction. Without this the
	// session would have no relation and no account, which is exactly the
	// zero-permission path A4.2a closes. A deployment without the creator seam
	// keeps the legacy row (test-only); production wires it.
	if s.cfg.SessionCreator != nil {
		if err := s.cfg.SessionCreator(r.Context(), tenantID, id); err != nil {
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, store.ErrConflict):
				status = http.StatusConflict
			case errors.Is(err, store.ErrNotFound):
				status = http.StatusNotFound
			}
			writeErr(w, status, err)
			return
		}
	} else if err := s.cfg.Store.CreateSession(r.Context(), tenantID, id); err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 201, map[string]any{"sessionId": id})
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	var body struct {
		Text      string `json:"text"`
		RequestID string `json:"requestId"`
		// Delivery selects how the loop consumes this input: "queue" (default)
		// waits for the next run, "guide" is injected into the running turn at a
		// tool boundary.
		Delivery string `json:"delivery"`
		// Selection names the provider/model this input asks its answer from. The
		// shell only stores the fact (verbatim); the product vocabulary is
		// validated through Config.ValidateSelection before the commit.
		Selection json.RawMessage `json:"selection"`
		// Attachments references already-uploaded blobs. The shared commit path
		// validates the array and canonicalizes it; the handler passes it through
		// verbatim so every path (input, retry, MCP) shares one gate.
		Attachments json.RawMessage `json:"attachments"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, 400, err)
		return
	}
	if strings.TrimSpace(body.Text) == "" {
		writeErr(w, 400, errors.New("text is required"))
		return
	}
	// A selection the server cannot vet is refused before any store IO or
	// commit: the kernel would also reject a non-object, but only after the
	// request entered the commit path.
	if len(body.Selection) > 0 {
		if err := s.vetSelection(r.Context(), tenantID, sessionID, body.Selection); err != nil {
			writeErr(w, 400, err)
			return
		}
	}
	delivery := body.Delivery
	switch delivery {
	case "":
		// Absent means queue (the pre-delivery contract). The field is not
		// injected: a client that never sends delivery must keep a byte-identical
		// payload, or its idempotent retry after a crash becomes a key conflict.
	case kernel.DeliveryQueue:
	case kernel.DeliveryGuide:
		// The downgrade rule: a guide input steers the turn that is running, so
		// it only stays a guide while an attempt is actually executing. Without
		// a live attempt there is nothing to steer and it is committed as queue
		// input — visible in the event, never silent.
		run, err := s.cfg.Store.GetRun(r.Context(), tenantID, sessionID)
		if err != nil || run.Status != kernel.RunStatusRunning {
			delivery = kernel.DeliveryQueue
		}
	default:
		writeErr(w, 400, fmt.Errorf("delivery must be %q or %q", kernel.DeliveryQueue, kernel.DeliveryGuide))
		return
	}
	requestID := body.RequestID
	if requestID == "" {
		requestID = r.Header.Get("X-Request-ID")
	}
	if requestID == "" {
		requestID = uuid.NewString()
	}
	// The commit itself is the shared path with POST /retry: payload shape,
	// external-session refusal, kernel commit and submissions bookkeeping all
	// live in commitUserInput.
	commit, err := s.commitUserInput(r.Context(), userInput{
		TenantID:    tenantID,
		SessionID:   sessionID,
		RequestID:   requestID,
		Text:        body.Text,
		Delivery:    delivery,
		Selection:   body.Selection,
		Attachments: body.Attachments,
	})
	if err != nil {
		writeInputError(w, err)
		return
	}
	status := 200
	if commit.Created {
		status = 201
	}
	response := map[string]any{
		"submissionId": commit.Submission.ID,
		"requestId":    requestID,
		"status":       commit.Submission.Status,
		"seq":          commit.Submission.Seq,
		"created":      commit.Created,
	}
	// The input is durable; if its run is waiting for a group slot, say so (202
	// + FIFO position + ETA). The state is read back after the commit because a
	// settlement may have promoted the run in between: reporting the live row is
	// honest, and a read failure must not fail a committed input.
	if s.annotateQueued(r.Context(), w, tenantID, sessionID, response) {
		status = http.StatusAccepted
	}
	writeJSON(w, status, response)
}

// annotateQueued adds the queued-admission block to a successful input response
// and reports whether the run is waiting (the caller answers 202). The read is
// best effort: a committed input must never fail because the queue-state read
// did.
func (s *Server) annotateQueued(ctx context.Context, w http.ResponseWriter, tenantID, sessionID uuid.UUID, response map[string]any) bool {
	if s.cfg.Placement == nil {
		return false
	}
	state, err := s.cfg.Placement.QueueState(ctx, tenantID, sessionID)
	if err != nil {
		s.cfg.Logger.Warn("read placement queue state after commit",
			"tenant_id", tenantID, "session_id", sessionID, "err", err)
		return false
	}
	if !state.Queued {
		return false
	}
	response["queued"] = queuedAdmissionBody(state)
	setQueuedRetryAfter(w, state.ETA)
	return true
}

// vetEventPayload applies the input gate to an edge event payload. Only
// user.message may carry a selection today (the edge whitelist is
// user.message), so the check is a targeted extraction rather than a second
// schema: a payload without a selection passes untouched and byte-identical.
func (s *Server) vetEventPayload(ctx context.Context, tenantID, sessionID uuid.UUID, payload json.RawMessage) error {
	selection, present := sessionbinding.Selection(payload)
	if !present {
		return nil
	}
	return s.vetSelection(ctx, tenantID, sessionID, selection)
}

// vetSelection checks a client-supplied selection before the input is
// committed. Object shape is the shell's own contract (the kernel persists the
// fact without interpreting it); the provider/model vocabulary belongs to the
// product layer, so a deployment without a wired validator refuses every
// selection rather than storing one it cannot honour. When the session-aware
// seam is wired it wins: the selection must resolve against THIS session's
// binding, exactly as the next attempt will.
func (s *Server) vetSelection(ctx context.Context, tenantID, sessionID uuid.UUID, selection json.RawMessage) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(selection, &obj); err != nil || obj == nil {
		return errors.New("selection must be a JSON object")
	}
	if s.cfg.ValidateSessionSelection != nil {
		return s.cfg.ValidateSessionSelection(ctx, tenantID, sessionID, selection)
	}
	if s.cfg.ValidateSelection == nil {
		return errors.New("selection is not supported by this server")
	}
	return s.cfg.ValidateSelection(selection)
}

// triggerRun enqueues a run without appending a user event. It is useful for
// retrying a failed run after the operator fixed the provider configuration.
// A missing (or foreign) session is a 404 and never creates a run row: an
// orphan runs row can never be claimed and would inflate the queue depth
// forever.
func (s *Server) triggerRun(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	if !s.requireWritableSession(w, r, tenantID, sessionID) {
		return
	}
	// This endpoint starts a run without a user.message. The Run is created by
	// EnqueueRun (one Run per trigger fact); placement is a separate preflight
	// that may only ensure the placement row. The authoritative group/quota
	// admission happens in the claim transaction (design 4.6), never here.
	if s.cfg.Placement != nil {
		if err := s.cfg.Placement.Prepare(r.Context(), tenantID, sessionID); err != nil {
			writeEnqueueError(w, err)
			return
		}
	}
	if err := s.cfg.Store.EnqueueRun(r.Context(), tenantID, sessionID); err != nil {
		writeEnqueueError(w, err)
		return
	}
	writeJSON(w, 202, map[string]any{"enqueued": true})
}

// runStatus reports the session's durable run state.
func (s *Server) runStatus(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	run, err := s.cfg.Store.GetRun(r.Context(), tenantID, sessionID)
	if err != nil {
		status := 500
		if errors.Is(err, store.ErrNoRun) {
			status = 404
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"status":     run.Status,
		"attempts":   run.Attempts,
		"cursorSeq":  run.CursorSeq,
		"leaseUntil": run.LeaseUntil,
		"lastError":  run.LastError,
	})
}

// runLoadout answers the service loadout a run pinned: the immutable snapshot
// id/revision and the graph generation that served it, plus the fencing epoch
// the run finished under. It is a read-only debug/audit endpoint; the
// run-status response keeps its existing shape. A run that settled before the
// runtime adopted loadout metadata answers zeros (it did not record a pin).
func (s *Server) runLoadout(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	if s.cfg.Loadouts == nil {
		writeErr(w, http.StatusServiceUnavailable, errKernelUnwired)
		return
	}
	pin, err := s.cfg.Loadouts.RunPin(r.Context(), kernel.Scope{TenantID: tenantID, SessionID: sessionID})
	if err != nil {
		status := 500
		if errors.Is(err, kernel.ErrNotFound) || errors.Is(err, kernel.ErrNoRunnable) {
			status = 404
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"loadoutId":  pin.LoadoutID,
		"revision":   pin.LoadoutRevision,
		"generation": pin.LoadoutGeneration,
		"ownerEpoch": pin.LoadoutOwnerEpoch,
	})
}

// appendEvent accepts one client event. The edge whitelist is exactly the
// kernel's edge-scoped kinds (user.message): any other kind is a 400, and a
// foreign or missing session is a 404 that does not leak existence. The
// requestId is the idempotency key: it is taken from the payload, then the
// X-Request-ID header, and generated when neither is present (a generated key
// cannot deduplicate a retry, so clients that retry must send one).
func (s *Server) appendEvent(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	if !s.requireWritableSession(w, r, tenantID, sessionID) {
		return
	}
	var body struct {
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, 400, err)
		return
	}
	if body.Kind == "" {
		writeErr(w, 400, errors.New("kind is required"))
		return
	}
	if class, known := kernel.KindClass(kernel.EventKind(body.Kind)); !known || class != kernel.ClassEdge {
		writeErr(w, 400, fmt.Errorf("kind %q is not accepted from clients; the edge whitelist is %s",
			body.Kind, edgeKindList()))
		return
	}
	if len(body.Payload) == 0 {
		body.Payload = json.RawMessage(`{}`)
	}
	if body.Kind == string(kernel.KindUserMessage) {
		stamped, err := stampUserMessagePayload(body.Payload)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		body.Payload = stamped
	}
	// The edge event is a second door into the event log, so it must apply the
	// same selection gate as POST /input. Without it a selection the server
	// cannot honour (unknown/archived/unsealed TeamBot, unknown Bot) would be
	// persisted verbatim; the runner resolves the newest user.message carrying a
	// selection, so every later attempt of that session would then fail before
	// any commit — unrecoverable from the client side (spec agent-team:
	// "MUST 在提交处拒绝，MUST NOT 先存历史后失败").
	if err := s.vetEventPayload(r.Context(), tenantID, sessionID, body.Payload); err != nil {
		writeErr(w, 400, err)
		return
	}
	requestID := r.Header.Get("X-Request-ID")
	if requestID == "" {
		var meta struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(body.Payload, &meta); err == nil {
			requestID = meta.RequestID
		}
	}
	if requestID == "" {
		requestID = uuid.NewString()
	}
	if s.cfg.Edge == nil {
		writeErr(w, http.StatusServiceUnavailable, errKernelUnwired)
		return
	}
	// A user.message accepted through this second edge door creates a pending
	// Run, so it needs the same placement preflight as /input and triggerRun
	// before commit; otherwise a fresh session's Run has no placement row and
	// claim admission can only bounce it to placement_unavailable forever.
	if body.Kind == string(kernel.KindUserMessage) && s.cfg.Placement != nil {
		if err := s.cfg.Placement.Prepare(r.Context(), tenantID, sessionID); err != nil {
			writeEnqueueError(w, err)
			return
		}
	}
	receipt, err := s.cfg.Edge.Commit(r.Context(), kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: tenantID, SessionID: sessionID},
		Kind:       kernel.EventKind(body.Kind),
		RequestID:  requestID,
		Payload:    body.Payload,
		NativeEdge: true,
	})
	if err != nil {
		writeEdgeError(w, err)
		return
	}
	// The edge event is a second door into the input log, so it is a second door
	// into the binding projection. The sessionbinding package is shared with
	// /input, /retry, the MCP bridge and the harnessext TurnStarter; a failure
	// returns 500 after the commit, and the requestId dedupe makes the client's
	// retry repair the projection.
	if err := sessionbinding.New(s.cfg.Store).Record(r.Context(), tenantID, sessionID,
		body.Payload, receipt.Seq, receipt.Deduped); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, 201, map[string]any{"seq": receipt.Seq, "deduped": receipt.Deduped})
}

// listEvents reads committed events through the kernel's read seam: a foreign
// or missing session is a 404 instead of a 200 with an empty list.
func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	after := parseAfter("", r.URL.Query().Get("after"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if s.cfg.Events == nil {
		writeErr(w, 503, errKernelUnwired)
		return
	}
	// Stream the page(s) event by event: no []store.Event for the whole
	// response and no full-document json.Marshal (issue #680).
	if started, err := streamingEventList(w, r, s.cfg.Events,
		kernel.Scope{TenantID: tenantID, SessionID: sessionID}, after, limit); err != nil {
		if !started {
			writeEdgeError(w, err)
		} else {
			s.cfg.Logger.Warn("event list stream aborted", "session_id", sessionID, "err", err)
		}
		return
	}
}

// writeEdgeError maps a kernel rejection onto the edge status. NotFound is the
// 404 that does not leak existence; a rejected request shape is the client's
// 400; a native edge write to an external session is 409; quota is 429;
// everything else is a 500.
func writeEdgeError(w http.ResponseWriter, err error) {
	if writePlacementError(w, err) {
		return
	}
	switch {
	case errors.Is(err, errKernelUnwired):
		writeErr(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, kernel.ErrNotFound):
		writeErr(w, http.StatusNotFound, errors.New("session not found"))
	case errors.Is(err, kernel.ErrExternalSession):
		writeErr(w, http.StatusConflict, errors.New("session is owned by an external backend; native input is not supported"))
	case errors.Is(err, kernel.ErrUnknownKind),
		errors.Is(err, kernel.ErrKeyKindMismatch),
		errors.Is(err, kernel.ErrInvalidRequest),
		errors.Is(err, kernel.ErrMissingToken):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, kernel.ErrQuota):
		writeErr(w, http.StatusTooManyRequests, err)
	case errors.Is(err, kernel.ErrKeyConflict),
		errors.Is(err, kernel.ErrExternalSession):
		writeErr(w, http.StatusConflict, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

// writePlacementError maps the harness admission decisions onto the wire:
//
//   - a spent tenant quota or a memory-budget refusal is 429 with a Retry-After
//     header (the typed CapacityError carries the explainable wait), never a
//     silent drop. A full group is no longer a 429: it is a queued admission
//     (202, see queuedAdmissionBody);
//   - a memory-bounded group with no estimate is 501: retrying cannot help until
//     configuration supplies the estimate;
//   - a placement conflict (draining/retired group, epoch/live-lease race,
//     already placed elsewhere) is 409 with the reason;
//   - a missing session is 404 without leaking existence, and an external
//     session is 409.
//
// It reports whether it wrote the response, so the generic writers can fall
// through for non-placement errors.
func writePlacementError(w http.ResponseWriter, err error) bool {
	var capacity *placement.CapacityError
	if errors.As(err, &capacity) {
		seconds := int(math.Ceil(capacity.RetryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		body := map[string]any{
			"error":             logsafe.Redact(err.Error()),
			"reason":            string(capacity.Reason),
			"resource":          capacity.Resource,
			"limit":             capacity.Limit,
			"active":            capacity.Active,
			"retryAfterSeconds": seconds,
		}
		if capacity.LimitBytes > 0 {
			body["limitBytes"] = capacity.LimitBytes
			body["usedBytes"] = capacity.UsedBytes
		}
		if capacity.GroupID != uuid.Nil {
			body["groupId"] = capacity.GroupID.String()
		}
		writeJSON(w, http.StatusTooManyRequests, body)
		return true
	}
	var unsupported *placement.UnsupportedError
	if errors.As(err, &unsupported) {
		body := map[string]any{
			"error":  logsafe.Redact(err.Error()),
			"reason": string(unsupported.Reason),
		}
		if unsupported.GroupID != uuid.Nil {
			body["groupId"] = unsupported.GroupID.String()
		}
		writeJSON(w, http.StatusNotImplemented, body)
		return true
	}
	var conflict *placement.Conflict
	if errors.As(err, &conflict) {
		body := map[string]any{
			"error":  logsafe.Redact(err.Error()),
			"reason": string(conflict.Reason),
		}
		if conflict.GroupID != uuid.Nil {
			body["groupId"] = conflict.GroupID.String()
		}
		writeJSON(w, http.StatusConflict, body)
		return true
	}
	switch {
	case errors.Is(err, placement.ErrSessionNotFound):
		writeErr(w, http.StatusNotFound, errors.New("session not found"))
		return true
	case errors.Is(err, placement.ErrExternalSession):
		writeErr(w, http.StatusConflict, errors.New("session is owned by an external backend; native runs are not supported"))
		return true
	}
	return false
}

// queuedAdmissionBody renders the queued admission contract: a 1-based FIFO
// position and an ETA derived from observed attempts (etaSeconds is null when
// there is no history, never a fabricated zero).
func queuedAdmissionBody(state placement.QueueState) map[string]any {
	body := map[string]any{
		"position":   state.Position,
		"active":     state.Active,
		"limit":      state.Limit,
		"etaKnown":   state.ETA.Known,
		"etaSeconds": nil,
	}
	if state.GroupID != uuid.Nil {
		body["groupId"] = state.GroupID.String()
	}
	if state.ETA.Known {
		seconds := int(math.Ceil(state.ETA.Wait.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		body["etaSeconds"] = seconds
		body["etaSamples"] = state.ETA.Samples
		body["etaBasis"] = state.ETA.Basis
	}
	return body
}

// setQueuedRetryAfter advertises when a queued client should poll again: the
// ETA when it is known, otherwise no header (an unknown wait is not a guess).
func setQueuedRetryAfter(w http.ResponseWriter, eta placement.QueueETA) {
	if !eta.Known {
		return
	}
	seconds := int(math.Ceil(eta.Wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
}

// writeEnqueueError maps the native queue seam's refusals: a missing (or
// foreign) session is 404; an external session is 409 because the session
// exists but must never enter the native run/lease flow.
func writeEnqueueError(w http.ResponseWriter, err error) {
	if writePlacementError(w, err) {
		return
	}
	switch {
	case errors.Is(err, store.ErrNoSession):
		writeErr(w, http.StatusNotFound, errors.New("session not found"))
	case errors.Is(err, store.ErrExternalSession):
		writeErr(w, http.StatusConflict, errors.New("session is owned by an external backend; native runs are not supported"))
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

// edgeKindList renders the client-writable whitelist for a 400 message.
func edgeKindList() string {
	kinds := kernel.EdgeKinds()
	out := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, string(kind))
	}
	return strings.Join(out, ", ")
}

// storeEvents removed (issue #680 P3): the event-list endpoint writes each
// event directly to the response (streamingEventList) and no longer maps a
// whole page to []store.Event.

// registerStreamDevice records the optional device identity of one SSE
// connection and returns its release closure. The id comes from
// X-Keel-Device-ID, falling back to ?deviceId= because a native EventSource
// cannot set headers (design §2.2). The value is opaque, not a secret.
//
// A missing id is the pre-presence behavior: no registration, no touch, and
// the connection cannot make any device look online. An invalid id is treated
// the same way (logged, stream unaffected): presence is best-effort metadata,
// and a malformed header must not tear down an otherwise valid event stream.
func (s *Server) registerStreamDevice(r *http.Request, tenantID, sessionID uuid.UUID) func() {
	noop := func() {}
	deviceID := r.Header.Get("X-Keel-Device-ID")
	if deviceID == "" {
		deviceID = r.URL.Query().Get("deviceId")
	}
	if deviceID == "" {
		return noop
	}
	if err := notify.ValidateDeviceID(deviceID); err != nil {
		s.cfg.Logger.Warn("sse device id rejected",
			"err", err, "tenant_id", tenantID, "session_id", sessionID)
		return noop
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok || principal.AccountID == uuid.Nil {
		// The stream was admitted without an account principal (e.g. a local
		// unauthenticated deployment). There is no account to attribute the
		// device to, so registration is skipped rather than guessed.
		return noop
	}
	release := s.cfg.Hub.RegisterDevice(tenantID, principal.AccountID, sessionID, deviceID)
	s.touchNotificationDeviceLastSeen(tenantID, principal.AccountID, deviceID)
	return release
}

// touchNotificationDeviceLastSeen fires the throttled last_seen_at write.
// It is deliberately detached from the request context: the stream outlives
// the request setup, and the touch must not be cancelled by a client that
// disconnects a moment later. The SQL only writes when the stored value is
// older than five minutes, so reconnect storms collapse to one write.
func (s *Server) touchNotificationDeviceLastSeen(tenantID, accountID uuid.UUID, deviceID string) {
	if s.cfg.Store == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := s.cfg.Store.TouchNotificationDeviceLastSeen(ctx, tenantID, accountID, deviceID,
			time.Now().UTC()); err != nil {
			s.cfg.Logger.Warn("notification device last_seen touch failed",
				"err", err, "tenant_id", tenantID, "device_id", deviceID)
		}
	}()
}

// streamEvents is the SSE endpoint. It subscribes to the hub for wakeups and
// runs a keyset query after its cursor; Last-Event-ID resumes exactly where the
// client left off.
func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	after := parseAfter(r.Header.Get("Last-Event-ID"), r.URL.Query().Get("after"))
	// The stream carries the same tenant boundary as GET /events: a foreign or
	// missing session is a 404 before any SSE headers are written. Otherwise the
	// stream would answer 200 with an empty body and never end, which both
	// leaks the difference and holds a stream slot forever.
	if s.cfg.Events == nil {
		writeErr(w, http.StatusServiceUnavailable, errKernelUnwired)
		return
	}
	if _, err := s.cfg.Events.LoadEvents(r.Context(),
		kernel.Scope{TenantID: tenantID, SessionID: sessionID}, 0, 1); err != nil {
		writeEdgeError(w, err)
		return
	}
	if !s.cfg.Admitter.Allow() {
		delay := s.cfg.Admitter.Delay() / 1000
		if delay < 1 {
			delay = 1
		}
		w.Header().Set("Retry-After", strconv.FormatInt(delay, 10))
		writeErr(w, http.StatusTooManyRequests, errors.New("too many new streams"))
		return
	}
	release, ok := s.cfg.Scheduler.AcquireControl()
	if !ok {
		s.cfg.Metrics.AdmissionReject.Add(1)
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, errors.New("control stream capacity exhausted"))
		return
	}
	defer release()
	s.cfg.Metrics.StreamsActive.Add(1)
	defer s.cfg.Metrics.StreamsActive.Add(-1)
	s.cfg.Metrics.StreamsTotal.Add(1)

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, errors.New("streaming unsupported"))
		return
	}

	// Optional presence registration (change keel-notify-devices, #349 stage
	// 2): a stream that names its device makes that device online for the
	// management view, and online for THIS session for future delivery.
	// Registration happens only after the Flusher probe succeeds, so a
	// connection the server cannot stream never produces even a transient
	// online window. The release runs on every later exit path.
	releaseDevice := s.registerStreamDevice(r, tenantID, sessionID)
	defer releaseDevice()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	flusher.Flush()

	rc := http.NewResponseController(w)
	wake, cancel := s.cfg.Hub.Subscribe(tenantID, sessionID)
	defer cancel()
	// Token-level partials are an opt-in bypass: no id line, no persistence, no
	// effect on Last-Event-ID. A nil source (or no ?partials=1) keeps the
	// historical behavior byte for byte.
	//
	// The subscription is deferred until the COMPLETE backlog through a
	// committed watermark is written (issue #117 reviews). The resume snapshot
	// is the live UNCOMMITTED draft only (never a committed body: #759) and is
	// captured when the source is subscribed, so:
	//
	//   - subscribing before any backlog could hand the client a draft that
	//     the backlog itself is about to reset, and later deltas would append
	//     to the previous step;
	//   - subscribing after only the first page is not enough either: a
	//     boundary in a later page must be on the wire before the snapshot, or
	//     the boundary would reset it, leaving suffixes without a prefix.
	//
	// The snapshot is gated on the hub generation sampled with the watermark;
	// the watermark is read before the subscription and the backlog is written
	// up to it; anything committed after that is delivered as an ordinary
	// event by the main loop below (the wake subscription precedes both reads,
	// so no gap can be missed).
	wantPartials := r.URL.Query().Get("partials") == "1" && s.cfg.Partials != nil
	partialsReady := !wantPartials
	var partialCh <-chan PartialFrame
	var cancelPartials func()
	defer func() {
		if cancelPartials != nil {
			cancelPartials()
		}
	}()
	var partialWatermark int64
	// watermarkSet distinguishes "not read yet" from a session whose newest
	// seq is legitimately 0 (no events): a 0 watermark still means the backlog
	// is complete.
	watermarkSet := false
	// watermarkGen is the hub generation read together with the watermark. The
	// resume snapshot is only served if the source's epoch has not advanced
	// since; otherwise a frame published in between would be lost.
	var watermarkGen uint64
	// watermarkAttempts bounds the re-fix loop below: a continuously productive
	// stream may never quiesce, and an advisory preview must never delay the
	// committed backlog.
	watermarkAttempts := 0
	subscribePartials := func(watermark int64, epoch uint64) {
		if partialsReady {
			return
		}
		partialsReady = true
		ch, cancel := s.cfg.Partials.SubscribePartialsAt(tenantID, sessionID, watermark, epoch)
		cancelPartials = cancel
		partialCh = ch
	}
	var drainDone <-chan struct{}
	if s.cfg.Drain != nil {
		drainDone = s.cfg.Drain.Done()
	}

	exit := func(reason string, err error) {
		ctxErr := ""
		if r.Context().Err() != nil {
			ctxErr = r.Context().Err().Error()
		}
		if atomic.AddInt64(&sseExitLogs, 1) <= 50 {
			s.cfg.Logger.Warn("sse exit", "reason", reason, "err", err, "ctx", ctxErr, "after", after,
				"request_id", RequestIDFrom(r.Context()),
				"tenant_id", tenantID, "session_id", sessionID)
		}
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	// The SQLite liustack cdc/queue Follow watcher (same-process and
	// cross-process commits) is the primary signal. The timer is only a safety
	// net for a missed notification: a 30s sweep where cdc normally delivers
	// well within 1s and this timer only covers a watcher that could not
	// start.
	fallbackInterval := 5 * time.Second
	if s.cfg.Hub != nil && s.cfg.Hub.LocalWakeups() {
		fallbackInterval = 30 * time.Second
	}
	fallback := time.NewTimer(fallbackInterval)
	defer fallback.Stop()

	for {
		// The partial subscription waits for the backlog through a watermark
		// that is fixed BEFORE the subscription is taken (see the comment at
		// the declaration). The first iteration pins it; later iterations just
		// write what was committed after it.
		events, err := s.cfg.Store.LoadEvents(r.Context(), tenantID, sessionID, after, 200)
		if err != nil {
			if r.Context().Err() != nil {
				exit("load-client-gone", err)
				return
			}
			// A transient pool/statement timeout must not tear down the stream:
			// the client keeps its cursor and the next attempt resumes there.
			s.cfg.Logger.Warn("sse load retrying", "err", err)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			continue
		}
		// Before the very first page is written, fix the watermark at the
		// newest committed seq. Everything up to it is written by this loop;
		// the snapshot is taken only after that, so it can never seed text
		// from a later step than the last boundary this client has seen.
		if wantPartials && !watermarkSet {
			// The generation is sampled BEFORE the watermark read: a frame
			// published while the watermark is read (or anywhere afterwards,
			// up to the subscription) then counts as a change, so the resume
			// snapshot cannot carry text from a step the client has no
			// boundary for. Sampling it in this order only ever makes the
			// gate more conservative (a publish in the window withholds the
			// snapshot, and the queued deltas carry the preview).
			epoch := s.cfg.Partials.Epoch(tenantID, sessionID)
			var latest int64
			var err error
			if s.cfg.WatermarkRead != nil {
				latest, err = s.cfg.WatermarkRead(r.Context(), tenantID, sessionID)
			} else {
				latest, err = s.cfg.Store.LatestEventSeq(r.Context(), tenantID, sessionID)
			}
			if err != nil {
				// A transient read failure is not proof the session has no
				// events: subscribing now would deliver a resume snapshot
				// with no known watermark, letting a later boundary be
				// seeded into it. Retry until the watermark is known.
				s.cfg.Logger.Warn("sse watermark read retrying", "err", err)
				select {
				case <-r.Context().Done():
					return
				case <-time.After(250 * time.Millisecond):
				}
				continue
			}
			partialWatermark = latest
			watermarkSet = true
			watermarkGen = epoch
		}
		for _, ev := range events {
			frame := fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.Kind, ev.Payload)
			if err := setWriteDeadline(rc, 10*time.Second); err != nil {
				exit("deadline", err)
				return
			}
			if _, err := w.Write([]byte(frame)); err != nil {
				exit("write", err)
				return
			}
			after = ev.Seq
		}
		if len(events) > 0 {
			flusher.Flush()
			if !fallback.Stop() {
				select {
				case <-fallback.C:
				default:
				}
			}
			fallback.Reset(fallbackInterval)
		}
		// Subscribe once the backlog through the watermark is on the wire
		// (also when the page is empty, e.g. a reconnect whose cursor is
		// already caught up). The live draft snapshot is served only when the
		// hub's generation still matches the one read with the watermark: a
		// draft change or commit while the backlog was written moves the
		// generation, so the subscription is live-only (a stale draft is never
		// seeded; the watermark orders the backlog, it does not select text).
		//
		// When the generation moved, re-fix the watermark so newer events are
		// written by the next iteration before the next subscription attempt.
		// After a few attempts (a continuously productive stream may never
		// quiesce) subscribe live-only: an advisory gap is better than a stale
		// preview that contradicts the committed log.
		if !partialsReady && watermarkSet && after >= partialWatermark {
			switch {
			case s.cfg.Partials.Epoch(tenantID, sessionID) == watermarkGen:
				subscribePartials(partialWatermark, watermarkGen)
			case watermarkAttempts < 3:
				watermarkAttempts++
				watermarkSet = false
				continue
			default:
				// The generation is stale, so this subscription serves no
				// snapshot (SubscribePartialsAt compares it under the lock).
				subscribePartials(partialWatermark, watermarkGen)
			}
		}
		select {
		case <-r.Context().Done():
			exit("done", r.Context().Err())
			return
		case <-drainDone:
			// The durable log is the truth: flush what the client has not seen,
			// then tell it to reconnect elsewhere and close at drain rate.
			if err := s.drainStream(r.Context(), w, flusher, rc, tenantID, sessionID, &after); err != nil {
				exit("drain", err)
			}
			return
		case <-wake:
		case partial, ok := <-partialCh:
			if !ok {
				partialCh = nil
				continue
			}
			if err := setWriteDeadline(rc, 10*time.Second); err != nil {
				exit("partial-deadline", err)
				return
			}
			// No `id:` line: a partial must never move the client's resume
			// cursor. A reconnect replays committed events from the cursor; a
			// resume snapshot (also id-less) may precede them only when there
			// is no backlog to write first.
			frame := "event: " + partial.Event + "\ndata: " + string(partial.Data) + "\n\n"
			if _, err := w.Write([]byte(frame)); err != nil {
				exit("partial-write", err)
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			if err := setWriteDeadline(rc, 10*time.Second); err != nil {
				exit("heartbeat-deadline", err)
				return
			}
			if _, err := w.Write([]byte(": heartbeat\n\n")); err != nil {
				exit("heartbeat-write", err)
				return
			}
			flusher.Flush()
		case <-fallback.C:
			// Safety net: a dropped NOTIFY costs at most one fallback interval.
		}
	}
}

// setWriteDeadline bounds one SSE write. ErrNotSupported means a middleware
// wrapper hides the underlying writer; that is a deployment bug, but SSE must
// keep working, so it is tolerated here (the file path fails loudly instead).
func setWriteDeadline(rc *http.ResponseController, d time.Duration) error {
	err := rc.SetWriteDeadline(time.Now().Add(d))
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

// upload accepts a raw body (Content-Type = mime) or multipart/form-data with a
// single "file" part, spools it, and returns the file id/url.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	release, ok := s.cfg.Scheduler.Acquire(stream.ClassOf(r.ContentLength))
	if !ok {
		s.cfg.Metrics.AdmissionReject.Add(1)
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, errors.New("upload capacity exhausted"))
		return
	}
	defer release()

	mime := r.Header.Get("Content-Type")
	if strings.HasPrefix(mime, "multipart/form-data") {
		// A multipart body has no single file size the quota middleware can
		// pre-check (and a chunked one has no Content-Length at all). Bound the
		// whole body with an envelope allowance so a file exactly MaxUpload still
		// fits, then judge the file itself by its declared size.
		r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUpload+multipartEnvelopeAllowance)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeMultipartReadError(w, err)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeMultipartReadError(w, err)
			return
		}
		defer file.Close()
		if header.Size > s.cfg.MaxUpload {
			writeErr(w, http.StatusRequestEntityTooLarge,
				fmt.Errorf("file is %d bytes; the upload limit is %d bytes", header.Size, s.cfg.MaxUpload))
			return
		}
		if s.cfg.Quota != nil {
			if _, err := s.cfg.Quota.AdmitStorage(r.Context(), tenantID, header.Size); err != nil {
				if !quota.WriteError(w, err) {
					writeErr(w, 500, err)
				}
				return
			}
		}
		if mime == "" || strings.HasPrefix(mime, "multipart/") {
			mime = header.Header.Get("Content-Type")
		}
		meta, err := s.cfg.Uploader.Put(r.Context(), tenantID, mime, file)
		if err != nil {
			writeUploadError(w, err)
			return
		}
		s.writeFileMeta(w, meta)
		return
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	if r.ContentLength < 0 {
		// A chunked raw body has no size the quota path can admit before bytes
		// are stored. Multipart is the supported chunked shape (it is bounded by
		// MaxUpload and its file size is checked after parsing); refusing here is
		// honest rather than silently skipping the tenant ceiling.
		writeErr(w, http.StatusLengthRequired,
			errors.New("raw uploads require Content-Length; use multipart/form-data for a chunked body"))
		return
	}
	if s.cfg.Quota != nil {
		if _, err := s.cfg.Quota.AdmitStorage(r.Context(), tenantID, r.ContentLength); err != nil {
			if !quota.WriteError(w, err) {
				writeErr(w, 500, err)
			}
			return
		}
	}
	meta, err := s.cfg.Uploader.Put(r.Context(), tenantID, mime, http.MaxBytesReader(w, r.Body, s.cfg.MaxUpload))
	if err != nil {
		writeUploadError(w, err)
		return
	}
	s.writeFileMeta(w, meta)
}

// writeUploadError maps an oversized upload onto 413 instead of the generic
// 500. Both bounds produce the same answer: the HTTP reader's MaxBytesError
// (multipart or raw body) and blob.Uploader's own ErrTooLarge (a direct store
// caller with a smaller MaxBytes).
func writeUploadError(w http.ResponseWriter, err error) {
	if uploadTooLarge(err) {
		writeErr(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	writeErr(w, 500, err)
}

// writeMultipartReadError keeps a malformed multipart body a 400 (the client
// sent a bad request) while the size bound stays a 413.
func writeMultipartReadError(w http.ResponseWriter, err error) {
	if uploadTooLarge(err) {
		writeErr(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	writeErr(w, http.StatusBadRequest, err)
}

func uploadTooLarge(err error) bool {
	var maxBytes *http.MaxBytesError
	return errors.Is(err, blob.ErrTooLarge) || errors.As(err, &maxBytes)
}

func (s *Server) writeFileMeta(w http.ResponseWriter, meta store.BlobMeta) {
	writeJSON(w, 201, map[string]any{
		"fileId":  meta.BlobID,
		"url":     "/v1/files/" + meta.BlobID.String(),
		"size":    meta.Size,
		"mime":    meta.Mime,
		"sha256":  hex.EncodeToString(meta.SHA256),
		"storage": meta.Storage,
		"chunks":  meta.Chunks,
		// Thumbnail lifecycle (keel-ga §5): the upload answers immediately with
		// status pending for a supported image; the client polls this URL.
		"thumbStatus":  meta.ThumbStatus,
		"thumbnailUrl": "/v1/files/" + meta.BlobID.String() + "/thumbnail",
	})
}

func (s *Server) fileMeta(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad file id: %w", err))
		return
	}
	meta, err := s.cfg.Store.BlobMetaOf(r.Context(), tenantID, id)
	if err != nil {
		status := 500
		if errors.Is(err, store.ErrNoBlob) {
			status = 404
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"fileId": meta.BlobID, "size": meta.Size, "mime": meta.Mime,
		"sha256": hex.EncodeToString(meta.SHA256), "storage": meta.Storage,
		"chunks": meta.Chunks, "complete": meta.Complete,
		"wireLength":   blob.WireLen(meta.Size),
		"thumbStatus":  meta.ThumbStatus,
		"thumbnailUrl": "/v1/files/" + meta.BlobID.String() + "/thumbnail",
	})
}

// fileThumbnail serves the generated 320px preview. Statuses are explicit so a
// client can distinguish "not an image" from "still working" from "failed":
//
//	200 image/png   thumbnail ready (bytes stream through the normal blob path)
//	202             generation pending; poll again
//	404             no blob for this tenant, or no thumbnail is applicable
//	409             generation failed permanently (or ready but not readable)
//
// It never answers 500 for a not-ready state, and it carries the same tenant
// predicate as every other file route.
func (s *Server) fileThumbnail(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad file id: %w", err))
		return
	}
	meta, err := s.cfg.Store.BlobMetaOf(r.Context(), tenantID, id)
	if err != nil {
		status := 500
		if errors.Is(err, store.ErrNoBlob) {
			status = 404
		}
		writeErr(w, status, err)
		return
	}
	switch meta.ThumbStatus {
	case store.ThumbPending:
		writeJSON(w, http.StatusAccepted, map[string]any{
			"status": store.ThumbPending, "fileId": meta.BlobID,
		})
		return
	case store.ThumbFailed:
		writeJSON(w, http.StatusConflict, map[string]any{
			"status": store.ThumbFailed, "fileId": meta.BlobID,
			"error": "thumbnail generation failed",
		})
		return
	case store.ThumbReady:
		// fall through to the bytes
	case store.ThumbNone:
		writeErr(w, 404, errors.New("no thumbnail for this blob"))
		return
	default:
		writeErr(w, 404, errors.New("no thumbnail for this blob"))
		return
	}
	if meta.ThumbBlobID == nil {
		writeErr(w, http.StatusConflict, errors.New("thumbnail is marked ready but has no object"))
		return
	}
	thumb, err := s.cfg.Store.BlobMetaOf(r.Context(), tenantID, *meta.ThumbBlobID)
	if err != nil {
		status := 500
		if errors.Is(err, store.ErrNoBlob) {
			status = 404
		}
		writeErr(w, status, err)
		return
	}
	if !thumb.Complete {
		writeErr(w, http.StatusConflict, errors.New("thumbnail is not complete"))
		return
	}
	if !s.cfg.Admitter.Allow() {
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, errors.New("too many new streams"))
		return
	}
	class := stream.ClassOf(thumb.Size)
	release, ok := s.cfg.Scheduler.Acquire(class)
	if !ok {
		s.cfg.Metrics.AdmissionReject.Add(1)
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, errors.New("stream capacity exhausted"))
		return
	}
	defer release()
	s.cfg.Metrics.StreamsActive.Add(1)
	defer s.cfg.Metrics.StreamsActive.Add(-1)
	s.cfg.Metrics.StreamsTotal.Add(1)

	h := w.Header()
	h.Set("Content-Type", thumb.Mime)
	h.Set("Content-Length", strconv.FormatInt(thumb.Size, 10))
	h.Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(200)
	guard := stream.NewGuard(w, stream.GuardConfig{Limiter: s.cfg.Limiter})
	n, err := s.cfg.Blobs.StreamRaw(r.Context(), tenantID, thumb.BlobID, thumb, guard, 0, 0)
	guard.Close()
	s.cfg.Metrics.BytesSent.Add(n)
	if err != nil {
		s.cfg.Logger.Error("thumbnail stream failed", "file", id, "err", err)
		panic(http.ErrAbortHandler)
	}
}

// file streams a blob as raw bytes or base64. Raw supports standard Range;
// base64 uses the client's wire offset (multiple of 4) so a resumed stream
// continues the same base64 sequence.
func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad file id: %w", err))
		return
	}
	meta, err := s.cfg.Store.BlobMetaOf(r.Context(), tenantID, id)
	if err != nil {
		status := 500
		if errors.Is(err, store.ErrNoBlob) {
			status = 404
		}
		writeErr(w, status, err)
		return
	}
	asBase64 := r.URL.Query().Get("format") == "base64"

	if !s.cfg.Admitter.Allow() {
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, errors.New("too many new streams"))
		return
	}
	class := stream.ClassOf(meta.Size)
	if asBase64 {
		class = stream.ClassOf(blob.WireLen(meta.Size))
	}
	release, ok := s.cfg.Scheduler.Acquire(class)
	if !ok {
		s.cfg.Metrics.AdmissionReject.Add(1)
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, errors.New("stream capacity exhausted"))
		return
	}
	defer release()
	s.cfg.Metrics.StreamsActive.Add(1)
	defer s.cfg.Metrics.StreamsActive.Add(-1)
	s.cfg.Metrics.StreamsTotal.Add(1)

	h := w.Header()
	h.Set("Accept-Ranges", "bytes")
	h.Set("Cache-Control", "private, max-age=3600")
	// A blob is user content. Never let a browser sniff it into a document, and
	// never let a top-level navigation render it inline on the app origin: an
	// SVG (or a mislabelled upload) must download instead of executing. Image
	// subresources (<Image>) ignore Content-Disposition, so avatars still paint.
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", "attachment")
	if meta.Mime != "" {
		h.Set("Content-Type", meta.Mime)
	}

	if asBase64 {
		total := blob.WireLen(meta.Size)
		off := parseAfter(r.Header.Get("Last-Event-ID"), r.URL.Query().Get("offset"))
		if off > total || off%4 != 0 {
			writeErr(w, 416, fmt.Errorf("invalid wire offset %d", off))
			return
		}
		h.Set("Content-Length", strconv.FormatInt(total-off, 10))
		status := 200
		if off > 0 {
			status = http.StatusPartialContent
			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, total-1, total))
			s.cfg.Metrics.Resumes.Add(1)
		}
		w.WriteHeader(status)
		guard := stream.NewGuard(w, stream.GuardConfig{Limiter: s.cfg.Limiter})
		n, err := s.cfg.Blobs.StreamBase64(r.Context(), tenantID, id, meta, guard, off)
		guard.Close()
		s.cfg.Metrics.BytesSent.Add(n)
		s.cfg.Metrics.ChunksFetched.Add((meta.Size + store.ChunkSize - 1) / store.ChunkSize)
		if err != nil {
			// Headers are gone; abort the connection without a second response.
			s.cfg.Logger.Error("file base64 stream failed", "file", id, "err", err)
			panic(http.ErrAbortHandler)
		}
		return
	}

	start, end := int64(0), meta.Size-1
	status := 200
	if rng := r.Header.Get("Range"); rng != "" {
		parsedStart, parsedEnd, ok := parseRange(rng, meta.Size)
		if !ok {
			h.Set("Content-Range", fmt.Sprintf("bytes */%d", meta.Size))
			writeErr(w, 416, errors.New("invalid range"))
			return
		}
		start, end = parsedStart, parsedEnd
		status = http.StatusPartialContent
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, meta.Size))
		s.cfg.Metrics.Resumes.Add(1)
	}
	h.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(status)
	guard := stream.NewGuard(w, stream.GuardConfig{Limiter: s.cfg.Limiter})
	n, err := s.cfg.Blobs.StreamRaw(r.Context(), tenantID, id, meta, guard, start, end-start+1)
	guard.Close()
	s.cfg.Metrics.BytesSent.Add(n)
	if err != nil {
		s.cfg.Logger.Error("file raw stream failed", "file", id, "err", err)
		panic(http.ErrAbortHandler)
	}
}

// parseRange parses "bytes=start-end" (single range only).
func parseRange(v string, size int64) (int64, int64, bool) {
	if !strings.HasPrefix(v, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(v, "bytes=")
	if strings.Contains(spec, ",") {
		return 0, 0, false
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	if parts[0] == "" {
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true
}

func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, http.ErrBodyReadAfterClose) {
			return errors.New("body closed")
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	// Encode field by field into a buffer instead of one json.Marshal call on
	// the whole document (issue #680); the bytes are identical to
	// json.Marshal(body). The complete encoded response is still buffered
	// before the status line so a marshal failure answers 500 like the
	// historical json.Marshal path (review P3) and cannot leave a partial body.
	//
	// The buffer therefore holds one full copy of the encoded response. The
	// unbounded session event list bypasses writeJSON via streamingEventList;
	// several remaining writeJSON callers (externalList, getTenantUsage,
	// pendingInputs, media/chat raw) are unbounded or can stay large: no LIMIT
	// on ListExternalSessions / full-group SumUsage; bodies are buffered whole,
	// same as before #680, and are not a streaming path.
	var buf bytes.Buffer
	if err := writeJSONStream(&buf, body); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func writeErr(w http.ResponseWriter, status int, err error) {
	if err != nil && errors.Is(err, store.ErrUnsupported) {
		// A storage seam the selected backend does not implement is a 501, not
		// a generic 500: the route exists but this deployment cannot serve it.
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error": "this deployment does not support the requested capability on its storage backend",
		})
		return
	}
	// An error message is composed by hand somewhere; masking credential-shaped
	// substrings here keeps a future `fmt.Errorf("... %s", key)` from becoming
	// a response-body leak. The status still carries the classification.
	writeJSON(w, status, map[string]any{"error": logsafe.Redact(err.Error())})
}

// writeErrCode is writeErr plus a stable machine-readable code. Routes whose
// failure classes share one status (413 for "too large" and "out of storage";
// 400 for three different URL refusals) use it so a client never has to parse
// the prose to pick the right remedy. The prose still goes through
// logsafe.Redact, and a storage seam the backend cannot serve still answers 501.
func writeErrCode(w http.ResponseWriter, status int, code string, err error) {
	if err != nil && errors.Is(err, store.ErrUnsupported) {
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error": "this deployment does not support the requested capability on its storage backend",
			"code":  code,
		})
		return
	}
	message := ""
	if err != nil {
		message = logsafe.Redact(err.Error())
	}
	writeJSON(w, status, map[string]any{"error": message, "code": code})
}
