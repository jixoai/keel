# Tasks — issue #228 / Phase 1

## 1. Direction and baseline (P0 / slice 1)
- [x] 1.1 Read client architecture, official-kit provenance, active specs and issue #228; freeze Phase 1 scope.
- [x] 1.2 Publish visual language, navigation, component strategy and the full-client slice roadmap in `design/UI-DIRECTION.md`; include #195 Owner semantics and #94/#178/#103 defect/acceptance mapping.
- [x] 1.3 Capture and inspect the actual baseline at 1280/390 before changing production UI code (1280 provided Chrome baseline; 390 true-viewport in-app browser; precise 2× CDP pairs supplemented by maintainer before package overwrite).

## 2. First vertical slice (P0 / slice 1)
- [x] 2.1 Replace semantic theme palettes application-wide (board/settings/plugins/auth/TUI/five states inherit the same source); define restrained surfaces, typography, spacing and interaction hierarchy.
- [x] 2.1a Design 3 product-semantic brand concepts, select 1, ship reproducible SVG/geometry + 16/24/32/512/1024 renders, header, favicon, native app and monochrome tray assets; inspect small/large on light/dark.
- [x] 2.2 Simplify desktop/mobile navigation and shared system chrome while preserving route, host and capability behavior.
- [x] 2.2a Record the fixed 80px rail as a deliberate supersession of the left-navigation resize (`app-shell` delta; `keel-pane-resize` marked historical); keep the session list/extension splitters and update the kit/tests to the 296px session-index default.
- [x] 2.3 Upgrade the session list and workspace header, keeping realtime updates and making session creation discoverable.
- [x] 2.4 Upgrade the welcome, reading column and composer; preserve stream, draft, queue, guide, stop, approval and scroll behavior.
- [ ] 2.5 Verify loading/empty/error/permission/success, 44px touch targets and 1280/390 layouts; verify light/dark.

## 3. Evidence and engineering gates (P0 / slice 1)
- [x] 3.1 Add focused TUI tests for responsive navigation, welcome prefills and state guidance.
- [x] 3.2 Run `cd web && nsh check` and relevant `nsh test --target tui <file>`; retain exact results.
- [x] 3.3 Run every executable `scripts/kit-*.mjs --self-test` and `--web web`; do not run the generated vocabulary as a CLI.
- [x] 3.4 Run `pnpm exec openspec validate keel-ui-overhaul --strict`.
- [x] 3.5 Capture final after and interaction screenshots, inspect/record remaining visual findings, and generate the HTML report with UI-file `UNCOVERED=0`.
- [x] 3.6 Record external gaps in root `NEEDS.md`, create focused local commits with the required attribution; PR #230 is open and remains draft until B/C clear and CI is green.
- [ ] 3.7 Archive this Phase 1 change only after acceptance and independent review; later slices use their own changes.

## Review gates (Phase 1)
- [x] A — Independent security review: capability gates, authentication boundary, fixture isolation, no secrets. **MERGE** (no P0/P1) on `63925bd4`; the later fix range has no security surface.
- [x] B — Independent function/linkage review: navigation → state → UI, no lost drafts, live events, failed actions readable. **MERGE** on `60f97715` after the width-test, fixed-rail contract and TUI icon-only P1s were closed.
- [x] C — Independent visual/device review: 1280/390, light/dark, five states, touch floors, no overflow. **MERGE** on `53e9451a` after the 390 welcome correction; P2s tracked in `NEEDS.md`.
- [x] P0/P1 findings cleared; remaining P2 items explicitly tracked in `NEEDS.md`. Do not equate local gate success with production acceptance; five-state/real-service/native and archive remain open.

## Full-client roadmap (planned, not Phase 1 completion claims)

| Priority | Slice | Surfaces | Acceptance focus |
| --- | --- | --- | --- |
| P0 | 1 · Quiet Workshop foundation | theme, app shell/navigation, system bar, workspace/session/chat welcome/composer; TUI regression | First runnable 1280/390 vertical slice, dark/light, five states, no protocol regressions |
| P0 | 2 · Working conversation | message/tool/approval hierarchy, model picker, status pane, keyboard and long-history navigation; TUI transcript | Streaming + detached scroll + approvals + stop + failure recovery, full reading density and accessibility |
| P0 | 3 · Board | queue, task/thread, need/action sheets, sync, automation | Clear task ownership/next action, complete write→SSE→UI loop, all five states; independent of #197 |
| P0 | 4 · Setup and trust | auth/bootstrap/password change, settings/models/secrets/storage/update | First successful session, field-level errors, permissions, destructive confirmation, 390 forms |
| P1 | 5 · Extensions and people | plugins, bots, teams, identity/records, plugin slots | Coherent navigation, installation/availability truth, dense lists, no raw JSON as default UI |
| P0 | 6 · Cross-host finish | system bar polish, web/native/TUI parity, empty/error vocabulary, light scheme audit, keyboard/reduced motion | Real native/touch hardware, full TUI shards, leak/overflow and regression evidence, release build |

Sequencing is delivery-driven, not a reduction in Owner scope. API/schema changes are permitted whenever a later slice cannot deliver a coherent experience on the current contract; each must include migration and tests. Existing `keel-work-ia` plans remain separate and must not be silently half-implemented here.
