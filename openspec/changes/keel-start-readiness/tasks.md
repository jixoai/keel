# Tasks: keel-start-readiness

## 1. Readiness window

- [x] 1.1 Replace the two 20s literals with a shared `readyTimeout` (90s) and
      keep the poll and probe intervals named.
- [x] 1.2 After the primary bound, keep waiting in one bounded
      `readyRetryTimeout` (30s) window and report why; only then print an
      actionable failure with the probe URL and manual command.
- [x] 1.3 Print the first-run expectation once when the waiter starts.

## 2. Tests

- [x] 2.1 `waitForReady` returns true for a scaled slow start that stays 503
      past the old 20s-equivalent point and then answers 200.
- [x] 2.2 `waitForReady` returns false at a short timeout, and the retry helper
      reports the final, actionable failure after both windows.
- [x] 2.3 `go test ./cmd/keel`, `go vet ./cmd/keel`, `openspec validate
      keel-start-readiness --strict`.

## 3. Delivery

- [x] 3.1 Commit with `🤖`, push the branch, open a PR referencing #24, and
      comment on the issue with behavior and test evidence.
- [ ] 3.2 Independent review of the PR with P0/P1 = 0 (kept open by design;
      no Codex).
