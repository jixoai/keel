# Proposal: keel-durable-triggers-embedding

## Why

Lens needs periodic work (GEO probes, GitHub sync, bid-document scans, weekly/monthly
reports) and embeddings (default local, cloud optional). Today Keel triggers exist only as
in-process plugin registrations with a durable catch-up cursor: there is no create/update
API, sidecar and product-pack triggers cannot be declared, and the engine has no database
source of truth for definitions. For embeddings, `modelprovider` has the `embedding`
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
  `enabled`, `owner`, `idempotency`, `maxConcurrent`, `catchUp`, `maxAttempts`,
  `retryBackoffMs`, `sessionId`, webhook secret *name*, revision) with list/get/create/
  update/delete and enable/disable.
- The engine loads enabled definitions from the database at boot and on change; the
  in-process registration path is retired for product use. Exactly one scheduler per
  tenant holds a DB lease; fires remain idempotent so a brief overlap cannot double-commit.
- Fire reuses the existing durable/idempotent/audit/task-card/ownership behavior. Add
  per-trigger quota/cost visibility through the existing usage ledger and provider
  telemetry.
- Sidecar plugins and product packs MAY declare scheduled definitions through the same
  service, with an immutable owner (`plugin:<id>` / `pack:<id>`); users create
  `user:<account>` definitions.

### B. Embedding feature port

- Add an `embedding.create` feature port: batched inputs, model/dimension/version
  metadata, typed errors, usage counts.
- Add provider adapters: a local adapter and a cloud (OpenAI-compatible `/v1/embeddings`)
  adapter. The local runtime is a supervised `llama-server` (llama.cpp, GGUF, CPU) on
  loopback behind the provider plugin; Keel does not bundle model weights and never
  auto-downloads them. ONNX is not the v1 runtime.
- Expose the port as a product tool `embedding` (action `create`) and a
  `POST /v1/embeddings` API for trusted service callers; it is **not** one of the 11
  builtin tools. Only registered when an embedding provider is configured.
- Record usage in the existing ledger (provider/model/dimension/version/inputs/tokens,
  tenant/Bot/session/tool-call id) and emit provider telemetry; no price is invented.
- Lens MAY use a temporary local scheduler/embedding adapter against this contract until
  the change lands, then switches to Keel; there is no long-term dual track.

## Capabilities

### New Capabilities

- `trigger-definitions`: durable trigger CRUD, database-sourced engine, single scheduler
  lease, idempotent fire, owner/declaration model and quota/cost visibility.
- `embedding-port`: `embedding.create` contract, local/cloud adapters, product tool/API
  exposure, metering and typed failure behavior.

### Modified Capabilities

None. The existing fire/audit/ownership semantics are reused, not redefined.

## Impact

- `internal/store`: `trigger_definitions`, `trigger_engine_leases`; keep `trigger_state`
  as the cursor. Migrations, tenant scoping and RLS registration.
- `internal/harnessext/triggers.go`: load definitions from the store, watch changes,
  scheduler lease, owner/revision; retire in-process product registration.
- `internal/harnessapi`: `GET/POST /v1/triggers`, `GET/PATCH/DELETE /v1/triggers/{id}`;
  keep `POST /v1/triggers/{id}/fire`; pack/plugin declaration path.
- `internal/modelprovider` / new embedding runtime package: the port, local/cloud
  adapters, batch/dimension/version validation and metering.
- `internal/harnessapi` tool assembly and `POST /v1/embeddings`: conditional product
  surface, `model.invoke` permission, Bot harness whitelist.
- `internal/usage` / telemetry: embedding usage rows and spans.
- Product packs: `templates.schedules` applies through the trigger definition service.
- Docs: `docs/HARNESS.md`, provider/embedding docs, Lens scheduler/embedding transition
  note.
