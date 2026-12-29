# chat-surface Specification

## Purpose
The headless conversation projection core (`@keel/chat-surface`): wire events
in, `ConversationView` out — the full-hydrate API and the windowed streaming
mode (bounded initial snapshot, on-demand older/newer paging, absolute turn
ordinals with non-session turns hidden from the UI, bounded retained cache),
with gap-buffer flushed events retained in the windowed cache.

## Requirements

### Requirement: Windowed initial load and sliding window

The engine MUST support a windowed attach loading a bounded initial snapshot
(configurable `pageTurns`/`windowTurns`, default 100) instead of the whole log.
Older/newer pages fetch one turn-aligned page. Retained turns MUST NOT exceed
the window: older prepends evict newest closed turns; tail growth evicts
oldest turns; an open turn MUST NOT be evicted. Window state (counts,
`hasOlder`/`hasNewer`, cursors) MUST be exposed.

#### Scenario: initial page only
- **WHEN** a host calls the windowed attach on a 10,000-turn source
- **THEN** exactly one range request for `turns=100` is issued and
  `view().turns` holds at most the window's turns, with `hasOlder=true`

#### Scenario: load older
- **WHEN** the host calls `loadOlder()` while `hasOlder` is true
- **THEN** one range request with `before=<oldestSeq>` is issued, the older
  turns prepend, and retained turns stay within the window cap

#### Scenario: short session
- **WHEN** the session has fewer turns than the page size
- **THEN** one page is applied with `hasOlder=false` and `hasNewer=false`

### Requirement: Eviction callback and bounded indexes

The projection MUST notify the host when turns are evicted from the window
(`onEvictedTurns`) so host-side indexes (attachments, MCP tool results) can
release entries for evicted turns; the projection's own indexes (`turnById`,
`toolCallIndex`, `inputsBySeq`) MUST be consistent with the retained turns.
Retained memory MUST scale with the window size, not total session length.

#### Scenario: eviction notification
- **WHEN** a turn leaves the window in either direction
- **THEN** the callback receives its turnId and the projection no longer holds
  its tool-call or input seq index entries

#### Scenario: open-tail retained memory stays bounded
- **WHEN** the tail turn is open and the host calls `loadOlder()` many times
- **THEN** the retained event cache and host per-turn indexes stay bounded by
  the retained window (not watermarked/gap events), and the view stays capped

#### Scenario: absolute unique ordinals across slide and gap
- **WHEN** a live turn or resync page arrives after the window slid, then
  `loadNewer()` refills the gap
- **THEN** retained turns keep their previous ordinals, new turn-boundary
  turns take their true absolute ordinals, and no session ordinal is
  duplicated or shifted

#### Scenario: non-boundary turns do not consume session ordinals
- **WHEN** a `manual_compact` maintenance turn (not a server turn boundary)
  exists after the tail or inside a gap fill, alongside a live queue turn, or
  a session has no `user.message` (one implicit segment), or a guide input
  merges into the running turn
- **THEN** the maintenance/unanchored or assistant-only continuation turn
  takes a non-session negative display value the UI does not render as `#N`,
  the implicit turn keeps server ordinal 1, guide inputs are not counted as
  boundaries (server and client agree), and every real `user.message` turn
  keeps its true absolute ordinal

### Requirement: Full hydrate API preserved

The existing `hydrate(events)` / `attach(source, {limit})` full-snapshot API
MUST remain available and unchanged for tests and other hosts, and a source
without paging support MUST fall back to the legacy snapshot path.

#### Scenario: legacy source fallback
- **WHEN** a windowed attach is given an `EventSource` without `range`
- **THEN** the engine loads via `list` and reports `hasOlder=false`

### Requirement: Live stream, decisions, pending cards and compaction preserved

Windowed mode MUST keep the existing live SSE behavior (tail frames apply
incrementally from the watermark), pending card queue, decision rows, stop
state, sorting, dedup, and compaction rows. A reconnect MUST resync from the
watermark without refetching the whole log.

#### Scenario: live update at tail
- **WHEN** a committed event arrives over the stream after a windowed attach
- **THEN** it applies incrementally and the window slides to keep the cap

#### Scenario: live tail event across a retained gap
- **WHEN** older pages pushed the retained window off the live tail (a cut
  exists) and a committed live event arrives beyond the cut
- **THEN** the event lands by sliding the retained window to the newest side,
  the retained count stays within `windowTurns`, and `hasNewer=true` with
  `tailBoundarySeq`/`gapCursor()` expose the missing turns so `loadNewer()`
  fills the gap in turn-aligned order

#### Scenario: open tail turn is counted but never evicted
- **WHEN** the tail turn is still running and the host calls `loadOlder()`
  repeatedly past the window cap
- **THEN** retained turns never exceed `windowTurns`, the open turn is never
  evicted, and closed turns are evicted with `onEvictedTurns`

#### Scenario: reconnect resync retains the window and cache
- **WHEN** the stream reconnects and the resync applies missed tail events
- **THEN** the retained event cache, cut/gap state and ordinals stay
  consistent, so a following `loadOlder()` keeps the newest live turn

#### Scenario: server-shaped ordinals
- **WHEN** a page arrives from a server-shaped source carrying only
  `firstOrdinal`/`lastOrdinal` (or neither, with the client deriving from the
  window)
- **THEN** retained turns keep their absolute 1-based display ordinals

#### Scenario: partials toggle reuses the window
- **WHEN** the host re-attaches the same session's source with a different
  `partials` flag
- **THEN** the loaded older pages and retained window stay, and only the live
  stream is restarted through the same tap wrapper

### Requirement: Gap-buffer flushed events enter the retained cache

In windowed mode the engine MUST retain every event the projection applies,
including events flushed out of the projection's gap buffer by a later
contiguous event. A following `loadOlder()` rebuild MUST therefore keep a
tail turn whose assistant event arrived out of order and was flushed.

#### Scenario: out-of-order live events survive loadOlder
- **WHEN** an out-of-order live `assistant.message` is buffered and a
  following `user.message` fills the gap and flushes it, then the host calls
  `loadOlder()`
- **THEN** the tail turn keeps its visible input and assistant text, and the
  retained event cache contains both the trigger and the flushed event

#### Scenario: a newer page flushes a buffered live event
- **WHEN** `loadNewer()` runs at the live tail and the page events flush a
  later live event from the gap buffer
- **THEN** both the page events and the flushed live event enter the retained
  cache, and a following `loadOlder()` keeps the tail turn's assistant text

#### Scenario: hydrated window replay is not double-collected
- **WHEN** an initial page, older page or newer page rebuilds the window
  through `hydrateWindow`
- **THEN** the rebuild sets the retained cache itself and the per-call
  collection hook does not append replay events on top of it
