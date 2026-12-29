# Proposal: keel-gap-buffer-retained-cache

> Issue: jixoai/keel#695 (P2, pre-existing defect in `packages/chat-surface`).
> Base `4db48e77f`; branch `fix/695-gap-buffer-retained-cache`.

## Why

`ChatSurfaceEngine.applyEvent` only calls `rememberEvents([event])` for the
single event that triggered `projection.apply(event)`. Events the projection
flushes out of its gap buffer during that call (an out-of-order live event
already buffered, applied once the missing seq arrives) reach the projection
through `applyOrdered` → `onApplied`, but never enter the engine's
`retainedEventCache`.

Repro on base `4db48e77f`: a windowed-attached engine at the live tail receives
`assistant.message` seq N+2 first (buffered), then `user.message` seq N+1
(triggers the flush), then `loadOlder()`. `applyOlderPage` rebuilds the
projection from `retainedEvents()`, which lacks the flushed assistant event,
so the tail turn loses its assistant text (`assistantOutput` becomes
`undefined`).

## What changes

- `engine.ts`: during the `projection.apply(event)` call the constructor's
  `onApplied` hook collects every applied event into a per-call scratch array
  when `windowedAttached`; after the call the engine calls
  `rememberEvents(collected)` (trigger + gap-buffer flushes in seq order)
  instead of `rememberEvents([event])`. The scratch array is cleared in
  `finally` and never set during `hydrateWindow` replay (those paths rebuild
  the cache themselves). Flushed events already passed the projection's
  insert-time cut/open-tail guards and stay bounded by `truncateRetainedCache`.
- `window.test.ts`: regression test delivering out-of-order live
  `assistant.message` then `user.message` at the live tail, asserting after
  `loadOlder()` that the tail turn keeps `visibleInputs` and `assistantOutput`
  and that `retainedEventCount()` includes both events. Fails on base with
  `assistantOutput: undefined`, passes with the fix.
- No projection API change; no behavior change to live slides, resync
  (`applyMany`) or in-order applies.

## Non-goals

No change to paging, gap/cut semantics, ordinal assignment, or the full
hydrate API. No archive in this change.

## Refs

Refs #695, #684, #687, #691.
