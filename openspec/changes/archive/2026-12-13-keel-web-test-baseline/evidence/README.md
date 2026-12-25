# Evidence — keel-web-test-baseline

All commands ran in the worktree on `origin/main` @ `562bb869` (nsh 0.9.0, macOS arm64).
No secret, token or credential is written here.

## Before

- `cd web && nsh test --target tui` → **960 tests: 937 passed, 21 failed, 2 skipped (21m 10s)**.
- The 21 names and categories are in `before.txt`.

## After

- `cd web && nsh test --target tui` → **962 tests: 960 passed, 0 failed, 2 skipped (20m 59s)**;
  exit 0. The baseline had 960 tests; this run adds the two P2 regression tests. See `after.txt`.
- The 2 skips are the existing native-only suites (`native-settings`, `native-shell`), which
  require `KEEL_AGENT_URL` + `--target macos`.

## Targeted runs

```
cd web
nsh check                                                        # exit 0
nsh test src/data/shares.test.ts                                 # 2/2
nsh test src/data/identity-access.test.ts                        # 3/3
nsh test src/data/identity-stream.test.ts                        # 23/23
nsh test src/open-intelligent/catalog/inventory.test.ts          # 2/2
nsh test src/screens/system-bar.test.tsx                         # 7/7 headless
nsh test --target tui src/screens/system-bar.test.tsx            # 7/7 (modules contract)
nsh test --target tui src/screens/share.tui.test.tsx             # 3/3
nsh test --target tui src/screens/books/i18n-english.tui.test.tsx  # 8/8 (incl. non-chrome 设置 guard)
nsh test --target tui src/screens/books/table-geometry.tui.test.tsx  # 3/3
nsh test --target tui src/plugins/slots.tui.test.tsx             # 3/3
nsh test --target tui src/screens/open-intelligent.tui.test.tsx  # 6/6
nsh test --target tui src/ui/kit/layout/resizable-pane.test.tsx  # 10/10 (incl. constrained squeeze)
nsh test --target tui realtime.test.tsx                          # 12/12, 8 consecutive runs
nsh test realtime.test.tsx                                       # 12/12 headless, 8 consecutive runs
cd web && KIT_SHOTS_DIR=/tmp/keel-kit-gate-138 bash ../scripts/kit-gate.sh
# kit-gate: PASS — registry/ui-alignment/table-columns/size/icon/imports/
# check-web/check-kit/tui-web/package-kit/3 viewports/coverage all PASS;
# tui-web 960/958/0/2 (production commit 4e6bc5ef); coverage 46/46 at 390/768/1280.
# The P2 commit changes tests/evidence only; its 962/960/0/2 full run is after.txt.
```

## Production fixes

- `permission-catalog.ts` / `shares.ts`: the last hardcoded Chinese sentences now read
  `identity.groups.*` and `share.relation.*`; both locales define them.
- `resizable.tsx` / `resizable-pane.tsx`: the terminal's 8px native splitter is reserved in
  the pane range (768 keeps the main column at 320 instead of 304); a terminal drag at an
  unchanged viewport persists its width.
- `system-bar.tsx`: a narrow terminal's six text actions use compact horizontal padding,
  leaving the plugin top-band slot 80px at 390 (was 24px; the contribution t() text was
  not rendered).
- No Go, CI, packaging or `nsh.json` change.
