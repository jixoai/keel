# Design: keel-fde2e-bu-cu-plugins

## 1. Topology and the protocol boundary

```
Keel session / model
  └─ approved plugin tool (sidecar, stdio JSON-RPC 2.0)
       ├─ keel.browser-use  →  browser  (bind|status|targets|run|stop|resume)
       └─ keel.computer-use →  computer (bind|status|targets|run|stop)
              │  HTTPS/HTTP (operator-controlled base URL)
              ▼
        Omni server (documented server surface)
          ├─ POST /api/cmd              command dispatch to the bound executor
          ├─ GET  /api/bridge/status    bound profile + executor truth
          ├─ POST /api/freeze|unfreeze  browser-window ownership freeze
          └─ GET  /api/cu/scope         CU app-scope read projection
              ▲
              │  outbound WSS (executor-initiated; Keel never listens)
        FDE2E BU browser extension / FDE2E CU (CUA) bridge
```

Keel is a command **consumer**, not an executor. The reference Omni integration
(`hermes-agent-plugins/plugins/fde2e_omni`) uses the same HTTP surface; the
executors connect outbound to Omni, so Keel must not proxy or accept executor
WebSockets. This keeps the security boundary where Omni already enforces it:
executor single-active routing, ownership gates, approvals, evidence and the
browser freeze barrier.

CU emergency stop is the one local seam: Omni's CU contract states that stop is
a machine-local right and exposes only a read-only `stopped-events` projection
(admin session only). The CU plugin therefore shells out to an operator-provided
`stopctl` wrapper on the controlled machine. No shell is used; the wrapper is a
single executable path with fixed arguments.

## 2. Packages and published tools

| Plugin | Kind / layer | Local tool | Published tool | Actions |
|---|---|---|---|---|
| `keel.browser-use` | `sidecar` / `provider` | `browser` | `keel_browser-use_browser` | `bind`, `status`, `targets`, `run`, `stop`, `resume` |
| `keel.computer-use` | `sidecar` / `provider` | `computer` | `keel_computer-use_computer` | `bind`, `status`, `targets`, `run`, `stop` |

Both packages use the existing plugin package format (no parallel extension
system): `plugin.yaml` + `extensibility.json` + `EXTENSIBILITY.md` + `README.md`
+ a zero-dependency Node sidecar. The sidecar speaks the gateway's stdio
newline-delimited JSON-RPC contract (`initialize`, `tools/list`, `tools/call`,
`close`).

The two sidecars share an identical `bridge-core.mjs` (byte-for-byte drift is
checked by a Go test) so the HTTP/error/redaction logic cannot diverge; each
`sidecar.mjs` supplies only the kind-specific allowlist, schemas and action
wiring.

## 3. Configuration

Configuration is host environment only; tool arguments can never set a URL or a
credential.

| Variable | Default | Required | Secret | Meaning |
|---|---|---|---|---|
| `KEEL_FDE2E_OMNI_URL` | `http://127.0.0.1:8788` | no | no | Omni base URL. Only loopback is accepted: Keel and Omni MUST share loopback. |
| `KEEL_FDE2E_PROFILE_ID` | — | yes for bind/status/targets/run/stop | no | Omni profile the executor is bound to. |
| `KEEL_FDE2E_BOUND_PROFILE_ID` | `KEEL_FDE2E_PROFILE_ID` | no | no | Bound-profile header; must equal the profile or Omni refuses `E_BOUND_MISMATCH`. |
| `KEEL_FDE2E_INTERNAL_TOKEN` | — | yes | **yes** | Omni internal token; sent only as `x-omni-internal` to an allowlisted host. |
| `KEEL_FDE2E_SESSION_KEY` | — | no | **yes** | `x-omni-session`; also the default freeze target for `browser.stop`. |
| `KEEL_FDE2E_TIMEOUT_MS` | `30000` | no | no | Default command HTTP budget; clamped to 305000ms so it stays under the host tools/call budget of 320s. |
| `KEEL_FDE2E_CU_STOPCTL` | — | yes for `computer.stop` | no | Absolute path to the local stopctl wrapper. |
| `KEEL_FDE2E_CU_STOP_TIMEOUT_MS` | `35000` | no | no | Stopctl wrapper timeout. |

The manifests declare the names in `entry.env`; the loader passes only those
host values. `KEEL_FDE2E_INTERNAL_TOKEN` is also declared in
`permissions.secrets`. The token is never logged, echoed in a tool result, or
accepted from model arguments.

Host allowlist: **IPv4 loopback** (`127.0.0.1`, `localhost`) only, matching
`permissions.net`; literal `::1`/`[::1]` is refused. Omni's internal token auth is loopback-only and a reverse
proxy strips `x-omni-internal`, so **Keel and Omni MUST share loopback**; a
token sent to a remote host would be both useless and a leak. A remote Omni
needs a real service-auth mode (not implemented here) and HTTPS. This is
fail-closed: a typo in the base URL produces `E_POLICY` before any credential
is sent.

## 4. Action semantics

### Common

- `bind` — verifies configuration and calls `GET /api/bridge/status`; returns
  the bound profile and executor truth (`online`, `kind`, `responsive`,
  `inFlight`, `queued`, capabilities). It does not create a binding: binding is
  performed by the BU/CU executor redeeming an Omni link, which is an operator
  action, not a model action.
- `status` — same read as `bind`, plus (CU, when configured) the local
  `stopctl status` projection. It never sends a command.
- `targets` — BU sends `windowList` through `/api/cmd` and returns the windows.
  CU sends `meta.capabilities` and reads `GET /api/cu/scope?profileId=…`; the
  scope read failure is reported as `scopeError` without hiding the capability
  matrix.
- `run` — `{command, targetTabId?, taskCardId?, stepId?}`; validates the command
  against the kind's closed allowlist before any HTTP call and forwards the
  complete command object unchanged. `targetTabId` is a non-negative integer
  (number or decimal string); opaque strings are rejected with
  `E_INVALID_ARGUMENT`. Omni still enforces its own whitelist,
  ownership and approval gates; the plugin does not duplicate or weaken them.
- `stop` — BU freezes the session's windows (`POST /api/freeze`) or named
  `windowIds`; requires a reason and either `KEEL_FDE2E_SESSION_KEY` or
  `windowIds`, with optional `taskId` attribution. CU runs the local stopctl
  wrapper (`stop --reason=… --wait=0`). The receipt is parsed before the exit
  code: exit 1 with a valid `STOPPED_UNCONFIRMED` receipt is
  `E_STOP_UNCONFIRMED` with residual state; a non-zero exit without a valid
  receipt is `E_STOP_FAILED`; only `STOPPED_CONFIRMED` is success.
- `resume` — BU only: `POST /api/unfreeze` for the same target. CU resume stays
  a human action on the controlled machine (`stopctl resume`); the plugin does
  not expose it.

### BU command allowlist (MVP)

`open`, `read`, `snapshot`, `click`, `fill`, `paste`, `insertText`, `press`,
`scroll`, `upload`, `waitFor`, `screenshot`, `getState`, `batch`, `windowList`,
`windowCreate`, `windowClose`, `readNotifications`, `waitNotifications`,
`getNotifications`, `handleDialog`, `watchDom`, `unwatchDom`, `listWatches`.

The seven BU-reserved commands (`windowFocus`, `windowBounds`,
`windowUpdateMeta`, `mailbox*`) are intentionally not exposed: the Omni cloud
surface rejects them with `E_INVALID_COMMAND`. CU command names are rejected
locally with `E_INVALID_COMMAND` before any request.

### CU command allowlist (MVP)

The closed 19-command set: `observe.capture`, `observe.ax_read`,
`observe.ax_poll`, `observe.ax_query`, `observe.diff_start`,
`observe.diff_stop`, `act.ax.click`, `act.ax.set_text`, `act.ax.perform`,
`act.vision.click`, `act.vision.type`, `act.vision.key`, `act.vision.drag`,
`act.vision.scroll`, `fde2e.request_control`, `fde2e.release_control`,
`meta.wait`, `meta.capabilities`, `batch_run`.

`intent_run` (the 20th, decision-kernel command) is a follow-up: it needs a
decision model and a long-running loop that are out of this MVP. Browser
command names are rejected locally with `E_INVALID_COMMAND`.

## 5. Permissions

Two new tenant keys:

| Key | Risk | Relation | Scope | Used by |
|---|---|---|---|---|
| `browser.use` | high | none | tenant/all | every action of `keel_browser-use_browser` |
| `computer.use` | high | none | tenant/all | every action of `keel_computer-use_computer` |

`internal/toolsurface` declares every `(tool, action)` mapping explicitly, so a
published plugin tool is never an undeclared surface. `internal/toolauth`
requires **both** the specific key and `plugin.invoke` for these two tools:

- `plugin.invoke` proves the plugin was installed through the lifecycle approval
  boundary;
- `browser.use` / `computer.use` prove the principal may drive a real browser or
  computer, independently of other plugin tools.

`bot-operator` receives both keys (it is the preset that runs the full builtin
tool surface and already holds `plugin.invoke`); `tenant-admin` and
`super-admin` receive them through the all-keys presets. A custom group must be
granted the specific key, otherwise the call is denied before the sidecar runs.
Denials flow through the existing `permission.denied` audit path.

## 6. Fail-closed matrix

| Condition | Result | Side effect |
|---|---|---|
| Missing profile id or internal token | `E_NOT_CONFIGURED` with `missing[]` | no request |
| Non-allowlisted Omni host | `E_POLICY` | no request, token never sent |
| Command outside the kind allowlist | `E_INVALID_COMMAND` | no request |
| Wrong-domain command (BU↔CU) | `E_INVALID_COMMAND` | no request |
| Omni 401/403/404 | upstream `code` when present, else `E_PROTOCOL` | no retry by default |
| Omni unreachable on a read | `E_OFFLINE` (`retryable:true`) | none |
| Omni unreachable after a mutation | `E_OFFLINE` (`retryable:false`; outcome unknown) | none |
| Response budget exhausted | `E_TIMEOUT` (`retryable:false`; outcome unknown) | none |
| HTTP redirect | `E_POLICY`; never followed, token never leaves the origin | none |
| Node < 20 | `E_RUNTIME_UNSUPPORTED` (typed preflight) | no request/process |
| CU `stop` without `KEEL_FDE2E_CU_STOPCTL` | `E_NOT_CONFIGURED` with operator hint | no process |
| Stopctl non-zero / unparsable | `E_STOP_FAILED` | stop flag may be set; report stdout/stderr excerpts |
| Plugin tool called without `browser.use`/`computer.use` | toolauth denial, sidecar never called | audited denial |

## 7. Output bounds and secret hygiene

Omni replies can contain screenshots and full page text. The sidecar applies a
bounded projection before returning a tool result:

- base64/data-URL image fields over 4 KiB are replaced by
  `{ "elided": true, "bytes": N }`; screenshot URLs are preserved;
- any single string over 32 KiB is truncated with an explicit `…[truncated N bytes]` suffix;
- the plugin HTTP budget is clamped to 305s, below the host's 320s
  `tools/call` deadline;
- the whole JSON reply is capped at 256 KiB, with a top-level `truncated: true`
  and the original byte count.

The internal token and caller session key are read from the host environment on
each call, never included in an error message, and never written to
stdout/stderr. Diagnostics go to stderr with the plugin id only.

## 8. Error taxonomy

Local codes: `E_NOT_CONFIGURED`, `E_POLICY`, `E_INVALID_ARGUMENT`,
`E_INVALID_COMMAND`, `E_OFFLINE`, `E_TIMEOUT`, `E_CANCELLED`,
`E_STOP_FAILED`, `E_STOPCTL_FAILED`, `E_STOP_UNCONFIRMED`,
`E_RUNTIME_UNSUPPORTED`, `E_PROTOCOL`.

Upstream codes matching `^E_[A-Z0-9_]+$` plus the CUA non-`E_` closed set
(`STALE_TARGET`, `GEOMETRY_CHANGED`, `INPUT_REFUSED`,
`FOREGROUND_TAKEOVER_REQUIRED`, `ACTION_OUTCOME_UNKNOWN`,
`UNSUPPORTED_CAPABILITY`) are passed through verbatim. `ACTION_OUTCOME_UNKNOWN`
is always non-retryable. Any other upstream error becomes `E_PROTOCOL`; the
plugin never invents a success shape for an upstream failure. `ok:false`
results are returned with `isError=true` and the same structured envelope.

## 9. Tests

- Go: manifest/official-package gate, published names, permission keys and
  action coverage, toolauth two-key requirement, catalog check.
- Node: sidecar JSON-RPC surface, allowlists, fail-closed configuration,
  fake Omni HTTP server (status/cmd/freeze/scope), header and token assertions,
  output elision, fake stopctl wrapper.
- Go integration: install the real package into a managed plugin root, enable
  it with a real sidecar process (skipped when `node` is absent), call the
  published tool against a fake Omni server, and assert disable removes the
  tool.

## 10. Non-goals and follow-ups

- Full BrowserAdapter schema mirror; the sidecar validates the command name and
  forwards the object, leaving argument validation to Omni/executor as the
  contracts require.
- `intent_run`, MUX principals, executor registry in Keel, remote CU stop.
- UI surfaces and plugin commands.
- Multi-binding role semantics (BU master/cluster) are executor-local and not
  modeled in Keel.

## As built (2026-11-29)

- Packages: `plugins/keel.browser-use` and `plugins/keel.computer-use`, both
  `sidecar`/`provider`, each with one aggregate tool and the official
  extensibility pair. `bridge-core.mjs` is byte-identical between the packages;
  `TestFDE2EPluginPackages` fails on drift.
- Permission surface: `browser.use` / `computer.use` are high-risk, tenant-only
  keys; `bot-operator` holds both. `internal/toolsurface` declares every action;
  `internal/toolauth` requires `plugin.invoke` plus the device key.
- The manifest `permissions.net` validator accepts a leading `*.` so a package
  can declare the grammar the permission policy implements; the FDE2E packages
  themselves declare loopback only, because the token-bearing bridge is
  loopback-only.
- Browser allowlist: 24 commands (the core browser operations plus window
  list/create/close, notification pull, dialog/DOM watches). CU allowlist: the
  19-command closed set; `intent_run` is not exposed.
- CU stop: fixed-argv local stopctl wrapper, no shell, child environment with the
  Omni token removed. `status` optionally appends `stopctl status`.
- Tests: Node tests use a fake Omni server and a fake stopctl wrapper; the Go
  harness test installs the real browser package, enables the real sidecar and
  calls it against a fake Omni server (`node` absent => skip).
- Residual: no UI, no `intent_run`, no MUX/principal, no direct executor WSS.

## 11. Residual risk: plugin bridge dispatch

The model tool path is gated by `browser.use`/`computer.use` plus
`plugin.invoke`. The internal plugin bridge
(`/v1/plugins/{id}/bridge/call`, and `Manager.InvokePluginTool`) remains governed
by its existing model: `plugin.invoke` at the route plus the calling plugin's
`permissions.tools`. A plugin explicitly approved to call the BU/CU tool could
therefore invoke it without the device key. Closing that gap requires
principal-aware bridge authorization (the bridge has no session principal today)
and is a follow-up, not silently widened here. The official plugins do not grant
other plugins their tools (`permissions.tools` is empty).
