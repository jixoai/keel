# Tasks: keel-start-readiness

## 1. Readiness window

- [x] 1.1 Replace the two 20s literals with a shared `readyTimeout` (90s) and
      keep the poll and probe intervals named.
- [x] 1.2 After the primary bound, keep waiting in one bounded
      `readyRetryTimeout` (30s) window and report why; only then print an
      actionable failure with the probe URL and manual command.
- [x] 1.3 Announce the wait only when the first probe is not already ready.
- [x] 1.4 Tie the waiter to the start context so it stops when `runServe`
      returns.

## 2. Tests

- [x] 2.1 `waitForReady` returns true for a scaled first run whose address
      refuses connections past the old 20s-equivalent point and then answers
      200, and retries after a per-probe timeout.
- [x] 2.2 The production `launchNativeWhenReady`/`openWhenReady` callers are
      driven with scaled windows and recording effects; the default budget is
      pinned so a 20s revert fails; timeout, cancellation and the actionable
      failure are covered.
- [x] 2.3 `go test ./cmd/keel`, `go vet ./cmd/keel`, `openspec validate
      keel-start-readiness --strict`.

## 3. Delivery

- [x] 3.1 Commit with `🤖`, push the branch, open a PR referencing #24, and
      comment on the issue with behavior and test evidence.
- [x] 3.2 Independent review of the PR with P0/P1 = 0 (kept open by design;
      no Codex).
