# Proposal: keel-session-list-refresh

## Why

Issue #744 (Owner 2026-12-29): clicking/focusing a session in the left list
re-renders/reloads the whole session list. Root-cause survey on main
`ba7283af6` found several independent causes in the client data-binding /
refresh path (measured before/after in `evidence/README.md`):

1. **A snapshot replay schedules a full list refresh on open.**
   `openSession` attaches the core engine; `web/src/data/core.ts`'s `tapped`
   forwards every historical control event (`decision`, `session.frozen`,
   `session.unfrozen`) from the snapshot page to the store's `onLiveEvent`,
   and `onLiveEvent` calls `scheduleRefresh()` for every non-partial event →
   600ms later `refreshSessions()` reads `GET /v1/sessions?limit=200`. Opening
   any session whose window holds a decision or freeze event therefore starts
   a list reload.
2. **`mergeSessions` recreates every row and every array on every refresh.**
   `web/src/data/store.ts` `mergeSessions` maps `current` to
   `{ ...row, ...clean(update) }` for all rows and unconditionally calls
   `this.sessions.set([...added, ...next])`. Even when the server answer is
   identical, every row object is new, so `Each`'s per-row item signal writes
   and every row's bindings re-run. The array write also re-runs every effect
   that reads `store.sessions()` (`sessionOrder`, icon prefetch, chrome).
3. **`mergeSessions` wipes client-enriched fields.** `http.ts`'s `sessionOf`
   always emits `lastMessage: undefined` (and `bot: undefined`, `title`, …);
   spreading the incoming row over the existing row overwrites the `lastMessage`
   that `enrich()` had filled from the tail, so every refresh blanks every
   preview until the follow-up tail reads land — a visible list reload/flicker.
4. **`patchSession` rewrites even when the patch is a no-op.**
   `engine.subscribe` calls `patchSession(sessionId, { pendingDecision:
   waitingIn(view) })` on every engine notification (including every partial
   token and every hydration step) and `patchSession` maps all rows and sets a
   new array every time, even when the row already holds that value.
5. **`enrich()` re-reads the same tails on every refresh.** The server list
   row carries no `lastMessage` / `pendingDecision`, so the completeness check
   never holds and every refresh issues up to 12 `tail()` reads, each followed
   by a `patchSession` full-array map.
6. **Whole-list wiring reads the row list unconditionally.** `WorkNavigation`
   rebuilds `filterRows(sessionsRows()...)` on each render; `sessionOrder`
   re-runs on every `sessions` write; `sessionsLoading` must stay false for a
   background refresh (it does today, verified).

The server-side sync surface audit (identity SSE still keyed on the coarse
`PRAGMA data_version` probe waking for any tenant-file commit; `all` expands to
every projection including `sessions`) belongs to the liustack feature adoption
tracked in #749. This change lists that audit and defers those items there so
the two lanes do not conflict.

## What changes

- **Store structural sharing (`web/src/data/store.ts`, test seams)**:
  - A pure `mergeSessionRows(current, incoming)` helper returns the existing
    array when nothing changed and reuses every unchanged row object; only
    rows whose content changed get a new object. Enriched client-only fields
    (`lastMessage`, `pendingDecision`) survive a server row that omits them;
    client-only `queue` is still dropped when the server row is not queued.
  - `patchSession` skips the write when every patched field already equals the
    row; otherwise replaces only the patched row (new array, other refs kept).
  - `enrich()` remembers the (sessionId, lastSeq) it already enriched so an
    unchanged refresh does not re-read the same tail.
- **Snapshot control replay must not schedule a list refresh
  (`web/src/data/core.ts`, `web/src/data/store.ts`)**: `CoreEngine.attach`
  passes a source/origin (`snapshot` vs `live`) to its `onEvent` tap; the store
  applies control facts locally (`applySessionFreeze`, `pendingDecision`
  patch) but skips `scheduleRefresh()` for snapshot-replayed events. Live
  stream frames keep the existing refresh.
- **Screen (`web/src/screens/work-navigation.tsx`)**: keep the `sessionOrder`
  effect and list rows identity-stable (verify with a TUI test that a session
  click keeps row refs, writes no `sessions` tick, issues no `/v1/sessions`
  read and shows no skeleton). No behavioral UI change.
- **Tests**: unit tests for merge/patch identity and enriched-field survival;
  a TUI harness test proving clicking a session does not refetch the list,
  does not bump the sessions tick and keeps row object identity; plus a
  negative control proving the baseline fails.
- **Measurement**: before/after counts of `/v1/sessions` reads, `sessions`
  signal ticks, tail reads and row-object re-creations on a session switch.

## Non-goals

- No server API/contract change; no PG removal or liustack cdc/queue migration
  (tracked in #749, see `design.md` §liustack audit + deferred list).
- No list sort/ordering/pin semantics change; no change to `Each` keys
  (`sessionId` already used).
- No change to whose `sessionsLoading` face shows (background refresh already
  never sets loading; `detect`/`finishSignIn` unchanged).
- No change to `session-list.tsx`'s design (it already keys rows by
  `sessionId`; its rows inherit the stable objects from the store).
