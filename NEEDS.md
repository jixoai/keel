# Remaining acceptance needs — Keel UI overhaul Phase 1

State: source changes are local to `task/keel-ui-overhaul`. The worktree preview uses `?fixture=1`; this is layout/interaction evidence, not proof of production service behavior. This file remains open until independent review and external acceptance are complete.

## Before PR evidence is finalized

- [x] After source commit `39f411545c65502831dbbb50a0dce3c9bbb46c55`, the maintainer recaptured all eight `after-{welcome,chat}-{1280,390}-{dark,light}.png` frames with the exact 2× CDP pipeline. 1280 frames are 2560×1800; 390 frames are 780×1688; all eight SHA-256 values differ. Original `before/` frames were left unchanged; the later C-axis correction below replaces only the 390 welcome pair.
- [x] Generated the step-by-step HTML report from that frozen source commit: `.agents/reports/keel/keel-ui-overhaul/report.html` (ignored local artifact), 8 steps, 29/29 local evidence checks, 16 timeline screenshots, 42 changed-file rows, `UNCOVERED=0`. The interaction frames are local-fixture 1× evidence; they supplement but do not replace the final 2× comparison frames. This report does not assert independent or production acceptance.
- [ ] Publish the report through the approved public reporting path only after the maintainer is authorized to open the PR; no public host, PR, push, deployment, or production change was performed here.

## Review corrections (2026-12-12)

- C-axis P1 (the 390 welcome pair showed the session list): replaced the four 390 welcome frames (`baseline-welcome-390-{dark,light}.png`, `after-welcome-390-{dark,light}.png`) and their `evidence/report/` copies with true empty-conversation states, captured after opening `session-row-demo-empty` at 390×844. They remain 2× (780×1688) and the report references the same filenames.
- C-axis P2 (search below the 44px floor): the 390 search's editable box measured 356×42 inside a 374×44 shell. `session-list.tsx` now requests 46px so the field itself is 44px; the rebuilt bundle measured 356×44 inside 374×46, and the step-1 1× screenshot was recaptured.
- C-axis P2 (mislabeled Settings step): `step-settings-models-390-dark-english.png` showed the light scheme; it is now `step-settings-models-390-english.png` with no theme claim. The clipped English Settings labels remain an open follow-up.
- C-axis re-review is pending; B-axis remains pending. Five-state completeness, 375/768/1440, native rendering and real-service proof remain open.

## Observed follow-up outside Phase 1

- [ ] At 390px in English Settings, the secondary navigation truncates several labels (including Appearance, Model access, Checkpoints, Capabilities and Shortcuts). Triage this in the Settings follow-up slice; it was observed but intentionally not folded into the workspace-first scope.

## Independent review gates

- [ ] A — independent security review of capability gates, authentication boundaries, fixture isolation and secret handling.
- [ ] B — independent function/linkage review of navigation, session ownership, real-service SSE/update behavior, approvals, failure recovery and draft persistence.
- [ ] C — independent visual/device review of 375/390/768/1440 layouts, dark/light, five states, touch bounds and overflow.
- [ ] Resolve all P0/P1 findings and record remaining P2 items before calling Phase 1 accepted. Do not archive this OpenSpec change before that point.

## Real environment and host verification

- [ ] Run the critical journey against an authorized real service/tenant; verify actual session creation (including explicit Bot choice when multiple Bots are available), SSE updates, send/approval/failure behavior and permissions. Fixture transport cannot establish these claims.
- [ ] Verify packaged native app icons, derived favicon/ICNS/ICO and tray artwork on supported host/device builds. `nsh package --target web` verifies only the web bundle; it does not prove native packaging or device rendering.
- [ ] Complete real native/touch hardware checks and the CI/release acceptance path. TUI tests and browser emulation are not native-device evidence.
- [ ] Revisit the known NSH 0.9.0 web-test runner failure (`nsh-testing` wasm `Screen::chain` cfg error) when upstream/toolchain support is available; do not attribute that known host compile issue to this UI change or claim the Web test shard passed.

## Local evidence boundary

- TUI checks and the packaged fixture preview prove only the exercised local paths. They do not substitute for the independent A/B/C reviews, CI, real service, native-device, PR, deployment or post-deployment verification above.
