# Design: keel-durable-triggers-embedding

## A. Durable trigger definitions

### A1. Canonical definition and storage

`TriggerSpec` (already the wire vocabulary in `internal/harnessext/triggers.go`) is the
single definition schema. A durable definition is `TriggerSpec` plus one new field,
`idempotency` (`window` for interval/cron, `caller` for webhook/manual), plus the
server-managed metadata (`owner`, `revision`, `created_by`/`created_at`/`updated_at`). The
SQL names below are the storage projection of those fields (`catch_up` is `catchUpLimit`,
etc.); there is no second public schema and no parallel field list to drift.

```sql
trigger_definitions (
  tenant_id uuid NOT NULL,
  id text NOT NULL,
  kind text NOT NULL,              -- interval | cron | webhook
  schedule text NOT NULL DEFAULT '',
  prompt text NOT NULL,
  bot_id text NOT NULL,
  session_id text NOT NULL DEFAULT '',
  enabled boolean NOT NULL DEFAULT true,
  owner text NOT NULL,             -- builtin | pack:<id> | user:<account-uuid>
  idempotency text NOT NULL,       -- window | caller (new TriggerSpec field)
  max_concurrent integer NOT NULL DEFAULT 1, -- maxConcurrent
  catch_up integer NOT NULL DEFAULT 3,       -- catchUpLimit
  max_attempts integer NOT NULL DEFAULT 3,
  retry_backoff_ms bigint NOT NULL DEFAULT 250,
  webhook_secret_env text NOT NULL DEFAULT '',
  webhook_tolerance_sec integer NOT NULL DEFAULT 300,
  revision bigint NOT NULL DEFAULT 1,
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id)
)
```

`trigger_state` is the durable catch-up cursor on PostgreSQL, the only v1 backend that
provides it. SQLite creates the same logical tables and enforces tenant scoping in the
store queries (SQLite has no RLS), but reports `triggers.catchup=false`, marks definitions
with `catchup=unsupported`, and resumes from the current window after a restart; it MUST
NOT fabricate catch-up or skipped audit. `trigger_engine_leases` holds one row per tenant
(`holder`, `expires_at`, `heartbeat_at`) and is the only scheduler ownership fact. No
webhook secret value is stored: only the environment variable name. The secret is resolved
at fire time and never serialized.

### A2. CRUD, ownership and declarations

```
GET    /v1/triggers            list definitions + status (trigger.read)
POST   /v1/triggers            create (trigger.manage)
GET    /v1/triggers/{id}       definition + status (trigger.read)
PATCH  /v1/triggers/{id}       update incl. enabled, expectedRevision (trigger.manage)
DELETE /v1/triggers/{id}       delete definition and cursor (trigger.manage)
POST   /v1/triggers/{id}/fire  existing manual/webhook fire
```

All six routes are added to the accessgate matrix (`ModeTenantKey`, the same keys the
existing trigger routes use). Validation reuses the trigger rules: kind, schedule parse,
prompt non-empty, Bot exists in the tenant and is not archived, webhook requires a secret
env name, interval/cron require a schedule and `idempotency=window`; webhook/manual require
`idempotency=caller`. `catchUpLimit`, `maxAttempts`, `retryBackoffMs`, `maxConcurrent` and
`webhookToleranceSec` are the existing `TriggerSpec` names and keep their existing bounds.
`expectedRevision` makes updates optimistic-concurrency safe (409 on mismatch).

`owner` is server-set and immutable: `user:<account>` for an API caller, `pack:<id>` for a
pack template applied by the host, `builtin` for host-seeded definitions. A sidecar plugin
does not write definitions in v1. The manifest's `provides.triggers` ids remain a static
inventory claim and are not consumed into definitions; `plugin:<id>` is reserved and MUST
NOT be written in v1. A pack-owned definition may be paused by a user
(`enabled=false`); the pack three-way diff treats that as a user edit.

Create/update/delete and enable/disable are audited with actor, owner, revision and the
effect. A delete removes the definition and its cursor; an in-flight fire finishes under
its existing idempotency key, and no new window is scheduled. No secret is returned by
list/get; `webhookSecretEnv` is public, the value is not.

### A3. Engine

- At boot the engine loads all enabled definitions from the database, then applies
  create/update/delete notifications (with periodic reconciliation as the backstop). There
  is no separately registered in-process definition for product use.
- Exactly one scheduler per tenant is active: a process acquires the `trigger_engine_leases`
  row with a short TTL (heartbeat well inside the TTL) and renews it. A lost lease stops
  scheduling immediately; on a backend with a durable catch-up cursor (PostgreSQL) a new
  holder continues from `trigger_state`, while SQLite resumes at the current window.
  Fires are already idempotent per window/key, so a brief overlap cannot commit twice.
- Catch-up uses the existing bounded `catch_up`/window policy; older missed windows are
  coalesced and audited as skipped. Manual and webhook fires never catch up.
- `maxConcurrent` still refuses excess fires with the existing bounded-busy error; the
  definition supplies the value.
- A definition whose Bot is missing/archived fails closed at fire time with the existing
  typed error; the definition remains visible with a failure status, never silently
  reassigned to another Bot.
- The in-process `Register` primitive is retired for product paths; tests may use a
  store-backed double. No compatibility shim keeps both scheduler sources alive.

### A4. Pack declarations, quota and Lens transition

- Product-pack `templates.schedules` calls the same create service with `owner=pack:<id>`
  during pack apply (the pack three-way diff owns updates/uninstall). Deleting the pack
  disables or removes its definitions according to the pack uninstall policy.
- Every fire consumes the existing run admission quota and `maxConcurrent` is the per-trigger
  bound. Usage/cost is visible through the existing usage ledger and provider telemetry,
  keyed by tenant/Bot/session/run. The trigger status exposes
  fires/failures/dedupes/throttled/skipped/lastStatus/lastError, `catchup`
  (`ok|unsupported`), and the definition revision.
- Lens replaces its temporary scheduler with these definitions; it does not import
  scheduler state, and both schedulers must not run in the same deployment. Definitions
  are recreated from Lens configuration through the API.

## B. Embedding feature port

### B1. Contract

```go
type EmbeddingRequest struct {
    ProviderID   string   // provider instance
    ModelID      string   // wire model
    Inputs       []string // order preserved
    Dimension    int      // 0 = model default
    ModelVersion string   // optional expected version/index tag
    BatchSize    int      // optional internal chunking hint
    RequestID    string   // required for the API; tool calls get a host-generated id
    Fallback     *EmbeddingFallback // optional per-request override, only if configured
}

type EmbeddingFallback struct {
    ProviderID string // explicitly configured cloud fallback target
}

type EmbeddingResult struct {
    Vectors      [][]float32
    ProviderID   string // provider instance that actually served the vectors
    ModelID      string
    ModelVersion string
    Dimension    int
    Usage        struct{ Inputs, InputTokens int64 }
    Fallback     *EmbeddingFallbackUsed // nil when no fallback ran
}

type EmbeddingFallbackUsed struct {
    FromProviderID string
    Reason         string // bounded, non-secret
}
```

Bounds: at most 256 inputs and 1 MiB of UTF-8 text per request; dimension 1–8192. The
result order matches the input order; a partial batch is a failure, not a shorter vector
list. `dimension_mismatch`, `model_not_found`, `model_version_mismatch`, `batch_too_large`,
`timeout`, `embedding_unavailable`, `policy_denied` and `invalid_request` are typed;
truncating or zero-padding a vector is forbidden. Error messages do not echo input text.

`requestId` is the metering/idempotency key: a replay with the same `requestId` records at
most one usage row; vectors may be recomputed, but a replay must not double-count. The API
requires it; the model tool always supplies a host-generated one.

### B2. Providers and local runtime

- A provider plugin MAY declare the `embedding` provider type and the
  `embedding.create` feature port as metadata, but v1 adapters are host code selected by a
  configured provider instance; no feature-port RPC is exposed. The instance selects:
  - **local**: host-supervised `llama-server` (llama.cpp, GGUF, CPU) on loopback, exposing
    an OpenAI-compatible `/v1/embeddings`. The instance configuration names `binaryPath`
    and `modelPath`. Keel core does not bundle and does not auto-download either the binary
    or the weights; an absent path fails closed. A distribution (for example `keel-lens`)
    MAY ship both, but their presence is configuration, not a Keel download. ONNX Runtime
    is deferred; CGO/bundled runtimes are not added in v1.
  - **cloud**: any OpenAI-compatible `/v1/embeddings` endpoint, with the credential through
    the existing `CredentialRef` (`${NAME}`/`env:`/`secret:`); no long-lived key in config.
  - An instance declared only by a sidecar plugin, not a host adapter, fails with
    `feature_port_not_served` (`embedding_unavailable` subtype) and never attempts RPC.
- The adapter reports the actual model id, dimension and version. The host does not assume
  that two models with the same name share a dimension.
- There is no automatic local→cloud fallback. A fallback is allowed only when the provider
  instance explicitly configures a fallback `providerId`; a per-request `Fallback` is
  honored only when that instance allows it, because sending text to the cloud is a privacy
  decision, not a retry detail. A fallback result sets `providerId` to the serving provider
  and records `fallback.fromProviderId`; the usage row is attributed to the serving
  provider and the audit records the fallback.

### B3. Exposure and metering

- The port is exposed as the product tool `embedding` with the closed action `create`. It
  is not one of the 11 builtin tools; it is registered only when an embedding provider is
  configured, requires `model.invoke`, and only reaches a Bot whose harness whitelist
  includes it. An unconfigured provider returns a typed refusal, not a fabricated vector.
- `POST /v1/embeddings` exposes the same contract to a trusted service caller (human
  session or bot key), with the same permission and the same request/response shape. This
  is the path for a companion such as Lens Core; it is not a new identity or a service
  token. In-process plugins call the port directly; a caller outside the host process uses
  `POST /v1/embeddings`, not a new cross-process RPC. The route is registered in the accessgate matrix with
  `model.invoke`.
- Every call records one row in `embedding_usage`:
  `(tenant_id, request_id, provider, model, model_version, dimension, input_count,
  input_tokens, bot_id, session_id, tool_call_id, created_at)`. Bot/session/tool-call are
  nullable for a service caller that has no session; the request id is always present. It stores no input text and
  no vectors. There is no model quota to apply (current quotas are run concurrency, event
  rate, stream/bandwidth and stored bytes); v1 enforces the batch/byte bounds and records
  usage for a future quota. No price is invented; cost belongs to the provider/telemetry
  layer.
- Keel does not persist vectors; the caller owns its index. A model/dimension/version
  change is a new index on the caller side, not an in-place mutation.

### B4. Lens transition

- Until this change lands, Lens Core may run a local adapter implementing the same
  request/response contract (mock or local); once Keel's port/API lands it switches to
  Keel and deletes the temporary adapter. There is no long-term dual track.
- Lens definitions of periodic work are recreated through the trigger API; the temporary
  scheduler is stopped before the Keel scheduler is enabled in the same deployment.
