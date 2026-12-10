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

## 5. Review fixes (PR #157)

- [x] 5.1 P0 fail-open admin round trip: `host.BoardConfig.Enabled` is `*bool`,
      so `PUT /v1/tenants/{id}/config` keeps `"enabled":false` in the
      canonical stored document. `TestBoardExplicitFalseRoundTrip` asserts
      `ParseTenantConfig → json.Marshal → boardintegration.ParseBoardFlags`
      (fail-before: stored `{"board":{"sync":{}}}` → flags On;
      pass-after: stored `{"board":{"enabled":false,...}}` → flags Off).
      `TestAdminConfigExplicitBoardFalseStaysOff` drives the real admin route
      on PostgreSQL (both the plain false and the sync-escalation body).
- [x] 5.2 P1 `keel start`: `localProductModules(configPath)` loads the
      installer's global document (`~/.keel/config.toml`) and overlays its
      declared `[modules]` table, so `[modules.board] enabled = false` is
      honored by the downloaded binary; an invalid document fails start
      instead of being ignored. `TestLocalProductModulesHonorsGlobalDisable`
      covers disable, absent table, and invalid file.
- [x] 5.3 P1 citations: the eight `internal/harnessapi/api.go` anchors were
      repointed from the OLD lock hashes to their true lines
      (503/527/538/692/723/735/738/739), every sentence was checked against
      the target line, the `internal/host/config.go` anchor moved to 219, and
      only then was the lock refreshed (`CITATIONS OK`, 1492).
- [x] 5.4 P2 release visibility: this is a release-visible behavior change.
      Deployments that never wrote `enabled = false` now serve the board on
      upgrade; the next `docs/releases/v<version>.md` MUST call out the
      default-on flip together with the disable path (deployment
      `[modules.board] enabled = false`, tenant `"board":{"enabled":false}`,
      and for the desktop `~/.keel/config.toml`).
- [x] 5.5 P3: header `canWrite()` accepts `board.manage` (matching the
      zero-channel gate), and the dead `channel.can.write` filters were
      removed; board v0.2.1's channel view has no per-channel `can` block, and
      the server re-checks write authority on every post.
