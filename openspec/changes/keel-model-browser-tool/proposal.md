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
(tasks 5.1/5.2) and the journal HTTP read routes are unshipped, and that
`keel.browser-use` only exists on the unmerged branch
`feat/fde2e-bu-cu-plugins` (`429b83fe`, not an ancestor of `main`) as a Node
sidecar over the Omni bridge.

This change plans the model surface over the existing BrowserPort contract. It
is planning-only: it changes no product code, no wire contract, no plugin and
no UI.

## What Changes

Planning only. The design fixes the surface entry, schema, identity/default
binding, permissions, fail-closed behavior, audit/journal semantics, dependency
ordering and test/evidence plan.

### 1. Model-facing entry: product-extra aggregate tool `browser`

- Add a product-extra aggregate tool named `browser` (not one of the eleven
  builtins), registered by the product layer in `ExtraTools` like `owner` and
  `sandbox`, with a harness-owned closed action schema and a product-layer
  backend. The eleven-builtin-name contract in
  `internal/toolsurface/surface.go:3-8,22-40` and `builtins.go:36-60` is
  unchanged.
- Reject the two alternatives in `design.md` §2: an action bolted onto an
  existing aggregate tool, and a static plugin-provided `browser` tool
  (reviving `keel.browser-use`).

### 2. Closed schema

- Actions are exactly the BrowserPort command set (`errors.go:10-30`):
  `open`, `read`, `snapshot`, `click`, `fill`, `press`, `scroll`, `waitFor`,
  `upload`, `download`, `screenshot`, `getState`, `resume`, `release`, `close`.
  `heartbeat` is not a model action.
- The model never supplies identity or refs: `accountRef`, `profileRef`,
  `tenantId`, `botId`, `accountId`, `sessionId`, `toolCallId` and `pluginId`
  are not schema fields and are refused with `policy_denied` if supplied.
- Per-command arguments follow the existing closed matrix
  (`wire.go:590-626`), bounded in length, `timeoutMs`, evidence bytes and
  result size; `upload.fileRef` is a Keel file reference, never a host path.
- The default-profile binding is derived from the trusted run/session
  principal (never model input): `accountRef = keel-account:<accountId>`,
  `profileRef = keel-profile:<accountId>:default` (profile key `default`),
  resolved through a host seam the adapter maps to a real browser profile.
- Results use the BrowserPort typed outcome/error vocabulary, bounded redacted
  evidence with hashes/refs, `needs_human` with instructions + `resume`,
  `unknown_outcome` with host-assigned `journalId` (never auto-retried), and
  `adapter_unavailable` fail-closed until a real adapter is statically bound.
  No credential or cookie capture; every call audits.

### 3. Permission key `browser.use`

- Register `browser.use` in `internal/access` (risk high, tenant-level key,
  tenant/all scopes; grammar matches `keys.go:275`). All `browser` actions map
  to it in the tool permission catalog. `super-admin`/`tenant-admin` inherit
  it through `allKeysAt` (`builtin.go:66-73,165-174`); `bot-operator` gets an
  explicit tenant-scope grant; `viewer` and `auditor` stay default-deny.
- The tool permission catalog and `knownToolActions()` gain the browser rows so
  `ValidatePermissionCatalog` (`permissions.go:297-302`) and the coverage gate
  (`permissions.go:184-197`) pass; no new HTTP/CLI/UI endpoint is added.

### 4. Dependencies and slices

- Implementation depends on (i) a real BrowserPort adapter binding (BU adapter
  5.1/5.2 or another adapter) for production use, and (ii) the journal HTTP
  read routes only if the model/UI needs HTTP reconciliation; the model tool
  can ship dark with mock + conformance tests and fail-closed production
  first.
- Slices S1 (host runtime/executor + default binding), S2 (tool surface +
  permission + backend), S3 (tests/evidence), S4 (docs). No slice touches
  `web/src/screens/board/*`, `web/src/ui/kit/components/{select,switch,checkbox,textarea}.tsx`,
  or any other `web/` file.

### 5. Explicitly not changed

- No BrowserPort wire/contract change; no new command; no plugin branch merge;
  no UI; no new HTTP route; no product implementation in this planning PR.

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
   5.1/5.2 and journal HTTP read routes land.

## Impact

- Planning files only under `openspec/changes/keel-model-browser-tool/`.
- Implementation will touch `internal/browserport` (host executor), `cmd/keel`
  (`browser_port*.go`, `browser_tool.go`, `serve.go` ExtraTools wiring),
  `internal/toolsurface` (`browser.go`, `permissions.go`,
  `permissions_test.go`), `internal/access` (`keys.go`, `builtin.go`, tests),
  `internal/toolauth` tests, and docs (`site/docs/harness/browser-port.md` +
  `zh` mirror, `docs/LENS-BROWSER-INTEGRATION.md`,
  `docs/PLUGIN-EXTENSIBILITY.md` §4.2). No `web/` files, no migrations, no
  new wire route.
- Runtime: no new process, no new HTTP route, no new durable table; audit
  reuses `auth_events`, journal reuses `browser_port_journal`, leases stay
  ephemeral in the adapter.
- Security: side-effecting browser automation behind a high-risk tenant key;
  no credential/cookie capture; identity and profile binding never come from
  model arguments; fail-closed on missing principal, missing audit/journal,
  or unbound adapter.
