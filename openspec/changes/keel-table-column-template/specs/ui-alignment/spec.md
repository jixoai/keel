# ui-alignment Specification (delta)

## Purpose

Adds the table half of the alignment contract: the header row and every body
row are laid out on one declared column template, the template fails closed
when a cell carries its own width or the track/cell count disagrees, and the
employee status track fits its widest two-badge state.

## ADDED Requirements

### Requirement: One column template per table

A `Table` MUST accept one `columns` list and give that same list to its header
row and every body row. A row MUST NOT fall back to per-row flex sizing when
the table declares a template. In template mode a cell MUST NOT carry its own
`flex` or `width`.

#### Scenario: the five identity tables

- **WHEN** the 员工 / 团队 / 账号 / 权限组 / 记录 tables render at 1024, 1280 or
  1440 (accounts and groups render their tables below 1440 by design)
- **THEN** every header cell and its data cell have the same x and width
  (difference at most 1px)
- **AND** the measured maximum before the fix was 221px (员工 1280)

#### Scenario: a legacy table

- **WHEN** a table passes no `columns`
- **THEN** its rows keep the flex fallback (a cell without `width` shares the
  row's room)
- **AND** existing two-column tables behave unchanged

### Requirement: The template contract fails closed

`columns` and a cell `width` MUST be mutually exclusive; passing both MUST
throw with a message naming the cell. A declared track count that disagrees
with the row's direct cell count MUST also throw. The static gate
`scripts/table-columns.mjs` MUST fail when a row goes back to flex, a screen
drops `columns`, a template cell keeps `width`, a track count mismatches, or
the employee status track is under 126px.

#### Scenario: a cell width beside columns

- **WHEN** a `Th`/`Td` inside a `columns` table passes `width={150}`
- **THEN** the render throws instead of silently ignoring the width

#### Scenario: a short template

- **WHEN** a row declares 6 tracks but renders 5 cells
- **THEN** the render throws naming the track and cell counts

#### Scenario: a flex regression

- **WHEN** `TableHeaderRow` or `TableBodyRow` stops using the shared template
- **THEN** `node scripts/table-columns.mjs --web web` exits non-zero and names
  the row, and its `--self-test` proves the rule fires

### Requirement: The employee status track fits two badges

The 员工 table's status track MUST be wide enough for the widest state
(「可用」 + 「已共享 N」) at 1024/1280/1440: at least 126px of content plus
padding, declared as 136px. Every row's badges MUST stay inside the status
cell and MUST NOT paint into the 最近活动 column.

#### Scenario: the shared row

- **WHEN** a Bot row shows both 可用 and 已共享 1
- **THEN** the rightmost badge's right edge is at or before the status cell's
  right edge
- **AND** the status cell does not overlap the 最近活动 cell

#### Scenario: the phone face

- **WHEN** the 员工 chapter renders at 390
- **THEN** it uses the existing cards (no table)
- **AND** the page has no horizontal overflow
