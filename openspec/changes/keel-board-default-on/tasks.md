# Tasks: keel-board-default-on

## 1. Default resolution

- [x] 1.1 `internal/deploymentconfig/config.go`: `defaultConfig()` enables
      `[modules.board]`; the loader's `*bool` overlay keeps explicit
      `enabled = false` authoritative (no migration; old documents get the
      default). Comment the three core modules vs opt-in superagent.
- [x] 1.2 `cmd/keel/start.go`: `localProductModules()` assembles identity,
      placement and board; superagent stays opt-in.
- [x] 1.3 `internal/boardintegration/flags.go`: tri-state `board.enabled`
      (absent/empty document = on, explicit false = off); `board.sync.enabled`
      stays opt-in and requires the board.
- [x] 1.4 `internal/host/config.go`: `ParseTenantConfig` applies the same
      default and the board docs stop claiming both switches default false.
- [x] 1.5 `internal/deploymentconfig/load_test.go`: a superagent project
      without `[modules.board]` validates (upgrade path); the "requires board"
      negative case now declares an explicit false.

## 2. Capability and entry hiding

- [x] 2.1 `internal/harnessapi`: `Config.BoardAvailable` seam and a `board`
      feature in `GET /v1/capabilities` (false when unwired).
- [x] 2.2 `cmd/keel/{board,serve}.go`: wire the closure from the opened surface
      (`BoardEnabled`), nil when the module is disabled.
- [x] 2.3 `web/App.tsx` registers the client half; `web/src/data/fixture.ts`
      advertises the fixture half.
- [x] 2.4 `web/src/screens/books/shell.tsx`: chapter entry takes a deployment
      `feature`; the board chapter requires `can("board")` in addition to
      `TASK_KEYS`, so an explicit off hides the rail and phone tab.
- [x] 2.5 `internal/harnessapi/api_test.go`: capability follows the seam
      (true / dispatch-time false / nil unwired).

## 3. Empty state with a create entry

- [x] 3.1 `BoardApi.boardCreateChannel` (optional) + `KeelHttp` implementation
      parsing `{channel}`; `FixtureBoard` supports it with a mutable channel
      list.
- [x] 3.2 `boardStore.createChannel`: POST, re-read channels (the create answer
      has no `can` block), merge cache, surface failures via `actionError`.
- [x] 3.3 Zero-channel empty state: a writer (board.write/board.manage with a
      transport that supports creation) gets a 创建频道 sheet; success opens
      the new-task sheet in that channel. A reader keeps the copy-request face.
- [x] 3.4 Header 新建任务 with no writable channel opens the create-channel
      sheet instead of a sheet whose select cannot be satisfied.

## 4. Tests and evidence

- [x] 4.1 Go: deployment default, explicit false, tenant flag truth table,
      host parse/merge, `keel start` modules, capability seam.
- [x] 4.2 Web TUI: `no-channels` writer creates a channel then a task;
      `no-channels-reader` keeps the permission face with no create entry;
      existing reader/denied/disabled faces unchanged.
- [x] 4.3 `nsh check`, the board TUI suite (14/14, including the new
      zero-channel and deployment-off cases), the books TUI suite (33/33),
      `go test ./internal/...`, `go test ./cmd/keel/`, `go vet` on the changed
      packages, and `node site/scripts/check-citations.mjs` (1492 anchors,
      repointed) all pass.
- [x] 4.4 Evidence: the PR body carries the default-on entry state, the
      zero-channel create journey and the explicit-off hidden entry, plus the
      verbatim test names/assertions (`TestLiteServeBoardDefaultOn`,
      `TestCapabilitiesBoardFollowsTheSeam`, the board TUI five-state test).
