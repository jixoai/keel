# Tasks: keel-session-list-refresh

## 1. Store structural sharing

- [x] 1.1 Add pure `mergeSessionRows(current, incoming)` in `web/src/data/store.ts`
      (exported for tests): reuse unchanged row objects, keep client-enriched
      `lastMessage`/`pendingDecision` against a server row that omits them,
      still drop `queue` when the server row is not queued, and return the same
      array when nothing changed. `mergeSessions` writes `sessions` only on a
      new array.
- [x] 1.2 Make `patchSession` a no-op when every patched field already equals
      the row; otherwise replace only the patched row.
- [x] 1.3 Guard `syncActiveFreezeFromList` / `applySessionFreeze` so
      `sessionFreeze` is not written when the derived state is equal.
- [x] 1.4 Memoize `enrich()` by session + lastSeq so an unchanged refresh does
      not re-read the same tail; clear the memo on session teardown / empty list.

## 2. Snapshot replay must not reload the list

- [x] 2.1 `web/src/data/core.ts` tap passes an origin (`snapshot` | `live`) to
      `onEvent`; snapshot control replay calls it with `snapshot`.
- [x] 2.2 `store.openSession`'s attach callback forwards the origin to
      `onLiveEvent(event, origin)`; snapshot origin applies local control facts
      but does not `scheduleRefresh()`. Live origin unchanged.

## 3. Tests (non-vacuous)

- [x] 3.1 Unit: `mergeSessionRows` — identical refresh keeps refs and returns
      the same array; one changed row replaced with others kept; enriched
      `lastMessage` survives a server row without it; new row prepended;
      queued `queue` drop rule still holds.
- [x] 3.2 Unit: `patchSession` no-op writes no `sessions` tick; a changed field
      replaces only that row (other refs kept). Use a `sessions` counter seam.
- [x] 3.3 Unit: `openSession` on a snapshot containing a decision/freeze event
      does not schedule a refresh timer / list read; live event still does.
- [x] 3.4 TUI harness: clicking a session row in `WorkNavigation` keeps row
      object identity, issues zero `/v1/sessions` reads, shows no
      `work-navigation-loading`; a negative control shows the baseline fails.
- [x] 3.5 Unit: `enrich` does not repeat tail reads for an unchanged row.

## 4. Verification and evidence

- [x] 4.1 Measure before/after counts (list reads, `sessions` ticks, tail
      reads, row-object recreation) and record in `evidence/README.md`.
- [x] 4.2 Gates: `cd web && nsh check`; targeted `nsh test --target tui`
      (work-navigation, session-list, store data tests, workspace-nav);
      composition/doctrine/alignment/table-columns/i18n lint, weight registry
      and page coverage checks, `git diff --check`.
- [x] 4.3 `pnpm exec openspec validate keel-session-list-refresh --strict`.

## 5. Deferred to #749 (liustack cdc/queue adoption)

- [ ] 5.1 Migrate identity SSE from the `PRAGMA data_version` probe /
      in-process `IdentityEvents` hub to per-table `cdc.Watch` + `queue.Follow`
      (specific kinds + row keys).
- [ ] 5.2 Delta session invalidation frames (`{kind:"session", sessionId,
      updatedSeq, ...}`) from cdc so the client calls `patchSession` instead of
      `refreshSessions`; keep full re-read as reconnect catch-up.
- [ ] 5.3 Split the `sessions` vs `pins`/`projects` invalidation kinds so
      `workNavigation.refreshForEvent` does not re-read Projects on a session
      list change.
- [ ] 5.4 Fold `internal/jobqueue` and other in-process buses onto liustack
      queue/cdc (owned by #749).
