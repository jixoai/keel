# Tasks: keel-table-column-template

## 1. Kit column template

- [x] 1.1 Add `web/src/ui/kit/components/table-layout.ts`: `tableRowLayout`,
      `tableCellLayout`, `tableTrackCount`, `tableCellCount`,
      `assertCellWidth`, `assertTemplateFitsRow`.
      Evidence: row template returns `{ display: "grid", gridTemplateColumns }`;
      a template cell returns `{}` (no flex/width); the old flex branch remains.
- [x] 1.2 `Table` provides `columns`; `TableHeaderRow`/`TableBodyRow` use
      `tableRowLayout(columns)` and validate the track/cell count; `Th`/`Td`
      use `tableCellLayout`.
      Evidence: `nsh test --target tui src/ui/kit/components/table-layout.test.tsx`
      2/2 pass; `node scripts/table-columns.mjs --web web` clean.
- [x] 1.3 A `Th`/`Td` `width` beside `columns` throws instead of being ignored.
      Evidence: table-layout.test.tsx asserts the throw for `150` and `26%`;
      scripts/table-columns.mjs flags a surviving `Th width` in a screen.

## 2. Five screens

- [x] 2.1 员工: `columns="minmax(0, 1fr) 150px 86px 170px 136px 110px"`.
      Evidence: geometry-after.json bots 1024/1280/1440 max |Δx|=|Δwidth|=0.
- [x] 2.2 团队: `columns="minmax(0, 1fr) 140px 220px 86px 110px 110px"`.
      Evidence: teams 1024/1280/1440 max |Δx|=|Δwidth|=0.
- [x] 2.3 账号: `columns="minmax(0, 1fr) 80px minmax(0, 1fr) 110px 120px"`.
      Evidence: accounts 1024/1280 max |Δx|=|Δwidth|=0.
- [x] 2.4 权限组: `columns="minmax(0, 1fr) 90px 90px 90px 130px"`; table row
      testID `group-table-row-<id>` (the 1440 index keeps `group-row-<id>`).
      Evidence: groups 1024/1280 max |Δx|=|Δwidth|=0.
- [x] 2.5 记录: `columns="110px minmax(0, 1fr) 120px 150px 130px"`.
      Evidence: records 1024/1280/1440 max |Δx|=|Δwidth|=0.
- [x] 2.6 Employee status track 136px; every row's two-badge state stays inside
      the cell, clear of 最近活动.
      Evidence: geometry-after.json `status` checks for all 7 rows at
      1024/1280/1440; TUI geometry test asserts ≥126px on all 7 rows.

## 3. Gates and evidence

- [x] 3.1 `scripts/table-columns.mjs` static gate + `--self-test` (flex row,
      cell width, missing columns, track/cell mismatch, 90px status, silent
      width, missing count check).
      Evidence: both commands exit 0; `scripts/kit-gate.sh` runs them.
- [x] 3.2 `web/scripts/table-column-geometry.mjs` serves a packaged build and
      asserts real absolute boxes at 1024/1280/1440 plus the 390 card face.
      Evidence: the pre-fix baseline fails with 221px (the old flex body cells
      grow to 152/166px, which hid the 90px status-track defect); this branch
      passes and writes `evidence/geometry-after.json`.
- [x] 3.3 OpenDesign direction / IA, nine-principles self-assessment and the
      five-state matrix are in the PR body (#103; retrospective because this PR
      started before the instruction).
      Evidence: PR #95 body sections `## 设计方向 / IA`, `## 九原则自评`,
      `## 五态证据`.

## 4. Verification

- [x] 4.1 `nsh check` clean.
- [x] 4.2 `nsh test --target tui src/ui/kit/components/table-layout.test.tsx`
      and `src/screens/books/table-geometry.tui.test.tsx` pass.
- [x] 4.3 `node scripts/table-columns.mjs --self-test` and `--web web` clean;
      `node scripts/ui-alignment.mjs --web web` clean.
- [x] 4.4 `nsh package --target web -o dist/web/keel` and packaged geometry
      script pass; `geometry-before.json` records the expected old failure.
