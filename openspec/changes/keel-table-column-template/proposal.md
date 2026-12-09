# Proposal: keel-table-column-template

## Why

Issue #94 P0-1 measured the 员工 table at 1280: the 「所属账号」 header sat at
x=634 while its data started at x=413 — a 221px offset. 团队 (190px) and 账号
(167px) had the same failure; 记录 was off by 150px at 1024. Readers read the
「状态/共享」 value as the 「默认模型」 column, which is an understanding-level
error, not polish.

The cause is per-row flex: `Th` without `width` took `flex: 1`, `Td` always
took `flex: 1`, so the header row and each body row sized their columns from
their own contents. The table needed one column template shared by every row.

A second defect surfaced once the template made both rows honor the declared
tracks: the employee 「状态」 track was 90px, but the widest state
(「可用」 + 「已共享 1」) needs 126px including 24px cell padding. At 90px the
second badge paints 24px past the cell edge, into 「最近活动」. The old flex
body cells happened to grow to 152/166px, which hid the defect rather than
fixing it.

The original PR's TUI geometry test did not catch either defect: the TUI engine
lays every flex cell out at an equal track width, and the web test engine's
`Th width` also failed to reproduce the packaged page. This change therefore
pins the mechanism in source and measures the packaged web build.

## What Changes

### 1. One column template per table

- `Table` accepts `columns` (NSH layout tracks, e.g.
  `"minmax(0, 1fr) 150px 86px"`).
- `TableHeaderRow` and `TableBodyRow` receive that one list as NSH layout input;
  NSH resolves it into absolute cell boxes (there is no CSS `display: grid` in
  the DOM).
- A template cell carries no `flex`/`width` of its own.

### 2. Fail-closed template contract

- `columns` plus a `Th`/`Td` `width` throws with a message naming the cell: the
  width used to be silently ignored, which is how the drift stayed hidden.
- A track count that disagrees with the row's direct cell count throws.
- The static gate `scripts/table-columns.mjs` fails if a row goes back to flex,
  a screen drops `columns`, a template cell keeps `width`, a track count
  mismatches, or the employee status track is under 126px.

### 3. Five screens migrate

员工 (`bots.tsx`), 团队 (`teams.tsx`), 账号 (`accounts.tsx`), 权限组
(`groups.tsx`) and 记录 (`records.tsx`) declare their existing fixed widths as
one template. The employee status track becomes 136px (24 padding + 38「可用」
+ 4 gap + 60「已共享 1」 + 10 slack). Groups' table row testID becomes
`group-table-row-<id>` so it no longer shares a name with the 1440 index row.

### 4. Evidence and tests

- `web/src/ui/kit/components/table-layout.test.tsx` tests the mechanism:
  row template, cell without width, columns+width throw, track/cell-count throw.
- `web/src/screens/books/table-geometry.tui.test.tsx` remains a product smoke
  (column count, header/data x/width, every employee status row ≥126px); it
  explicitly does not claim to catch the flex regression.
- `web/scripts/table-column-geometry.mjs` serves a packaged build, measures the
  real absolute boxes at 1024/1280/1440 plus the 390 card face, and exits
  non-zero on the old flex implementation (221px) while passing on this one.

## Capabilities

### Modified Capabilities

- `ui-alignment`: one table column template shared by header and body rows, a
  fail-closed columns/width contract, and a status track wide enough for its
  badges.

## Impact

- `web/src/ui/kit/components/table.tsx`
- new `web/src/ui/kit/components/table-layout.ts`
- new `web/src/ui/kit/components/table-layout.test.tsx`
- `web/src/screens/books/{bots,teams,accounts,groups,records}.tsx`
- `web/src/screens/books/table-geometry.tui.test.tsx`
- new `scripts/table-columns.mjs`
- new `web/scripts/table-column-geometry.mjs`
- `scripts/kit-gate.sh`

No wire, store or permission change. `settings.tsx` is untouched.
