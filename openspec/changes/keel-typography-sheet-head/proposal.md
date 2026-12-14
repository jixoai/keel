# SheetHead title typography patch

## Why

Issue #299's typography audit measured `bots-head-title` at 40px/48px: the shared
`SheetHead` used the `display` type role for every page H1. `display` (40/46 in the
design language) is reserved for a welcome or empty-state sentence; a management
page's one H1 is the `title` role (28/34). The board header was compacted to 28/34
in #304, but every other `SheetHead` user (bots, teams, accounts, groups, records)
still rendered the oversized display title.

## What changes

- `SheetHead` renders its H1 at the kit's `typeScale["2xl"]` (28px) with
  `lineHeight.tight` (34px) on desktop — the same tokens and result as the board
  header after #304.
- A phone keeps the existing 20/24 responsive exception (`typeScale.section`),
  so the 390px pages do not grow an oversized H1. The board header explicitly
  keeps 28/34 on a phone via `titleScale="title"`, unchanged.
- TUI typography assertions lock 28/34 on desktop for every `SheetHead` route,
  20/24 on a 390 phone, and 28/34 for the board header at both widths.

## Non-goals

No layout, copy, data, API, permission, or control behavior changes. No new type
tokens or raw px constants: only existing `typeScale` and `lineHeight` tokens.

## Owner acceptance

At 1280×900 and 390×844, dark and light, the management pages and the board show
a compact title hierarchy: desktop H1 28/34, phone H1 20/24 (board 28/34), no
horizontal overflow, and no page title at the 40/48 display scale.
