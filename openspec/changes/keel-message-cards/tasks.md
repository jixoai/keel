# Tasks: keel-message-cards

## 1. Server truth (backend)

- [x] 1.1 `packages/chat-surface/src/types.ts`: `QueueItemView` += `attachments?`, `editing?`, `createdAt?`;
      add `PendingInputsView` and the `input.edit` / `input.withdraw` wire events.
- [x] 1.2 `internal/store`: read unconsumed inputs by session (ledger query), and idempotent
      `EditPendingInput` / `WithdrawPendingInput` keyed by `requestId`; `409 input_consumed` once consumed.
      No new table.
- [x] 1.3 `internal/httpapi`: `GET /v1/sessions/{id}` returns `pendingInputs[]`;
      `PATCH /v1/sessions/{id}/inputs/{requestId}` and `DELETE ...` with stable error codes
      (`input_consumed`, `input_not_found`); audit both.
- [x] 1.4 `internal/kernel`: validate `input.edit`/`input.withdraw` events; freezing derived in seq order;
      refuse consuming a frozen input (`input_frozen`).
- [x] 1.5 Tests: idempotent PATCH, consumed → 409, withdraw removes from projection, frozen refuses consumption,
      edit keeps attachments/delivery, restart/replay reproduces the same pending set.

## 2. Client contract (frontend data layer, no visuals)

- [x] 2.1 `web/src/data/contract.ts` + `store.ts`: read `pendingInputs[]` as the single queue source;
      remove client-side queue guessing; expose edit/withdraw actions and the frozen set.
- [x] 2.2 `composer.tsx` queue projection consumes the server list (no local queue state); send still
      creates a message; stop moves out of the card area (ownership, not styling).
- [x] 2.3 Tests: frozen cards refuse send; editing another card does not drop text; withdraw propagates to
      TUI and web from one projection; no duplicate card on reopen.
- [x] 2.4 Hydrate/reconcile (#656): the server's `pendingInputs[]` is *unconsumed*, so the input of the
      running turn is still listed; `hydratePending` must exclude every requestId a turn already owns
      (or one already consumed) while still hydrating genuinely queued inputs in order with the frozen
      derivation intact. Tests: `packages/chat-surface/test/hydrate-pending.test.ts` (six cases) and the
      `composer-queue-preview.tui.test.tsx` view-level case; before/after evidence in
      `openspec/changes/keel-ui-conversation/evidence/issue-656/`.

## 3. UI expression (vision-owned, blocked on 1+2)

- [ ] 3.1 Card stack visuals, in-card editing, frozen styling, send/queue/guide fusion, stop placement —
      per `design/DESIGN-LANGUAGE-V2.md`; before/after evidence and five states.
- [ ] 3.2 390/1280, dark/light, 44px; no layout shift when a card freezes.

## 4. Gates

- [x] 4.1 `go build ./...`, focused `go test` for store/httpapi/kernel; `nsh check`;
      conversation/composer TUI suites; strict OpenSpec; shards `--check`.
- [ ] 4.2 Independent A/B/C; no archive, no #228 close, no push before review.
