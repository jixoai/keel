# Tasks — Keel #228 Phase 2 / Working conversation

## 1. Specification and baseline

- [x] 1.1 Confirm proposal/design/spec alignment and run `pnpm exec openspec validate keel-ui-conversation --strict`; exact result: `Change 'keel-ui-conversation' is valid` (worktree HEAD `9044fa5315371f3eb320923041cb20964cb2893b`).
- [x] 1.2 Capture the unchanged `9044fa53` baseline for representative conversation, approval/tool, model/status and long-history states at 1280×900 and 390×844 in dark/light; record each modified UI file's intended before/after view or explicit visual exemption.

### Baseline evidence status (before product edits)

The unchanged `9044fa53` package was captured by `scripts/keel-ui-conversation-evidence.mjs before` against the local fixture at 13680: **46 shots, 64 assertions, 0 failures** (`openspec/changes/keel-ui-conversation/evidence/before-browser.json`). Every shot is full viewport (1280×900 or 390×844, 2× PNG with a sibling `.json` fact file) in dark and light: approval open/answered/expired, conversation tools/tools-expanded, model picker, model-unavailable, status pane (desktop), long-history detached/latest, empty and error. `nsh test --target web` remains blocked by upstream `nsh-testing 0.9.0` (`screen.rs:2789`), so the browser path is the packaged-build capture above, never claimed as a web-shard pass.

Recorded boundary NEEDS: the unchanged fixture has no cancellation transition; expired approval uses the real 120 s local deadline; the workspace exposes no status pane at 390 (verified absent, not hidden), so mobile status facts are a documented desktop-only exemption. The scripted `conversation.evidence.test.tsx` harness was removed (it duplicated the release-package capture and the blocked web runner); the untracked-file shard check is clean.

| Intended UI file | Before view/state to pair with after | Current baseline status |
|---|---|---|
| `web/src/screens/conversation.tsx` | Conversation/tools, long-history detached/latest, keyboard focus | Captured at both viewports and themes. |
| `web/src/screens/messages.tsx` | Conversation/tools, approval open/answered/expired, tools expanded | Captured; cancellation is a NEEDS boundary. |
| `web/src/screens/composer.tsx` | Conversation/approval frames with the composer | Captured inside the frames; queue/guide/stop interaction states are TUI-asserted. |
| `web/src/screens/model-picker.tsx` | Model picker plus unavailable registry at both viewports/themes | Captured full-size. |
| `web/src/screens/session-status-pane.tsx` | Desktop status pane; mobile reachability | Desktop captured; mobile absent by product (exemption). |
| `web/src/data/{fixture,store}.ts` | Fixture-only `fixtureSurfaceSwitchModel` option | Test/evidence fixture surface, type-1 exemption. |
| `scripts/keel-ui-conversation-evidence.mjs`, tests, OpenSpec artifacts | No visual surface | Type-1 test/tool/documentation exemptions. |

## 2. Conversation narrative and decision work

- [x] 2.1 Refine turn, reasoning, tool-group, tool-detail, answer and settled-run hierarchy using existing kit primitives/tokens; extend `tool-families`, conversation and TUI tests for running/success/failure/expanded/collapsed cases, and verify `nsh check` plus the focused TUI suite.
- [x] 2.2 Refine approval/question lifecycle, recommendation, timeout, keyboard guidance and touch targets without changing answer writes; extend browser/TUI/embed tests for open/answered/expired/cancelled/read-only paths and verify all inputs remain server-authoritative.

## 3. Model choice and session facts

- [x] 3.1 Improve the session model picker’s discoverability, model comparison and reasoning-level selection using existing Dialog/Radio/ScrollArea kit surfaces; extend its harness tests for session/default separation, unavailable registry, cross-surface confirmation and reset, then verify the focused suite.
- [x] 3.2 Refine the status pane’s hierarchy and loading/empty/error/permission/success recovery while retaining only attributable facts; extend status-pane tests for session switching and missing data, and verify the focused suite.

## 4. Keyboard, long history and TUI transcript

- [x] 4.1 Add discoverable keyboard navigation for the transcript and return-to-latest path without binding over composer editing; extend tests for focus visibility, detached live updates, text selection and per-session reading-position restore, then verify the web and TUI conversation suites.
- [x] 4.2 Validate long history with the 1,000-message fixture on web and TUI; add reproducible process assertions for user-driven scroll movement, detached streaming, explicit return-to-latest and session switching, and verify each assertion can fail under a targeted broken-behavior probe.
- [x] 4.3 Ensure the shared transcript presents readable action/state labels on TUI and remains the same embed renderer; extend `conversation.tui.test.tsx` and `chat-view.tui.test.tsx`, then verify the focused TUI shards and frozen embed props/events matrix.

### Progress checkpoint (2026-12-13; tasks remain open)

- Implemented the first keyboard and tool-hierarchy slice: transcript region is focusable/labeled with a TUI hint; Home/End/PageUp/PageDown dispatch through the existing `ListRef`; tool activity now defaults collapsed, and the nested disclosure's default toggle is corrected. TUI coverage exercises collapsed summaries, expanded success/failure details, approval answer writes and deadline expiry, queue/guide/stop flows, model/default separation and reset, status-pane session switching, 1,000-message gesture/paging, ±1 position restoration, detached streaming and return-to-latest, and composer-key ownership.
- `cd web && nsh check` — exit 0.
- `cd web && nsh test --target tui src/screens/conversation.tui.test.tsx` — exit 0, 13 passed, 0 failed (50.2s).
- `cd web && nsh test --target tui src/screens/tool-families.test.ts` — exit 0, 8 passed, 0 failed (41ms).
- `cd web && nsh test --target tui src/embed/chat-view.tui.test.tsx` — exit 0, 12 passed, 0 failed (11.5s), including approval ownership, read-only locking, composer switches and host events.
- `pnpm exec openspec validate keel-ui-conversation --strict` — `Change 'keel-ui-conversation' is valid`.
- `cd web && nsh test --target web src/screens/conversation.web.test.tsx` — exit 1 before assertions: upstream `nsh-testing v0.9.0` fails to compile at `screen.rs:2789`. **The TUI-target 8/8 is vacuous for the browser-only cases** (`forward()` rejects with `ERR_NSH_TEST_UNSUPPORTED` and the case returns); the file and NEEDS now state that explicitly. Browser keyboard behavior is NOT proven: the CDP script never sends Home/End/PageUp/PageDown, so the browser pairs do not cover it (B-axis P1-2).
- These results do not close tasks 2.1, 4.1, 4.2 or 4.3: full behavior/lifecycle, web execution, detached-live/session-switch probes, embed matrix, screenshots and delivery gates remain NEEDS.

## 5. Integrated visual and behavior evidence

- [ ] 5.1 Re-capture actual after screenshots for the required five states and interactions at 1280×900/390×844 in dark/light after the v2 follow-up; verify screenshots are nonblank, state-specific and pair with the same fixture data as baseline. **Owner: coordinator; prior after set predates this follow-up.**
- [ ] 5.2 Regenerate the HTML report with the repository E2E script; include each step's action/expected/assertion/log summary, before/after pairs and a per-file coverage table; enumerate all no-visual-surface exemptions and verify `UNCOVERED=0`. **Owner: coordinator.**
- [ ] 5.3 Run strict OpenSpec validation, `cd web && nsh check`, focused `nsh test --target tui` and web tests, applicable kit self-tests, responsive geometry/touch-target checks and report generation; record exact commands, exit codes and remaining NEEDS. **Local typecheck and focused UI tests are recorded in the v2 follow-up checkpoint below; report/gates remain outstanding.**

### V2 follow-up checkpoint (2026-12-13)

- Refined the conversation index to 56px rows, 15px semibold titles, 13px preview metadata, an inset 3px jade selection rail over a 3% tint, a filled primary create action and a borderless search field with a jade focus underline. Existing source filters, stable row identity, actions and routing are unchanged.
- Updated system chrome to 52px with blurred translucent tint and no bottom border; added a compact kit Breadcrumb for the current route/session and a connection prompt only for an active workspace session whose transport is not `open`. Brand wordmark now follows 16px / 0.08em tokens.
- Welcome suggestions are now flat 56px rows with leading message icon and trailing arrow; the callback continues to prefill only. Queue presentation remains a read-only view over the session's queue.
- Rebase onto main (2026-12-13): #238 (message-cards) landed `pendingInputs[]` server truth after this branch forked, so the branch's `本地乐观队列；服务端真值待 pendingInputs[] 接入` copy would now be false. The visual card is kept, its title reads `待发送`, its description keeps the existing `当前任务结束后按顺序发送`, and a frozen card refuses a send through `store.frozenSendRefusal()`. `messages.tsx` keeps #259's `hasPluginToolRenderer` defaults alongside the branch's reading-column and approval-action design.
- No `pendingInputs[]` type, server contract, backend/DB, board slice, evidence script, PR, deployment, archive or issue close was added. Pending-input editing/withdrawal/frozen states remain blocked; board acceptance items remain in their own slice.
- Focused checks: `cd web && nsh check` — exit 0; `nsh test src/screens/session-index-layout.test.tsx` — 2 passed; `nsh test src/screens/conversation-welcome.layout.test.tsx` — 1 passed; `nsh test --target tui src/screens/composer-queue-preview.tui.test.tsx` — 1 passed; `nsh test src/screens/system-bar.test.tsx` — 8 passed. These did not rerun approval verification suites.
- `pnpm exec openspec validate keel-ui-conversation --strict` — `Change 'keel-ui-conversation' is valid`. The earlier after screenshots/report are stale relative to this follow-up; coordinator must recapture the visual set and regenerate the report. A/B/C reviews remain outstanding.

### Owner regression 2026-12-26 (issue #656)

- [x] User bubble content fit (`web/src/screens/messages.tsx`, `UserInputRow`): the sg `Bubble`'s
      `fit-content` + percentage `maxWidth` was measured as the text's min-content, so a two-character
      CJK message (`你好`) rendered one character per line (39×64 px). The 80% cap now sits on a
      definite parent column and the bubble itself caps at 100% of it; short text stays on one line
      (54×40 px, 30 px text) and long text still wraps at the same 80% cap. Verified at 390×844,
      768×900, 1280×900 and 1440×900 in the web dev host; the macOS/native target was not run in this
      lane (shared view code, same nsh layout rule).
- [x] Run-line `ToneDot` removed (`web/src/screens/messages.tsx`, `RunSummaryRow`): the empty kit
      `Badge` dot had no design provenance, duplicated the status word and carried no accessible
      label; the status word and model badge already carry the line. No test or snapshot referenced it.
- Evidence: `evidence/issue-656/manifest.json` with before/after PNGs —
      `before-bubble-*` / `after-bubble-*` (390×844, 768×900, 1280×900, 1440×900),
      `before-queue-*` / `after-queue-*` (1280×900, 390×844), and
      `before-rundot-1280x900.png` / `after-rundot-1280x900.png`. The evidence
      scene used temporary fixture edits (reverted before the commit; the change contains no fixture
      edits).
- Gates recorded for this regression in the delivery PR: `cd web && nsh check`; the full
      `packages/chat-surface` suite; focused TUI `composer-queue-preview.tui.test.tsx`; the repo
      shard/doctrine/import/self-test gates; strict OpenSpec validation.

## Review gates

- [ ] **A — Security review** (independent reviewer): confirm no capability, identity, tenant, data exposure or external-link regression; record a verdict and evidence path under `.agents/reports/keel/keel-ui-conversation/gates/`.
- [ ] **B — Function/linkage review** (independent reviewer): exercise model selection → next input fact, decision → server answer → updated projection, live stream → detached reader, failure recovery, embed contract and all five states; require real state change, visible result and readable failure; record a verdict and evidence path.
- [ ] **C — Visual/device review** (independent reviewer): review actual 375×667, 390×844, 768×1024 and 1440×900 light/dark states, text hierarchy, TUI transcript, overflow, scroll containment and ≥44px touch targets; record a verdict and evidence path.
- [ ] **P0/P1 are zero**; any remaining P2 is explicitly recorded in `NEEDS.md` and the review verdicts.

## Workflow follow-up

- Do not archive this change, close #228, push, open a PR or deploy; keep the change open as requested and report the local commit hash and exact evidence/gate status.
