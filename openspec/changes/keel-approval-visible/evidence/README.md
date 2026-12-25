# Approval card while a run is parked — evidence (issue #116)

Date: 2026-12-09. Change: `keel-approval-visible`.

## Baseline

| Build | Commit | Notes |
|---|---|---|
| `v0.12.0` (before) | `9088f4cc` (annotated tag `v0.12.0` object `370b625b` → commit `9088f4cc`) | the Owner's build; its **decision path** is identical to `origin/main` `0ded80e9`. `web/src/data/store.ts` whole-file diff is **not** empty: #114 (`0ded80e9`) added exactly two unrelated fixture hunks (`devFlag`, `denyModelRead`). Reverse-applying those two hunks yields a byte-identical `store.ts` to `v0.12.0` (`diff` → 0 lines). `packages/chat-surface/src`, `internal/harnessext`, `internal/harnessapi` have **zero** diff lines. #115 (`bd49d9dc`) changed the conversation layout (`conversation.tsx`, `messages.tsx`, the kit) with no decision hunks. |
| fix (after) | `task/keel-approval-visible` head | `web/src/data/store.ts` parked-window journal sync + `web/src/data/store.decisions-live.test.ts` |

Both builds are `scripts/package-web.sh` (the release web bundle); the native
macOS/Windows clients package the same `web/` bundle, so this is the shared
render path, not a browser-only screen.

### Reproducing the baseline claim

```bash
# zero-diff dependencies of the decision path
git diff --stat v0.12.0..origin/main -- packages/chat-surface/src internal/harnessext internal/harnessapi

# store.ts: the only difference is #114's two fixture hunks
git diff v0.12.0..origin/main -- web/src/data/store.ts | grep -c '^@@'   # 2
git diff v0.12.0..origin/main -- web/src/data/store.ts > /tmp/114.patch
git show v0.12.0:web/src/data/store.ts > /tmp/old.ts
git show origin/main:web/src/data/store.ts > /tmp/new.ts
mkdir -p /tmp/cmp/web/src/data && cp /tmp/new.ts /tmp/cmp/web/src/data/store.ts
git -C /tmp/cmp apply -R /tmp/114.patch          # reverse the #114 hunks
diff /tmp/old.ts /tmp/cmp/web/src/data/store.ts  # 0 lines ⇒ identical
```

## The exact event sequence

The harness API commits kernel events; a decision is **not** a kernel event kind
(`internal/harnessext/decisions.go`, `docs/CHAT-SURFACE.md` §3), so the SSE
stream never carries one. For a blocking `approve` call the sequence is:

```
seq 1  user.message        { text, requestId, delivery:"queue" }            -> committed
seq 2  assistant.message   { content:[text, toolCall approve], stopReason:"tool_use" } -> committed
       (the run now executes approve; DecisionBroker.Wait blocks the run)
       decision journal    { decisionId, prompt, options, status:"open", seq:1 }  -> NOT on the stream
       ... no run.finished until the human answers or the decision times out ...
```

The client projects the journal with `syncDecisions` (`GET
/v1/sessions/{id}/decisions`). On 0.12.0 it ran only at session open and on
`run.finished`; the blocked run never finishes, so the card never appeared. A
reload re-ran the open-time read and showed it (the “刷新才有” shape).

The evidence harness reproduces exactly this: the session transcript is served
with the committed `user.message` + `assistant.message` (unfinished `approve`
tool call), the journal is **empty at the open-time read** and opens the
question 1.5 s later, and the SSE stream carries no decision.

## Harness

`web/scripts/approval-visible-evidence.mjs` serves one packaged build plus a
stub Harness API on the same origin (`127.0.0.1:13697`, inside the project's
13600–13799 range) and drives Chrome with playwright-core
(`PLAYWRIGHT_CORE=/path/to/playwright-core/index.mjs` when it is not installed
in the repo).

```bash
# after (fix)
node web/scripts/approval-visible-evidence.mjs \
  --dist web/dist/web/keel/Keel --label after

# before (a clean v0.12.0 worktree built with scripts/package-web.sh)
node web/scripts/approval-visible-evidence.mjs \
  --dist <v0.12.0-worktree>/web/dist/web/keel/Keel --label before
```

## Result

| Build | Viewport | Card visible | Journal reads | Served open rows |
|---|---|---|---|---|
| before (0.12.0) | 1280×900 | **no** | 1 | 0 |
| before (0.12.0) | 390×844 | **no** | 1 | 0 |
| after (fix) | 1280×900 | **yes** | 11 | 6 |
| after (fix) | 390×844 | **yes** | 11 | 6 |

“Journal reads” is the number of `GET /v1/sessions/{id}/decisions` requests the
client made during the capture. The before build reads once (the open-time
projection) and never again; the fixed build keeps reading while the turn is
parked and draws the card (the header and the session row switch from 运行中 to
等待确认).

The after capture was taken **before** the P2 single-flight fix (PR #120
review). Its raw request log shows the duplicate chain the review caught:
`/decisions` reads in pairs ~5–60 ms apart every second (22 reads across the
two viewports, e.g. `15.696/15.702`, `16.707/16.712`). The fix (`decisionPoll-
InFlight` + `decisionPollGeneration`) is pinned by two cases in
`store.decisions-live.test.ts`: one read per second (adjacent reads ≥400 ms
apart) and no chain across stop/reopen. A fresh browser capture could not be
produced under the local nsh 0.9.0: `nsh check` fails on the unrelated
`composer.tsx:826 listMarker` type drift (the repo still pins 0.8.1), so the
packaged bundle could not be rebuilt here.

Raw per-run JSON (requests, page text, page errors, screenshots):
`evidence-before.json`, `evidence-after.json`. No page errors in either run.

## Screenshots

- `screens/before-desktop-1280.png` — 0.12.0: `approve` row “工作中 29 秒”,
  header 运行中, **no card**
- `screens/before-mobile-390.png` — the same at 390
- `screens/after-desktop-1280.png` — fix: the card “需要你的确认 / 发布 Keel
  0.12.0 到生产环境？/ Yes / No”, header and row 等待确认
- `screens/after-mobile-390.png` — the same at 390

## Regression gate

`web/src/data/store.decisions-live.test.ts` drives the real store and the real
`KeelHttp` over a stub `fetch` serving the same wire shapes (transcript list +
SSE + journal). Four cases: the card appears without a reload; an answer from
another client moves the open card to answered; a long session anchors the card
at the ledger tail (the journal `seq` is per-decision, so using it would sort
the card to the top, off-screen); the journal poll stops after `run.finished`.

- On `v0.12.0` (same file copied into a clean `v0.12.0` worktree):
  `3 tests: 0 passed, 3 failed` — all at “the card appears” (4 s timeout).
- On the fix: `3 tests: 3 passed, 0 failed`.
- The fourth case (ledger-tail anchor) was added with the anchor fix and
  `cd web && nsh check` passes. Its run was blocked in this session: the shared
  `nsh` TUI host build was saturated by concurrent agent builds (load average
  >450), so the four-case run did not complete here. The three cases above are
  the ones the issue needs (they fail on 0.12.0 and pass on the fix).

## Review follow-up (PR #120, P2)

Two defects the first review found, both fixed in the second commit:

1. **Duplicate polling chain.** The tick nulled its timer before awaiting the
   journal read; `applyDecision` notifies the engine, the store re-entered
   `syncDecisionPoll`, and a second 0 ms chain started — the raw request log
   shows paired `/decisions` reads ~5–60 ms apart every second. The fix adds
   `decisionPollInFlight` (one chain per session) and `decisionPollGeneration`
   (a tick from a previous opening cannot reschedule across stop/reopen). The
   cadence stays 1 s, the session token guard is unchanged.
2. **`timed_out` read as open.** The backend's durable status word is
   `timed_out` (`internal/harnessext/decisions.go:34`), while `web/src/data/
   http.ts` mapped only `timeout`, so a timed-out journal row stayed open and
   the card never left 等待确认. Both spellings now normalize to the terminal
   `timeout` state.
3. **Silent journal-discovered approvals.** The synthetic row path now calls
   the same `announceDecision` handler the live event uses (badge, notification
   and approval cue, once per decision id), instead of restoring the card
   silently.

Covered by `store.decisions-live.test.ts`: one read per second (adjacent reads
≥400 ms apart), no chain across stop/reopen, `status=timed_out` → terminal
card, and one announcement per decision id.

### Measured results (local nsh 0.9.0, repo still pins 0.8.1)

`cd web && nsh test --target tui src/data/store.decisions-live.test.ts`:

- On the fixed head (`cf9dcde4`): **8 tests: 8 passed, 0 failed (14.9 s)**.
- Negative control (the same test file against the pre-P2 code `6aeeb13b`,
  i.e. the first fix without the two review commits): **8 tests: 4 passed,
  4 failed** —
  - 停驻窗口每秒只读一次: `expected 6 to be less than or equal to 4`
  - `timed_out` 终态: `condition did not settle in time` (the row never left open)
  - 通知同源: `not a function` (the seam the earlier head did not have)
  - 停止后重开: `expected 18 to be less than or equal to 4`

The four baseline cases (card appears, other-client answer, ledger-tail anchor,
no poll after `run.finished`) pass on both, which is the expected split: they
pin the original #116 fix, the four new ones pin the review findings.

`nsh check` under nsh 0.9.0 reports one **unrelated** error —
`src/screens/composer.tsx(826,15): 'listMarker' does not exist in type
'RichEditorStyles'` — a 0.9.0 type drift being fixed in the nsh-0.9 upgrade
branch, not in this change (`composer.tsx` is untouched by this PR).

## Windows / native path

The macOS and Windows native clients are the same NSH app built from `web/`
(`scripts/package-native.sh`, `scripts/package-native-windows.sh` →
`nsh package --target windows` → `cmd/keel/assets/client.zip`), and
`web/App.tsx` renders the same conversation/`ApprovalCard` as the browser. There
is no second native approval dialog, so the missing card is not web-only: a
Windows client on 0.12.0 had the same parked state and the same missing card.
The fix is in the shared store, so both native clients get it.

Not run on this host: the Windows runner itself (no Windows host). Residual
risk is limited to the NSH Windows WebView's rendering of the same TSX; the
390/1280 layout is covered by the browser capture above, and the card is drawn
by the same `ApprovalCard` component.
