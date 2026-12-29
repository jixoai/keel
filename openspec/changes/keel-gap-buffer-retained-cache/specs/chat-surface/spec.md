# chat-surface Specification

## Purpose

The headless conversation projection core (`@keel/chat-surface`): wire events
in, `ConversationView` out. This delta fixes the windowed engine's retained
event cache so gap-buffer flushed events survive a following older-page
prepend.

## ADDED Requirements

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
