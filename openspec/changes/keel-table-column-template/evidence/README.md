# Table column-template evidence

Packaged-bundle geometry for issue #94 P0-1/P0-2 and #103. The TUI engine lays
flex cells out at an equal track width, so these measurements use the real
`nsh` packaged site and NSH's absolute cell boxes.

## Commands

```bash
# New bundle (this branch) — must pass.
scripts/package-web.sh
PLAYWRIGHT_CORE=/path/to/playwright/index.mjs \
  node web/scripts/table-column-geometry.mjs \
    --root web/dist/web/keel/Keel --label after \
    --report openspec/changes/keel-table-column-template/evidence/geometry-after.json \
    --shots openspec/changes/keel-table-column-template/evidence/screens

# Old bundle — must find the known failures and exit 0 with --expect-fail.
PLAYWRIGHT_CORE=/path/to/playwright/index.mjs \
  node web/scripts/table-column-geometry.mjs \
    --root /Users/kzf/Dev/GitHub/jixoai/keel-main/web/dist/web/keel/Keel \
    --label before --report openspec/changes/keel-table-column-template/evidence/geometry-before.json \
    --shots openspec/changes/keel-table-column-template/evidence/screens --expect-fail
```

## Result

- `geometry-before.json`: 35 checks, 11 failed. 员工 1280 max |Δx|/|Δwidth| =
  221/221px; 团队 190/161; 账号 167/143; 记录 1024 150/223.
- `geometry-after.json`: 35 checks, 0 failed. All five tables at 1024/1280/1440
  have |Δx| = |Δwidth| = 0; every 员工 row's status cell is 136px with the
  rightmost badge inside it (1024: 868 ≤ 890; 1280: 1108 ≤ 1130; 1440:
  1188 ≤ 1210); 390 renders 7 cards with scrollWidth 390 on a 390 viewport.

The screenshots are `before-*` / `after-*` for 员工/团队/账号/权限组/记录
(accounts/groups only below 1440; 390 is the card face).
