# NEEDS — keel-ui-conversation

Status: active; none of these are acceptance evidence. Do not mark the change complete, archive it, close #228, or describe the delivery as production-ready until the required gates below are satisfied.

## Baseline evidence (task 1.2)

- Full 1280×900 dark conversation/tools.
- Full 1280×900 detached long-history captures in dark and light themes.
- Full 390×844 light detached long-history capture.
- Full 1280×900 dark model-picker capture.
- An open/answerable approval baseline if the unchanged fixture permits it; the available expired approval is not a substitute.
- Verify the mobile status-pane surface exists; capture it if reachable, otherwise record the verified exemption.

## Verification blocked or incomplete

- `nsh test --target web src/screens/conversation.web.test.tsx` is blocked before assertions by the installed upstream `nsh-testing v0.9.0` compile error at `screen.rs:2789` (`Screen::chain` on `&screen::Screen`). Fix or obtain an approved upstream test-runtime path before claiming browser coverage; do not treat the failed build as a test pass.
- The new 1,000-message TUI case now covers gesture movement, keyboard paging, session-switch restoration, detached live output, and return-to-latest. The browser counterparts and real-device visual behavior remain unverified.
- Approval answer writes and queue/guide/stop interactions have fixture-backed TUI coverage; embed read-only ownership is covered by the existing ChatView shard. Cancellation transitions, real-service behavior, and the five required UI states still need explicit end-to-end confirmation.
- Model-picker and status-pane interactions have TUI coverage only. Browser layout, unavailable-registry/permission/error states, responsive navigation, and ≥44px touch targets are not yet evidenced.

## Delivery evidence and review

- Capture actual after screenshots for the required five states and interactions at 1280×900 and 390×844 in dark/light; verify each is full-size, nonblank, state-specific, and paired to the same fixture data as baseline.
- Generate the HTML report with the repository E2E script. Include each action, expected result, assertion/log summary, before/after pairs, and changed-file coverage; enumerate all no-visual-surface exemptions and prove `UNCOVERED=0`.
- Complete responsive geometry and ≥44px hit-target checks, plus the required device/TUI review matrix.
- Obtain independent A/B/C reviews with recorded verdicts and evidence paths. P0/P1 status is not assessed; do not claim they are zero. Record any P2 in this file.
- Local commit remains pending. Do not push, open a PR, deploy, archive the change, or close #228.
