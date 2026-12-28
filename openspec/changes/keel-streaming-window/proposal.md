# Proposal: keel-streaming-window

> Issue: jixoai/keel#681 (T0 architecture requirement, Owner 2026-12-28).
> Branch `t0/streaming-window`, base `origin/main` @ `1d246e147`.

## Why

The Owner's ruling (2026-12-28): a fixed 500-turn window is wrong. The
conversation surface needs a **streaming, intelligent sliding window**:

- first paint loads **100 turns** (configurable window/page size, default 100);
- detection sentinels are mounted at the head and tail of the list; while a
  sentinel is inside the viewport the next 100 turns keep loading, until the
  sentinel leaves the viewport; scrolling an invisible sentinel back into view
  triggers the next 100-turn load again;
- loading itself is streaming: backend **QueryDB → PIPE → SSE/WS**, page by
  page with keyset cursors, never loading the whole log or creating a server
  memory peak.

Current state on `1d246e147` violates all three:

- `web/src/data/core.ts:34-38` fixes `createSurfaceEngine({ sessionId,
  windowTurns: 500 })` — turns older than 500 are trimmed and unreachable; a
  10k-turn session cannot be read past the tail window.
- `web/src/data/core.ts:174-180` attaches with `{ limit: 2000 }`; the engine's
  `fillFromSource` pages forward from `after=0`, fetching the **entire** log
  into the frontend before `hydrate`/`applyMany`, then trims.
- The backend only has a forward cursor `GET /v1/sessions/{id}/events?after=&limit=`
  (`internal/httpapi/server.go:295`, kernel clamp `internal/kernel/read.go:11-30`).
  There is no reverse cursor / turn-aligned range read, so paging backwards is
  impossible without reading everything.
- `web/src/data/core.ts:39,43`: `attachmentsByRequest` and
  `toolResultsByCall` grow for the whole session; measured locally 179.4 MiB
  for 2000 turns × 90 KB tools and 45.8 MiB for 10k turns × 4 KB tools, even
  though the projection only kept the tail window.

## What Changes

- **Backend reverse/forward segmented streaming endpoint**:
  `GET /v1/sessions/{id}/events/range` (new file
  `internal/httpapi/events_range.go`) streams a turn-aligned segment over SSE
  (`text/event-stream`) with `before=` (exclusive upper seq cursor, older
  pages), `after=` (exclusive lower seq cursor, newer pages) or neither (newest
  tail page), and `turns=` (default 100, max 500). A **turn boundary is a
  committed `user.message` event** — the same identity the chat surface uses
  (`t_<seq>`): every `user.message` starts a segment, compaction/run/other
  events stay in the segment their seq falls in, and an open/running turn (no
  closing `run.finished` yet) is simply the last segment. The store scans the
  log with a small keyset row iterator (page size ≤ 200 rows): a lightweight
  boundary lookup finds the turn edge, then rows stream in ascending seq order,
  emitted page by page to the SSE writer and flushed — memory is O(page +
  one row), independent of session length. Kernel/LogStore gain
  `LoadEventsRange` (+ `EventRangeQuery`/`EventRangeInfo`), SQLite gets a new
  `internal/kernel/sqlite_range.go`, PG and Mem implement the same contract.
  The existing `GET /events` and `GET /events/stream` routes stay intact.
  Accessgate registers `GET /v1/sessions/{id}/events/range` as a
  `session.read` resource route (mirroring `/events`).
- **chat-surface windowed mode** (alongside the existing full `hydrate` API,
  which stays for tests/other hosts):
  - `ProjectionOptions.pageTurns` (default 100) and `hydrateWindow(events,
    { firstOrdinal })` rebuild the projection from the retained window while
    preserving host-injected state (pending card stack, decision journal rows,
    optimistic inputs, stop intent, connection).
  - `ChatSurfaceEngine.attachWindowed(source, opts)`, `loadOlder()`,
    `loadNewer()`, `window()` expose window state/cursors. Initial load is one
    tail page (`turns = pageTurns`); older/newer pages are turn-aligned range
    reads; live SSE frames still apply incrementally at the tail. The window is
    bounded by `windowTurns` (retained cap); loading older evicts newest closed
    turns, loading newer/live growth evicts oldest turns — a real sliding
    window whose retained size scales with the window, not the session.
  - `PagedEventSource` (EventSource extension) adds
    `range({before, after, turns})`; sources without it (older deployments,
    fixtures/tests) fall back to the legacy snapshot path so existing hosts keep
    working.
- **web adapter + UI**:
  - `core.ts` stops fixing `windowTurns: 500` and `limit: 2000`: it uses the
    windowed mode with configurable `windowTurns` (initial/page size default
    100) and page size 100; attachments/tool-result indexes are pruned with
    the window (entries for evicted turns are deleted) so retained memory
    scales with the window, not the session.
  - `conversation.tsx` mounts head/tail sentinel rows
    (`conversation-sentinel-head` / `conversation-sentinel-tail`) inside the
    List, reads NSH's native viewability (`onViewableItemsChange`) to decide
    whether a sentinel is in the viewport: sentinel viewable → load the next
    page in that direction; leave viewport → stop; re-enter → load again.
    Scroll anchoring (`maintainVisibleContentPosition`) plus anchor-preserving
    restore keeps the reader's place when older turns prepend.
  - New locale keys for the sentinel loading rows in both `en.json` and
    `zh-CN.json`.
- **Docs**: `docs/CHAT-SURFACE.md` drops the fixed 200/500 window wording and
  documents the windowed streaming protocol; `web/README.md` documents the
  range endpoint and sentinel behavior.

## Capabilities

### New Capabilities

- `session-event-range`: turn-aligned reverse/forward SSE range streaming
  endpoint over the event log, with server-side keyset scanning and bounded
  memory.

### Modified Capabilities

- `chat-surface`: windowed streaming mode, bounded retained window and index
  eviction, alongside the existing full hydrate API.
- `app-shell`: conversation list head/tail sentinel-driven on-demand loading
  and scroll anchoring.
- `localization`: new sentinel loading strings in both catalogs.

## Non-goals

- No change to the existing `GET /v1/sessions/{id}/events` or
  `/events/stream` contracts (other callers — tail enrichment, multiplexed
  stream, legacy clients — keep working byte-for-byte).
- No new event kind, no change to the event schema or kernel write path.
- No change to `packages/chat-surface/src/types.ts` (frozen contract); the
  windowed API is additive.
- No new npm dependency; no change to decision stream, queue truth or server
  SSE resume (`Last-Event-ID`) semantics.
