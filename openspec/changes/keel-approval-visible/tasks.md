# Tasks: keel-approval-visible

## 1. Root cause and projection

- [x] 1.1 Reproduce with a real approval-requiring tool call: a committed
      transcript whose newest turn carries an unfinished `approve` tool call
      (the run blocks on `DecisionBroker.Wait`) and a journal that opens the
      question afterwards. Record the event sequence: kernel
      `user.message` → `assistant.message` (toolCall `approve`, `stopReason:
      tool_use`) → (no `run.finished` while parked); journal row `status=open`.
- [x] 1.2 Confirm the real transport never streams decisions: the kernel kind
      registry has no `decision` kind and the SSE loop writes only committed
      kernel events; the client’s live `decision` handler is fed by the fixture
      only. `syncDecisions` ran only at open and on `run.finished`.
- [x] 1.3 Add the parked-window journal sync: while `busy` and (an unfinished
      tool call exists OR an open decision exists), read the journal
      immediately and then at most once a second; apply only rows whose
      `status`/`seq` moved; stop on settle/close/no journal read. Token-guard
      by the open session and reset the applied-row map per opening.
- [x] 1.4 Anchor the synthesized row at the conversation ledger tail: the
      journal `seq` is per-decision, not a session sequence, so a mid-session
      question would otherwise sort before the whole transcript (off-screen).

## 2. Regression gate

- [x] 2.1 New `web/src/data/store.decisions-live.test.ts`: real store + real
      `KeelHttp` + stub `fetch` serving the live shapes. Case A: the card
      appears without a reload and the surface reads `waiting`. Case B: an
      answer from another client moves the open card to `answered`. Case C: the
      journal poll stops after `run.finished` (no residual reads).
- [x] 2.2 Confirm the gate fails on `v0.12.0`/old behavior (journal read once,
      no card) and passes on the fix.

## 3. Verification and hand-off

- [x] 3.1 `cd web && nsh check`; the data layer, the commands/embed chat
      suites and the new regression test. (The full TUI run also shows four
      unrelated failures that fail on `v0.12.0` too: identity-access/shares
      wording, the open-intelligent catalog count and the plugin-slots timing.)
- [x] 3.2 Browser evidence: the approval card at 390 and 1280 on the fixed
      build, plus the 0.12.0 before state (no card) from the same harness.
- [x] 3.3 Native/Windows note: the NSH Windows app packages the same
      `web/` bundle; state the shared path and the residual risk (not run on
      this host).
- [x] 3.4 `openspec validate keel-approval-visible --strict`.
- [ ] 3.5 Commit with 🤖, push `task/keel-approval-visible`, open a PR
      referencing issue #116 (do not merge).
