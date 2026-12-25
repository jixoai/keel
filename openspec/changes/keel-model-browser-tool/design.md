# Design: keel-model-browser-tool (planning)

## 1. Baseline and verified facts (`origin/main` `775d816c`)

All citations were read from the isolated worktree at `origin/main`
`775d816caf158af94f98f97dd8f9e9678649ccc5` on 2026-12-22, except the
`keel.browser-use` branch citations, which are from
`origin/feat/fde2e-bu-cu-plugins` `429b83fe27181c729e041f9c96f195ca5b915b61`
(not an ancestor of `main`; `git merge-base --is-ancestor` exits 1).

### 1.1 The eleven-builtin surface contract

- `internal/toolsurface/surface.go:1-12` is the contract: the model sees
  exactly eleven builtin tools, plus approved plugin `provides.tools` and
  product extras (`media/decision`, super-agent `report`/`ask`, `owner`).
  Dynamic capabilities enter through an aggregate tool's action, never by
  registering a new builtin tool name.
- `surface.go:22-40` enumerates the eleven constants and the product-extra
  `Owner = "owner"`; `builtins.go:36-40` returns exactly those eleven from
  `BuiltinNames()`; `builtins.go:46-60` builds only those eleven in
  `BuiltinTools`.
- `openspec/specs/tool-surface/spec.md:8-43` requires the builtin set to stay
  exactly eleven and explicitly allows the product layer to register extra
  tools (media/decision, super-agent `report`/`ask`, `owner`), each with a
  runtime permission catalog declaration and a Harness whitelist gate.
- `surface.go:150-204` is `actionTool`: closed `actions`, `sequential`,
  `unknownToRun`, per-call `WithToolCallID(ctx, callID)` at line 184, and the
  generic `unknown_action` result through `unknownAction` for out-of-set
  actions. `surface.go:211-225` provides `schema` and `schemaWithActions`
  (advertised enum + optional open validation schema).
- Precedents: `internal/toolsurface/owner.go:10-20,106-131` (`owner` product
  extra, harness-owned closed action schema, nil backend -> `not_wired`,
  sequential) and `internal/toolsurface/sandbox.go:10-23,58-77` (`sandbox`
  product extra, closed actions, sequential, nil backend -> `not_wired`).
- Registration is `cmd/keel/serve.go:1517-1519`:
  `ExtraTools: append(superagentWorkerModelTools(...), NewOwnerTool(...),
  NewSandboxTool(...))`. `internal/host/host.go:76-106` registers builtins and
  `ExtraTools` through the same `tools.allow` filter and fails assembly when
  `toolsurface.ValidatePermissionCatalog()` fails.
- `internal/agent/runner.go:391-421` filters the registry by the Bot's Harness
  `ToolIDs` whitelist; a tool not whitelisted is not visible and a tool the
  registry does not serve is dropped with a diagnostic. A product extra only
  enters a Bot's model face when `harness.tools` lists it.

### 1.2 Permission vocabulary, catalog and endpoint coverage

- `internal/access/keys.go:11-14` says permission keys are the only product
  vocabulary (`domain.action`); `keys.go:275` is the key grammar; tool keys
  include `shell.exec`, `vision.ground` (`keys.go:130,140`) and are declared
  in `keyCatalog` (`keys.go:396-405` for resource-scoped runtime tool keys;
  `tenantScopes = {tenant, all}` at `keys.go:281-284`).
- `internal/access/builtin.go:64-159` holds the seeded presets: `super-admin`
  is `allKeysAt(ScopeAll)`, `tenant-admin` is `allKeysAt(ScopeTenant)` (both
  pick up a new key automatically through `allKeysAt` at `builtin.go:165-174`);
  `bot-operator` is an explicit list (lines 75-134), `viewer` (135-154) and
  `auditor` (155-159) are explicit read-only lists.
- `internal/toolsurface/permissions.go:1-15` states every model tool call
  declares exactly one permission key; a tool published by an approved plugin
  is gated by `plugin.invoke`. `permissions.go:140-152` lists `owner` rows
  and `169-176` lists `sandbox` rows. `permissions.go:180-197` projects every
  `(tool, action)` into `PermissionEndpoints()`; `199-226` is `RequiredKey`
  with a fail-closed base key for unknown actions; `257-268` is
  `defaultToolKeys`; `271-295` is `knownToolActions` (includes `Owner` and
  `Sandbox`); `297-302` is `ValidatePermissionCatalog`, run at host assembly.
- `internal/toolauth/authorizer.go:85-125` resolves the session principal,
  parses the action, looks up `RequiredKey`, and falls back to `plugin.invoke`
  only for an unknown (plugin) tool; `authorizer.go:189-200` shows a product
  extra (`owner`) can require an additional key for a sensitive action.
- `internal/toolsurface/permissions_test.go:16-30` pins the expected tool list
  (currently builtins + media + report/ask + Owner + Sandbox);
  `129-145` runs the coverage gate over `PermissionEndpoints()`;
  `152-175` pins that `bot-operator` holds the whole runtime tool surface
  (except `Owner` and `Sandbox`).
- `internal/access/coverage.go:138` is `CheckCoverage`; `PermissionEndpoints`
  feeds it. There is no new HTTP/CLI/UI endpoint in this change, so the tool
  rows are the only coverage additions.
- A permission key addition has mandatory repository obligations beyond the
  registry: `internal/access/keys_test.go:59-95`
  (`TestRegistryCoversAcceptanceSurface` compares the acceptance list length
  against `Keys()`), `keys_test.go:117-122` (`wantCatalogSize = 78` pinned),
  and the display set (`web/src/data/permission-catalog.ts:1-25,169-186,215-242`
  `CAPABILITIES` + `DOMAIN_ORDER`, `web/locales/en.json:732-742,836` and
  `web/locales/zh-CN.json:732-742,836` `identity.domain.*` /
  `identity.capability.*`, `web/src/data/fixture-identity.ts:484-530,1682-1687`
  `CURRENT_PERMISSIONS` and the `CAPABILITIES`-derived known-key check, plus
  the TUI catalogue test `web/src/screens/books/books.tui.test.tsx:206`, which
  must stay green but derives its count from `CAPABILITIES.length` and needs
  no count edit). The `vision.ground` precedent (`67f1340a`) updated
  `keys_test.go`, `permission-catalog.ts`, both locales and
  `books.tui.test.tsx`, but not `fixture-identity.ts`; that fixture row is
  added here to keep `CURRENT_PERMISSIONS` aligned with the catalogue.
  `permission-catalog.ts:175-186` falls back to raw key/`normal`/`ALL_SCOPES`
  for a missing entry, and `fixture-identity.ts:1682-1687` rejects an unknown
  harness permission as `invalid_permission_key`.
- `internal/botteam/coherence.go:130-161` is the domain-side builtin
  tool->key copy; `coherence_test.go:190-199` rejects non-builtin rows from
  the domain catalog. Product extras deliberately do not enter it (see
  `coherence.go:163-167`). `owner` tool edits that declare a product extra
  with omitted `permissions` are refused because `ToolRequiredKeys` is empty
  (`cmd/keel/owner_tool.go:608-614,1420-1428`); an explicit `browser.use`
  grant must be passed.
- `internal/host/config.go:38-67,482-494`: the tenant document is decoded
  strictly (`DisallowUnknownFields`); its `tools` section is only
  `ToolsConfig{Allow []string}` (`config.go:219-226`). Adding a tenant-level
  browser configuration field would be a separate product-config change.

### 1.3 BrowserPort contract and shipped boundary

- `internal/browserport/errors.go:10-30` is the closed command set (12 page
  commands + `resume`/`release`/`close`) plus the wire-only `heartbeat`;
  `errors.go:73-87` the closed outcomes (`ok`, `needs_human`, `timeout`,
  `cancelled`, `unknown_outcome`, `failed`); `errors.go:111-124` the closed
  error codes (`invalid_request`, `not_found`, `profile_busy`, `lease_lost`,
  `needs_human`, `timeout`, `cancelled`, `unknown_outcome`, `unsupported`,
  `adapter_unavailable`, `policy_denied`).
- `internal/browserport/contract.go:8-19` bounds inline evidence
  (HTML 256 KiB, text/snapshot 64 KiB, refs `blob:sha256:`);
  `contract.go:229-274` defines `Request`/`Result`; `contract.go:291-300`
  states the adapter MUST bind identity only from `Invocation`, never from
  model-controlled arguments; `contract.go:283-289` snapshot refs are opaque
  and lease-scoped.
- `internal/browserport/identity.go:5-20` makes
  `tenantId/botId/accountId/sessionId/toolCallId` mandatory trusted
  invocation tokens; `identity.go:56-64` makes `AccountRef`/`ProfileRef`
  opaque and never model-visible; `identity.go:89-104` requires an exact
  tenant/account/ref binding match (no wildcard).
- `internal/browserport/contract.go:297-299` exposes lease renewal only as the
  separate `Port.Heartbeat` control operation, not as a page-command
  side-effect; `openspec/changes/keel-browser-port/specs/browser-port/spec.md:117`
  says `heartbeat` MAY renew; `internal/browserport/browserporttest/conformance.go:507-565`
  tests idle TTL expiry (`512-514`) and `Heartbeat` directly (`553-558`) and
  never asserts that a page command renews a lease. The mock's per-command
  `Touch` (`internal/browserport/mock.go:607-614`) is implementation
  behavior, not a conformance guarantee.
- `internal/browserport/lease.go:13-17` TTL 5 min / max lifetime 60 min;
  `lease.go:30-38` one active lease keyed by `(tenant, accountRef, profileRef)`;
  `lease.go:166-200` `profile_busy` with bounded retry; `lease.go:272-288`
  rejects a foreign caller or ref with `policy_denied`/`lease_lost`.
- `internal/browserport/wire.go:22-37` `WireVersion = 1`, path
  `/v1/browser-port/v1/commands`, 1 MiB body cap, 1-300 s deadline;
  `wire.go:172-205` loopback + constant-time secret + strict JSON + request
  validation before envelope consumption; `wire.go:427-454` envelope
  verification and invariant that `BotID` must be present; `wire.go:504-541`
  wire request validation; `wire.go:544-584` per-command argument validation;
  `wire.go:587-626` the closed `argsAllowedFields` matrix. The wire is the
  sidecar surface; v1 has no model caller.
- `internal/browserport/journal.go:3-20` documents the journal is a host
  facility, unknown-outcome-only, host-assigned `journalId`, caller/operator
  reads, and "there is no anonymous or model-facing read";
  `journal.go:291-378` `RecordUnknown`; `journal.go:385-439` `ForCaller`;
  `journal.go:441-450` `ForOperator`.
- `internal/browserport/audit.go:18-24` the three audit kinds
  (`browser_port.command`, `browser_port.lease`, `browser_port.journal`);
  `audit.go:212-260` `AuditEventOfResult` (identity, refs, command, outcome,
  error code, phase/attempted, evidence digests only); `audit.go:376-445`
  fail-closed validation.
- `cmd/keel/serve.go:1974-1976` mounts the wire handler; `serve.go:2695-2709`
  builds the production auditor and journal from the core store;
  `serve.go:3441-3459` creates the loopback URL and per-process secret before
  sidecar boot; `serve.go:3730-3765` arms the wire only when a sidecar
  manifest declares both `KEEL_BROWSER_PORT_URL` and
  `KEEL_BROWSER_PORT_SECRET`.
- `cmd/keel/browser_port.go:179-195` selects the adapter: `mock` only when
  `KEEL_BROWSER_PORT_MOCK` is on; otherwise `browserPortUnavailable`.
  `browser_port.go:274-288` answers every command with `adapter_unavailable`.
- `openspec/changes/keel-browser-port/design.md:17-20,64-67,286-292,331-341`
  and `tasks.md:57-59,182-185` record the v1 boundary: no model tool, mock is
  dev/test only, journal reads are host surfaces, BU adapter tasks 5.1/5.2
  remain open.
- `docs/LENS-BROWSER-INTEGRATION.md` §3.4/§10 and
  `site/docs/harness/browser-port.md` §6.1 record the current limits: journal
  HTTP read routes are wired (caller `GET /v1/browser-port/v1/journal/{journalId}`
  verifying the envelope read-only without consuming the nonce; operator admin
  route), `requestId` idempotency is not a replay guarantee, the BU adapter is
  not delivered, `site/docs/harness/browser-port.md` §10 describes the
  model-side `browser` tool, CA/USB unsupported.

### 1.4 The unmerged `keel.browser-use` reference

- `origin/feat/fde2e-bu-cu-plugins:plugins/keel.browser-use/plugin.yaml:1-37`
  declares a `kind: sidecar` provider plugin, `provides.tools: [browser]`,
  loopback-only net permissions and `KEEL_FDE2E_*` env (Omni URL, profile id,
  bound profile id, internal token, session key, timeout).
- `EXTENSIBILITY.md:9-12` says the model-facing tool is `browser` but the
  **published** name is `keel_browser-use_browser`; actions are
  `bind`/`status`/`targets`/`run`/`stop`/`resume`; `run` forwards one raw
  Omni `command` object from a 24-command allowlist (`README.md:15-45`); the
  binding is one env-configured Omni profile per sidecar; `browser.use` +
  `plugin.invoke` is the permission requirement (`EXTENSIBILITY.md:30-35`).
- `internal/pluginpkg/manifest.go:795-804,818-843` namespaces a sidecar tool
  as `<plugin>.<local>` normalized to wire-safe `<a-zA-Z0-9_-{1,64}>`;
  `internal/harnessext/plugin_sidecar.go:513-550` enforces the declared
  `provides.tools` surface and that published-name grammar. That branch
  therefore cannot publish a tool named exactly `browser`.
- The branch itself does not rely on `plugin.invoke` alone: it adds
  `KeyBrowserUse = "browser.use"` (`origin/feat/fde2e-bu-cu-plugins:internal/access/keys.go:139,316`;
  `builtin.go:81` grants it to `bot-operator`) and a toolauth dual gate that
  requires both `browser.use` and `plugin.invoke` for
  `toolsurface.BrowserUse` (`branch internal/toolauth/authorizer.go:189-199`,
  `branch internal/toolsurface/surface.go:35-41` names the published tool
  `keel_browser-use_browser`). On `main`, plugin tools are gated only by
  `plugin.invoke` (`internal/toolauth/authorizer.go:121-125`); the branch's
  dual gate does not change the tool name, plugin-install boundary or Omni
  bridge facts below.
- In-process plugin tools are published verbatim, not namespaced
  (`internal/pluginpkg/manifest.go:838-839`), and a duplicate tool name fails
  registry registration (`internal/agenttool/registry.go:70-79`). No
  in-process plugin on `main` declares `browser`; this change reserves the
  name for the product extra so a future in-process plugin declaring it fails
  assembly loudly instead of shadowing the product tool.
- The branch's sidecar is a Node process (`sidecar.mjs` -> `bridge-core.mjs`)
  over the loopback Omni `/api/cmd` bridge. It has none of BrowserPort's
  trusted-invocation binding, lease registry, evidence bounds/hashing, journal
  or `auth_events` audit; it is not a BrowserPort adapter.

### 1.5 Product-layer backend conventions

- `cmd/keel/owner_tool.go:142-170` and `cmd/keel/sandbox_tool.go:81-105`
  show the trusted-context pattern: `agentcore.ToolRunScopeFromContext(ctx)`
  gives tenant/session, `accesswire.Bridge.SessionPrincipal(ctx, tenantID,
  sessionID)` gives the Bot/account principal, and failures are typed tool
  results (`run_scope_missing`, `permission_denied`, `not_wired`,
  `backend_error`).
- `internal/agentcore/tool_scope_ctx.go:16-25,42-46,50-63` defines the run
  scope and the per-call `ToolCallID`; `toolsurface/surface.go:184` stamps the
  tool call id into the context before invoking the tool.
- `internal/toolsurface/errors.go:22-72` is the tool error envelope
  (`ErrorResultWithFeedback`, `unknownAction`, `notWired`).

## 2. Decision: how the model-facing tool enters the surface

### 2.1 Options evaluated

| Option | Entry mechanism | Assessment |
| --- | --- | --- |
| (a) Product-extra aggregate tool `browser` registered by the product layer | `ExtraTools` in `cmd/keel/serve.go:1517-1519`, harness-owned `actionTool` (`surface.go:150-225`), backend interface like `OwnerBackend`/`SandboxBackend` | **Recommended.** Exact tool name `browser` (reserved for the product extra; in-process plugins publish verbatim and a duplicate fails registration, `manifest.go:838-839`, `agenttool/registry.go:70-79`); closed action set in one harness-owned schema; every action has a `browser.use` permission row; eleven builtins unchanged (`BuiltinNames` stays 11); follows the sanctioned product-extra path in `surface.go:3-8` and `openspec/specs/tool-surface/spec.md:8-43`; product backend owns trusted-context resolution, default binding, executor, audit and fail-closed adapter selection; no plugin install/approval boundary needed. |
| (b) An action on an existing aggregate tool (e.g. `bash` or `mcp`) | Add browser action(s) to an existing builtin's closed action set | **Rejected.** No existing aggregate owns a browser resource; it would change a builtin tool's schema/description and manifest hash for every bot/run, merge unrelated permissions (a `bash` browser action would be gated by `shell.exec` unless the catalog splits per action, which the aggregate model does not express cleanly), and remove independent revocation of browser access. It also contradicts "an aggregate tool owns its capability family" (`surface.go:3-8`) and would make the browser surface invisible as a capability in permission UIs. |
| (c) Static plugin-provided `browser` tool (revive `keel.browser-use`) | Install `keel.browser-use` sidecar via `provides.tools` | **Rejected as the model surface.** Published tool name is `keel_browser-use_browser`, not `browser` (`manifest.go:799-804,830-843`; `plugin_sidecar.go:519-523`); installing the plugin changes the tool manifest hash and needs install approval; the unmerged branch adds `browser.use` and a toolauth dual gate requiring `browser.use` AND `plugin.invoke` (`branch keys.go:139,316`; `branch authorizer.go:189-199`; `branch builtin.go:81`; on `main` plugin tools are gated by `plugin.invoke` only, `authorizer.go:121-125`), so the capability key exists on the branch but the tool still sits behind the plugin boundary and name; the branch is a Node bridge directly to Omni (env-token, single profile id, raw Omni commands) and bypasses BrowserPort's trusted invocation, lease registry, evidence bounds, journal and audit (`keel-browser-port/design.md:17-20,331-341`). It also requires a second runtime (Node >= 20) and duplicates trusted-context/auth. Keeping the branch unmerged and un-revived is consistent with issue #565's options; a plugin bridge is not a BrowserPort client. |
| (d) Dynamic capability via `mcp` aggregate | Expose a browser MCP server | **Rejected.** MCP tools are external servers and would be gated by `mcp.use`/server configuration, not a browser key; trusted tenant/Bot/account/session binding would not be derived by Keel, and BrowserPort's lease/journal/audit contract would be bypassed. No new `browser` action on `mcp` would satisfy the capability boundary. |

### 2.2 Recommended shape

- Add `const Browser = "browser"` (product extra; not in `BuiltinNames`) and
  `NewBrowserTool(backend BrowserBackend) agentcore.AgentTool` in a new
  `internal/toolsurface/browser.go`. `BrowserBackend` mirrors `SandboxBackend`:
  `Invoke(ctx context.Context, action string, args json.RawMessage)
  (agentcore.AgentToolResult, error)`.
- `NewBrowserTool` uses `actionTool` with:
  - `name: "browser"`; a description that states the closed action set, that
    identity/refs come from trusted context, that `needs_human` requires a
    human in the visible window and then `resume`, and that `unknown_outcome`
    is terminal (no retry);
  - `schema: schemaWithActions(browserActions, browserSchemaExtra())` so the
    model sees the capability boundary as an enum (`surface.go:220-225`);
  - `validationSchema: schema(browserSchemaExtra())` (action stays a plain
    string, like `ownerValidationSchema` `owner.go:100-104`), so an out-of-set
    action reaches the tool's typed envelope instead of generic validation;
  - `actions: browserActions`, `sequential: true` (browser state is ordered
    within a model turn: open -> click -> read; `surface.go:174-179`), and
    `unknownToRun: false` so an out-of-set action returns the generic typed
    `unknown_action` with `availableActions` (`surface.go:192-203`,
    `errors.go:53-60`) and never runs the backend;
  - `backend == nil` -> `notWired(Browser, ...)` (`errors.go:70-72`), keeping
    the tool present (surface is constant per assembly) while failing closed.
- Reserve the tool name `browser` for this product extra: sidecar/webview
  tools are namespaced (`manifest.go:818-843`) but in-process plugin tools are
  published verbatim (`manifest.go:838-839`), and a duplicate tool name fails
  registry registration (`agenttool/registry.go:70-79`). No in-process plugin
  on `main` declares `browser`; a future one would fail assembly, not shadow
  the product tool.
- Register `toolsurface.NewBrowserTool(browserToolBackend)` in `ExtraTools`
  beside `NewOwnerTool`/`NewSandboxTool` at `cmd/keel/serve.go:1517-1519`.
  `BuiltinNames()`/`BuiltinTools()` are untouched; the eleven-builtin manifest
  hash does not change. `ValidatePermissionCatalog` runs at host assembly
  (`host.go:102`) and requires the new rows. The Bot's Harness must list
  `browser` (runner.go:391-421); a Bot without it never sees the tool.

## 3. Closed schema

### 3.1 Actions

`browserActions` is the exact BrowserPort command list in contract order
(`errors.go:44-49`):

```
open, read, snapshot, click, fill, press, scroll, waitFor, upload,
download, screenshot, getState, resume, release, close
```

`heartbeat` is a wire-level control mapped to `Port.Heartbeat` (not a page
command; `errors.go:24-29`, `wire.go:39-41`). It is **not** a model action:
exposing it would let a model hold a profile indefinitely within the
60-minute max lifetime without doing work, and the model cannot call it while
waiting for a human. The model gets exactly the 15 commands; `leaseId` is
returned by `open` and passed to every other action (except `open`, which
forbids a lease id, mirroring `wire.go:532-537`).

**Lease renewal does not rely on adapter page-command renewal.** Renewal is
only the contract `Port.Heartbeat` operation (`contract.go:297-299`), the
browser-port spec says `heartbeat` MAY renew
(`openspec/changes/keel-browser-port/specs/browser-port/spec.md:117`), and the
conformance suite tests TTL expiry and `Heartbeat` directly, never
page-command renewal (`browserporttest/conformance.go:507-565`); the mock's
per-command `Touch` (`mock.go:607-614`) is not a contract guarantee. The
model path therefore uses a narrow host renewal path: after returning a
`needs_human` result, the host executor heartbeats only that lease through a
bounded 30 s ticker until `resume`/`release`/`close`, a
`lease_lost`/`policy_denied` result, the 60-minute max lifetime, or the
run/session terminates (`design.md §4`). It does not heartbeat ordinary
successful `open`/page-command/`resume` calls or idle leases, so an abandoned
`open` expires at the 5-minute idle TTL and frees the profile. A conforming
adapter that renews only on `Heartbeat` keeps the lease alive through a long
human step; `Heartbeat` failure is audited and yields
`lease_lost`/`policy_denied` for later calls.

The action list is a new local `var browserActions` (like
`ownerActions`/`sandboxActions`), with string values equal to the BrowserPort
commands; it is declared in `knownToolActions()` (`permissions.go:271-295`)
so `ValidatePermissionCatalog` checks every action has a permission row.

### 3.2 Arguments (closed per-command matrix)

The model tool accepts only the BrowserPort `Args` fields (`contract.go`
`Args`, `wire.go:587-626`) and `leaseId` (plus the `action` envelope field).
The matrix follows `argsAllowedFields` (`wire.go:590-626`) with two deliberate
differences: `authMethod` is not a model field (§3.2 below), and the
host-issued `leaseId` is a model field handled outside `Args`. `upload` has
no `ref`: the wire matrix allows only `selector`, `fileRef`, `timeoutMs` for
`upload` (`wire.go:615-616`), so the model schema mirrors that exactly and a
`ref` on `upload` is `invalid_arguments`:

| Action | Allowed model fields |
| --- | --- |
| `open` | `url` (absolute `http`/`https` only), `timeoutMs` (optional) |
| `read` | `selector?`, `format?` (`text`\|`html`), `timeoutMs?` |
| `snapshot` | `timeoutMs?` |
| `click` | `selector` or `ref`, `timeoutMs?` |
| `fill` | `selector`, `value`, `timeoutMs?` |
| `press` | `key`, `selector?`, `timeoutMs?` |
| `scroll` | `dx`, `dy`, `timeoutMs?` |
| `waitFor` | at least one of `selector`, `text`, `url`, `timeoutMs?` |
| `upload` | `selector`, `fileRef`, `timeoutMs?` (no `ref`: `wire.go:615-616`) |
| `download` | `selector` or `ref`, `timeoutMs?` |
| `screenshot` | `fullPage?`, `timeoutMs?` |
| `getState`, `resume`, `release`, `close` | `timeoutMs?` |

- `leaseId`: opaque host-returned token, 1-128 bytes (`lease.go:26-27`
  `maxLeaseIDBytes`; the wire accepts up to 256 but the registry rejects
  longer as `lease_lost` — the model schema enforces ≤128).
- **No identity or ref fields:** `accountRef`, `profileRef`, `tenantId`,
  `botId`, `accountId`, `sessionId`, `toolCallId`, `pluginId` are absent from
  the schema and are explicitly checked by the backend against the raw JSON
  key set before any executor call. If present — even if equal to the
  caller's binding — the backend returns the toolsurface
  `invalid_arguments` envelope (`CodeInvalidArguments`, `surface.go:103-135`),
  never calls the adapter and opens no profile. `toolsurface` has no
  `policy_denied` envelope code; the BrowserPort `policy_denied` code is only
  produced by the port/lease layer and is mapped into the toolsurface envelope
  (`§3.4` mapping table). This is stronger than a silent strip: it matches
  `identity.go:56-64,89-104` and the browser-port spec's "model tries to
  choose another account" scenario.
- **No `authMethod`:** the schema excludes it; the backend passes the zero
  value (password default). `ca_certificate`/`usb_key` are explicitly
  unsupported in BrowserPort; omitting the field prevents the model from
  asking for a partial flow and keeps the typed `unsupported` refusal for a
  future schema that adds it.
- **Per-command closedness:** any field outside the action's row is
  `invalid_arguments` (never ignored), matching `wire.go:544-559`.
- **Limits:** `url` ≤ 2048 bytes; `selector` ≤ 512; `value` ≤ 16 KiB;
  `key` ≤ 64; `text` ≤ 2048; `selector`/`ref`/`fileRef` tokens non-empty and
  whitespace-free; `leaseId` ≤ 128; `dx`/`dy` within ±100000; `format` and
  `fullPage` enums/bools as the contract. `timeoutMs`: the model schema uses a
  **stricter model-side bound** of `1000..300000` ms and further clamps to the
  host deadline (default 30 s); the wire rejects only negative `timeoutMs`
  (`wire.go:545`) and clamps positive values to the request deadline
  (`wire.go:245-249`; the deadline is 1–300 s, `wire.go:32-37`), so this is a
  model-surface bound, not a wire-contract bound. `fileRef`: BrowserPort only
  says "Keel file reference" (`contract.go:222-224`) and the mock only
  rejects path-shaped values (`mock.go:991-992,1470-1472`); there is no host
  file-reference resolver in the contract. This change therefore defines
  `fileRef` as an **adapter-local opaque token**: the model layer enforces a
  conservative token check (non-empty, ≤ 512 bytes, no `/`, `\`, `..` or
  `file:` scheme, no whitespace), passes it unchanged to the adapter, and the
  adapter resolves it; a host-side resolver is a follow-up, not part of this
  change. A host-path-shaped value is refused with `invalid_arguments` before
  dispatch. The backend validates and clamps these before constructing
  `browserport.Request`.

### 3.3 Trusted identity and default-profile binding

The model path is host-mediated: there is no sidecar secret and no
`keel.invocation` envelope. The trusted identity is the session principal,
reused from the product-extra pattern:

1. `scope, ok := agentcore.ToolRunScopeFromContext(ctx)` -> tenant/session
   (`owner_tool.go:147-160`, `sandbox_tool.go:85-97`); if absent ->
   `run_scope_missing`.
2. `principal, err := access.Bridge.SessionPrincipal(ctx, tenantID,
   sessionID)` -> `AccountID` and `BotID`; if absent/disabled ->
   `permission_denied` (`owner_tool.go:162-167`, `sandbox_tool.go:99-103`).
   `BotID` is mandatory for BrowserPort (`wire.go:440-442` requires a
   Bot-owned invocation), so a session without a Bot fails closed with
   `adapter_unavailable` (or `permission_denied` if no principal). A session
   owned by a human account with no Bot has no browser profile binding.
3. `toolCallID := agentcore.ToolCallIDFromContext(ctx)`; `surface.go:184`
   stamps the provider tool call id before `Execute`. It must be a token
   ≤128 bytes; if missing or malformed, the backend assigns a host-generated
   `browser-req-<32 hex>` value and uses it as both `ToolCallID` and
   `requestId` (never model-supplied; same fallback as step 5).
4. `Invocation` is constructed:
   `TenantID: scope.TenantID`, `BotID: principal.BotID`,
   `AccountID: principal.AccountID.String()`, `SessionID: scope.SessionID`,
   `ToolCallID: toolCallID`, `PluginID: ""`. The model path has no plugin id;
   the journal records the caller via the five mandatory identity fields
   (`journal.go:291-378`); a future caller-kind extension is out of scope.
   `Invocation.Validate()` (`identity.go:25-54`) is checked before any Port
   call; a partial invocation returns `adapter_unavailable` with no evidence.
5. `requestID` is derived once per model tool call, never model-supplied:
   reuse `toolCallID` when it is a valid token (non-empty, ≤128 bytes, no
   whitespace, the same `validJournalToken` shape `journal.go:612-614` and
   `validWireToken` `wire.go:653-655` require), otherwise generate
   `browser-req-<32 hex>` from `crypto/rand`. The same value is passed to the
   shared executor, written as `AuditEvent.RequestID` (`audit.go:215-260`) and
   passed to `Journal.RecordUnknown` (which hard-requires a valid requestId,
   `journal.go:302-304`). Stability rule: within one tool call the value is
   fixed and identical across command audit and journal row; a new model call
   (even a retry) gets a new provider tool-call id and therefore a new
   requestId; the model cannot supply or reuse a `requestId` (not in the
   schema, refused `invalid_arguments`). As shipped, requestId is a
   correlation key, not an idempotency guarantee
   (`docs/LENS-BROWSER-INTEGRATION.md:226`).

**Default-profile binding rule.** BrowserPort requires opaque `accountRef`
and `profileRef` (`contract.go:229-239`, `identity.go:56-87`). The model has
no profile-selection argument, so the product backend resolves a deterministic
default binding from the trusted principal:

- profile key: `default` (the only key in v1; canonical spelling `"default"`);
- `accountRef := "keel-account:" + principal.AccountID.String()`;
- `profileRef := "keel-profile:" + principal.AccountID.String() + ":default"`.

The adapter owns the mapping from these opaque strings to its own browser
profile (the BU adapter would map the profile ref through its binding table;
`keel-profile:<accountId>:default` is not an Omni profile id and never
appears in the wire). The host never interprets the refs; it only binds and
compares them (`identity.go:56-64`, `lease.go:30-38`). One active lease per
`(tenant, accountRef, profileRef)` follows from `lease.go:34-38`; a second
`open` returns `profile_busy` with `retryAfterMs`. The host does not impose
a global one-account-one-profile rule; the canonical default naturally gives
each account one default profile, while a product/adapter may bind other
profiles through a static resolver seam later.

A `BrowserBindingResolver` interface is added in the product layer
(`cmd/keel`/`internal/browserport`) so tests and a future explicit binding
table can replace the default implementation without changing the model
schema. Resolution never reads model arguments, headers or query parameters.
No tenant-document field is added in this change: `host.TenantConfig` decodes
strictly and adding a `browser` section is a separate product-config change
if an operator override is later required.

### 3.4 Result shape

The backend returns a structured tool result (JSON content + structured
content, matching `sandboxJSONResult`/`ownerJSONResult` shapes) whose normal
envelope is:

```json
{
  "outcome": "ok|needs_human|timeout|cancelled|unknown_outcome|failed",
  "leaseId": "lease-…",
  "pageId": "page-…",
  "url": "https://example.test/",
  "title": "Example",
  "evidence": {
    "url": "https://example.test/",
    "title": "Example",
    "capturedAt": "…",
    "html": "bounded redacted prefix",
    "htmlTruncated": true,
    "htmlSha256": "…",
    "htmlRef": "blob:sha256:…",
    "text": "…",
    "textTruncated": false,
    "textSha256": "…",
    "textRef": "blob:sha256:…",
    "snapshot": "…",
    "snapshotSha256": "…",
    "snapshotRef": "blob:sha256:…",
    "screenshotSha256": "…",
    "screenshotRef": "blob:sha256:…",
    "screenshotWidth": 1280,
    "screenshotHeight": 720,
    "downloadSha256": "…",
    "downloadRef": "blob:sha256:…",
    "downloadFilename": "report.pdf",
    "downloadBytes": 12345
  },
  "state": { "url": "…", "title": "…", "pageId": "…", "lease": { "leaseId": "lease-…", "state": "active", "expiresAt": "…" } },
  "snapshotRefs": [{ "ref": "…", "selector": "#submit", "label": "Go" }],
  "human": { "reason": "login", "instructions": "…", "windowVisible": true, "expiresAt": "…" },
  "timeout": { "phase": "observe", "attempted": false },
  "attempted": false,
  "journalId": "bpj_…",
  "error": { "code": "adapter_unavailable", "message": "…", "retryable": false }
}
```

- Fields are omitted when absent (`state`, `human`, `timeout`, `journalId`,
  `error`, `snapshotRefs`, truncated flags/empty evidence fields). `evidence`
  obeys the contract bounds (`contract.go:8-19`): inline HTML/text/snapshot
  are bounded and redacted, full bytes are content-addressed by ref, and
  screenshot/download bytes are **never** inlined (only hash, ref,
  dimensions/filename/size). Fill values and credentials never appear in the
  result; redaction is fail-closed (`evidence.go`).
- `outcome` is always one of the closed set (`errors.go:73-87`);
  `error.code` is always one of the closed codes when non-ok (`errors.go:111-124`).
  `outcome=needs_human` is not `IsError`; the others (`failed`, `timeout`,
  `cancelled`, `unknown_outcome`) and pre-dispatch refusals map to the
  toolsurface error envelope with `IsError` and a tool feedback hint (see
  §3.5-3.7). `outcome=ok` is `IsError=false`.
- Model-surface bounds are the same as the wire: bounded HTTP-like JSON
  result; the evidence fields keep the `browserport` JSON tags so a future
  transport/UI can render the same shape (`wire.go:715-719`). The tool adds
  no screenshot/download byte payload.
- **Fixed model-visible projection (MUST):** the model result is a strict
  projection of the BrowserPort `Result`, never the raw host result. It
  contains exactly: `outcome`, `leaseId`, `pageId`, `url`, `title`, `evidence`
  (bounded redacted fields + hashes/refs, no bytes), `snapshotRefs`, `state`
  (`url`, `title`, `pageId`, and `lease` limited to `{leaseId, state,
  expiresAt}`), `human` (`reason`, `instructions`, `windowVisible`,
  `expiresAt`), `timeout` (`phase`, `attempted`), `attempted`, `journalId`,
  and `error` (`code`, `message`, `retryable`, `retryAfterMs`). It MUST omit
  `accountRef`, `profileRef`, and the identity echo `tenantId`/`botId`/
  `accountId`/`sessionId`/`pluginId` everywhere model-visible, including
  `state.lease` and `lease`; those refs/identity fields remain in host audit
  and journal rows only (`lease.go:497-505` echoes refs for the host contract,
  which the projection strips). The model can never feed a ref back; the
  schema rejects any attempt. Implementation tests pin this exact projection.
- **Tool envelope code mapping** (`toolsurface` has no `policy_denied` code,
  `surface.go:103-135`; `CodeConflict` is `read.go:17`): pre-dispatch schema/
  field/identity refusal -> `invalid_arguments`; missing run scope ->
  `run_scope_missing`; missing principal -> `permission_denied`; runtime/
  audit/journal absent -> `not_wired`. For a BrowserPort result the
  structured result keeps the closed BrowserPort `error.code`; the toolsurface
  `error.code` field is mapped: `invalid_request` -> `invalid_arguments`,
  `not_found` -> `not_found`, `profile_busy`/`lease_lost` -> `conflict`,
  `policy_denied` -> `permission_denied`, `adapter_unavailable`/`timeout`/
  `cancelled`/`unknown_outcome`/`unsupported` -> `backend_error`. `ok` and
  `needs_human` are non-error (`IsError=false`).

### 3.5 `needs_human` and `resume`

- When the adapter returns `outcome:"needs_human"`, the result includes
  `human.{reason, instructions, windowVisible, expiresAt}`, `leaseId` and
  evidence if the page was observed. `reason` is the closed
  `login|2fa|captcha|consent|other` (`errors.go:147-168`).
- The tool result carries a hint/next_action in the tool feedback envelope:
  "A human must act in the visible browser window (`windowVisible:true`).
  Relay `instructions` to the user; do not type credentials or one-time codes
  into `fill`. After the user confirms the step is complete, call
  `browser {action:\"resume\", leaseId:\"…\"}`. If `windowVisible` is false, the
  adapter cannot satisfy a human step; report that limitation."
- A human types credentials directly into the visible window; Keel never
  receives them (`openspec/changes/keel-browser-port/design.md:217-237`). A headless
  adapter MUST NOT return `needs_human`; it returns `unsupported`, which the
  tool reports as a typed failure with a hint.
- `resume` re-observes the page. If the human state is unresolved, the result
  remains `needs_human` (still bounded by the human/lease timeout); if resolved,
  it continues. `resume` is subject to the same `browser.use` key and the same
  open `leaseId`; a stale lease returns `lease_lost` and the model must not
  retry a side effect (`openspec/changes/keel-browser-port/design.md:229-237`).
  Because the host renewal ticker (`§3.1`, `§4`) heartbeats only the lease
  whose human step is pending, a long human step does not expire the lease
  from adapter inactivity; the ticker stops at `resume`/release/close/run
  termination, the lease still ends at the 60-minute max lifetime
  (`lease.go:13-17`), and a lost lease is reported as `lease_lost`, never a
  fabricated continuation.
- No new approval/tool flow is invented; the existing `approve` tool is for
  host decisions and is not used to capture browser credentials.

### 3.6 `unknown_outcome` and `journalId`

- An adapter `unknown_outcome` is terminal for automation. The host executor
  journals it before releasing the result, exactly as the wire does
  (`wire.go:277-318`; `journal.go:291-378`), and returns the host-assigned
  `journalId` (`bpj_...`, `journal.go:271`). Only `unknown_outcome` carries a
  `journalId` (`contract.go:269-271`); the adapter never sets it.
- If the journal is not wired, or the journal/audit write fails, the result is
  withheld as a non-retryable `adapter_unavailable` and no success/evidence is
  returned (`wire.go:291-315`; `keel-browser-port/design.md:314-323`). If the journal row was
  written but its audit failed, the journalId may be kept in the command audit
  row as the wire does, but the caller still gets the refusal.
- The model-facing result carries `outcome:"unknown_outcome"`,
  `attempted:true`, `journalId`, `error.code:"unknown_outcome"` with
  `retryable:false`, and a hint: "Do not retry this side-effecting action.
  Call `browser {action:\"getState\", leaseId}` to observe the current page,
  report the outcome and journalId; an operator can reconcile the journal."
  The model is not given a journal read tool; `journal.go:18-20` keeps reads
  as host surfaces (`ForCaller`/`ForOperator`), and the caller journal HTTP
  route (wired by `keel-browser-port` task 3.6) remains a host surface
  (`LENS-BROWSER-INTEGRATION.md` §3.4), not a model tool.
- `getState` after a lost lease returns `lease_lost`, never a fabricated ok
  (`keel-browser-port/design.md:207-210`).

### 3.7 `adapter_unavailable` — fail-closed today

- Production binds the fail-closed port until a real adapter is statically
  assembled: `browserPortAdapter(false)` returns `browserPortUnavailable`
  (`browser_port.go:179-188,274-288`), whose every command is
  `outcome:"failed"`, `error.code:"adapter_unavailable"`, non-retryable (or
  `retryable:false`) with no evidence and no lease. `KEEL_BROWSER_PORT_MOCK`
  is a development/test switch only (`browser_port.go:179-182`,
  `keel-browser-port/design.md:64-67`); production must never bind mock success.
- The model tool is registered as a constant product extra, so a model can
  call it before an adapter exists; the backend must return the typed
  `adapter_unavailable` (or `not_wired` if the product runtime is absent),
  never invent success or fall back to mock. Its hint says the browser
  capability is not configured in this deployment.
- Today no real adapter is bound (`keel-browser-port` tasks 5.1/5.2 open,
  `tasks.md:182-185`); therefore the implementation's production acceptance
  test is precisely: with `BrowserPortMock=false`, every `browser` action
  returns `adapter_unavailable` and writes the failed command audit row.
- `profile_busy` and `adapter_unavailable` may carry `retryAfterMs`. The
  browser-port design text says 0-60000 (`keel-browser-port/design.md:257-261`),
  but the shipped lease registry caps it at 30 s (`lease.go:24-25,188-201`)
  and the conformance suite asserts `<= 30000` (`browserporttest/conformance.go:474`);
  for the current adapter/lease registry the bound is **0-30000 ms**. The model
  tool preserves it and hints "retry later" only where the contract allows it.
  Side-effecting commands are never auto-retried; read-only commands (`read`,
  `snapshot`, `getState`, `screenshot`) are the only retryable ones within the
  deadline (`keel-browser-port/design.md:259-261`).

### 3.8 Policy: no credential/cookie capture; audit every call

- The tool accepts no cookie, storage-state, password, token, auth-header or
  attachment-bytes argument. `fill` receives non-secret form values only; its
  value is redacted from evidence and never written to audit
  (`keel-browser-port/design.md:211-215`, `contract.go` `Args.Value` comment). Login/2FA/captcha/
  consent are delegated to `needs_human`; `fill` of a password-like field is
  not a credential capture path because the adapter/adapter policy must
  never return the value in evidence; the tool schema description tells the
  model not to enter credentials and to use `needs_human`.
- `upload` takes an adapter-local Keel `fileRef` opaque token (conservative
  non-path check at the model layer; `contract.go:222-224`, `mock.go:991-992,1470-1472`),
  never a host path;
  `download` returns metadata/hashes only, never bytes; `screenshot` returns
  hash/ref/dimensions only. Evidence redaction is fail-closed: a redaction
  failure fails the command (`keel-browser-port/design.md:270-272`, `evidence.go`).
- **Audit every call.** The model-path executor writes the same audit rows as
  the wire: one `browser_port.command` row per call (tenant, Bot, account,
  session, tool-call id, adapter, accountRef, profileRef, command, outcome,
  error code/phase/attempted, duration, leaseId, journalId, requestId, five
  evidence SHA-256 digests) plus lease acquire/release/close rows and the
  expiry sweep/drain (`audit.go:18-24,212-260`; `wire.go:328-383`). The
  terminal audit row runs on a detached bounded context and is written before
  the result is released; an audit failure withholds the result as
  non-retryable `adapter_unavailable` (`audit.go:90-110`; `keel-browser-port/design.md:314-323`).
  Permission denials before the backend are audited by the existing access
  engine/toolauth denial path (`authorizer.go:85-160`).
- The model path sets `Invocation.PluginID=""`; audit rows therefore carry no
  pluginId but carry all five caller identity fields and the adapter name.
  The adapter name is `mock` only in dev/test; production is `unavailable`
  until a real adapter is bound (`browser_port.go:190-195`).

## 4. Host executor and wiring

The wire handler currently owns the execute -> `normalizeWireResult` ->
unknown journal -> command audit -> lease audit/drain pipeline
(`wire.go:211-326`). Duplicating that logic in the model backend would drift
the journal/audit fail-closed behavior. The design factors a host-side
`browserport.Executor` (new file in `internal/browserport`, or a host
package) that both callers use:

- `Execute(ctx, Invocation, AccountRef, ProfileRef, Command, LeaseID, Args,
  requestID)` runs validation, `Port.Execute` (or `Port.Heartbeat`), result
  normalization, unknown-outcome journal-before-release, command audit,
  lease lifecycle audit, and lease audit drain with the exact semantics the
  wire already has (`wire.go:172-326`). It never authenticates the wire secret
  or envelope — those stay in the wire handler. `requestID` is always the
  host-derived value from §3.3; the executor never accepts it from the model.
- **Model-path lease renewal:** only a lease with a pending `needs_human`
  continuation is heartbeated. The executor starts a bounded 30 s ticker when
  it returns `needs_human`, calls `Port.Heartbeat` on the trusted
  `Invocation`/refs, and stops the ticker on `resume`, `release`/`close`, a
  `lease_lost`/`policy_denied` result, the adapter's 60-minute max lifetime,
  or run/session termination. Ordinary successful commands and idle leases
  are not renewed, so an abandoned `open` expires at the 5-minute idle TTL and
  frees the profile. Heartbeat rows are audited via `AuditEventOfHeartbeat`
  (`audit.go:262-290`); an audit failure withholds the command result as usual.
  This is the contract renewal path (`contract.go:297-299`), not the mock's
  per-command `Touch`; sidecar/wire leases keep their own caller-driven
  `heartbeat` behavior and are not auto-heartbeated by the host.
- `cmd/keel/serve.go` builds one `browserPortRuntime` (port + auditor +
  journal + executor + lease sweep) from the core store, independent of
  whether a sidecar route is armed. The wire handler's audience/secret
  injection remains gated by manifest declarations (`serve.go:3730-3765`),
  so the sidecar surface is unchanged; the model tool can work in a
  deployment with no BrowserPort sidecar. The wire route, its auth edge and
  its secret are not loosened or bypassed.
- The browser tool backend resolves the runtime lazily (like
  `liveCheckpointRuntime` usage) because `ExtraTools` is assembled at
  `serve.go:1517-1519` before the plugin surface constructs the runtime at
  `serve.go:3762`. Before the runtime is set (or if the store/audit/journal
  wiring is absent), every call returns typed `not_wired` or
  `adapter_unavailable`; it never runs without audit/journal.
- The runtime's lease audit sweep runs for the model path too (same 30 s
  bounded sweep, `browser_port.go:234-263`), so a naturally expired lease is
  audited even when no sidecar calls the wire. `KEEL_BROWSER_PORT_MOCK`
  selects the mock adapter only in dev/test (`browser_port.go:179-188`); the
  static adapter selection is shared by the wire and model path.

Alternative considered and rejected: having the model backend call the
loopback wire over HTTP with a host-minted secret/envelope. It would require
the backend to hold the process secret, mint envelopes for an audience tool
it does not own, and add a network round trip; it also breaks the wire's
"only one sidecar consumer" invariant (`browser_port.go:57-94`). Calling the
host runtime in-process is simpler and keeps the wire's trust boundary.

## 5. Permissions

### 5.1 Key

Add `KeyBrowserUse = "browser.use"` in `internal/access/keys.go`:

```go
key(KeyBrowserUse, "Use the browser", RiskHigh, RelationNone, tenantScopes...)
```

- Name matches the existing key grammar (`keys.go:275`); `browser.use` is the
  only key for the capability. It is tenant-level (`RelationNone`,
  `tenantScopes`: tenant/all) like `mcp.use`/`sandbox.run` (`keys.go:386,429`),
  because the browser profile binding is account-scoped by trusted context,
  not a Keel resource with own/team relation tuples. The session is the caller
  identity; the account-derived binding prevents cross-account use. Risk is
  `high` (drives a real logged-in browser; side-effecting navigation/upload/
  download; no credential read; not an identity/permission mutation, so not
  `critical`).
- Every `browser` action (`open` through `close`, including `release`/`close`)
  maps to `browser.use` in `toolPermissionCatalog`; there is no split
  read-only key. Rationale: `read`/`snapshot`/`getState`/`screenshot` require
  an open lease and can expose page content from a logged-in profile;
  `open` itself is a navigation side effect; one key makes revocation
  atomic and avoids a weaker key that could drive a live browser. Rejected
  alternative: separate `browser.read` (would not map cleanly to the
  stateful lease lifecycle and would complicate Bot coherence).

### 5.2 Preset grants

- `super-admin` and `tenant-admin`: automatically include `browser.use`
  through `allKeysAt(ScopeAll)` / `allKeysAt(ScopeTenant)` (`builtin.go:66-73,165-174`).
  No manual rows needed.
- `bot-operator`: add `{Key: KeyBrowserUse, Scope: ScopeTenant}` to the
  explicit list (`builtin.go:75-134`). The preset is the operator runtime-tool
  surface and `TestBotOperatorHoldsTheWholeToolSurface` pins every non-owner/
  non-sandbox tool key (`permissions_test.go:152-175`). If the key is granted
  at team/own scope it is invalid (tenant-level key allows only tenant/all;
  `selfCheckCatalog` rejects), so tenant scope is the correct row.
- `viewer` and `auditor`: no grant (default deny). Their explicit lists are
  read-only (`builtin.go:135-159`); a custom group or direct grant can add
  `browser.use` explicitly.
- `owner`/`sandbox` precedent: product extras with tenant-admin-only keys are
  excluded from the operator test; `browser.use` is not such a key (operators
  run bots), so no exclusion is added. Open question 4 asks for confirmation.

### 5.3 Tool permission catalog and coverage obligations

- Add `Browser` to `knownToolActions()` with all `browserActions`
  (`permissions.go:271-295`), and 15 `{Tool: Browser, Action: <action>,
  Key: access.KeyBrowserUse}` rows to `toolPermissionCatalog`
  (`permissions.go:140-176` next to `Owner`/`Sandbox`). This is required by
  `ValidatePermissionCatalog` (`permissions.go:297-302`) and run at host
  assembly (`host.go:102`).
- `PermissionEndpoints()` automatically emits one `Endpoint{Kind: EndpointTool}`
  per row (`permissions.go:186-197`); `TestPermissionEndpointsPassTheCoverageGate`
  (`permissions_test.go:129-145`) proves `browser.use` is registered and
  every row has a key. No HTTP/CLI/UI endpoint is added in this change;
  therefore no `access.EndpointHTTP`/`EndpointCLI`/`EndpointUI` rows are
  added. Any future browser UI/CLI/admin journal route MUST declare
  `browser.use` (HTTP/CLI/UI) and pass the coverage gate in its own change.
- Update `TestPermissionCatalogIsComplete` (`permissions_test.go:16-30`) to
  include `Browser` among product extras; update `TestRequiredKeyMapping`
  and add browser-specific cases. `botteam`'s domain catalog stays
  builtin-only (`coherence.go:130-161`); product extras are resolved by
  toolauth at call time, and an explicit permission is required when `owner`
  edits a Bot's tool list with a product extra (`owner_tool.go:608-614,1420-1428`).
- **Mandatory registry and display-catalogue updates (S2.1/S2.4):**
  add `KeyBrowserUse` to the acceptance-surface list in
  `internal/access/keys_test.go:59-95`, update `wantCatalogSize` from 78 to 79
  at `keys_test.go:117-122`, and update the web display set:
  `web/src/data/permission-catalog.ts` (`spec("browser.use", ... , "high",
  TENANT_SCOPES)` in `CAPABILITIES` plus a `browser` entry in `DOMAIN_ORDER`),
  `web/locales/en.json` and `web/locales/zh-CN.json`
  (`identity.domain.browser`, `identity.capability.browser_use`), and
  `web/src/data/fixture-identity.ts` (add `"browser.use": "tenant"` to
  `CURRENT_PERMISSIONS` at `484-530`; the known-key check at `1682-1687` is
  `CAPABILITIES`-derived so the catalogue entry fixes `invalid_permission_key`).
  `books.tui.test.tsx:206` derives `全部能力（N 项）` from `CAPABILITIES.length`
  and needs no hard-coded count. Precedent: `67f1340a` (`vision.ground`)
  updated the registry, catalogue, locales and TUI test, but not
  `fixture-identity.ts`; the fixture row is an additional requirement here.
- `toolauth` (existing) evaluates `RequiredKey("browser", action)` and the
  access engine checks `browser.use` + Bot Harness narrowing. There is no new
  auth code path; tests pin the denial before backend execution.

## 6. Dependency ordering and slices

### 6.1 External dependencies

1. **Real BrowserPort adapter binding (required for production activation).**
   BU adapter tasks 5.1/5.2 (`keel-browser-port/tasks.md:182-185`,
   `keel-browser-port/design.md:331-341`) or another real adapter must be statically bound and
   pass the conformance suite (`internal/browserport/browserporttest`) before
   production can do more than `adapter_unavailable`. The model tool can land
   first and stay fail-closed; it must not ship a mock success path.
2. **Journal HTTP read routes (delivered separately).** Caller
   `GET /v1/browser-port/v1/journal/{journalId}` and operator admin
   `GET /v1/admin/browser-port/journal/{journalId}` are wired by
   `keel-browser-port` task 3.6 (PR #614; `LENS-BROWSER-INTEGRATION.md` §3.4,
   `keel-browser-port/design.md` §1/§5). The model tool returns `journalId`
   and can call `getState`; it does not read the journal through the model.
3. **No dependency on UI/board work or plugin install.** No board/form screen
   or kit component files are touched: `web/src/screens/board/*`,
   `web/src/ui/kit/components/{select,switch,checkbox,textarea}.tsx` are owned
   by other in-flight PRs and out of scope. The only `web/` files in
   implementation scope are the permission display set required by a key
   addition (`web/src/data/permission-catalog.ts`,
   `web/locales/en.json`, `web/locales/zh-CN.json`,
   `web/src/data/fixture-identity.ts`, and the TUI catalogue assertion
   `web/src/screens/books/books.tui.test.tsx:206`); no other `web/` file
   changes.

### 6.2 Slices

- **S1 — Host BrowserPort runtime + executor + default binding** (no model
  tool yet): factor the execute/journal/audit pipeline
  (`internal/browserport/executor.go`), build the runtime independent of the
  wire audience (with adapter selection still fail-closed/mock-dev-only),
  add lease sweep and host `Port.Heartbeat` renewal for model-only calls, add
  `BrowserBindingResolver` with canonical default
  (`keel-account:<accountId>` / `keel-profile:<accountId>:default`).
  Wire regression tests pin the live route semantics unchanged.
- **S2 — Tool surface, permission key and model backend**: add
  `KeyBrowserUse` + `bot-operator` grant + `keys_test.go` acceptance/catalogue
  size updates + the web permission display catalogue/locales/fixture entries;
  add
  `internal/toolsurface/browser.go` (`Browser`, `browserActions`,
  `BrowserBackend`, `NewBrowserTool`, argument model); add 15 permission rows
  + `knownToolActions` + updated tests; add `cmd/keel/browser_tool.go`
  backend (trusted context, args allowlist/limits, identity-field refusal,
  default refs, result projection, feedback hints); register
  `NewBrowserTool` in `serve.go` `ExtraTools`.
- **S3 — Tests and evidence**: Go unit tests with mock/conformance + wire
  regression, denial tests, fail-closed adapter test, audit/journal
  assertions; `go vet`; run affected packages.
- **S4 — Docs**: update `site/docs/harness/browser-port.md` and the `zh`
  mirror, `docs/LENS-BROWSER-INTEGRATION.md`,
  `docs/PLUGIN-EXTENSIBILITY.md` §4.2, and any harness docs index link;
  state the model surface is now planned/implemented and keep the BU adapter
  limitations accurate (journal HTTP read routes are wired by
  `keel-browser-port` task 3.6).
- **S5 — Later external follow-ups (not this change)**: BU adapter 5.1/5.2
  binding, any browser UI. These are tracked in keel-browser-port/issue #565;
  this change must not claim them; journal HTTP read routes were delivered by
  `keel-browser-port` task 3.6.

## 7. Tests, evidence and acceptance

Implementation acceptance (tracked in `tasks.md`):

- **Closed schema / surface**: `BuiltinNames()` still returns 11 and
  `BuiltinTools` unchanged; `NewBrowserTool` advertised enum is exactly the
  15 actions; unknown action returns `unknown_action` with `availableActions`
  and no backend call; adding browser rows keeps
  `ValidatePermissionCatalog` green and `TestPermissionCatalogIsComplete`
  updated; nil backend returns `not_wired`; sequential mode set.
- **Identity and default binding**: model args containing `accountRef`,
  `profileRef`, `tenantId`, `botId`, `accountId`, `sessionId`, `toolCallId`,
  `pluginId` return toolsurface `invalid_arguments`, never reach the executor
  and open no profile; principal/run scope missing returns typed refusal;
  derived `Invocation` carries tenant/Bot/account/session/tool-call (with tool
  call id from context); `requestId` is the tool call id when valid or a
  host-generated `browser-req-<hex>`, identical in command audit and journal
  row, and a model-supplied `requestId` is refused; default refs are exactly
  `keel-account:<accountId>` and `keel-profile:<accountId>:default`; two
  accounts derive distinct bindings; second open on same binding returns
  `profile_busy` with retryAfterMs; foreign refs/leases return
  `policy_denied`/`lease_lost`; the model result (including `state.lease`)
  contains no `accountRef`/`profileRef`/identity fields.
- **Model-path lease renewal**: with a mock/conformance adapter that renews
  only on `Port.Heartbeat` (no page-command `Touch`), a pending `needs_human`
  lease survives an interval longer than the 5-minute TTL while the host
  ticker runs and stops renewing on `resume`/release/close/run termination,
  `lease_lost` and the max lifetime; an ordinary `open` abandoned without a
  human step is not renewed and expires at the 5-minute idle TTL, freeing the
  profile; heartbeat rows are audited; the executor never relies on
  page-command renewal.
- **Permissions**: `browser.use` registered (`RiskHigh`, tenant/all scopes)
  with `internal/access/keys_test.go` acceptance list and catalogue size
  (78->79) updated, and the web display catalogue/locales/fixture entries
  present (TUI catalogue test with its derived count and the fixture known-key
  check pass); super-admin/tenant-admin/bot-operator hold it; viewer/auditor
  do not;
  missing `browser.use` denies at toolauth before backend (no adapter call,
  no browser port audit row); Harness narrowing without the key denies;
  coverage gate over `PermissionEndpoints()` passes.
- **Adapter fail-closed**: with `BrowserPortMock=false`, every action gives
  `outcome:"failed"`, `error.code:"adapter_unavailable"`, no evidence/lease,
  and a `browser_port.command` audit row; with `KEEL_BROWSER_PORT_MOCK=1`
  only dev/test fixtures succeed; production never binds mock.
- **Outcomes/evidence/audit/journal** (mock adapter unless noted):
  - Mock fixture bindings: `DefaultMockConfig` uses static `acct-alpha` /
    `profile-alpha` refs (`mock.go:184-188`), which do not match the canonical
    `keel-account:<accountId>` / `keel-profile:<accountId>:default` refs; S3
    tests construct a `browserport.MockConfig` whose `Bindings` use the exact
    derived refs (`MockConfig.Bindings`, `mock.go:168,396`) and/or inject a
    test `BrowserBindingResolver`, instead of relying on the default fixture.
  - `open/read/snapshot/click/fill/press/scroll/waitFor/upload/download/
    screenshot/getState/release/close` happy paths; evidence bounds, hashes,
    refs, redaction (password/CSRF/cookie-shaped values absent; fill value not
    echoed; screenshot/download bytes absent).
  - `needs_human` login/2FA/captcha/consent: human object + hint; `resume`
    while pending returns `needs_human`; after human resolution returns
    continuation; no credential returned/stored.
  - `timeout` phase/attempted; `cancelled`; `unknown_outcome` carries host
    `journalId`, journal row only unknown_outcome, no page body/form value/
    cookie, result withheld on journal/audit failure as non-retryable
    `adapter_unavailable`, no automatic retry.
  - Audit rows: one `browser_port.command` per call with all five identity
    fields, refs, command, outcome, error, phase/attempted, duration,
    leaseId/journalId/requestId and five digests; open/close/release lease
    rows; expiry sweep/drain; audit failure withholds result.
  - Wire conformance: exported `browserporttest` suite passes for mock;
    existing wire auth/loopback/secret/envelope tests remain green with the
    shared executor.
- **Evidence commands**: `go test` on affected packages (`internal/browserport`,
  `internal/toolsurface`, `internal/access`, `internal/toolauth`, `cmd/keel`),
  `go vet`, `openspec validate keel-model-browser-tool --strict`, and
  `git diff --check`. Because S2 updates the web permission display set, run
  the web checks for it (at minimum the TUI `books.tui.test.tsx` catalogue
  assertion, the fixture identity tests, and the web typecheck/lint gate the
  repo uses for `web/src/data/permission-catalog.ts`; precedent `67f1340a`
  included `books.tui.test.tsx`); no board/form screen or kit component test
  is needed because none of those files change.

## 8. Non-goals and out of scope

- No product implementation in this planning change (only
  `openspec/changes/keel-model-browser-tool/` files).
- No BrowserPort v1 contract change, no new command, no wire route/auth/secret
  change, no model-visible journal read tool.
- No BU adapter implementation (keel-browser-port tasks 5.1/5.2); journal HTTP
  read routes are wired by `keel-browser-port` task 3.6, not this change.
- No reviving or merging `plugins/keel.browser-use` or its Omni/Node bridge;
  no `keel.plugin-market` catalog changes; no new plugin.
- No model-selected profile/account/tenant; no multiple profiles per account;
  no tenant-document config change in this change.
- No CA certificate/USB key flows, CAPTCHA solving, credential/cookie capture,
  offline work queue, platform/selector-change detection, automatic retry of
  side-effecting commands.
- No board/form UI or screen/kit `web/` changes: `web/src/screens/board/*`
  and `web/src/ui/kit/components/{select,switch,checkbox,textarea}.tsx` are
  untouched. The only `web/` changes in implementation scope are the
  permission display catalogue/locales/fixture set required by the
  `browser.use` key addition (§5.3, S2).
