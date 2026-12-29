# Design: keel-streaming-window

> Issue #681. Context: `web/src/data/core.ts` (fixed `windowTurns: 500`,
> `{ limit: 2000 }`), `packages/chat-surface/src/engine.ts` (`fillFromSource`),
> `packages/chat-surface/src/projection.ts` (`trimTurns` at 1299),
> `internal/httpapi/server.go` (`listEvents` at 887, `streamEvents` at 1153),
> `internal/kernel/read.go` (`LoadEvents` at 11-30, clamp 1000/200).

## 1. Turn boundary

A turn in Keel is identified by its `user.message` (the chat surface derives
`t_<seq>` when no explicit `turnId` is present; queue/guide consumption and
`run.finished` attach to the newest open turn). The backend therefore defines:

- **turn boundary event**: `kind = 'user.message'` committed with a delivery
  other than `guide` (a guide/steer input merges into the running turn and
  opens no turn segment, so it is excluded from `LoadTurnBoundaries`,
  `CountTurnBoundaries` and page ordinals; the chat surface's
  `isTurnBoundaryEvent` applies the same rule).
- A **segment** starts at a `user.message` seq and covers every event up to
  (not including) the next `user.message`.
- A session with no `user.message` (e.g. only system/compaction rows) is one
  implicit segment starting at seq 1, so paging still works.
- A **running/open turn** is just the last segment: it has no terminator; the
  SSE range read returns it as the newest page, and live tail frames continue
  from `after=<last returned seq>` over the existing `/events/stream`.
- **Compaction** events are ordinary rows inside their seq's segment; they are
  never dropped and never split a segment.

## 2. `GET /v1/sessions/{id}/events/range` (QueryDB → PIPE → SSE)

Query parameters:

| param | meaning |
|---|---|
| `before=<seq>` | exclusive upper bound: return turns whose events are all `< before`. Used to page older history. |
| `after=<seq>` | exclusive lower bound: return events `> after`, used to page newer history. |
| `turns=<n>` | number of `user.message` boundaries per page; default 100, min 1, max 500. |
| (`ScanPage`, internal only) | per-row keyset scan page size (default 200, max 500); not an HTTP query parameter. |

Exactly one of `before` / `after` may be set; neither means "newest tail page".
Both set is 400 (ambiguous direction). Unknown query values are 400.

**Wire format** — SSE (`Content-Type: text/event-stream`), one frame per event:

```
id: <seq>
event: <kind>
data: <payload json>

```

and one terminal metadata frame (no `id:` line — never a cursor):

```
event: range
data: {"nextBeforeSeq":N,"nextAfterSeq":M,"hasOlder":true,"hasNewer":false,"firstOrdinal":F,"lastOrdinal":L,"turns":100,"count":C}
```

- Events stream in ascending seq order within the page.
- `nextBeforeSeq` = first seq in the page (use as `before=` for the next older
  page); `nextAfterSeq` = last seq in the page (use as `after=` for the next
  newer page).
- `hasOlder` / `hasNewer` tell the client whether another page exists in that
  direction (computed by probing one boundary/row past the page edge — indexed
  keyset query, no full scan). `firstOrdinal` / `lastOrdinal` give the page's
  first/last turn 1-based display ordinals (0 for an empty page; computed from
  the session's `user.message` boundaries via `CountTurnBoundaries`).
- An empty page always answers `hasOlder=false, hasNewer=false` and zeros for
  the cursors/ordinals: there is no page edge to probe and a client must never
  loop on a sentinel past the tail.
- **First frame** is a `range.start` metadata frame? No — keep it minimal:
  only the terminal `range` frame; the client uses the events plus the
  terminal frame. (If a page has zero events the response still emits the
  terminal `range` frame and ends with 200.)
- Read errors before headers → normal JSON error (404 missing/foreign session,
  400 bad params, 503 unwired). Mid-stream errors close the stream (client
  sees a short body and can retry from its last cursor).

**Server memory discipline**:

- The kernel read seam `LoadEventsRange(ctx, scope, EventRangeQuery)`
  takes `{Before, After, Turns, ScanPage, Emit}` and returns the page metadata
  `EventRangeResult{ NextBeforeSeq, NextAfterSeq int64; HasOlder, HasNewer bool; Count, FirstOrdinal, LastOrdinal int }`.
  Events are emitted one at a time through `Emit`; the HTTP handler writes and
  flushes each frame as it arrives.
- Boundary discovery: a single indexed query over `user.message` seqs below/
  above the cursor (`WHERE kind='user.message' AND seq < before ORDER BY seq
  DESC LIMIT turns+1`, and similarly for `after`/forward) using the primary
  key/tenant index — O(turns).
- Row streaming: keyset scan `WHERE seq > cursor AND seq < upper ORDER BY seq
  LIMIT ScanPage`, repeated; each page is emitted then released. The handler
  never holds more than one scan page in memory (≤ 200 rows) + the boundary
  array (≤ 500 seqs).
- For the newest page (`before=0`, `after=0`): find the newest `turns`
  `user.message` boundaries with `ORDER BY seq DESC LIMIT turns`, then scan
  from the oldest of them to the end (open turn included).
- For `after>0`: scan rows `> after`; stop at the first `user.message` beyond
  the boundary window (turns counted in the forward direction); `hasNewer`
  probes one more boundary or one more row.
- For `before>0`: find the newest `turns` boundaries `< before`; scan rows from
  that oldest boundary up to (exclusive) `before`. `hasOlder` probes one older
  boundary or row.

This is `QueryDB → PIPE → SSE`: the DB row iterator feeds an event channel / the
writer directly; rows are marshalled and flushed one at a time.

**Compaction / running turn / edge cases**:

- Running turn: no terminator needed; the newest page includes every row up to
  the current tail at the time of the snapshot query. Events committed after
  the range scan starts are delivered by the live `/events/stream` from the
  client's watermark.
- Compaction rows are returned as normal events in their segment.
- Fewer than `turns` boundaries → one page with `hasOlder=false`.
- Empty session → terminal `range` with zeros.
- Foreign/missing session → 404 (same tenant boundary as `/events`).
- `before` beyond tail → newest page.
- `after` beyond tail → empty page, `hasNewer=false`.

**Kernel / store API (additive)**:

```go
// kernel/seams.go Reader gains:
LoadEventsRange(ctx context.Context, scope Scope, q EventRangeQuery) (EventRangeResult, error)

type EventRangeQuery struct {
    Before   int64 // exclusive upper seq; 0 = no upper bound (tail/newer)
    After    int64 // exclusive lower seq; 0 = no lower bound
    Turns    int   // user.message boundaries per page (default 100, max 500)
    ScanPage int   // rows per internal keyset scan page (default 200, max 500)
    Emit     func(Event) error // one call per emitted event in ascending seq order
}

type EventRangeResult struct {
    NextBeforeSeq int64 // first event seq in the page (0 when empty)
    NextAfterSeq  int64 // last event seq in the page (0 when empty)
    HasOlder      bool
    HasNewer      bool
    Count         int
    FirstOrdinal  int // 1-based ordinal of the page's first turn (0 when empty)
    LastOrdinal   int // 1-based ordinal of the page's last turn (0 when empty)
}
```

`LogStore` gains the low-level `LoadEventsReverse` and `LoadTurnBoundaries`
(PG, SQLite, Mem) plus the optional `CountTurnBoundaries` ordinal counter
(tested on all three). New files: `internal/kernel/range.go` (kernel seam +
shared boundary/ordinal logic), `internal/kernel/sqlite_range.go`,
`internal/kernel/pg_range.go`, `internal/kernel/mem_range.go`, and
`internal/httpapi/events_range.go` (handler). Existing `LoadEvents` stays
unchanged.

**Accessgate**: add
`resource(http.MethodGet, "/v1/sessions/{id}/events/range", access.KeySessionRead, "session", "path:id")`
next to the existing `/events` rule. Route matrix + freeze coverage tests pick
it up automatically; `route_matrix_test.go` asserts every registered route is
declared and every declaration is registered.

## 3. chat-surface windowed mode

The frozen `SurfaceEngine` (`types.ts`) keeps `hydrate(events)`. The engine
class adds an additive windowed surface:

```ts
export interface WindowState {
  loadedTurns: number;        // turns currently retained
  windowTurns: number;        // retained cap (slide size)
  pageTurns: number;          // initial/page size (default 100)
  hasOlder: boolean;
  hasNewer: boolean;
  oldestSeq: number;          // 0 when empty
  newestSeq: number;          // projection watermark (lastSeq)
}
```

- Defaults: `ConversationProjection` uses `DEFAULT_WINDOW_TURNS = 200` and
  `DEFAULT_PAGE_TURNS = 100`. `createSurfaceEngine({ sessionId })` keeps those
  projection defaults unless `windowTurns`/`pageTurns` are passed. The web
  adapter (`createCoreEngine`) passes `windowTurns: 300, pageTurns: 100` by
  default (three pages so a prepend keeps an anchor and the newer side).
- `projection.hydrateWindow(events, { firstOrdinal?, keep?, preserveHostState? })`:
  like `hydrate`, but keeps the host-injected pending stack (pending cards),
  decision rows and known-request ledger when `preserveHostState` is set
  (`keep="oldest"|"newest"` picks which side of the cap to retain), and sets
  the `ordinal` base so a window's first turn keeps its true ordinal
  (`firstOrdinal + index`). Retained turns keep their previous ordinal across a
  rebuild. `ordinal` stays display-only.
- `engine.attachWindowed(source, { partials, pageTurns, windowTurns })`:
  - snapshot step = one `source.range({ turns: pageTurns })` tail page (or
    `source.list` fallback if the source is not paged).
  - applies the page with `firstOrdinal` from the server page metadata
    (`firstOrdinal`, else `lastOrdinal - turnCount + 1`, else 1), sets
    `hasOlder/hasNewer` from the page metadata.
  - subscribes live stream from `lastSeq` as before.
- Resync/reconnect in windowed mode pages only the missing tail via `list` and
  applies it through the engine's windowed `applyMany` (which updates the
  retained event cache, cut/gap state and ordinals like a live frame).
- `engine.loadOlder()`: while `hasOlder` and not in flight; calls
  `source.range({ before: oldestSeq, turns: pageTurns })`; prepends events into
  the projection via `projection.hydrateWindow([...page.events, ...retained],
  { firstOrdinal, preserveHostState: true, keep: "oldest" })` and drops newest
  closed turns to keep `windowTurns`. Returns `LoadPageResult`
  `{ loadedTurns, hasOlder, hasNewer, skipped }`.
- `engine.loadNewer()`: page-newer direction. Cursor selection: when a tail gap
  exists (older prepends evicted turns, or a live slide crossed a gap) it pages
  from `gapCursor` — the end of the retained contiguous prefix — and keeps
  `hasNewer` true until the gap closes; otherwise, at the tail, it pages from
  `newestTurnStart - 1` (re-delivering the newest retained turn idempotently so
  the page holds full turns), and when the retained window stops below the
  watermark it pages from `retainedEndSeq()`. Newer pages from `after=` are
  turn-aligned range reads; live frames handle normal tail growth.
- **Sliding window / retained memory**: an older prepend adds turns at the
  head and drops the newest CLOSED turns beyond `windowTurns`. An open turn is
  never evicted, but it is counted in the cap: retained turns never exceed
  `windowTurns`; when an open turn survives while closed turns around/before it
  are dropped the retained window contains a gap (reported as `hasNewer` +
  `tailBoundarySeq`; `loadNewer` fills it). Live tail growth drops the oldest
  closed turns (`trimTurns`). The engine's retained event cache
  (`retainedEventCount()`, exposed in `WindowState`) and the web adapter's
  attachment/tool-result indexes are pruned against
  `projection.retainedEventRanges()` / the engine's `retainedSeqRanges()` (the
  actual retained turn seq ranges), not against the watermark, so an open tail
  kept across a sliding gap cannot retain evicted turns' events or indexes.
- **Ordinals** (`jixoai/keel#687` P2 + review): a page's server
  `firstOrdinal` / `lastOrdinal` metadata yields a boundary-seq -> ordinal map
  and a `knownTurnCount` floor. Retained turns keep their previous display
  ordinal across rebuilds. A turn anchored to a committed non-guide
  `user.message` boundary (by turn start seq or any visible-input seq) takes
  that boundary's absolute ordinal; a live non-guide `user.message` beyond the
  known set gets `floor + 1` as its boundary ordinal (so both an immediate turn
  and a later queue-drain turn read the same value). Turns that are NOT session
  turn boundaries — `manual_compact` maintenance turns, unanchored turns and
  assistant-only continuation turns (`origin=goal_continuation`, no new
  `user.message`) — never consume or shift a session ordinal; they take a
  negative, decreasing non-session ordinal. The UI prints `#N` only for a
  positive session ordinal: `AssistantHeader` omits the detail when
  `ordinal <= 0` (`ordinalDetail()` in `web/src/screens/messages.tsx`, unit
  tested), and `manual_compact` turns render as a maintenance row rather than
  an assistant header. An implicit
  no-boundary session (`Sessions without user.message page as one segment`)
  keeps the server's ordinal 1 for its single turn. Sources without ordinal
  metadata keep the legacy sequential window numbering.
- **trimTurns eviction callback**: `ProjectionOptions.onEvictedTurns?: (turnIds:
  string[]) => void` so the host (web adapter) can delete attachments/tool
  result entries for evicted turns.
- New `PagedEventSource` interface (additive to `types.ts`? `types.ts` is
  frozen — add it in `engine.ts` and re-export from `index.ts`):

```ts
export interface EventPage {
  events: WireEvent[];
  nextBeforeSeq: number;
  nextAfterSeq: number;
  hasOlder: boolean;
  hasNewer: boolean;
}
export interface EventRangeRequest {
  before?: number;
  after?: number;
  turns?: number;
}
export interface PagedEventSource extends EventSource {
  range(req: EventRangeRequest): Promise<EventPage>;
}
```

- Backward compatibility: `attach(source, {limit})` unchanged for full-hydrate
  hosts and tests; `attachWindowed` falls back to `source.list(after=0)` only
  when `source.range` is absent (fixtures/tests/old deployments) and then
  treats the result as one page with `hasOlder=false, hasNewer=false`.

## 4. web adapter (`web/src/data/core.ts`)

- `createCoreEngine(sessionId, options?: { windowTurns?: number; pageTurns?: number })`
  defaults to `windowTurns: 300, pageTurns: 100`. No more `limit: 2000`,
  no more 500 fixed window.
- `attach` uses `core.attachWindowed(tapped(source), { partials, pageTurns,
  windowTurns })` when `source.range` exists; else legacy `core.attach`. When
  the core is already windowed (partials toggle / stream restart) it calls
  `core.reattachStream(tapped(source), { partials })` instead: the engine
  matches the same session source by `sessionId`/identity, keeps the retained
  window and loaded older pages, rebuilds the tap wrapper and restarts only the
  live stream.
- Index eviction: the adapter owns `attachmentRequests: Map<turnId,
  Set<string>>` and `toolCallsByTurn: Map<turnId, Set<string>>`:
  - indexing records which turn each requestId/toolCallId belongs to (turnId
    derived from the owning turn or `t_<seq>`);
  - the core's `onEvictedTurns` callback deletes those ids from
    `attachmentsByRequest` / `toolResultsByCall`; for attachments submitted
    optimistically the entry is also dropped when the input's turn is evicted;
  - `attachmentsByRequest`/`toolResultsByCall` sizes are therefore bounded by
    the retained window.
- `CoreEngine` adds `loadOlder()`, `loadNewer()`, `window()`.
- `HttpEventSource.range()`: `GET /v1/sessions/{id}/events/range?before=&after=&turns=`
  reads SSE body (same pump as stream), accumulates events until the terminal
  `event: range` frame, resolves the page; abort-safe; errors map to
  `KeelApiError`.
- `FixtureEventSource.range()`: in-memory equivalent over `peer.events` with the
  same turn boundaries (`user.message`) so TUI/headless fixture tests exercise
  the windowed protocol and sentinel triggers.
- `store.ts`: `openSession` unchanged in shape; `store.loadOlder()`,
  `store.loadNewer()`, `store.windowState()` delegate to the engine. The store
  must still call `onLiveEvent` for tail SSE frames; older-page events must NOT
  fire the live-event path (snapshot control kinds only, same as `tapped`).

## 5. UI sentinels (`web/src/screens/conversation.tsx`)

NSH 0.11's `List` exposes no IntersectionObserver, but it exposes real layout
and viewability computed natively:

- `onViewableItemsChange({ viewableItems, changed })` reports the item range in
  the viewport (`viewabilityConfig.itemVisibleThreshold`, default any visible
  pixel).
- `ref` gives `scrollToOffset`, `scrollToIndex`, `scrollToEnd`;
  `onScroll` gives offset/size/contentSize; `onLayout` gives bounds. NSH's
  `List` keeps visible rows in place on prepend (`maintainVisibleContentPosition`
  handles tail following); there is no explicit `measureScrollPosition`-based
  restore in `conversation.tsx`.

Design:

- Two synthetic sentinel rows are prepended/appended to `rows()` when the
  engine reports `hasOlder` / `hasNewer`:
  `{ kind: "sentinel", id: "sentinel-head" }` at the head and
  `{ kind: "sentinel", id: "sentinel-tail" }` at the tail. They render a small
  centered loading row (`Spinner` + `t("conversation.window.loadingOlder")` /
  `t("conversation.window.loadingNewer")`, testIDs
  `conversation-sentinel-head` / `conversation-sentinel-tail`).
- `viewabilityConfig={{ itemVisibleThreshold: 0 }}`? A zero threshold is
  invalid; default (any visible pixel) is used. `onViewableItemsChange` gives
  `key`s; `keyExtractor` returns `row.id`, so sentinel presence in
  `viewableItems` is an exact in-viewport test.
- Trigger logic (deterministic, testable):
  - when head sentinel becomes viewable and `hasOlder && !loadingOlder` →
    `store.loadOlder()`;
  - when tail sentinel becomes viewable and `hasNewer && !loadingNewer` →
    `store.loadNewer()`;
  - when a sentinel leaves the viewport (`changed` entry `isViewable=false`),
    the "in view" latch resets, so re-entering the viewport triggers again.
  - Because a loaded page prepends rows while the sentinel stays in the
    viewport (e.g. short page), `onViewableItemsChange` fires again and the
    next page loads until the sentinel leaves the viewport (the "keep loading
    while sentinel is visible" behavior). A guard prevents concurrent loads.
  - NSH's own `onLoadMoreAtStart`/`onLoadMore` are not used for this: they
    fire once per approach and never on initial paint; the Owner requires
    "sentinel still in viewport → keep loading" and "re-enter → load again",
    which the viewability-driven latch gives exactly. `onScroll` fallback:
    when a test host or platform does not emit `onViewableItemsChange` for
    sentinels (e.g. not yet measured), the `onScroll` handler checks whether
    the head/tail sentinel is within the viewport using
    `scroll().offset` + `viewportHeightPx()` + the sentinel's `onLayout`
    offset stored relative to content; this is the deterministic fallback
    documented in the code. The primary path is viewability.
- **Anchor preservation**: NSH `List` keeps visible rows in place when items
  are prepended and `maintainVisibleContentPosition` keeps the following
  position at the tail; the windowed loader writes no scroll memory of its own
  (no `measureScrollPosition` restore path exists).
- Sentinel decision is one pure exported function: `sentinelLoadDecision` +
  `applySentinelDecision` (invoked by `observeSentinels`, not dead code). A
  sentinel triggers only while visible AND its direction has more pages; an
  exhausted direction clears its latch.
- Empty/edge states: fewer than 100 turns → one page, both sentinels absent
  (`hasOlder=false, hasNewer=false`); single turn → no sentinel; running turn
  at tail → tail sentinel only when `hasNewer` is true (normally live frames
  cover it, so `hasNewer=false` at tail). A live tail slide across a gap keeps
  `hasNewer=true` with `tailBoundarySeq`/`gapCursor` so the tail sentinel and
  `loadNewer` fill the missing turns.

## 6. Bounded indexes and memory evidence

- Projection: `trimTurns` already evicts from `turnById`, `inputsBySeq`,
  `toolCallIndex`. Add eviction of `knownRequests`? Keep the 10k cap (it holds
  request ids only, small). Add `onEvictedTurns`.
- Web adapter: index eviction as §4. Result: with a 100-turn window and pages
  of 100, retained `attachmentsByRequest`/`toolResultsByCall` entries are
  bounded by the window (both directions), independent of total session
  length (10k-turn fixture retains same order as 200-turn).
- Tests:
  - chat-surface: windowed attach fetches exactly one 100-turn page first
    (`range` calls recorded: `{ turns: 100 }`, no `after=0` full list);
    `loadOlder` moves cursor to `before=oldestSeq`; `hasOlder` flips false on
    short sessions; running turn/compaction preserved; evicted turns trigger
    callback; retained turns ≤ window cap while 10k turns stream.
  - web: `conversation.window.test.tsx` with a paged fixture source asserts
    initial request is one 100-turn range, head/tail sentinel in-viewport
    triggers next page, leaving stops, re-entering triggers again; memory
    test asserting adapter index sizes scale with window not session.
  - Go: SQLite range read tests (turn boundaries, running turn, compaction,
    before/after, hasOlder/hasNewer, cross-tenant 404, bad params 400), HTTP
    SSE streaming test over SQLite (`newSQLiteServerForTest`), 100k-event
    fixture test reading pages with an allocation bound (heap delta bounded,
    no whole-log load), accessgate matrix test.
