# app-shell Specification

## Purpose

The web/TUI conversation shell. This delta adds sentinel-driven on-demand
history loading to the conversation list.

## ADDED Requirements

### Requirement: Sentinel-driven on-demand window loading

The conversation list MUST mount a head and a tail sentinel row while more
history exists that way. A sentinel inside the list viewport MUST trigger the
next 100-turn page in its direction; while it stays in view after a page
arrives the next page MUST load; leaving the viewport MUST stop loading;
re-entering MUST trigger again. Initial paint MUST request about 100 turns.
Visibility MUST use NSH `onViewableItemsChange`, with an `onScroll` +
measured-bounds fallback when unavailable.

#### Scenario: initial paint requests 100 turns
- **WHEN** a 10,000-turn session opens
- **THEN** exactly one range request for `turns=100` is issued before the
  first paint and both sentinels are mounted

#### Scenario: head sentinel in viewport
- **WHEN** the head sentinel enters the viewport and `hasOlder` is true
- **THEN** the next older 100-turn page loads and prepends

#### Scenario: leaving stops, re-entering triggers
- **WHEN** the sentinel leaves the viewport
- **THEN** loading stops; when scrolling brings it back the next page loads
  again

#### Scenario: short session
- **WHEN** the session has fewer than 100 turns
- **THEN** no sentinel loads are triggered and the list shows all turns

### Requirement: Scroll position stays stable on prepend

Prepending older turns MUST keep the reader's visible rows in place (anchor
preservation), using NSH's list anchoring plus a measured scroll-position
restore when required.

#### Scenario: prepend while scrolled up
- **WHEN** the reader is scrolled up and an older page prepends
- **THEN** the previously visible row stays at the same offset in the viewport

### Requirement: Bounded host indexes

The web adapter's attachment and MCP tool-result indexes MUST release entries
for turns evicted from the window, so retained memory scales with the window
and not with total session length.

#### Scenario: long session memory
- **WHEN** a long session is paged through with a 100-turn window
- **THEN** index entry counts stay bounded by the window size
