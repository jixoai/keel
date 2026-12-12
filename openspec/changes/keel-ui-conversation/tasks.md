# Tasks — Keel #228 Phase 2 / Working conversation

## 1. Specification and baseline

- [x] 1.1 Confirm proposal/design/spec alignment and run `pnpm exec openspec validate keel-ui-conversation --strict`; exact result: `Change 'keel-ui-conversation' is valid` (worktree HEAD `9044fa5315371f3eb320923041cb20964cb2893b`).
- [ ] 1.2 Capture the unchanged `9044fa53` baseline for representative conversation, approval/tool, model/status and long-history states at 1280×900 and 390×844 in dark/light; record each modified UI file's intended before/after view or explicit visual exemption.

### Baseline evidence status (before product edits)

All captures below are from the unchanged `9044fa53` package/fixture. The scripted web capture `web/src/screens/conversation.evidence.test.tsx` is present, but `nsh test --target web` stops while compiling upstream `nsh-testing 0.9.0` (`error[E0599]: &screen::Screen is not an iterator`, `screen.rs:2789`), before any test assertion or screenshot run. Do not treat the harness attempt as a pass. The unchanged package baseline also passes `cd web && nsh check` (exit 0) and `cd web && nsh test --target tui src/screens/conversation.tui.test.tsx` (3 passed, 0 failed). The existing IAB page's screenshot attempt timed out after 30 seconds and its theme switch locator timed out; no replacement web server was started because no task-worktree port registration is available.

- Full-size screenshots currently available: `1280x900-light-conversation-tools.png`, `1280x900-dark-approval-tool.png`, `1280x900-light-approval-expired.png`, `1280x900-dark-status-pane.png`, `1280x900-light-status-pane.png`, `1280x900-light-model-picker.png`, `390x844-dark-conversation-tools.png`, `390x844-light-conversation-tools.png`, `390x844-dark-approval-expired.png`, `390x844-light-approval-expired.png`, `390x844-dark-model-picker.png`, `390x844-light-model-picker.png`, and `390x844-dark-long-history-detached.png`.
- Incomplete/cropped states: `1280x900-dark-model-picker.png` is 500×650; `1280x900-dark-long-history.png` and `1280x900-light-long-history.png` are 370×790 crops and show the latest/bottom rather than a detached reader; `390x844-light-long-history.png` is full-size but also at latest/bottom. These cannot stand in for full viewport detached-history baselines.
- The approval baseline is explicitly **expired**: the card shows `已超时` and disabled options. It proves the truthful terminal state and tool context, not an open answerable decision. The existing desktop dark approval/tool image is full-size; mobile dark/light expired approval images are full-size.
- The mobile layout has no captured status-pane state yet; whether its status facts have a mobile presentation must be verified before calling it an exemption.
- Required remaining baseline NEEDS before task 1.2 can be checked: full 1280×900 dark conversation/tools; full 1280×900 detached long-history in both themes; full 390×844 light detached long-history; full 1280×900 dark model picker; an open/answerable approval baseline if the unchanged fixture permits it; and mobile status-pane behavior/evidence.

| Intended UI file | Before view/state to pair with after | Current baseline status |
|---|---|---|
| `web/src/screens/conversation.tsx` | 1280×900 and 390×844 conversation/tools; desktop and mobile dark/light; detached long history plus return-to-latest | Conversation/tools exist in both themes on mobile and in light desktop; desktop dark and detached long-history gaps above remain. |
| `web/src/screens/messages.tsx` | Same conversation/tools rows plus approval open/answered/expired/cancelled and TUI transcript | Conversation/tools and expired approval exist; open/answerable, answered, cancelled and TUI-specific visual baselines remain. |
| `web/src/screens/composer.tsx` | Conversation/approval with queue, guide, send/stop and compact composer states at both viewports/themes | Composer is present in full-size conversation/approval frames; queue/guide/stop interaction-state baselines are not yet captured. |
| `web/src/screens/model-picker.tsx` | Model picker at 1280×900 and 390×844, dark/light; session choice vs tenant default | Mobile and light desktop are full-size; desktop dark is a 500×650 crop. |
| `web/src/screens/session-status-pane.tsx` | Desktop 1280×900 light/dark; mobile equivalent only if the product exposes a status surface at 390×844 | Desktop light/dark are full-size; mobile reachability remains unverified. |
| Test/evidence harnesses and OpenSpec artifacts | No visual surface; list as type-1 test/tool/documentation exemptions in the final coverage table | No exemption is claimed until the final changed-file set is known. |

## 2. Conversation narrative and decision work

- [ ] 2.1 Refine turn, reasoning, tool-group, tool-detail, answer and settled-run hierarchy using existing kit primitives/tokens; extend `tool-families`, conversation and TUI tests for running/success/failure/expanded/collapsed cases, and verify `nsh check` plus the focused TUI suite.
- [ ] 2.2 Refine approval/question lifecycle, recommendation, timeout, keyboard guidance and touch targets without changing answer writes; extend browser/TUI/embed tests for open/answered/expired/cancelled/read-only paths and verify all inputs remain server-authoritative.

## 3. Model choice and session facts

- [ ] 3.1 Improve the session model picker’s discoverability, model comparison and reasoning-level selection using existing Dialog/Radio/ScrollArea kit surfaces; extend its harness tests for session/default separation, unavailable registry, cross-surface confirmation and reset, then verify the focused suite.
- [ ] 3.2 Refine the status pane’s hierarchy and loading/empty/error/permission/success recovery while retaining only attributable facts; extend status-pane tests for session switching and missing data, and verify the focused suite.

## 4. Keyboard, long history and TUI transcript

- [ ] 4.1 Add discoverable keyboard navigation for the transcript and return-to-latest path without binding over composer editing; extend tests for focus visibility, detached live updates, text selection and per-session reading-position restore, then verify the web and TUI conversation suites.
- [ ] 4.2 Validate long history with the 1,000-message fixture on web and TUI; add reproducible process assertions for user-driven scroll movement, detached streaming, explicit return-to-latest and session switching, and verify each assertion can fail under a targeted broken-behavior probe.
- [ ] 4.3 Ensure the shared transcript presents readable action/state labels on TUI and remains the same embed renderer; extend `conversation.tui.test.tsx` and `chat-view.tui.test.tsx`, then verify the focused TUI shards and frozen embed props/events matrix.

### Progress checkpoint (2026-12-13; tasks remain open)

- Implemented the first keyboard and tool-hierarchy slice: transcript region is focusable/labeled with a TUI hint; Home/End/PageUp/PageDown dispatch through the existing `ListRef`; tool activity now defaults collapsed, and the nested disclosure's default toggle is corrected. TUI coverage exercises collapsed summaries, expanded success/failure details, approval answer writes and deadline expiry, queue/guide/stop flows, model/default separation and reset, status-pane session switching, 1,000-message gesture/paging, ±1 position restoration, detached streaming and return-to-latest, and composer-key ownership.
- `cd web && nsh check` — exit 0.
- `cd web && nsh test --target tui src/screens/conversation.tui.test.tsx` — exit 0, 9 passed, 0 failed (42.7s; longest case 24.9s).
- `cd web && nsh test --target tui src/screens/tool-families.test.ts` — exit 0, 8 passed, 0 failed (41ms).
- `cd web && nsh test --target tui src/embed/chat-view.tui.test.tsx` — exit 0, 12 passed, 0 failed (11.5s), including approval ownership, read-only locking, composer switches and host events.
- `pnpm exec openspec validate keel-ui-conversation --strict` — `Change 'keel-ui-conversation' is valid`.
- `cd web && nsh test --target web src/screens/conversation.web.test.tsx` — exit 1 before assertions: upstream `nsh-testing v0.9.0` fails to compile at `screen.rs:2789` (`&screen::Screen is not an iterator`, `Screen::chain`). The new browser keyboard case is therefore still unverified; no browser assertions or screenshots ran.
- These results do not close tasks 2.1, 4.1, 4.2 or 4.3: full behavior/lifecycle, web execution, detached-live/session-switch probes, embed matrix, screenshots and delivery gates remain NEEDS.

## 5. Integrated visual and behavior evidence

- [ ] 5.1 Capture actual after screenshots for the required five states and interactions at 1280×900/390×844 in dark/light; verify screenshots are nonblank, state-specific and pair with the same fixture data as baseline.
- [ ] 5.2 Generate the HTML report with the repository E2E script; include each step's action/expected/assertion/log summary, before/after pairs and a per-file coverage table; enumerate all no-visual-surface exemptions and verify `UNCOVERED=0`.
- [ ] 5.3 Run strict OpenSpec validation, `cd web && nsh check`, focused `nsh test --target tui` and web tests, applicable kit self-tests, responsive geometry/touch-target checks and report generation; record exact commands, exit codes and remaining NEEDS.

## Review gates

- [ ] **A — Security review** (independent reviewer): confirm no capability, identity, tenant, data exposure or external-link regression; record a verdict and evidence path under `.agents/reports/keel/keel-ui-conversation/gates/`.
- [ ] **B — Function/linkage review** (independent reviewer): exercise model selection → next input fact, decision → server answer → updated projection, live stream → detached reader, failure recovery, embed contract and all five states; require real state change, visible result and readable failure; record a verdict and evidence path.
- [ ] **C — Visual/device review** (independent reviewer): review actual 375×667, 390×844, 768×1024 and 1440×900 light/dark states, text hierarchy, TUI transcript, overflow, scroll containment and ≥44px touch targets; record a verdict and evidence path.
- [ ] **P0/P1 are zero**; any remaining P2 is explicitly recorded in `NEEDS.md` and the review verdicts.

## Workflow follow-up

- Do not archive this change, close #228, push, open a PR or deploy; keep the change open as requested and report the local commit hash and exact evidence/gate status.
