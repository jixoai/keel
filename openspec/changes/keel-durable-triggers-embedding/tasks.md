# Tasks: keel-durable-triggers-embedding

## A1. Trigger persistence and API

- [ ] A1.1 Add `trigger_definitions` (storage projection of `TriggerSpec` plus the
      `idempotency` field, owner, revision and audit timestamps) and
      `trigger_engine_leases`; keep `trigger_state` as the cursor.
- [ ] A1.2 Add `GET/POST /v1/triggers`, `GET/PATCH/DELETE /v1/triggers/{id}` with
      `trigger.read`/`trigger.manage`, optimistic revision checks and field-level validation;
      register every route in the accessgate matrix.
- [ ] A1.3 Enforce server-set immutable owners (`builtin`/`pack`/`user`); reject
      `plugin:<id>` in v1; hide the webhook secret value on every read.
- [ ] A1.4 Add PostgreSQL and SQLite migrations, tenant scoping and schema/conformance
      tests (SQLite has no RLS; the store must scope every query); catch-up is PG-only and
      the SQLite capability matrix/docs report `triggers.catchup=false`.

## A2. Engine

- [ ] A2.1 Load enabled definitions at boot and apply live create/update/delete changes;
      seed built-in triggers once with `owner=builtin`; remove product reliance on
      in-process registration; delete the `Plugin.Triggers` activation loop (no
      compatibility shim); `provides.triggers` is inventory-only.
- [ ] A2.2 Implement the tenant scheduler lease with heartbeat, expiry and takeover; stop
      scheduling immediately on lease loss.
- [ ] A2.3 Keep fire on the existing idempotent/durable/audit/task-card/ownership path;
      add definition revision/owner to audit.
- [ ] A2.4 Implement pack template declaration into definitions (`owner=pack:<id>`) and
      owner cleanup on pack disable/uninstall; do not consume `provides.triggers` ids.
- [ ] A2.5 Expose per-trigger status and cost visibility through the existing ledger
      and telemetry.

## A3. Trigger tests and docs

- [ ] A3.1 Tests: CRUD/revision conflict, owner forging, live enable/disable, lease
      takeover, overlap idempotency, missing/archived Bot, delete during a fire; assert a
      plugin manifest `provides.triggers` entry creates no definition on enable/disable and
      built-in triggers are seeded once with `owner=builtin`.
- [ ] A3.2 Tests: pack-declared schedules, user pause visibility, concurrency refusal,
      sidecar `provides.triggers` ids not auto-declaring.
- [ ] A3.3 Document the definition schema, API, single-scheduler lease, the
      inventory-only status of `provides.triggers` in v1, and the Lens scheduler
      switch-over (no dual scheduling) in `site/docs/harness/` and
      `site/docs/zh/harness/`.

## B1. Embedding port

- [ ] B1.1 Add the `embedding.create` request/result types, `requestId`, batch/byte/
      dimension bounds, ordered results, fallback metadata and typed errors.
- [ ] B1.2 Select a host embedding adapter from the configured provider instance; do not
      expose a feature-port RPC; a sidecar-only declaration returns
      `feature_port_not_served`.
- [ ] B1.3 Add the local adapter: supervised `llama-server` on loopback with explicit
      `binaryPath` and `modelPath`, no auto-download and typed unavailability.
- [ ] B1.4 Add the cloud adapter: OpenAI-compatible `/v1/embeddings`, `CredentialRef`
      resolution, explicit per-instance fallback and no implicit fallback.

## B2. Exposure and metering

- [ ] B2.1 Register the `embedding` product tool (action `create`) only when configured;
      keep the 11 builtin tools unchanged; gate by `model.invoke` and the Bot harness.
- [ ] B2.2 Add `POST /v1/embeddings` for trusted service callers with the same contract,
      permission and metering; register it in the accessgate matrix.
- [ ] B2.3 Add the `embedding_usage` table (provider, model, model version, dimension,
      input count, input tokens, tenant, Bot, session, tool-call/request id; Bot/session/
      tool-call nullable for a session-less service caller) in both dialects; write one
      row per requestId and emit a provider telemetry span; never store input text or
      vectors.
- [ ] B2.4 Enforce the hard batch/byte bounds; do not claim or implement a model quota
      that does not exist. Return a typed refusal before the provider call when a bound is
      exceeded.

## B3. Tests, docs and transition

- [ ] B3.1 Tests: ordered batch, requestId replay metering, dimension/version mismatch,
      local missing model/binary, explicit fallback, hard-bound refusal, tool-surface count
      and no content persistence.
- [ ] B3.2 Document the port, local runtime choice and binary/weight distribution boundary
      (llama.cpp), cloud adapter, bounds, metering and the Lens temporary-adapter
      switch-over (no long-term dual track).
- [ ] B3.3 Run `go test` affected packages, `go vet`, `openspec validate
      keel-durable-triggers-embedding --strict`; independent review P0/P1=0.
