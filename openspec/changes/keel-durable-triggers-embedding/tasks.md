# Tasks: keel-durable-triggers-embedding

## A1. Trigger persistence and API

- [ ] A1.1 Add `trigger_definitions` (including owner, idempotency, maxConcurrent,
      catchUp, attempts/backoff, webhook secret env name, revision) and
      `trigger_engine_leases`; keep `trigger_state` as the cursor.
- [ ] A1.2 Add `GET/POST /v1/triggers`, `GET/PATCH/DELETE /v1/triggers/{id}` with
      `trigger.read`/`trigger.manage`, optimistic revision checks and field-level validation.
- [ ] A1.3 Enforce server-set immutable owners (`user`/`plugin`/`pack`/`builtin`); hide the
      webhook secret value on every read.
- [ ] A1.4 Migrations, tenant scoping/RLS and schema tests.

## A2. Engine

- [ ] A2.1 Load enabled definitions at boot and apply live create/update/delete changes;
      remove product reliance on in-process registration.
- [ ] A2.2 Implement the tenant scheduler lease with heartbeat, expiry and takeover; stop
      scheduling immediately on lease loss.
- [ ] A2.3 Keep fire on the existing idempotent/durable/audit/task-card/ownership path;
      add definition revision/owner to audit.
- [ ] A2.4 Implement plugin/pack declaration into definitions and owner cleanup on
      disable/uninstall.
- [ ] A2.5 Expose per-trigger status and quota/cost visibility through the existing ledger
      and telemetry.

## A3. Trigger tests and docs

- [ ] A3.1 Tests: CRUD/revision conflict, owner forging, live enable/disable, lease
      takeover, overlap idempotency, missing/archived Bot, delete during a fire.
- [ ] A3.2 Tests: pack-declared schedules, user pause visibility, quota/concurrency refusal.
- [ ] A3.3 Document the definition schema, API, single-scheduler lease and Lens scheduler
      switch-over (no dual scheduling).

## B1. Embedding port

- [ ] B1.1 Add the `embedding.create` request/result types, batch/byte/dimension bounds,
      ordered results and typed errors.
- [ ] B1.2 Add the `embedding` provider type wiring and the feature-port resolution from a
      configured provider instance.
- [ ] B1.3 Add the local adapter: supervised `llama-server` on loopback with an explicit
      GGUF path, no auto-download and typed unavailability.
- [ ] B1.4 Add the cloud adapter: OpenAI-compatible `/v1/embeddings`, `CredentialRef`
      resolution and no implicit fallback.

## B2. Exposure and metering

- [ ] B2.1 Register the `embedding` product tool (action `create`) only when configured;
      keep the 11 builtin tools unchanged; gate by `model.invoke` and the Bot harness.
- [ ] B2.2 Add `POST /v1/embeddings` for trusted service callers with the same contract,
      permission and metering.
- [ ] B2.3 Record usage (provider/model/dimension/version/inputs/tokens/correlation) and a
      provider telemetry span; never store input text or vectors.
- [ ] B2.4 Apply existing model quota and the hard batch/byte bounds; return a typed refusal
      before the provider call when refused.

## B3. Tests, docs and transition

- [ ] B3.1 Tests: ordered batch, dimension/version mismatch, local missing model, explicit
      fallback, quota refusal, tool-surface count and no content persistence.
- [ ] B3.2 Document the port, local runtime choice (llama.cpp), cloud adapter, bounds,
      metering and the Lens temporary-adapter switch-over (no long-term dual track).
- [ ] B3.3 Run `go test` affected packages, `go vet`, `openspec validate
      keel-durable-triggers-embedding --strict`; independent review P0/P1=0.
