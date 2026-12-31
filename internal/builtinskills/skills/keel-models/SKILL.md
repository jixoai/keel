---
name: keel-models
description: "Built-in Keel manual: Provider and model configuration, the tenant models document and its rules, model capabilities (including supportsNativeWebSearch from #761), pricing, default selection and the models.csv catalog."
license: MIT
---

# Keel Models

## What it is

Keel resolves models in three layers:

1. **Built-in catalog** — compiled into the binary. It supplies provider facts and the embedded
   `models.csv` database (42 providers / ~700 models, refreshed from `jixoai/models-json`).
2. **Tenant models document** — the JSON object stored through `PUT /v1/settings/models` (or booted
   from `KEEL_MODELS_CONFIG`). It is sparse: absent keys inherit, `null` clears, arrays replace
   wholesale.
3. **Selection** — `{providerId, modelId, reasoningLevel?}` naming exactly one identity. A model is
   always identified by `(providerId, modelId)`; a bare `modelId` resolves only when it maps to
   exactly one provider, otherwise it fails closed.

Rules apply in fixed layer order, later matching rules patching over earlier ones within a list:

```text
modelRules           (model glob, case-insensitive, "*" wildcard)
→ modelApiRules      (model glob + apiType)
→ siteRules          (model glob + exact normalized baseUrl)
→ providerModelRules (exact providerId + modelId)
```

Provider families (`provider.type`, open vocabulary): `llm`, `realtime`, `image`, `video`, `tts`,
`stt`, `decision`, `generic`. `api.type` is one of `openai-chat-completions`, `openai-responses`,
`anthropic-messages`, `demo`. `api.wire` on media families accepts `task-job` (submit → poll
`GET {base}/tasks/{id}` → result URL). `visibility` is `visible` (default) or `hidden`; hidden
providers are dropped from both projections and never executable.

## When to use

- When adding/changing a Provider or model, choosing a default model, or diagnosing why a model
  `executable`/`selectable` flag is false.
- When a run fails with an unknown provider/model, missing credential or incomplete model.
- Before asking the user for a model id: consult the catalog projection to avoid inventing one.

## How to use

### Models document fields

Provider entry:

```json
{
  "id": "my-gateway",
  "name": "My Gateway",
  "type": "llm",
  "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example/v1", "headers": {}},
  "access": {"type": "api-key", "ref": "secret:MY_GATEWAY_KEY"},
  "modelIds": ["deepseek-v4.1-flash", "claude-sonnet-5"],
  "visibility": "visible"
}
```

- `access.type`: `api-key` needs `env` (env var name) or `ref` (`secret:NAME` / `env:NAME` /
  `${NAME}`); `none` means credential-free. Literal secrets are rejected. Credential resolution
  order: explicit `ref` → `access.env` environment variable → tenant secret of the same name →
  process legacy key → fail closed. A provider whose credential cannot resolve stays visible with an
  issue but is not executable.
- `id` is a non-whitespace token; the direct-credential route's narrower grammar
  `[A-Za-z0-9][A-Za-z0-9._-]{0,127}` is only needed for `PUT .../credential`.
- Provider types and model family: an absent `type` means `llm`. A single provider can serve
  several families via `modelRules`/`providerModelRules` setting `providerType`.

Model capability and option facts (sparse `ModelConfig` — via `modelRules` / `providerModelRules`):

| Field | Meaning |
| --- | --- |
| `enabled` | bool; false keeps the model visible but inert (with an issue). |
| `providerType` | overrides the provider family for this model. |
| `properties.contextWindow` | max input tokens; `> 0` required to execute. |
| `properties.inputFormat.{text,image,video,audio,pdf}` | accepted input modalities. |
| `properties.outputFormat.{text,image,video,audio}` | produced modalities. |
| `properties.supportsToolCall` | tool calling. |
| `properties.supportsJsonSchemaOutput` | structured JSON output. |
| `properties.supportsNativeWebSearch` | native web-search capability fact (issue #761). |
| `options.reasoningLevel` | `{values: [...], map: {<level>: <request patch>}}`; every allowed level needs a map entry. Known levels include `off`, `low`, `medium`, `high`, `xhigh` (vocabulary is per model). |
| `options.maxOutputTokens` | `{max, map}`; max output budget and optional default request patch. |
| `pricing` | display/estimate only, per 1M tokens. |
| `taxonomy` | optional classification (`kind` + first-class subcategory). |

A model is executable only when it is complete: family, API, access, context window, output limit,
and reasoning-level map all resolve; `selectable` additionally requires the model to be enabled,
visible and belong to a session-capable family (llm/realtime/image/video/tts/stt; a `decision`
model is executable as a capability endpoint but never selectable as a conversation model and
cannot be a Team captain).

### Native web search (#761)

`properties.supportsNativeWebSearch` is a model fact declared in the document and surfaced through
`GET /v1/models` / `GET /v1/providers`; the embedded catalog populates it from the upstream
models.csv capability column (`webSearch`). Issue #761 is the lane that wires native search into
runtime requests; in a build where that sender is not present, setting this flag only records the
capability and does not create a search tool or alter the wire request. Do not promise a model
"searched the web" unless a tool result or provider response proves it.

### Pricing

`pricing` is display and estimation metadata, never execution data and never sent upstream.
Fields: `currency` (ISO-4217), `input`/`output`/`cacheRead`/`cacheWrite` per 1M tokens,
`unit` (`per_1m_tokens` in models-json shapes), `free` (explicit zero/free marker), `notes`
(≤200 chars, no newlines), `baseline`, `tiers` (ascending `minContextTokens` overrides),
`source`, `raw`. Omitted price is "未声明", distinct from a real 0. `pricing` never affects
executability.

### Default selection and convergence

- The tenant document's `selection` names the default model. `GET /v1/settings/models` also
  returns the effective `selection` even when the document declares none (for example derived from
  legacy flat agent fields or the deployment catalog).
- If `selection` is missing/incomplete, the runtime/demo fake is not a durable model; configuring a
  complete default model through `PUT /v1/settings/models` converges a seeded local Owner Bot from
  the `fake/fake` placeholder without a restart. A reset to a model-less deployment document leaves
  an existing real binding untouched.
- Removing a provider that the document declares is protected: a provider still referenced by an
  agent or team is refused with the referrers listed; omit only providers not referenced or hide
  them with `visibility: "hidden"`. If the default selection names the provider, repoint it in the
  same write (CLI: `--repoint-selection <providerId>/<modelId>`).

### Catalog lookup and probes

- `GET /v1/models/catalog?modelId=...` (batch ≤64, optional `providerId`/`kind`) matches against the
  embedded/persisted models.csv by exact → case → normalized → family prefix → token overlap, with
  `matchedBy`, `confidence`, `approximate` and a ready-to-save `config` patch.
- `GET /v1/models/catalog/status` reports source (`embedded`/`persisted`), release/commit/sha.
- `POST /v1/providers/{id}/test` sends one minimal model-list request with the resolved credential
  and reports `providerId`, `providerType`, `endpoint`, `apiType`, `status`, `latencyMs`, `models`
  and issues. Without a resolvable credential it fails as `needs_auth` without sending.

## Boundaries and forbidden

- **Never invent model ids or providers.** Use `keel model list` or the `/v1/models` / `/v1/providers`
  projections, or the catalog lookup; an id that is not configured is an error, not a guess.
- **Never write a literal credential** into `access`, `api.headers`, or any field. `api.headers`
  refuses credential header names with a value (`Authorization`, `x-api-key`, etc.).
- **Never embed provider credentials in `baseUrl`**; it is validated and refused.
- **Never delete a referenced provider** or reset the models override without user intent; a reset
  changes the serving generation immediately for new runs.
- **Never assume `executable`/`selectable`** from presence in the document — read `issues` and the
  flags from `/v1/providers` and `/v1/models`.
- **Never fabricate a `supportsNativeWebSearch` result** or claim network access in the sandbox
  shell (no `curl`/`wget`).
- **Never change `expectedRevision` semantics**: send the revision you read; on 409 re-read.
- **Do not treat the in-process demo provider as production**; it answers from compiled-in data.
- **Do not rely on `modelIds` order or a bare model id routing**; identity is `(providerId,
  modelId)`.

## Example commands

Host CLI reads and writes:

```sh
keel model providers
keel model list
keel model show <providerId>/<modelId>
keel model catalog <providerId>
keel model catalog <providerId> --refresh
keel model lookup <modelId> --kind llm
keel model provider show <providerId>

keel model provider add my-gateway --type llm --api-type openai-chat-completions \
  --base-url https://gw.example/v1 --ref secret:MY_GATEWAY_KEY --model deepseek-v4.1-flash
keel model provider update my-gateway --visibility hidden
keel model provider remove my-gateway --repoint-selection other/model
keel model provider test my-gateway
```

HTTP projection reads (with the caller's auth/tenant headers):

```sh
curl -s http://127.0.0.1:13750/v1/providers
curl -s http://127.0.0.1:13750/v1/models
curl -s 'http://127.0.0.1:13750/v1/models/catalog?modelId=gpt-5.2'
curl -s http://127.0.0.1:13750/v1/models/catalog/status
```

## On failure

- `unknown provider "<id>"` from a run: the provider is not declared/resolvable; check
  `GET /v1/providers` and the credential (`needs_auth`, env unset, deleted secret, stored override
  rejected at boot with `field:"storedOverride"`). Fix the document or secret and retry/restart per
  the reported state.
- `model is not executable` / `not selectable`: read its `issues` from `/v1/models`; typical causes
  are missing `contextWindow`/`maxOutputTokens`, undeclared reasoning-level map, disabled model,
  hidden provider, or a decision-family model (not selectable for sessions).
- `missing_credentials` / `needs_auth`: set the referenced env var on the host process, or store the
  tenant secret and reference it with `secret:NAME`; `PUT /v1/settings/providers/{id}/credential`
  returns the exact `secretRef` to put in the document, but remember to save the document too.
- `400` field issues on PUT: fix the named field path; nothing was stored. Common: literal secret in
  `access.ref`, credential header, unknown model key.
- `409` revision conflict: re-read, re-edit, write with the new revision.
- `409` provider in use: read `references` in the body; repoint bots/teams first or hide the
  provider.
- `provider test` reports `unreachable`/`needs_auth`/`http_...`: report the measured status and
  issue, do not claim success; check base URL, api type and credential.
- Catalog lookup miss: ask the user or pick an existing configured model; do not invent one.

