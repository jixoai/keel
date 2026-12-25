# Proposal: keel-board-default-on

## Why

Issue #146 (T0, Owner): 任务看板功能默认开启，不再要求用户先配置/启用。 The board
module is fully built (surface, storage bindings, permissions, sync, web/TUI client),
but every enablement layer defaulted to "off":

- `deploymentconfig.defaultConfig()` enabled only identity and placement, so a
  project without a `[modules]` table served no board.
- `keel start`'s `localProductModules()` returned only identity and placement, so a
  downloaded binary never mounted `/v1/board`.
- `boardintegration.ParseBoardFlags` treated an absent tenant `board` section as
  off, so even a mounted board answered 404 `board_disabled` until an operator
  wrote a tenant document.
- The web rail gated the 任务 chapter on permission keys only, so an explicitly
  disabled deployment still showed an entry that opened a dead page.
- A fresh board has zero channels and the web client had no channel-create path,
  so the zero-channel empty state was a dead end (copy a permission request) even
  though the caller was the tenant owner.

Owner's acceptance is explicit: a brand-new `keel start` must show and serve the
task board with no configuration, and an upgraded install must behave the same
unless an operator explicitly disables it.

## What Changes

- **Deployment default on.** `defaultConfig()` enables `[modules.board]` unless an
  explicit `enabled = false` is declared. The loader already overlays a declared
  value (`*bool`), so explicit false still wins and no migration exists (alpha
  zero-compat: an old document without the table simply gets the new default).
- **`keel start` default on.** `localProductModules()` assembles the board beside
  identity and placement; superagent stays opt-in (it needs operator facts).
- **Tenant default on.** `boardintegration.ParseBoardFlags` reads `board.enabled`
  through a tri-state pointer: absent (including an empty document or empty
  `[board]`) means on, an explicit false means off. `board.sync.enabled` stays
  opt-in and still requires the board. `host.ParseTenantConfig` applies the same
  default to the admin-facing document vocabulary.
- **Explicit off hides the entry.** `GET /v1/capabilities` gains a `board` feature
  that is true only when the surface is mounted and the deployment tenant's switch
  is on. The web client registers the client half and the 账簿 rail/phone tab hides
  the 任务 chapter when the capability is false; a direct route still renders the
  disabled/permission face rather than a blank page.
- **Empty state has a way forward.** The zero-channel queue empty state offers a
  writer (board.write/board.manage) a 创建频道 sheet backed by
  `POST /v1/board/channels`; creation re-reads the channel list and opens the
  new-task sheet in that channel. A reader keeps the copy-request face. The
  ordinary empty queue keeps its 新建任务 entry.
- **Permission gates unchanged.** `board.read`/`board.write`/`board.manage` and
  channel relations still decide visibility and writes; the default only removes
  the extra enablement step. A caller without `board.read` still gets the
  permission/migration/not-found face, never an empty page.

Out of scope: seeding a default channel server-side (the writer creates the first
one through the existing route), changing the board module's own default, and
sync being on by default (it needs a platform connection).

## Impact

- Affected spec: `agent-board` (default enablement, capability discovery, empty
  state).
- Affected code: `internal/deploymentconfig` (default), `cmd/keel/start.go`,
  `internal/boardintegration/flags.go`, `internal/host/config.go`,
  `internal/harnessapi/api.go` + `cmd/keel/{serve,board}.go` (capability),
  `web/App.tsx`, `web/src/data/{capabilities,fixture,fixture-board,board,board-wire,http}.ts`,
  `web/src/screens/{books/shell.tsx,board/{page,queue,harness}.tsx}`.
- Docs: `README.md`, `docs/RUNBOOK.md` default statements.
- No storage, wire-format, permission-key or migration change.
