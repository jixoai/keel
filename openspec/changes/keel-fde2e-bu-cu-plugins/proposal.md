# Proposal: keel-fde2e-bu-cu-plugins

## Why

Keel has no official way to drive FDE2E Browser Use (BU) or Computer Use (CU).
The plugin coverage matrix lists both as W2 `planned` (`keel.browser-use`,
`keel.computer-use`), and the model therefore cannot browse a real, logged-in
browser or operate a real desktop through the FDE2E execution fleet.

Omni already integrates both through one documented server surface: the Hermes
`fde2e_omni` plugin sends `POST /api/cmd` with a profile-bound executor and
carries the browser command union and the CU 19-command closed set over the same
channel. Omni owns executor registration, single-active routing, ownership,
approval and freeze; Keel must consume that surface rather than invent a second
executor protocol.

## What Changes

- Add two official sidecar plugin packages:
  - `plugins/keel.browser-use` — one aggregate tool `browser`
    (`keel_browser-use_browser`) for bind/status/targets/run/stop/resume.
  - `plugins/keel.computer-use` — one aggregate tool `computer`
    (`keel_computer-use_computer`) for bind/status/targets/run/stop.
- The transport is the documented Omni HTTP surface:
  `POST /api/cmd`, `GET /api/bridge/status`, `POST /api/freeze`,
  `POST /api/unfreeze`, `GET /api/cu/scope`. Executor connections stay outbound
  from BU/CU to Omni; Keel never accepts an inbound executor connection.
- Add explicit permission keys `browser.use` and `computer.use`, and map every
  action of the two published tools in `internal/toolsurface` to those keys.
  `toolauth` additionally requires `plugin.invoke`, so an installed plugin is
  not sufficient by itself.
- Fail closed when the bridge is unconfigured: missing profile id, internal
  token or (for CU stop) the local stopctl wrapper produces a typed
  `E_NOT_CONFIGURED` result with the missing names, and no outbound request is
  attempted.
- CU emergency stop is a local operation on the controlled machine because Omni
  deliberately exposes no remote stop. The plugin runs an operator-supplied
  `stopctl` wrapper through `KEEL_FDE2E_CU_STOPCTL`; without it, `stop` is
  explicitly unavailable. The plugin never claims a remote stop exists.
- Document configuration, secret handling, the exact command allowlists,
  error taxonomy and an operator runbook. No secret is committed; the internal
  token and session key are only read from the host environment and only sent
  to a loopback Omni (Keel and Omni must share loopback).
- Update `plugins/COVERAGE.md` and
  `plugins/keel.plugin-market/catalog.json` through the catalog script.
- Add Go unit/integration tests plus zero-dependency Node tests with a fake Omni
  server and a fake stopctl wrapper.

## Impact

- New model tools appear only after the package is installed and enabled; the
  eleven builtin tools and their manifest hash are unchanged.
- New tenant permission keys require grants. `tenant-admin`/`super-admin` get
  them through the all-keys presets; `bot-operator` is extended so the standard
  operator Bot keeps the full tool surface.
- No compatibility layer: this is the first BU/CU integration in Keel, and the
  packages declare a closed action set.

## Out of scope (explicit follow-ups)

- Full BrowserAdapter command schema mirroring and every 33-command union entry;
  the MVP allowlist covers the documented browser operations that the official
  contracts describe as cloud-executable.
- CU `intent_run` (decision-kernel loop) and arbitrary `batch_run` plans: the
  MVP exposes the 19-command closed set minus `intent_run`, and `batch_run`
  remains one Omni approval unit.
- Direct WebSocket attachment to a BU/CU executor, MUX/principal multi-tenant
  arbitration, and a Keel-hosted executor registry.
- Remote CU emergency stop: Omni explicitly does not provide it; the local
  stopctl wrapper is the supported path.
- A UI surface (status card, freeze timeline) and plugin commands.
