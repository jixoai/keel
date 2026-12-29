# Tasks: keel-gap-buffer-retained-cache

> Issue jixoai/keel#695. Base `4db48e77f`, branch `fix/695-gap-buffer-retained-cache`.

- [x] 1.1 Read issue #695 and verify the repro on base: `engine.applyEvent`
      only calls `rememberEvents([event])` for the trigger event; gap-buffer
      flushes reach the projection via `applyOrdered`/`onApplied` only.
- [x] 1.2 Author `proposal.md`, this `tasks.md`, and the `chat-surface` spec
      delta (`Gap-buffer flushed events enter the retained cache`).
- [x] 2.1 Add the regression test in `packages/chat-surface/test/window.test.ts`
      (out-of-order live `assistant.message` then `user.message`, `loadOlder()`
      keeps the tail turn's assistant text; `retainedEventCount()` includes
      the flushed event); prove it fails on base code.
- [x] 2.2 Implement in `packages/chat-surface/src/engine.ts`: collect
      `onApplied` events per `projection.apply` call while `windowedAttached`
      and call `rememberEvents(collected)` on `"applied"`; never collect during
      `hydrateWindow` replay.
- [x] 2.3 Fix the `applyNewerPage` non-cut (live tail) branch to use the
      engine's windowed per-event `applyMany` path, so a newer page that
      flushes a buffered live event retains the flushed event too; add
      regression test and prove it fails on head `61b7e736a`.
- [x] 3.1 Run `bun test packages/chat-surface` (all pass) and
      `git diff --check`.
- [x] 3.2 Validate the change with `openspec validate --strict`.
- [x] 4.1 Commit, push, open PR against `main`; no archive, no merge.
