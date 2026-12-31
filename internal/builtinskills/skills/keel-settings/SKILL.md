---
name: keel-settings
description: "Built-in Keel manual: the settings surface (/v1/settings/* and the Settings pages) — models document, Providers and credentials, secrets, skills, plugins, self-update — plus the safe read-validate-write-audit-rollback procedure for changing your own configuration."
license: MIT
---

# Keel Settings

## What it is

Keel's tenant configuration lives behind the authenticated `/v1/settings/*` subtree (the Settings
page is its UI). Tenant is always derived from the session/auth principal; no route accepts a
tenant id in a body or query, and a body that carries `tenantId` is refused. Key surfaces:

| Surface | Routes | Required permission key |
| --- | --- | --- |
| Models document | `GET /v1/settings/models`, `PUT /v1/settings/models`, `DELETE /v1/settings/models` | `model.read` / `model.configure` |
| Providers/models projection | `GET /v1/providers`, `POST /v1/providers/{id}/test`, `GET /v1/models`, `GET /v1/models/reference`, `GET /v1/models/catalog`, `GET /v1/models/catalog/status` | `model.read`; test = `model.configure`; catalog/reference = `model.read` |
| Tenant secrets | `GET /v1/settings/secrets`, `PUT /v1/settings/secrets/{name}`, `DELETE /v1/settings/secrets/{name}` | `secret.read.metadata` / `secret.write` |
| Provider direct credential | `PUT /v1/settings/providers/{id}/credential` | `secret.write` |
| Skill library | `/v1/settings/skills*` (see `keel-skills`) | `skill.read` / `skill.manage` |
| Plugin inventory | `GET /v1/settings/plugins`; lifecycle under `/v1/plugins*` | `plugin.read`; lifecycle keys `plugin.lifecycle.*` |
| Self-update | `GET /v1/settings/update`, `GET /v1/settings/update/progress`, `POST /v1/settings/update/check`, `POST /v1/settings/update/apply`, `PUT /v1/settings/update/settings` | `update.read` / `update.manage` |
| Policy approvals | `GET/POST /v1/policy-approvals/{decisionId}` | `shell.exec.policy` (answer is human-only) |

Also relevant non-settings configuration routes: Bot/Team/Role/Profile/Account/Permission
(`/v1/bots*`, `/v1/team-bots*`, `/v1/roles*`, `/v1/profiles*`, `/v1/accounts*`,
`/v1/permission-groups*`; see `keel-bots-teams`), and `PUT /v1/tenants/{id}/config` (operator
credential only; tenant agent-config document; it refuses a `models` section because models have
their own write path).

### Models document shape (`PUT /v1/settings/models`)

The body is a JSON object (not a wrapper):

```json
{
  "expectedRevision": 0,
  "providers": [
    {
      "id": "my-gateway",
      "name": "My Gateway",
      "type": "llm",
      "api": {
        "type": "openai-chat-completions",
        "baseUrl": "https://gateway.example.com/v1",
        "headers": {"X-Trace": "keel"}
      },
      "access": {"type": "api-key", "ref": "secret:MY_GATEWAY_KEY"},
      "modelIds": ["deepseek-v4.1-flash"],
      "visibility": "visible"
    }
  ],
  "modelRules": [],
  "modelApiRules": [],
  "siteRules": [],
  "providerModelRules": [],
  "selection": {"providerId": "my-gateway", "modelId": "deepseek-v4.1-flash", "reasoningLevel": "high"}
}
```

- `expectedRevision` is optional and is **stripped** before storing; every other key travels
  verbatim. Send the revision you read from `GET /v1/settings/models`; a stale revision returns 409
  with the current revision.
- Validation happens before storage through the runtime's own construction; issues come back as
  field-path `issues` and nothing is stored. If storing succeeds but applying the new generation to
  the runtime fails, the server rolls the stored row back and reports a reload error.
- `GET /v1/settings/models` returns `{revision, source: "stored"|"deployment", document, selection,
  issues}`. `source: "deployment"` means no stored override is in effect; a rejected stored override
  appears in `issues` with `field: "storedOverride"` and the deployment document is serving.
- `DELETE /v1/settings/models[?expectedRevision=N]` clears the override and restores the deployment
  document; it is idempotent and returns `{revision, source: "deployment"}`.
- Secrets/credentials: `access.type` is `api-key` (needs `env` or `ref`) or `none` (credential-free,
  e.g. demo provider). Literal keys, tokens or `Bearer ...` header values are refused. Reference
  forms are `secret:NAME` (tenant encrypted secret), `env:NAME`, `${NAME}`. Secret names match
  `^[A-Za-z_][A-Za-z0-9_]{0,63}$`, are stored encrypted, and are never echoed; `PUT
  /v1/settings/secrets/{name}` body is `{"value": "..."}`; a blank value is refused. Deleting a
  secret referenced by the stored models document is refused with 409 until a document without the
  reference is saved (or the override reset). `PUT /v1/settings/providers/{id}/credential` with
  `{"value":"..."}` stores the key under a derived tenant secret name and returns
  `{providerId, secretName, secretRef, preview, updatedAt}`; it does not touch the models document —
  put the returned `secretRef` into the provider's `access.ref` and save the document. A 503 means
  tenant secret storage is disabled (`KEEL_SECRET_KEY` not configured; `keel start` persists a local
  key, so it is enabled there).
- Successful `PUT /v1/settings/models` converges a seeded Owner Bot that still carries the
  zero-config `fake/fake` placeholder onto the new default selection without a restart.

### Bots / Teams / permissions

Configuration of identities is covered in `keel-bots-teams` and `keel-access-sandbox`. The
model-facing `owner` tool is the agent's path; HTTP routes `/v1/bots*`, `/v1/team-bots*`,
`/v1/roles*`, `/v1/profiles*`, `/v1/permission-groups*` are the same APIs humans use.

### Plugins and update

`GET /v1/settings/plugins` returns the plugin inventory from the plugin manager (built-in and
installed). Lifecycle writes are `POST /v1/plugins/install`, `POST /v1/plugins/{id}/enable`,
`POST /v1/plugins/{id}/disable`, `POST /v1/plugins/{id}/uninstall`, `POST /v1/plugins/{id}/update`,
`POST /v1/plugins/{id}/purge-data`, gated by the corresponding `plugin.lifecycle.*` keys. The
self-update routes exist only on local products (`keel start`/local-only serve); a multi-tenant
deployment answers 501. Apply needs `update.manage`; status/check need `update.read`.

## When to use

- When the user asks you to configure a Provider/model, change the default model, rotate a key,
  change update settings, list secrets/plugins, or "change your own configuration".
- Before offering a model in a new Provider, or after a model runtime error that names a missing
  credential/provider.
- When settings writes return 409/400/422 and you need the right read-modify-write order.

## How to use

### Safe self-config procedure (read → validate → write → audit → rollback)

1. **Read current state.** For model config: `GET /v1/settings/models` (record `revision`, `source`,
   `document`, `selection`, `issues`). For identities: `owner list_bots` or `GET /v1/bots/{id}`.
   For skills: `GET /v1/settings/skills`. Never write from memory.
2. **Change the minimum.** Edit only the field you intend; preserve every other key in `document`
   verbatim. For `owner update_bot`, omitting `permissions` preserves the stored narrowing, while
   supplying `permissions` replaces the entire set — always list every key the Bot already holds
   plus the change.
3. **Validate before the authoritative write where possible.** Provider/model validation happens
   server-side on `PUT /v1/settings/models` (field-path `issues`; nothing stored on failure). For a
   Provider's credential, `POST /v1/providers/{id}/test` sends one minimal model-list request with
   the resolved credential and reports status/latency/model count — it never reports a success it
   did not observe. `keel model catalog <id> --refresh` uses the same probe.
4. **Write with the revision guard.** Put your read `revision` into `expectedRevision`. On 409,
   re-read, re-apply your change to the new document, and retry once — never blind-retry.
5. **Apply/read back and audit.** `PUT` returns `{revision, source, selection, providersExecutable,
   modelsSelectable}`; re-read `GET /v1/settings/models` and `GET /v1/providers`/`GET /v1/models`
   to confirm the effective state. For identity writes, re-read `owner list_bots`/`GET /v1/bots/{id}`.
   Writes are audited by the server (grant/revoke, bot update, policy writes, settings/skill/plugin
   mutations); never invent an audit record.
6. **Roll back on failure or surprise.** Keep the previous document (or previous field value). To
   roll back a models write, `PUT` the previous document (or `DELETE /v1/settings/models` to return
   to the deployment document) with the new revision; to roll back an identity edit, call
   `update_bot` again with the previous value. If a write was accepted but the runtime failed to
   apply it, the server already compensated the stored row; report the reload error verbatim.

### Agent vs. human paths

- **Model-facing tool you have:** `owner` (`update_bot` on `botId:"owner"` for your own model,
  instruction, tools, permissions; `create_bot`/`create_team`/etc. for others). Effective permission
  is `Account ∩ Harness`; changing permissions needs `account.permission.grant`; grants must be
  within the caller's own set; a shared Profile is refused.
- **Settings HTTP API:** use when the task is tenant settings (models document, secrets, skills,
  plugins, update). In session bash there is no `keel` command and no `curl`/`wget`; if you need an
  HTTP call, either the available model tools cover it or a host-side caller must perform it. Do
  not pretend an HTTP call succeeded.
- **Host CLI:** `keel model provider add|update|test`, `keel skills ...`, `keel bot ...` for humans
  or host agents; same server write paths.

### Examples

Read the models document, change the default selection, write with the revision, read back:

```sh
# 1. read
curl -s -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  http://127.0.0.1:13750/v1/settings/models
# 2. PUT the edited document (preserve all other fields; expectedRevision = revision just read)
curl -s -X PUT -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  -H 'Content-Type: application/json' \
  --data @models-document.json \
  http://127.0.0.1:13750/v1/settings/models
# 3. confirm
curl -s -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  http://127.0.0.1:13750/v1/providers
```

Change your own default model with the `owner` tool (Owner Bot):

```json
{"action":"update_bot","botId":"owner","providerId":"my-gateway","modelId":"deepseek-v4.1-flash"}
```

Change your own instruction without touching tools or permissions:

```json
{"action":"update_bot","botId":"owner","instruction":"You are the tenant owner's standing agent. Load keel-overview, then keel-settings when configuring Keel."}
```

Store a provider credential as a secret via the host CLI / API:

```sh
# human CLI (host-side)
keel model provider update my-gateway --ref secret:MY_GATEWAY_KEY
# or, server-side via HTTP:
curl -s -X PUT -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  -H 'Content-Type: application/json' -d '{"value":"<key>"}' \
  http://127.0.0.1:13750/v1/settings/secrets/MY_GATEWAY_KEY
```

## Boundaries and forbidden

- **Never put a literal credential** in any document/request/body/tool argument. Only `env:` /
  `secret:` / `${NAME}` references. Never print a secret value or a full bot key.
- **Never write a `tenantId` into a settings body**; the tenant comes from the authenticated
  principal. A body with `tenantId` is refused.
- **Never bypass revision guards** (`expectedRevision`) or pin guards; on 409/`pinned`, re-read and
  resolve explicitly.
- **Never replace an identity's permission set from memory** — `permissions` replaces the stored
  set. Read `list_permissions {held:true}` and `list_bots` first and carry over every existing key.
- **Never modify the deployment super-admin / operator surfaces** (`/v1/tenants/{id}/config`,
  `keel admin`, `keel storage`, `POST /v1/tenants`) from a Bot session; a tenant key cannot reach
  them and attempting to bypass is forbidden.
- **Never delete a secret still referenced** by the stored models document; edit the document or
  reset it first.
- **Never use the self-update apply path** without explicit user instruction and `update.manage`;
  on multi-tenant deployments the route is 501 by design.
- **Never claim a settings write succeeded** without the server response (`revision`) or a read-back.
- **Do not assume `access.env` values are visible inside session sandboxes**: host env names are
  resolved by the server process, not by the Bot shell (which has a minimal fixed env allowlist).
- **Do not assume a model/provider is executable** because it is listed: check `executable` /
  `selectable` and `issues` from `/v1/providers` and `/v1/models`; an incomplete provider stays
  visible but inert.

## Example commands

```sh
keel --help
keel model --help
keel model provider add <id> --type llm --api-type openai-chat-completions \
  --base-url https://host.example/v1 --env PROVIDER_KEY --model <model-id>
keel model provider update <id> --ref secret:PROVIDER_KEY
keel model provider test <id>
keel model catalog <id>
keel model lookup <model-id> --kind llm
```

```json
{"action":"list_permissions","held":true}
```
```json
{"action":"list_bots","limit":20}
```

## On failure

- `409` revision conflict: re-read `GET /v1/settings/models`, merge your edit into the new document,
  retry with the current `revision`. `409` provider in use (deletion): the body lists
  `references`; repoint or hide the provider instead of removing it. `409` pinned skill: unpin first.
- `400` field issues: the response has `issues: [{field, message}]`; fix the exact field (for example
  `api.baseUrl`, `access.ref`, `selection.providerId`). Nothing was stored.
- `422` reload error: the stored row was compensated; the message names the apply failure. Fix the
  document or reset it; the previous generation keeps serving.
- `403` / `permission_denied`: the error names the missing key or relation (and sometimes
  `requiredKey`, `scope`). Ask the owner/human to grant it; do not retry with another identity.
- `503` secret storage unavailable: `KEEL_SECRET_KEY` not configured for this deployment. Report the
  exact reason (`GET /v1/settings/secrets` shows `available:false` + `reason`).
- `501` self-update not wired: this deployment is not a local product; the route is intentionally
  unavailable.
- `not_configured` / `no_providers` issue on startup: configure a provider and selection; the
  zero-config `fake/fake` placeholder only proves visibility and is not an executable model.
- HTTP from session bash fails because no `curl`/`wget` exists: don't retry; use a model tool or
  ask a host-side caller. State plainly that the HTTP call could not be made from the sandbox.
- Read-back disagrees with the write response: trust the read; the write may have been superseded.
  Re-read and explain the conflict.
