# Design: keel-durable-triggers-embedding

## A. Durable trigger definitions

### A1. Schema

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
  owner text NOT NULL,             -- builtin | plugin:<id> | pack:<id> | user:<account-uuid>
  idempotency text NOT NULL,       -- window | caller
  max_concurrent integer NOT NULL DEFAULT 1,
  catch_up integer NOT NULL DEFAULT 3,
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

`trigger_state` stays the durable catch-up cursor. `trigger_engine_leases` holds one row
per tenant (`holder`, `expires_at`, `heartbeat_at`) and is the only scheduler ownership
fact. No webhook secret value is stored: only the environment variable name. The secret is
resolved at fire time and never serialized.

### A2. CRUD and ownership

```
GET    /v1/triggers            list definitions + status (trigger.read)
POST   /v1/triggers            create (trigger.manage)
GET    /v1/triggers/{id}       definition + status (trigger.read)
PATCH  /v1/triggers/{id}       update incl. enabled, expectedRevision (trigger.manage)
DELETE /v1/triggers/{id}       delete definition and cursor (trigger.manage)
POST   /v1/triggers/{id}/fire  existing manual/webhook fire
```

- Validation reuses the trigger rules: kind, schedule parse, prompt non-empty, Bot exists
  in the tenant and is not archived, webhook requires a secret env name, interval/cron
  require a schedule. `expectedRevision` makes updates optimistic-concurrency safe (409 on
  mismatch).
- `owner` is server-set: `user:<account>` from the API caller, `plugin:<id>` / `pack:<id>`
  from the declaration path, `builtin` for host-seeded definitions. It is immutable. A
  pack-owned definition may be paused by a user (`enabled=false`); the pack three-way diff
  treats that as a user edit.
- Create/update/delete and enable/disable are audited with actor, owner, revision and the
  effect. A delete removes the definition and its cursor; an in-flight fire finishes under
  its existing idempotency key, and no new window is scheduled.
- No secret is returned by list/get; `webhookSecretEnv` is public, the value is not.

### A3. Engine

- At boot the engine loads all enabled definitions from the database, then applies
  create/update/delete notifications (with a periodic reconciliation as the backstop).
  There is no separately registered in-process definition for product use.
- Exactly one scheduler per tenant is active: a process acquires the `trigger_engine_leases`
  row with a short TTL (heartbeat well inside the TTL) and renews it. A lost lease stops
  scheduling immediately; a new holder takes over and continues from `trigger_state`.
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

### A4. Declarations and quota

- Plugin and pack declarations call the same create/update service with their owner. A
  sidecar plugin's `provides.triggers` ids are declared into definitions at activation;
  deleting the plugin/pack disables or removes its definitions according to the pack
  uninstall policy.
- Every fire consumes the existing model/run quota; `maxConcurrent` is the per-trigger
  bound. Usage/cost is visible through the existing usage ledger and provider telemetry,
  keyed by tenant/Bot/session/run. The trigger status exposes fires/failures/dedupes/
  throttled/skipped/lastStatus/lastError and the definition revision.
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
    RequestID    string   // idempotency/metering correlation
}

type EmbeddingResult struct {
    Vectors     [][]float32
    ProviderID  string
    ModelID     string
    ModelVersion string
    Dimension   int
    Usage       struct{ Inputs, InputTokens int64 }
}
```

Bounds: at most 256 inputs and 1 MiB of UTF-8 text per request; dimension 1–8192. The
result order matches the input order; a partial batch is a failure, not a shorter vector
list. `dimension_mismatch`, `model_not_found`, `model_version_mismatch`, `batch_too_large`,
`timeout`, `embedding_unavailable`, `policy_denied` and `invalid_request` are typed;
truncating or zero-padding a vector is forbidden. Error messages do not echo input text.

### B2. Providers and local runtime

- A provider plugin declares the `embedding` provider type and serves the
  `embedding.create` feature port. The provider instance selects the adapter:
  - **local**: the plugin supervises `llama-server` (llama.cpp, GGUF, CPU) on loopback,
    exposing an OpenAI-compatible `/v1/embeddings`. Keel does not bundle weights, does not
    auto-download a model, and does not pretend a model exists: the model path is explicit
    configuration, and an absent model fails closed. ONNX Runtime is deferred; CGO/bundled
    runtimes are not added in v1.
  - **cloud**: any OpenAI-compatible `/v1/embeddings` endpoint, with the credential through
    the existing `CredentialRef` (`${NAME}`/`env:`/`secret:`); no long-lived key in config.
- The adapter reports the actual model id, dimension and version. The host does not assume
  that two models with the same name share a dimension.
- There is no automatic local→cloud fallback. A fallback is allowed only when the provider
  instance explicitly configures it, because sending text to the cloud is a privacy
  decision, not a retry detail.

### B3. Exposure and metering

- The port is exposed as the product tool `embedding` with the closed action `create`.
  It is not one of the 11 builtin tools; it is registered only when an embedding provider
  is configured, requires `model.invoke`, and only reaches a Bot whose harness whitelist
  includes it. An unconfigured provider returns a typed refusal, not a fabricated vector.
- `POST /v1/embeddings` exposes the same contract to a trusted service caller (human
  session or bot key), with the same permission and the same request/response shape. This
  is the path for a companion such as Lens Core; it is not a new identity or a service
  token. In-process plugins call the port directly; sidecar plugins use the API/tool
  rather than a new cross-process RPC.
- Every call records a usage row (provider, model, dimension, version, input count, input
  tokens, tenant/Bot/session/tool-call/request id) and a provider telemetry span. It stores
  no input text and no vectors. Existing model quota applies; if no quota is configured,
  the batch/byte bounds above are the hard limit. No price is invented; cost belongs to
  the provider/telemetry layer.
- Keel does not persist vectors; the caller owns its index. A model/dimension/version
  change is a new index on the caller side, not an in-place mutation.

### B4. Lens transition

- Until this change lands, Lens Core may run a local adapter implementing the same
  request/response contract (mock or local); once Keel's port/API lands it switches to
  Keel and deletes the temporary adapter. There is no long-term dual track.
- Lens definitions of periodic work are recreated through the trigger API; the temporary
  scheduler is stopped before the Keel scheduler is enabled in the same deployment.
