# NEEDS — keel-ui-conversation

Status: active; none of these are acceptance evidence. Do not mark the change complete, archive it, close #228, or describe the delivery as production-ready until the required gates below are satisfied.

## Baseline evidence (task 1.2) — CLOSED

The unchanged `9044fa53` package was captured at 1280×900 and 390×844 in dark/light: approval open/answered/expired, conversation tools/tools-expanded, model picker, model-unavailable, status pane (desktop), long-history detached/latest, empty and error. 46 shots, 64 assertions, 0 failures (`evidence/before-browser.json`); the implementation has the same 46 states (`evidence/after-browser.json`). Every shot is full viewport with a sibling `.json` fact file.

Boundaries recorded: the fixture has no cancellation transition; expired approval uses the real 120 s local deadline; the workspace exposes no status pane at 390 (verified absent), so mobile status facts are a desktop-only exemption.

## Changed files vs visual surface

- COVERED: `conversation.tsx` and `messages.tsx` (their behavior appears in the differing before/after pairs: keyboard/latest behavior in TUI+browser, approval title/ink, collapsed tool default).
- `session-status-pane.tsx`: the new plugin loading/error/403 states are asserted in `conversation.tui.test.tsx`; the 1280 light web status-pane pair is byte-identical, so it is recorded as a no-change regression frame rather than claimed coverage.
- 20 of the 46 pairs are byte-identical no-change regression frames (error, model picker/unavailable, forced-expanded tools, light status pane, and three detached-history frames); the report lists them explicitly.
- EXEMPT (type 1, no separate visual surface): `conversation.tui.test.tsx`, `conversation.web.test.tsx`, `fixture.ts`/`store.ts` evidence flags, the capture script and OpenSpec artifacts.
- UNCOVERED: 0.

## Verification blocked or incomplete

- `nsh test --target web` is blocked by upstream `nsh-testing v0.9.0` (`screen.rs:2789`). The TUI-target run of `conversation.web.test.tsx` is **vacuous for its browser-only cases** (`forward()` rejects with `ERR_NSH_TEST_UNSUPPORTED`, the case returns early); it must not be cited as browser coverage. The browser *keyboard* behavior is not covered at all: the CDP capture script sends no Home/End/PageUp/PageDown. The packaged pairs cover layout/state, not key handling.
- Real service/tenant, real SSE latency, native devices and windows/real-hardware touch are not exercised. Fixture evidence only.
- Cancellation transitions and real-service five-state failures remain unverified end to end.
- The rebase (2026-12-13) moved the new breadcrumb's labels into the `shell.*`
  locale namespace because global chrome is scanned by the English acceptance
  suites. `systemBarConnectionNotice`'s three labels (`连接已断开` / `正在重连` /
  `连接中`) are still Chinese literals: it renders only for a live workspace
  session whose transport is not open, which the English suites never enter, and
  `system-bar.test.tsx` pins its exact strings. English copy for that notice is an
  open gap.

## Review

- Independent A/B/C are dispatched by the main agent after this freeze; this file records no verdict yet. A/B/C P0/P1 status is not assessed here.

## Delivery

- Local commit only. Do not push, open a PR, deploy, archive the change, or close #228.
