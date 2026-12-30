# Evidence: keel-session-list-refresh

Issue #744 — session-list refresh and data-binding audit (PR #751).

## Root causes (first fix at `ba7283af6`; PR #751 review fixes at `ec15c78ca`)

- `web/src/data/core.ts` `tapped()` replayed snapshot control kinds
  (`decision`, `session.frozen`, `session.unfrozen`) through `onEvent` with no
  origin discriminator; `store.onLiveEvent` ended in `scheduleRefresh()`
  (600ms) → `refreshSessions()` → `GET /v1/sessions?limit=200`. Opening any
  session whose window holds a decision/freeze event triggered a list read.
- `web/src/data/store.ts` `mergeSessions`: `{ ...row, ...clean(update) }` for
  every row and unconditional `this.sessions.set([...added, ...next])`. Every
  refresh replaced every row object and the array.
- `web/src/data/http.ts` `sessionOf` emits `lastMessage: undefined` (server
  listing has no `lastMessage`/`pendingDecision`); the spread wiped the
  tail-enriched `lastMessage`, so every refresh blanked previews until the
  12 tail reads landed.
- `store.patchSession`: `sessions.update((rows) => rows.map(...))` on every
  engine notify (each partial token/hydration step), even with an unchanged
  `pendingDecision`; the pre-hydrate `connecting` view ('no decisions yet')
  flipped the badge false then back, rebuilding the row twice on open.
- `store.enrich`: completeness guard never holds (server rows lack
  `lastMessage`/`pendingDecision`), so every refresh re-read up to 12 tails and
  patched each (more full-array writes).
- `syncActiveFreezeFromList` / `applySessionFreeze` built a fresh
  `freezeOfSummary` object and wrote `sessionFreeze` each refresh (strict-equal
  signal write notifies); applying a snapshot freeze event also flipped
  `frozenAt` (RFC3339Nano vs the listing's microsecond column) and dropped the
  display name the event does not carry.

PR #751 review findings fixed at `ec15c78ca`:

- P1: `range` tagged every page `"snapshot"`, including `loadOlder`/
  `loadNewer` pages (`packages/chat-surface/src/engine.ts:598,636`); an older
  page's stale `session.frozen` re-froze an unfrozen session until reopen.
  Fix: `TapOrigin` gains `"history"` — a `range` call with a cursor is history
  and `onLiveEvent` returns early for it; the cursor-less tail page stays
  `"snapshot"`. Regression test: tail unfrozen + `loadOlder` older stale
  frozen → session stays unfrozen.
- P2-1: `mergeSessionRows` rebuilt `[]` on an empty account refresh. Fix:
  empty current + empty listing returns the same array; store writes nothing.
- P2-2: `enrich` memo (`<sessionId>:<lastSeq>`) was never pruned: a row that
  left the listing and returned with the same `lastSeq` never re-read its
  tail; unbounded. Fix: `pruneEnrichedMemo` on every merge.
- P2-3: opening a frozen session rebuilt its row twice (RFC3339Nano `at` vs
  microsecond listing `frozenAt`, missing display name in the event). Fix:
  `reconcileFreeze` (`sameInstant` millisecond compare, keep listing spelling
  and display name/reason) + `applySessionFreeze` reconciles against the
  listing/projection; the pre-hydrate `connecting` badge patch is skipped.
- P2-4: TUI harness only clicked a session with no control event. Fix: added
  a TUI case opening `s-refresh-work` (snapshot has an open `decision`):
  0 list reads, 0 writes, both row refs kept.
- Keyboard regression exposed by stable rows: a pointer press on a row leaves
  the row's control holding pointer focus; Enter then presses that control
  instead of reaching the approval card (`overFocused: "pointer"` docs). The
  double row rebuild had been dropping focus and hiding this. Fix: the card's
  Enter binding carries `overFocused: "pointer"`; the conversation TUI suite
  (pointer press on the row, then Down/Enter answers the approval) passes
  again.
- Follow-up P2 (reviewer delta on `50bd22ad2`): `reconcileFreeze` inherited
  `frozenByDisplayName`/`freezeReason` across an actor change, so a stale
  listing frozen by Alice (`a1`) lent her name to a newer snapshot freeze by
  `b2` when the open read failed. Fix: inherit name/reason only when the
  incoming actor is absent or equals the existing actor; test: actor-changed
  freeze without open read keeps `b2` + the event reason and clears the stale
  display name (fails without the guard: `expected "Alice" to be undefined`).
- Follow-up P3: enrichment memo now maps each session id to the `lastSeq` it
  covered (one entry per listed session; a moved `lastSeq` replaces it,
  prune drops absent/moved rows). Test: six refreshes with moving `lastSeq`
  give 6 tail reads and memo size 1; same-seq refresh gives no read. `TapOrigin`
  comment names the literal type members.
- P3: baseline wording corrected (below); design liustack audit corrected
  (`cdc_orphan` is cdc `List`/`Unwatch` orphan cleanup, retention cleanup is
  in `queue.Follow`; `internal/jobqueue` is the bash background-job manager,
  a redesign not a swap; `routeCDCMessage` decodes only `tenant_id`/
  `session_id`); #749 deferral keeps the note that Owner's backend sync ask is
  not delivered by this client-side change.

## Red → green

Independent probes (not the new tests: they import `mergeSessionRows`/
`sessionsWritesForTest` which do not exist at base):

- Baseline (files reset to `origin/main` `ba7283af6`) identical-listing probe:
  `sameArray=false`, row refs replaced on refresh. Head: same array/row refs.
- Baseline snapshot-open probe (open a session whose snapshot has an open
  decision, 800ms window): +1 `GET /v1/sessions`. Head: 0 list reads, 0 refresh
  schedules; a live `assistant.message` still schedules +1.
- PR #751 review probes run on `ec15c78ca` (previous head), same test file at
  head:
  - `loadOlder` stale frozen → `frozen=true` (fail); head `false`.
  - `loadOlder` historic open decision → announced `s-older-decision:d-old`;
    head `[]`.
  - empty account empty listing → 1 write; head 0.
  - frozen snapshot open → 6 writes; head 4 (no rebuilt row).
  - row leaves and returns → 1 tail read; head 2.
  - TUI snapshot-control open → 5 writes; head 3, both row refs kept.
- TUI harness (`session-list-refresh.tui.test.tsx`): clicking a row → 0 list
  reads, 0 `sessions` writes, both row refs kept, no
  `work-navigation-loading`.
- Background refresh of the identical listing: 1 list read, 0 `sessions`
  writes, 0 new tail reads, both row refs kept.
- Live message on the open session: only that row replaced; other ref kept.

## Commands run on head (rebased on `origin/main` `30438c88f`)

- `cd web && nsh check` — no type errors.
- `nsh test --target tui src/data/store.merge.test.ts` — 19/19.
- `nsh test --target tui src/screens/session-list-refresh.tui.test.tsx` — 4/4.
- `nsh test --target tui src/data/store.queue.test.ts src/data/store.freeze.test.ts
  src/data/store.auth.test.ts src/data/store.cards.test.ts
  src/data/identity-stream.test.ts src/data/store.decisions-live.test.ts
  src/data/store.local-admin.test.ts src/data/window.test.ts
  src/data/fixture-window.test.ts` — PASS.
- `nsh test --target tui src/screens/work-navigation.test.tsx` — 18/18.
- `nsh test --target tui src/screens/session-list-is-mine.test.ts
  src/screens/reduced-motion.test.ts src/data/work-navigation.test.ts
  src/weights/workspace-nav/machines.test.ts
  src/weights/workspace-nav/weights.tui.test.tsx` — 54/54.
- `nsh test --target tui src/screens/work-icon-tickets.test.tsx
  src/screens/session-freeze.tui.test.tsx src/screens/session-index-layout.test.tsx
  src/screens/share.tui.test.tsx` — 11 pass, 2 headless-only skipped.
- `nsh test --target tui src/screens/conversation.tui.test.tsx` — 19/19
  (includes the approval keyboard case: press row, Down/Enter answers).
- `nsh test --target tui App.tui.test.tsx --filter "waiting session row opens"
  --filter "命令面板"` — 3/3.
