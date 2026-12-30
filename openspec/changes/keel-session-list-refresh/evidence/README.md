# Evidence: keel-session-list-refresh

Issue #744 — session-list refresh and data-binding audit.

## Root causes (source at `origin/main` `ba7283af6`)

- `web/src/data/core.ts` `tapped()` replays snapshot control kinds (`decision`,
  `session.frozen`, `session.unfrozen`) through `onEvent` with no origin
  discriminator; `store.onLiveEvent` ends in `scheduleRefresh()` (600ms) →
  `refreshSessions()` → `GET /v1/sessions?limit=200`. Opening any session whose
  window holds a decision/freeze event triggered a list read.
- `web/src/data/store.ts` `mergeSessions`: `{ ...row, ...clean(update) }` for
  every row and unconditional `this.sessions.set([...added, ...next])`. Every
  refresh replaced every row object and the array.
- `web/src/data/http.ts` `sessionOf` emits `lastMessage: undefined` (server
  listing has no `lastMessage`/`pendingDecision`); the spread wiped the
  tail-enriched `lastMessage`, so every refresh blanked previews until the
  12 tail reads landed.
- `store.patchSession`: `sessions.update((rows) => rows.map(...))` on every
  engine notify (each partial token/hydration step), even with an unchanged
  `pendingDecision`.
- `store.enrich`: completeness guard never holds (server rows lack
  `lastMessage`/`pendingDecision`), so every refresh re-read up to 12 tails and
  patched each (more full-array writes).
- `syncActiveFreezeFromList` / `applySessionFreeze` built a fresh
  `freezeOfSummary` object and wrote `sessionFreeze` each refresh (strict-equal
  signal write notifies).

## Red → green (baseline = `git checkout` of the two edited files, same tests)

- Baseline probe (identical listing folded twice): `sameArray=false`,
  `a1Kept=false`, `b1Kept=false` — every row object replaced on each refresh.
  Head: `mergeSessionRows` returns the same array/row refs (`store.merge.test.ts`).
- Baseline probe (open a session whose snapshot carries an open decision):
  `listReads` +1 in 800ms. Head: `listReads` +0 and `refreshSchedules` +0;
  a live `assistant.message` still schedules the refresh (`store.merge.test.ts`).
- TUI harness (`session-list-refresh.tui.test.tsx`): clicking a row → 0 list
  reads, 0 `sessions` writes, both row refs kept, no
  `work-navigation-loading`; baseline rebuilt both rows.
- Background refresh of the identical listing: 1 list read, 0 `sessions`
  writes, 0 new tail reads, both row refs kept.
- Live message on the open session: row patched (its `lastSeq`/`runStatus`
  moved → new object), other row ref kept, no skeleton.

## Commands run on head

- `cd web && nsh check` — no type errors.
- `nsh test --target tui src/data/store.merge.test.ts src/screens/session-list-refresh.tui.test.tsx` — 14/14.
- `nsh test --target tui src/data/store.queue.test.ts src/data/store.freeze.test.ts src/data/store.auth.test.ts src/data/store.cards.test.ts src/data/identity-stream.test.ts src/data/store.decisions-live.test.ts src/data/store.local-admin.test.ts src/data/window.test.ts src/data/fixture-window.test.ts` — PASS.
- `nsh test --target tui src/screens/work-navigation.test.tsx` — 18/18.
- `nsh test --target tui src/screens/session-list-is-mine.test.ts src/screens/reduced-motion.test.ts src/data/work-navigation.test.ts src/weights/workspace-nav/machines.test.ts src/weights/workspace-nav/weights.tui.test.tsx` — 54/54.
- `nsh test --target tui App.tui.test.tsx --filter "waiting session row opens" --filter "命令面板"` — 3/3.
