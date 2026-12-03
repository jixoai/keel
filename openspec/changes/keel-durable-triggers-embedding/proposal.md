# Proposal: keel-durable-triggers-embedding

## Why

Lens needs periodic work (GEO probes, GitHub sync, bid-document scans, weekly/monthly
reports) and embeddings (default local, cloud optional). Today Keel triggers exist only as
in-process plugin registrations with a durable catch-up cursor: there is no create/update
API for product triggers, product-pack schedules cannot be declared, and the engine has no
database source of truth for definitions. For embeddings, `modelprovider` has the `embedding`
provider-type vocabulary but no `embedding.create` runtime port, no local adapter and no
metering. Lens would otherwise build a second scheduler and embedding stack, which violates
the "strong dependency on Keel" premise.

This change makes trigger definitions durable and queryable in Keel, and makes embeddings
a provider feature port with a stable call contract. It adds no dynamic plugin runtime:
definitions are rows, adapters are static providers, and external services own only
ephemeral state.

## What Changes

### A. Durable trigger definitions

- Add a DB-backed trigger definition (`tenant`, `bot`, `kind`, `schedule`, `prompt`,
  `enabled`, `owner`, `idempotency`, `maxConcurrent`, `catchUpLimit`, `maxAttempts`,
  `retryBackoffMs`, `sessionId`, `webhookSecretEnv`, `webhookToleranceSec`, revision) with
  list/get/create/update/delete and enable/disable. The wire shape is the existing
  `TriggerSpec` plus one explicit `idempotency` field (`window|caller`); the database
  columns are its storage projection, not a second public schema.
- The engine loads enabled definitions from the database at boot and on change; the
  in-process registration path is retired for product use. Exactly one scheduler per
  tenant holds a DB lease; fires remain idempotent so a brief overlap cannot double-commit.
- Fire reuses the existing durable/idempotent/audit/task-card/ownership behavior. Add
  per-trigger cost visibility through the existing usage ledger and provider
  telemetry.
- Definition writers in v1 are the user API (`owner=user:<account>`), product-pack
  templates (`owner=pack:<id>`) and builtin seeding (`owner=builtin`). Sidecar plugins do
  not declare definitions in v1. The manifest's `provides.triggers` ids remain a static
  inventory claim and are **not** consumed into definitions; a plugin-owned declaration
  payload/auth contract is deferred. The `plugin:<id>` owner value is reserved and MUST NOT
  be written in v1.

### B. Embedding feature port

- Add an `embedding.create` feature port: batched inputs, model/dimension/version
  metadata, typed errors, usage counts and a `requestId` correlation/idempotency key.
- Add provider adapters: a local adapter and a cloud (OpenAI-compatible `/v1/embeddings`)
  adapter. The local runtime is a supervised `llama-server` (llama.cpp, GGUF, CPU) on
  loopback behind the provider plugin. Keel core does not bundle or auto-download model
  weights **or** the `llama-server` binary: the provider configuration names both paths and
  the adapter fails closed if either is absent. A distribution such as `keel-lens` MAY ship
  them, but Keel core never fetches them. ONNX is not the v1 runtime.
- Expose the port as a product tool `embedding` (action `create`) and a
  `POST /v1/embeddings` API for trusted service callers; it is **not** one of the 11
  builtin tools. Only registered when an embedding provider is configured.
- Record every call in a dedicated `embedding_usage` table with provider, model,
  model version, dimension, input count, input tokens, tenant, Bot, session,
  tool-call/request id; emit provider telemetry. Keel does **not** persist input text or
  vectors. There is no existing model quota to apply (the current quota dimensions are run
  concurrency, event rate, stream/bandwidth and stored bytes); v1 uses the hard batch/byte
  bounds and records usage for future quota work. No price is invented.
- Lens MAY use a temporary local scheduler/embedding adapter against this contract until
  the change lands, then switches to Keel; there is no long-term dual track.

## Capabilities

### New Capabilities

- `trigger-definitions`: durable trigger CRUD, database-sourced engine, single scheduler
  lease, idempotent fire, owner model and cost visibility.
- `embedding-port`: `embedding.create` contract, local/cloud adapters, product tool/API
  exposure, usage metering and typed failure behavior.

### Modified Capabilities

- `harness-core`: the trigger dedupe/catch-up and concurrency/ownership requirements gain
  the database-backed definition source and the per-tenant scheduler lease. The precise
  delta is in `specs/harness-core/spec.md`.
- `plugin-system`: the lifecycle requirement retires trigger registration; definitions are
  database-owned and built-ins are seeded with `owner=builtin`. Delta in
  `specs/plugin-system/spec.md`.
- `plugin-architecture`: the reversible-side-effect requirement removes triggers from the
  registration set. Delta in `specs/plugin-architecture/spec.md`.

## Impact

- `internal/store`: `trigger_definitions`, `trigger_engine_leases` and `embedding_usage`;
  keep `trigger_state` as the cursor. PostgreSQL and SQLite migrations, tenant scoping and
  dialect conformance (SQLite does not use RLS).
- `internal/harnessext/triggers.go`: load definitions from the store, watch changes,
  scheduler lease, owner/revision; retire in-process product registration.
- `internal/harnessapi`: `GET/POST /v1/triggers`, `GET/PATCH/DELETE /v1/triggers/{id}`;
  keep `POST /v1/triggers/{id}/fire`; register the routes in the accessgate matrix.
- `internal/modelprovider` / new embedding runtime package: the port, local/cloud
  adapters, batch/dimension/version validation, explicit fallback and metering.
- `internal/harnessapi` tool assembly and `POST /v1/embeddings`: conditional product
  surface, `model.invoke` permission, Bot harness whitelist.
- `internal/usage` / telemetry: `embedding_usage` rows and spans; the model-token
  `usage_ledger` is unchanged.
- Product packs: `templates.schedules` applies through the trigger definition service.
- Docs: `site/docs/harness/` trigger and embedding pages in English and
  `site/docs/zh/harness/`, plus the Lens scheduler/embedding transition note.
