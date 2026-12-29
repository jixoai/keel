# Tasks: keel-streaming-window

> Issue jixoai/keel#681. Branch `t0/streaming-window`, base `1d246e147`.

## 1. Change and design

- [x] 1.1 Read project/global rules, `github-collab`, issue #681, backend
      (`internal/httpapi/server.go`, `internal/kernel/read.go`/`sqlite.go`/
      `pg.go`/`mem.go`/`seams.go`, `internal/accessgate/matrix.go`),
      chat-surface (`packages/chat-surface/src/*`), web (`web/src/data/core.ts`,
      `http.ts`, `store.ts`, `conversation.tsx`, `messages.tsx`), NSH list
      APIs (`onViewableItemsChange`, `onLoadMore*`, `measureScrollPosition`),
      existing tests and docs.
- [x] 1.2 Author `proposal.md`, `design.md`, this `tasks.md`, and spec deltas
      for `session-event-range` (new), `chat-surface`, `app-shell`,
      `localization`.
- [x] 1.3 Turn boundary = `user.message`; running/open turn is the last
      segment; compaction stays in its segment.

## 2. Backend: turn-aligned reverse/forward range read

- [x] 2.1 `internal/kernel/range.go`: `EventRangeQuery`, `EventRangeResult`,
      `LoadEventsRange` on `Kernel` + `Reader` seam, defaults (turns 100 / max
      500, scan page 200 / max 500), validation, boundary logic, page ordinal
      metadata (`FirstOrdinal`/`LastOrdinal`).
- [x] 2.2 `internal/kernel/sqlite_range.go`: SQLite keyset/paged implementation
      (boundary scan over `kind='user.message'`, keyset row scan, existence
      probe, 404 semantics); `LoadEventsRange` on `SQLiteStore`.
- [x] 2.3 PG (`internal/kernel/pg.go` or `pg_range.go`) and Mem
      (`internal/kernel/mem.go` or `mem_range.go`) implementations; shared
      tests run against all backends where feasible.
- [x] 2.4 `internal/httpapi/events_range.go`: SSE handler
      `GET /v1/sessions/{id}/events/range` (params `before`, `after`, `turns`,
      validation, 404/400/503, frame write + flush per event, terminal
      `event: range` frame). Register route in `server.go` and accessgate
      matrix (`session.read` resource rule). Update any fake `kernel.Reader`
      test doubles (`emptyEvents`, `emptyEventReader`, `notFoundReader`,
      harnessext/harnessapi fakes) for the added interface method.
- [x] 2.5 Tests: `internal/kernel/range_test.go` (SQLite: turn alignment,
      running turn, compaction, before/after/no-cursor, short/empty, tenant
      boundary, validation); `internal/httpapi/events_range_test.go` (HTTP SSE
      streaming over SQLite, frame ids, terminal metadata, 404/400, 100k-event
      fixture heap/alloc bound); access gate matrix tests.
- [x] 2.6 `go test ./internal/kernel ./internal/httpapi ./internal/accessgate`
      + `-race` on the new tests.

## 3. chat-surface windowed mode

- [x] 3.1 `projection.ts`: `ProjectionOptions.pageTurns` (default 100),
      `onEvictedTurns`, `hydrateWindow(events, { firstOrdinal, keep,
      preserveHostState })`, sliding-window trim in both directions (open turns
      never evicted but counted in the cap), keep `hydrate` unchanged.
- [x] 3.2 `engine.ts`: `ChatSurfaceEngine` windowed surface —
      `attachWindowed(source, { partials, pageTurns, windowTurns })`,
      `loadOlder()`, `loadNewer()`, `window()`, `PagedEventSource` /
      `EventRangeRequest` / `EventPage` types, legacy `list` fallback;
      `index.ts` exports. Live stream, decisions, pending cards, stop, dedup,
      resync preserved.
- [x] 3.3 Tests in `packages/chat-surface/test/window.test.ts`: initial page
      is exactly one range request (`turns=100`), no full-log list; loadOlder
      / loadNewer cursors and hasOlder/hasNewer; running turn + compaction;
      eviction callback + index consistency; retained window bounded across
      10k events; legacy source fallback; live tail update sliding the window;
      memory scaling with window not session (larger session → same retained
      turn/index counts).
- [x] 3.4 `cd packages/chat-surface && bun test` (and `tsc --noEmit` if
      available).

## 4. web adapter + UI sentinels

- [x] 4.1 `web/src/data/http.ts`: `HttpEventSource.range()` parsing the
      `events/range` SSE body until the `event: range` terminal frame;
      abort/cancel safe; errors as `KeelApiError`.
- [x] 4.2 `web/src/data/fixture.ts`: `FixtureEventSource.range()` with the same
      turn-boundary semantics (so TUI/headless fixtures use the windowed
      protocol).
- [x] 4.3 `web/src/data/core.ts`: configurable `windowTurns`/`pageTurns`
      (defaults 300/100, no fixed 500, no `limit: 2000`); `attach` uses
      windowed mode and an in-place `reattachStream` on the same session
      source; `loadOlder`/`loadNewer`/`windowState()`/`indexSizes()`;
      attachments / tool-result indexes pruned to the retained window on every
      notification; exported `WindowState`.
- [x] 4.4 `web/src/data/store.ts`: expose `loadOlder()`, `loadNewer()`,
      `windowState()` (delegating to engine); keep `attach` callback handling
      for live tail frames only; keep openSession shape, pending inputs,
      decisions, freeze.
- [x] 4.5 `web/src/screens/conversation.tsx`: head/tail sentinel rows
      (`conversation-sentinel-head` / `-tail`), `onViewableItemsChange` latch
      (in-view triggers next page; stays in view keeps loading; leave resets;
      re-enter triggers) via the pure exported `sentinelLoadDecision` /
      `applySentinelDecision`, `onScroll` + sentinel bounds fallback, loading
      guard; anchor preservation relies on NSH `List` prepend anchoring +
      `maintainVisibleContentPosition` (no `measureScrollPosition` restore).
      Added locale keys `conversation.window.loadingOlder` / `loadingNewer` in
      both `en.json` and `zh-CN.json` (no hardcoded strings).
- [x] 4.6 Tests:
      - `web/src/data/core.test.ts` (or existing data test file): initial
        attach requests one 100-turn range; attachment/tool-result index
        sizes bounded by window over a long synthetic session; loadOlder /
        loadNewer cursors; legacy source fallback.
      - `web/src/screens/conversation.window.test.tsx` (TUI/headless):
        initial 100-turn load only; head sentinel in viewport triggers next
        page; sentinel leaving stops; re-entering triggers again; tail sentinel
        into newer page (if hasNewer) or absent at live tail; short session
        no sentinel; single turn; running turn; prepend anchor stays stable;
        i18n keys in both locales.
      - Existing TUI stress tests: `conversation.mounts.test.tsx`,
        `conversation.tui.test.tsx` (stress-1000 = 500 turns; verify
        `压测消息 500` at tail and Home/End still reaches oldest loaded page;
        add/adjust so initial 100 turns loads and older loads via sentinel).
- [x] 4.7 `cd web && nsh check` failed in the #684 lane because the
      `third_party/nsh-solid-glass` submodule was uninitialized; re-run in the
      #687 follow-up lane with the submodule initialized (or report honestly if
      the local NSH version differs from CI's pinned v0.11.0). Targeted
      `nsh test` for the window/decision/fixture data tests runs locally.

## 5. Docs

- [x] 5.1 `docs/CHAT-SURFACE.md`: remove fixed 200/500 window wording; document
      windowed streaming protocol (turn boundary, range endpoint, sentinels,
      eviction, bounded indexes).
- [x] 5.2 `packages/chat-surface/README.md`: windowed mode usage + window
      defaults.
- [x] 5.3 `web/README.md`: events/range endpoint, sentinel behavior, window
      settings.
- [x] 5.4 `node site/scripts/check-citations.mjs`; repoint any changed cited
      lines (`server.go` lines cited by site docs stay intact — put the new
      route registration on a new line without moving existing lines; if a
      cited line moved, update the site doc + lock with `--update` after
      verification).

## 6. Gates and evidence

- [x] 6.1 `go test -race ./internal/kernel ./internal/httpapi ./internal/accessgate`
      and targeted new tests; `go vet`.
- [x] 6.2 `cd packages/chat-surface && bun test`.
- [x] 6.3 `cd web && nsh check`; targeted `nsh test` for touched tests
      (headless/TUI); restore `web/nsh.lock` if modified.
- [x] 6.4 `node scripts/i18n-lint.mjs --web web` (exit 0; baseline-aware; no
      new hardcoded strings — avoid `--update-baseline` unless truly needed).
- [x] 6.5 `node site/scripts/check-citations.mjs`.
- [x] 6.6 `openspec validate keel-streaming-window --strict`.
- [x] 6.7 Commit with trailer `🤖jixoai/keel@fern682⌨️`, push
      `t0/streaming-window`, open PR against `main` with `Refs #681`,
      evidence (initial request counts, sentinel tests, memory numbers), gate
      transcript, residuals. (Merged as PR #684.)

## 7. Independent review fixes (issue #687 / PR #684 follow-up)

- [x] 7.1 P1-1: open tail turn no longer breaks the `windowTurns` cap —
      `dropNewestTurns`/`trimTurns` count the open turn and drop closed turns.
- [x] 7.2 P1-2: live tail slide across a retained cut reports the gap
      (`hasNewer`, `tailBoundarySeq`, `gapCursor()`) and `loadNewer` fills it.
- [x] 7.3 P1-3: windowed `applyMany`/resync goes through the cached windowed
      apply path; reconnect resync keeps the retained cache and ordinals.
- [x] 7.4 P2-4: server range metadata carries `firstOrdinal`/`lastOrdinal`
      (kernel `CountTurnBoundaries` on SQLite/PG/Mem), client derives from
      server metadata and tests use a server-shaped source.
- [x] 7.5 P2-5: empty `after=`/`before=` pages answer `hasOlder=false,
      hasNewer=false` with zero cursors/ordinals.
- [x] 7.6 P2-6: partials toggle reattaches in place: `core.ts` passes a
      rebuilt tap wrapper to `engine.reattachStream`, which matches source
      identity by `sessionId`; loaded pages and the retained window stay.
- [x] 7.7 P2-7: `TestEventsRangeFlushesEachFrame` records Write/Flush
      interleaving and fails when the per-frame `Flush` is removed.
- [x] 7.8 P2-8: `TestRangeTenantAndSessionIsolation` seeds a same-tenant
      sibling session and a foreign-tenant row in the tenant file; dropping
      either SQL predicate fails it.
- [x] 7.9 P2-9: `applySentinelDecision` is the function the UI calls; the
      latch is live state (cleared when a direction is exhausted) and tested.
- [x] 7.10 P2-10: design/tasks/docs aligned with actual names/defaults
      (`EventRangeResult`, `hydrateWindow`, `windowTurns` 300 in core,
      server ordinals, resync/gap/open-turn semantics); `nsh check` claim
      documented as re-run in this lane with result recorded in the PR.
- [x] 7.11 Review round 2 (dfba1524, head `15c25aff5`):
      - P1 retained memory bounded with an open tail: cache pruned from
        `retainedEventRanges()` (not watermark); `retainedEventCount` exposed;
        web adapter `pruneIndexes` uses `retainedSeqRanges()`.
      - P2 absolute unique ordinals across slide/gap/resync: per-page boundary
        seq -> ordinal map + `knownTurnCount` floor; retained turns keep
        previous ordinals; new turns number from the floor.
      - P2-8 `TestRangeTenantAndSessionIsolation` asserts exact seq set/order
        for `LoadEventsReverse` and exact boundary list (session-predicate
        drop now fails).
      - P3 fixture `lastOrdinal` clamped, `before=` past tail `hasNewer=false`,
        design `loadNewer` cursor described accurately, `sentinelLoadDecision`
        drops unused `previous` arg and documents the pure latch.
- [x] 7.12 Review round 3 (5404d701, head `69edb254b`):
      - Ordinals for non-user-message turns: `manual_compact` maintenance
        turns and unanchored turns take a negative non-session display value
        and never consume/shift a session ordinal; turns anchored to a
        committed boundary take its absolute ordinal; live non-guide
        `user.message` beyond the known set is assigned `floor + 1`; implicit
        single-segment sessions keep ordinal 1.
      - Guide inputs excluded from turn boundaries consistently: kernel
        `LoadTurnBoundaries`/`CountTurnBoundaries` (SQLite/PG/Mem) and the
        client `isTurnBoundaryEvent` (engine page ordinal map/counts and
        projection) share the non-guide `user.message` rule.
      - P3: `knownTurnCount` floor path pinned by mutation (disabling it now
        fails the ordinal tests).
- [x] 7.13 Review round 4 (delta-3, head `85a02b43e`):
      - P2 assistant-only / `goal_continuation` turns kept internal negative
        non-session ordinals; UI header detail is `ordinalDetail(ordinal)`
        which omits `#N` when `ordinal <= 0` (no `#-1`); design.md "never
        rendered" claim aligned; tests for assistant-only recovery turn (+
        live q2 stays #2), implicit multi-run, and `ordinalDetail` unit.
