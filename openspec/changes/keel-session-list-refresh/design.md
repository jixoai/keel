# Design: keel-session-list-refresh

## Root causes (verified on `ba7283af6`, evidence in `evidence/README.md`)

| # | Surface | Evidence | Why it reloads the list |
|---|---|---|---|
| R1 | `web/src/data/core.ts` `tapped()` snapshot tap + `store.onLiveEvent` | Snapshot `list`/`range` replay calls `onEvent` for `SNAPSHOT_CONTROL_KINDS` (`decision`, `session.frozen`, `session.unfrozen`); `onLiveEvent` ends in `scheduleRefresh()` (600ms) → `refreshSessions()` → `GET /v1/sessions?limit=200` | Opening any session whose window contains a decision/freeze event triggers a full list read |
| R2 | `web/src/data/store.ts` `mergeSessions` | `next.push({ ...row, ...clean(update) })` for every row; `this.sessions.set([...added, ...next])` unconditionally | Every refresh replaces every row object and the array, so `Each` rows' item signals change and all row bindings re-run |
| R3 | `web/src/data/store.ts` `mergeSessions` + `http.ts` `sessionOf` | `sessionOf` always emits `lastMessage: undefined` (server list has no `lastMessage`/`pendingDecision`), spread wipes the enriched `lastMessage` | Every refresh blanks every row preview until the per-row `tail()` reads land → visible list flicker |
| R4 | `web/src/data/store.ts` `patchSession` + `openSession` engine subscription | `engine.subscribe` calls `patchSession(sessionId, { pendingDecision: waitingIn(view) })` on every notify (each partial token, hydration step); `patchSession` maps the whole array and calls `sessions.update` unconditionally | Active-session token/hydration activity rewrites the list array every time, even when the value is unchanged |
| R5 | `web/src/data/store.ts` `enrich` | Completeness check `row.title && row.lastMessage && row.pendingDecision !== undefined` never holds because the server row lacks `lastMessage` | Every refresh reads up to 12 `tail()` requests and patches each → more full-array rewrites |
| R6 | `web/src/screens/work-navigation.tsx` `WorkNavigation` | `sessionOrder` effect reads `store.sessions()` and re-runs on R2/R4 writes; `iconFileIds` effect reads `store.sessions()` | Whole-list wiring re-runs on every list write; `LayoutAnimation.configureNext` fires when the order string changes (a real reorder only). Verified the order string uses `sessionId:updatedAt` — an active-row switch does not change it |
| R7 | `web/src/data/identity-stream.ts` `sessions` fact | The server still emits coarse `sessions` on shares/archive/pin/project-link (in-process) and `all` from the `PRAGMA data_version` probe (`tenant_watch.go`); each `sessions`/`all` fact re-reads `GET /v1/sessions` | Cross-process/file-level writes pick the `all` kind (which names no projection) and the client cannot patch locally without knowing the session id. Holding a coarse vocabulary fixed in this change; the delta-fact design is deferred to #749 (liustack cdc/queue adoption) |

Notes on things checked that were **not** causes (keep as-is):

- `openSession` itself does not call `refreshSessions()`. It resets
  conversation/partial/connection/decision state and reads the pending card
  stack once; none of those feed a row's visible fields except the active row
  (which legitimately changes).
- `store.sessionsLoading` is only set `true` in `detect()` and
  `finishSignIn()` (boot/sign-in). Background refreshes never flip it, so
  switching sessions shows no skeleton today; the harness test pins this.
- `Each` in `work-navigation.tsx` already keys rows by `sessionId`, and NSH's
  `Each` keeps a row's element nodes (with `<If>` branches inside) by key; it
  writes only the row's item signal when the item is not `===` the previous
  one. R2/R4 turned every row into a new object, defeating that retention.

## Client fix design

### 1. Pure structural-sharing merge (`web/src/data/store.ts`)

Add a pure helper, exported for tests:

```ts
export function mergeSessionRows(current: SessionSummary[], incoming: SessionSummary[]): SessionSummary[]
```

Semantics:
- `clean(row)` drops the client-only `queue` fact when the server row is not
  `queued` (unchanged rule).
- When `current.length === 0`, return `sortNewestFirst(incoming.map(clean))`.
- Otherwise, for each `current` row: if the incoming row exists, build the
  merged candidate `{ ...row, ...clean(update) }` but keep fields the server
  row omits (`title`, `lastMessage`, `pendingDecision` — the fields the client
  enriches; `sessionOf` emits them as `undefined` for a server listing); a
  server value (defined, including `false`) wins.
- Compare the merged candidate with the current row by deep JSON equality
  (`sameRowContent`: missing and `undefined` are equal; arrays element-wise;
  objects by key set) because the HTTP parser re-creates `bot` and
  `projectChips` on every answer even when their content is identical. If
  equal, reuse the current row object; otherwise use the merged object.
- New rows (unknown ids) are sorted newest first and prepended, as today; a
  current row absent from the listing is dropped (counts as a change).
- If no row was replaced or dropped and no row was added, return the **same
  array reference**; the caller then skips `sessions.set`. Otherwise return a
  new array with unchanged rows as the same references.

`mergeSessions` becomes: `const next = mergeSessionRows(this.sessions(), incoming);
if (next !== this.sessions()) this.commitSessions(next);` then
`syncActiveFreezeFromList()`. `commitSessions` is the single list-write
choke point (`sessions.set(next)` + the `sessionsTick` test counter).

nsh's `signal.set` compares with `JS_IsStrictEqual` (primitives by value,
objects by identity). `syncActiveFreezeFromList` / `applySessionFreeze`
constructed a fresh `freezeOfSummary` object on every refresh, so
`sessionFreeze.set` notified the header/composer every time even when equal.
Fix: `sameFreeze(a, b)` shallow compare and skip the write when equal.

### 2. `patchSession` no-op skip + single-row replace

```ts
private patchSession(sessionId: string, patch: Partial<SessionSummary>) {
  const current = this.sessions();
  const index = current.findIndex((row) => row.sessionId === sessionId);
  if (index < 0) return;
  const row = current[index];
  const keys = Object.keys(patch) as (keyof SessionSummary)[];
  const sameValue = (key: keyof SessionSummary): boolean =>
    key === "pendingDecision"
      ? Boolean(row[key]) === Boolean(patch[key])
      : row[key] === patch[key];
  if (keys.every(sameValue)) return;
  const next = current.slice();
  next[index] = { ...row, ...patch };
  this.commitSessions(next);
}
```

This keeps every other row reference; nsh's `Each` sees the same item for
other keys → no row re-run; only the patched row's item signal changes.
`pendingDecision` is a boolean badge (`=== true` at every reader), so
`undefined` (never enriched) and `false` are the same "not waiting" fact for
that write.

### 3. Snapshot control replay must not schedule a list refresh

`CoreEngine.attach(source, partials, onEvent)` gives the store no way to tell
a snapshot-replayed control event from a live stream frame. Change the tap to
pass an origin discriminator: extend the internal tap callback signature to
`(event, origin: "snapshot" | "live")`. `SNAPSHOT_CONTROL_KINDS` replay passes
`"snapshot"`, `stream.onEvent` passes `"live"`. In `store.openSession`, the
attach callback calls `this.onLiveEvent(event, origin)`: `"snapshot"` applies
the local control facts (freeze/decision/pendingDecision) but does not call
`scheduleRefresh()`. Live frames keep the 600ms refresh. The `UiEngine`
interface is untouched (the `attach` method is on `CoreEngine`, not the frozen
contract); the `addEventListener`-style public contract `onEvent` is the tap's
own parameter.

Alternative considered: drop `scheduleRefresh()` from `onLiveEvent` entirely
and rely on identity stream/refresh triggers — rejected because a live
`run.finished` changes `runStatus`/`updatedAt` and the list row badge needs
reconciliation for events the server pushes to the session stream without a
`sessions` identity frame (e.g. run start/finish from the runner).

### 4. Enrichment memo

Remember per session the last enriched `(lastSeq, title, lastMessage, pendingDecision)`
input; `enrich(rows)` skips a row whose tuple matches the previous enrich (and
its row still has the enriched facts). This removes the 12 tail reads per
background refresh when nothing moved. Reset the memo on account session clear
(`clearSessionState`) and when the list is emptied.

But: freshness — a row whose `lastSeq` moved gets re-read; the completeness
check also still applies. Since `rows` comes from the server list (with
`lastSeq`), `lastSeq` only advances when events committed; a decision opened
without a new seq? Decisions are events (seq increments), so `lastSeq` moves.
The `pendingDecision` badge is also patched from live events on the active
row. For a non-active row where another client opened a decision, the server
`lastSeq` changes → re-read. Good.

### 5. Screen (`work-navigation.tsx`)

- Keep `Each` key = `sessionId`; rows now receive stable objects for unchanged
  rows.
- `sessionOrder` effect: already compares `sessionId:updatedAt` string; no
  change needed (pinned by test that active-row switch does not fire
  `LayoutAnimation`/rerun list). We keep `sessionListAnimation` exported.
- Optional micro-optimization: none needed for correctness; avoid rewriting
  rows arrays (`visiblePinned()`, `filterRows(...)`) because `Each` re-runs its
  `of` accessor on signal changes and diffs by key — with stable row objects
  the item signals don't write for kept rows.

### 6. `syncActiveFreezeFromList` equality guard

`freezeOfSummary` returns new objects; add `sameFreeze(a, b)` shallow compare
and skip `sessionFreeze.set` when equal.

## liustack/sqlite feature audit (scope-relevant; full adoption in #749)

| Surface today | Mechanism on main | Should use | Disposition |
|---|---|---|---|
| Session events SSE wakeup (`internal/store/cdc_watch.go`, `internal/httpapi/hub.go`) | `cdc.Watch("events")` + `queue.Follow` per tenant, dedicated OpenCDC handle, `queue.ErrGap`/`cdc.ErrChangesLost` → coarse wake, startup wake, ref-counted watcher, `cdc.Unwatch` on last cancel; `queue.Follow` retention cleanup via orphan lock (`cdc_orphan.go`) | Already the private engine: `cdc` + `queue.Follow`; could narrow with `cdc.UpdateOf`/`cdc.Columns` so change rows carry `session_id` and `published_at` (already decoded from JSON) | Keep; note #749 may fold identity into the same watcher |
| Identity invalidation SSE (`internal/harnessapi/identity_events.go`, `internal/store/tenant_watch.go`, `identity_bus.go`) | In-process `IdentityEvents` hub + per-tenant `PRAGMA data_version` 200ms probe → `all` frame (coalesced 1/s); handlers publish coarse kinds after writes | `cdc.Watch` per watched identity table (`accounts`, `bots`, `team_bots`, `permission_groups`, `roles`, `profiles`, `sessions`, …) + `queue.Follow` pushing specific kinds with row keys; optionally `cdc.Columns("id")` for delta facts (`sessionId` + `updatedSeq`) so the client can patch the row instead of reloading `GET /v1/sessions` | **Deferred to #749** (its lane deletes PG and migrates the identity bus/probe + jobqueue to cdc/queue). This change only fixes the client to treat `sessions`/`all` refresh as a structural-sharing merge (no visible reload). |
| Client `GET /v1/sessions` invalidation (`web/src/data/identity-stream.ts`) | Coarse `sessions`/`all` kind → full `refreshSessions()` (now merge-no-op when unchanged) | Delta frames `{kind:"session", sessionId, updatedSeq, lastMessageAt, runStatus, pendingDecision}` from a cdc-driven identity stream → `store.patchSession` for one row; keep full re-read as reconnect catch-up | **Deferred to #749** (contract change + server). Client-side prerequisite (`applySessionPatch`) is the same `patchSession` improved here. |
| `workNavigation.refreshForEvent()` on `sessions` fact (`web/src/data/work-navigation.ts`) | Re-reads `listProjects`+details and `listSessionPins` whenever `sessions`/`all` fires, even when only a share/archive/pin changed | Split the fact vocabulary (`sessions` vs `pins`/`projects`) so a session-list change does not re-read Projects; or let `cdc` emit table-specific kinds (`session_pins`, `projects`) | Deferred to #749; listed there. No change here (the work-nav refresh only runs on a `sessions`/`all` fact event, never on a session click). |
| `workNavigation.ensureLoaded()` initial reads | `listProjects` + `getProjectDetail` per project + `listSessionPins` — N+1 detail reads | Server could return list with detail summary; separate lane | Not this issue. |
| Identity/Board/jobqueue other row-watch surfaces (`internal/store/identity_bus.go`, `internal/jobqueue/*`, `board` SSE) | In-process bus / custom persistent queue tables / head-poll | `cdc.Watch` + `queue` (Retain/Dead/Requeue) / `replica` | **Deferred to #749** (its scope). |

## Measurement plan

In `evidence/README.md` and the PR: before/after on a fixture TUI app with
deterministic session rows and a stub `/v1/sessions` counter:
- `/v1/sessions` reads during a session switch (including snapshot control
  replay): before ≥1 after attach; after 0.
- `sessions` signal writes (instrument a test seam counting `sessions.set`
  via a wrapper or compare `store.sessions()` reference before/after and
  count `mergeSessionsForTest` ticks): before every refresh; after 0 on
  unchanged refresh.
- Row object identity: `const row = store.sessions().find(...)`;
  `mergeSessionsForTest(sameRows)` keeps `row` `===` after the fix.
- `tail()` requests per unchanged refresh: before up to 12; after 0.
- `patchSession` no-op: before writes every `engine.subscribe` notify; after
  none when `pendingDecision` unchanged.
