# chat-surface Specification

## Purpose

The headless conversation projection core (`@keel/chat-surface`): wire events
in, `ConversationView` out. This delta adds a windowed streaming mode beside
the existing full-hydrate API.

## ADDED Requirements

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
