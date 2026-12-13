# trigger-crud Specification

## Purpose
Keel 的通用动态触发器写面：任何持有自己 schedule 文档的产品（如 omni-v2 BFF）都能把文档
投影成鉴权的 `TriggerSpec` 注册，并通过 HTTP CRUD 校验、更新与撤销；fire 语义、Bot 归属、审计、
初始任务卡、catch-up 游标与幂等键全部复用既有引擎，Keel 不新增定义持久化。

## Requirements

### Requirement: Trigger CRUD routes and permission keys

The API MUST expose `GET /v1/triggers/{id}` (200 `{"trigger": TriggerStatus}`, 404 when absent or
owned by another tenant), `POST /v1/triggers` (201), `PATCH /v1/triggers/{id}` (200) and
`DELETE /v1/triggers/{id}` (204). Reads MUST require `trigger.read`; create, patch, delete and
fire MUST require `trigger.manage`. `GET /v1/triggers` and `POST /v1/triggers/{id}/fire` keep
their current contract.

#### Scenario: read a created trigger
- **WHEN** a caller creates a trigger and reads it back
- **THEN** `GET /v1/triggers/{id}` answers 200 with the same definition

#### Scenario: write permission missing
- **WHEN** a caller holding only `trigger.read` POSTs, PATCHes or DELETEs
- **THEN** the gate refuses with 403 and the handler is never reached

### Requirement: Trigger routes are checked in tenant-key mode

Triggers are tenant-global registrations with no relation tuples, so every trigger route MUST be
declared in the route matrix in the tenant-key mode. A grant at own or team scope MUST NOT reach
a trigger route; the key MUST be held at tenant or all scope.

#### Scenario: own-scoped read
- **WHEN** a caller holds `trigger.read` at own scope
- **THEN** every trigger route answers 403 with the required key in the body

### Requirement: A tenant never sees or mutates another tenant's trigger

The caller's `X-Tenant-ID` is the only tenant a trigger route operates on. A trigger registered
in another tenant MUST answer the same 404 as a missing one on read, patch and delete, and MUST
NOT appear in the caller's list.

#### Scenario: cross-tenant read
- **WHEN** a caller in tenant B reads, patches or deletes a trigger created in tenant A
- **THEN** each route answers 404 and tenant B's list does not contain it

### Requirement: The create body is a TriggerSpec with a server-owned identity

The create body MUST be a `TriggerSpec` object and MUST reject unknown fields with 400. `id`,
`kind` (interval/cron/webhook), `prompt` and `botId` MUST be required. The server MUST override
`tenantId` with the caller's tenant and MUST set `owner` to the stable non-plugin token `api`;
a body value for either field MUST be ignored, never honored.

#### Scenario: forged tenant or owner
- **WHEN** a create body carries another tenant's `tenantId` or `owner: "plugin:x"`
- **THEN** the created trigger reports the caller's tenant and `owner: "api"`

#### Scenario: duplicate id
- **WHEN** a second create names an id already registered in this tenant
- **THEN** the server answers 409 and the original registration is unchanged

### Requirement: A trigger id is a safe path segment

The id MUST be at most 128 bytes of ASCII letters, digits, `.`, `_`, `-` or `:` so it is a safe
URL path segment and a stable component of the scheduled idempotency key. Any other byte MUST be
refused with 400 rather than normalized into a different id.

#### Scenario: unsafe id
- **WHEN** a create names an id containing a space or a slash
- **THEN** the server answers 400 and nothing is registered

### Requirement: Create validation is the engine's registration validation

`RegisterContext` MUST be the only validator on the create path, so the wire path and the
boot/plugin path cannot disagree. It MUST reject an unknown kind, a non-positive or sub-second
interval, an invalid cron expression and an unresolvable or archived Bot with 400.

#### Scenario: invalid schedule or Bot
- **WHEN** a create names `schedule: "every day"`, a sub-second interval, an unknown kind, or a Bot that does not exist in the tenant
- **THEN** the server answers 400 and nothing is registered

### Requirement: PATCH accepts exactly the mutable fields

The PATCH body MUST be exactly `enabled` (bool), `schedule` (string), `prompt` (string),
`catchUpLimit`, `maxAttempts` and `maxConcurrent` (int). Any other field MUST answer 400, and a
body naming no field MUST answer 400. A non-positive attempt/concurrency bound MUST answer 400.
`schedule` MUST NOT be writable on a webhook trigger.

#### Scenario: unknown patch field
- **WHEN** a PATCH body carries `tenantId` or an empty object
- **THEN** the server answers 400 and the trigger is unchanged

### Requirement: PATCH preserves the trigger's identity

Only the named fields MAY change. `id`, tenant, `botId`, `kind` and `owner` MUST be preserved
whatever the request or mutation tries to set, because those are the facts the delete/patch
authorization was decided against.

#### Scenario: mutation tries to re-bind
- **WHEN** a patch path attempts to change `botId`, `kind` or `owner`
- **THEN** the stored trigger keeps its original Bot, kind and owner

### Requirement: A replacement is validated before it is committed

The replacement spec MUST be fully validated by the same registration validation, including
Bot resolution, BEFORE anything is committed. When validation fails the previous registration
MUST stay live and unchanged and the error MUST be returned (400).

#### Scenario: rejected patch keeps the old registration
- **WHEN** a PATCH names an invalid schedule, a blank prompt or a Bot that is now missing
- **THEN** the server answers 400, the definition is unchanged and the trigger is still fireable

### Requirement: A successful PATCH swaps schedulers atomically

On success the engine MUST replace the runtime in one critical section, stop the old scheduler
and start the new one. A fire already in flight MAY finish under its own idempotency key, and
its audit and counters MUST land on the surviving definition rather than be lost.

#### Scenario: patch prompt and fire
- **WHEN** a caller PATCHes `{"prompt":"patched"}` and then fires the trigger
- **THEN** the fired turn's text is `patched` and the fire still runs as the trigger's Bot

#### Scenario: concurrent replacement
- **WHEN** two patches race the same trigger
- **THEN** one wins, the other retries, and a still-conflicting write answers 409

### Requirement: A PATCH moves the observed history with the definition

Observable history — fires, failures, dedupe/throttle/reject/skip counts, the audit trail, last
status, last fire time and the catch-up cursor — MUST move to the replacement. A pause/resume
MUST NOT look like a new trigger and MUST NOT lose a pending restart catch-up position.

#### Scenario: pause and resume
- **WHEN** a caller disables an interval trigger and re-enables it
- **THEN** no window runs while disabled, a manual fire answers 409, and re-enabling resumes scheduling with the same counters

### Requirement: Only API-owned triggers are mutable

A trigger created through this surface MUST carry `owner: "api"`. A trigger registered by a
plugin, builtin or boot path MUST stay observable but MUST NOT be patched or deleted here: both
MUST answer 403 with the stable code `trigger_read_only` and leave the registration unchanged.

#### Scenario: plugin-owned trigger
- **WHEN** a caller PATCHes or DELETEs a trigger whose owner is a plugin id
- **THEN** the server answers 403 `trigger_read_only` and the plugin's trigger keeps firing

### Requirement: DELETE stops scheduling and is idempotent in effect

`DELETE /v1/triggers/{id}` MUST stop the trigger's scheduler, remove the registration and answer
204. Absence MUST be the postcondition: a repeated delete answers 404, and removing an absent
registration MUST NOT be an error for the engine.

#### Scenario: delete during a fire
- **WHEN** a trigger is deleted while a fire is in flight
- **THEN** the fire finishes under its own idempotency key, no new window is scheduled and the delete answers 204

### Requirement: Keel keeps no trigger definitions

Keel MUST NOT persist a definition created through this surface. The creating client owns its
schedule document and MUST re-register after a restart. Keel MAY keep the existing
`trigger_state` catch-up cursor, which is not a definition store and MUST NOT resurrect a
deleted definition.

#### Scenario: restart without persistence
- **WHEN** the Keel process restarts and the client has not re-registered its triggers
- **THEN** `GET /v1/triggers` is empty and no window fires

### Requirement: A webhook secret never enters or leaves the wire

`TriggerSpec.WebhookSecret` MUST stay un-serialized (`json:"-"`). A create body MUST NOT be able
to supply a secret value; only `webhookSecretEnv` (the variable name) is public, and the value is
resolved from the environment at registration. Every CRUD response MUST NOT contain the value;
`webhookConfigured` MUST report only whether one resolved.

#### Scenario: create with a secret field
- **WHEN** a create body carries `webhookSecret`
- **THEN** the value is ignored and the trigger reports `webhookConfigured: false` unless `webhookSecretEnv` resolves

#### Scenario: read never leaks the secret
- **WHEN** a trigger created with `webhookSecretEnv` is listed or read
- **THEN** the response contains the variable name only, never the resolved value

### Requirement: CRUD writes are safe against shutdown and concurrency

`TriggerEngine` MUST provide `Unregister(id) bool`: it stops the scheduler, removes the
registration, is idempotent, returns false for an absent id and is safe after `Close`. Every
CRUD write MUST take the engine lock only for the map transition — never across Bot resolution
or a fire — and a write after `Close` MUST answer the typed closed refusal (503).

#### Scenario: concurrent writes and shutdown
- **WHEN** create/patch/delete calls run while the engine closes
- **THEN** every failure is the typed closed refusal and `Close` returns without waiting on a held lock
