# Keel UI overhaul — Phase 1

## Why

GitHub issue #228 authorizes a designer-led rebuild of the entire Keel client. The present shell spends too much horizontal space on numbered navigation and repeats low-priority controls; the workspace does not yet feel like a calm, approachable professional product. Owner explicitly excludes OpenDesign and grants API/schema refactoring authority where required.

## What Changes

- Establish **Quiet Workshop**: warm graphite / paper, a restrained jade accent, strong typography, shallow surfaces, and purposeful motion. Publish the design direction and a screen-by-screen roadmap.
- Deliver the first runnable vertical slice: semantic light/dark theme tokens applied application-wide, a compact labelled desktop navigation rail and accessible mobile tabs, quieter system chrome, a clearer session list, workspace header, welcome and composer.
- Replace the resizable desktop chapter rail with a **fixed 80px labelled rail**. This is a deliberate Phase 1 product decision (`design/UI-DIRECTION.md` §5: “stable, not another resizable content pane”); it supersedes the left-navigation resize clause of the completed `keel-pane-resize` change, recorded as an `app-shell` delta. The session list and right extension rail keep their splitters, keyboard steps and persistence.
- Design a product-semantic brand mark (three concepts → one selected geometric source), and derive web/header/favicon, native app and template tray assets. Brand artwork is exempt from lucide; interface icons are not.
- Preserve the existing headless conversation engine, permission/capability gates, SSE event ingestion, scroll intent, delivery/stop/decision semantics and embedded chat contract. No API or database change is required by this slice.
- Capture actual before/after browser evidence at 1280×900 and 390×844, plus the first slice's loading/empty/error/permission/success and interaction paths. Generate the HTML report and changed-file coverage from a script.

## Scope

Phase 1 changes the workspace and shared chrome only. Board, settings, plugins, auth and deeper TUI polish are explicitly planned follow-up slices, not claimed as redesigned. Their existing functions must remain navigable. Theme changes intentionally propagate across them.

## Non-goals

- No push, PR, merge, CI workflow edit or deployment; maintainers own those steps.
- No changes to main, issue #223 or issue #197 worktrees.
- No OpenDesign, Codex, compatibility shims or second component library.
- No pretend live backend results. Fixture screenshots are labelled as fixture evidence; real-service and real-device gaps belong in NEEDS.md.

## Impact

- `web/theme.json`, `web/App.tsx`, shared kit layout/tokens, books shell, system bar, session list and workspace conversation/composer.
- `design/UI-DIRECTION.md`, focused UI tests and the evidence generator.
- API/schema/migration: unchanged in Phase 1. Follow-up slices may change them with explicit contracts and tests.

## Acceptance

Strict OpenSpec validation, `nsh check`, relevant `nsh test --target tui <file>`, all kit self-tests and web lints, browser path and screenshot inspection. Known NSH 0.9.0 web-test compilation failure is not misrepresented as a passing gate. Delivery requires independent review; this phase does not imply issue #228 is complete.
