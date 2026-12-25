# Proposal: keel-model-browser-tool

## Why

Keel's BrowserPort v1 is a provider-neutral contract for a trusted sidecar: a
loopback wire, a single-profile lease, typed outcomes, evidence, a durable
`unknown_outcome` journal and audit (`openspec/changes/keel-browser-port/`).
v1 deliberately has **no model-facing `browser` tool**; `design.md:17-20` and
task 1.5 (`tasks.md:57-59`) defer the model surface to a separate change with
a closed schema and a default-profile binding.

The gap is now concrete. Void confirmed on `jixoai/fde2e-void#50` that its V1
story needs a **Keel-side model-facing `browser` tool** (closed schema +
default profile binding + permission key). Void's own WebView viewer does not
use BrowserPort; issue `jixoai/keel#565` records that the BU adapter
(tasks 5.1/5.2) is unshipped (journal HTTP read routes were wired by
`keel-browser-port` task 3.6 / PR #614), and that
`keel.browser-use` only exists on the unmerged branch
`feat/fde2e-bu-cu-plugins` (`429b83fe`, not an ancestor of `main`) as a Node
sidecar over the Omni bridge.

This change implements the model surface over the existing BrowserPort contract.
It started planning-only (no product code, no wire contract, no plugin, no UI);
S1 is implemented and landed dark (shared host executor, host BrowserPort
runtime, canonical binding resolver, needs_human-only heartbeat renewal), and
S2 (tool surface, `browser.use` key, model backend), S3 (tests/evidence) and
S4 (docs) are implemented on `feat/565-s2-browser-tool` (PR #581). S5 (BU
adapter binding, browser UI; journal HTTP read routes are delivered separately)
remains out of scope and unimplemented.

## What Changes

Planning history plus S1–S4 implementation. The design fixes the surface entry,
schema, identity/default binding, permissions, fail-closed behavior,
audit/journal semantics, dependency ordering and test/evidence plan; S1 has
landed dark and S2–S4 (tool surface, permission key, model backend, tests and
docs) are implemented on `feat/565-s2-browser-tool` (PR #581), while S5
(real adapter binding, browser UI; journal HTTP read routes delivered by the
`keel-browser-port` change) remains out of scope.

### 1. Model-facing entry: product-extra aggregate tool `browser`

- Add a product-extra aggregate tool named `browser` (not one of the eleven
  builtins), registered by the product layer in `ExtraTools` like `owner` and
  `sandbox`, with a harness-owned closed action schema and a product-layer
  backend. The eleven-builtin-name contract in
  `internal/toolsurface/surface.go:3-8,22-40` and `builtins.go:36-60` is
  unchanged.
- Reject the three alternatives in `design.md` §2: an action bolted onto an
  existing aggregate tool (b), a static plugin-provided `browser` tool
  (reviving `keel.browser-use`; the unmerged branch adds `browser.use` and a
  dual `browser.use` + `plugin.invoke` gate but still publishes
  `keel_browser-use_browser` over a Node/Omni bridge) (c), and an MCP
  aggregate action (d). `browser` is reserved as the product-extra name; an
  in-process plugin publishing it would fail assembly at duplicate
  registration (`manifest.go:838-839`, `agenttool/registry.go:70-79`).

### 2. Closed schema

- Actions are exactly the BrowserPort command set (`errors.go:10-30`):
  `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`,
  `upload`, `download`, `screenshot`, `getState`, `resume`, `release`, `close`.
  `heartbeat` is not a model action.
- The model never supplies identity or refs: `accountRef`, `profileRef`,
  `tenantId`, `botId`, `accountId`, `sessionId`, `toolCallId` and `pluginId`
  are not schema fields and are refused with the toolsurface
  `invalid_arguments` envelope if supplied; the BrowserPort `policy_denied`
  code stays in the port/lease layer and is mapped into the envelope.
- Per-command arguments follow the existing closed matrix
  (`wire.go:590-626`), bounded in length, `timeoutMs`, evidence bytes and
  result size; `upload` accepts only `selector` (no `ref`, `wire.go:615-616`)
  plus `fileRef`/`timeoutMs`, and `upload.fileRef` is an adapter-local opaque
  Keel file reference (conservative non-path token check), never a host path.
- The default-profile binding is derived from the trusted run/session
  principal (never model input): `accountRef = keel-account:<accountId>`,
  `profileRef = keel-profile:<accountId>:default` (profile key `default`),
  resolved through a host seam the adapter maps to a real browser profile.
- Results use the BrowserPort typed outcome/error vocabulary, bounded redacted
  evidence with hashes/refs, `needs_human` with instructions + `resume`,
  `unknown_outcome` with host-assigned `journalId` (never auto-retried), and
  `adapter_unavailable` fail-closed until a real adapter is statically bound.
  The model projection omits `accountRef`/`profileRef` and the identity echo
  fields (`tenantId`, `botId`, `accountId`, `sessionId`, `pluginId`); every
  call gets a host-derived `requestId` (tool call id when valid, else
  `browser-req-<hex>`) used in audit/journal and never supplied by the model;
  host lease renewal uses `Port.Heartbeat` only while `needs_human` is pending,
  so an abandoned ordinary lease expires at the idle TTL; it never relies on
  adapter page-command renewal. No credential or cookie capture; every call audits.

### 3. Permission key `browser.use`

- Register `browser.use` in `internal/access` (risk high, tenant-level key,
  tenant/all scopes; grammar matches `keys.go:275`). All `browser` actions map
  to it in the tool permission catalog. `super-admin`/`tenant-admin` inherit
  it through `allKeysAt` (`builtin.go:66-73,165-174`); `bot-operator` gets an
  explicit tenant-scope grant; `viewer` and `auditor` stay default-deny.
- The tool permission catalog and `knownToolActions()` gain the browser rows so
  `ValidatePermissionCatalog` (`permissions.go:297-302`) and the coverage gate
  (`permissions.go:184-197`) pass; no new HTTP/CLI/UI endpoint is added.
- The key addition MUST also update `internal/access/keys_test.go:59-95` and
  `keys_test.go:117-122` (catalogue size 78 -> 79) plus the web permission
  display set (`web/src/data/permission-catalog.ts`,
  `web/locales/en.json`, `web/locales/zh-CN.json`,
  `web/src/data/fixture-identity.ts`, TUI catalogue assertion).

### 4. Dependencies and slices

- Implementation depends on (i) a real BrowserPort adapter binding (BU adapter
  5.1/5.2 or another adapter) for production use; the journal HTTP read routes
  are separately wired by `keel-browser-port` task 3.6, and the model tool can
  ship dark with mock + conformance tests and fail-closed production first.
- Slices S1 (host runtime/executor + default binding + lease renewal), S2
  (tool surface + permission key/display set + backend), S3 (tests/evidence),
  S4 (docs). S1–S4 are implemented (S1 merged dark; S2–S4 in PR #581, on
  `feat/565-s2-browser-tool`); S5 remains unimplemented. No slice touches
  `web/src/screens/board/*` or
  `web/src/ui/kit/components/{select,switch,checkbox,textarea}.tsx`; the only
  `web/` files in scope are the permission display catalogue/locales/fixture
  set required by the key addition (S2) and its TUI catalogue test.

### 5. Explicitly not changed

- No BrowserPort wire/contract change; no new command; no plugin branch merge;
  no new UI; no new HTTP route; no product implementation in the planning PR.
  S1 (already landed dark) adds only the shared host executor/runtime/binding
  seam and renewal; S2–S4 (PR #581) add the tool surface, permission key,
  model backend, tests and docs.

## Capabilities

### New Capabilities

- `model-browser-tool`: the model-facing `browser` product-extra tool over
  BrowserPort: surface entry, closed schema, trusted identity and default
  profile binding, `needs_human`/`resume`, `unknown_outcome`/`journalId`,
  fail-closed adapter behavior, evidence/audit, permission key and preset
  grants, slices, tests and acceptance gates.

### Modified Capabilities

None. The existing `browser-port` contract and `tool-surface` contract already
permit a product-extra tool with a permission catalog declaration; this change
adds the new capability's delta only.

## Open questions for review

1. Tool name: confirm the model-facing tool is exactly `browser` (product
   extra) and no consumer expects the namespaced plugin name
   `keel_browser-use_browser`.
2. Default binding: confirm the canonical default refs
   `keel-account:<accountId>` / `keel-profile:<accountId>:default`, or whether
   an explicit per-account binding table/config is required before BU adapter
   mapping can accept these opaque refs.
3. One key `browser.use` for all actions vs. splitting read-only and
   side-effecting actions (design recommends one key; the browser is stateful
   and read actions require an open lease).
4. Whether `bot-operator` should hold `browser.use` by default (design
   recommends yes, matching the existing runtime-tool preset test) or only
   `tenant-admin`/explicit grants.
5. Ship order: land the tool dark (mock/conformance + fail-closed production)
   before the BU adapter binding, or hold implementation until keel-browser-port
   5.1/5.2 lands (journal HTTP read routes are already wired by task 3.6).

## Impact

- Planning files under `openspec/changes/keel-model-browser-tool/`; S1–S4
  implementation landed as described below.
- Implementation touches `internal/browserport` (host executor), `cmd/keel`
  (`browser_port*.go`, `browser_tool.go`, `serve.go` ExtraTools wiring),
  `internal/toolsurface` (`browser.go`, `permissions.go`,
  `permissions_test.go`), `internal/access` (`keys.go`, `builtin.go`,
  `keys_test.go`), `internal/toolauth` tests, the web permission display set
  (`web/src/data/permission-catalog.ts`, `web/locales/en.json`,
  `web/locales/zh-CN.json`, `web/src/data/fixture-identity.ts`), and docs
  (`site/docs/harness/browser-port.md` + `zh` mirror,
  `docs/LENS-BROWSER-INTEGRATION.md`, `docs/PLUGIN-EXTENSIBILITY.md` §4.2).
  No board/form screen or kit component files, no migrations, no new wire
  route.
- Runtime: no new process, no new HTTP route, no new durable table; audit
  reuses `auth_events`, journal reuses `browser_port_journal`, leases stay
  ephemeral in the adapter.
- Security: side-effecting browser automation behind a high-risk tenant key;
  no credential/cookie capture; identity and profile binding never come from
  model arguments; fail-closed on missing principal, missing audit/journal,
  or unbound adapter.
