# Evidence — keel-composer-dock-en-evidence (#781, PR #780 / #775 follow-up)

Before/after evidence for the composer dock English-locale fit and the narrow
first frame. Every rectangle is read from the live DOM (`getBoundingClientRect`)
of a real packaged web build (`cd web && nsh package --target web`) served on
loopback and driven by Playwright + Headless Chrome in `?fixture=1` mode; the
screenshots are the `composer-surface` box + 8 px at 2× dark. The geometry JSON,
per-check results and `capture.mjs` sit beside this README.

## Provenance (code heads)

| package | code head | build | app bundle | index sha256 | package digest |
|---|---|---|---|---|---|
| before | `eabaec8964639522ff10569e11f379d2f5ecd93b` (`origin/main`) | detached worktree `/private/tmp/keel-781-before`, `cd web && nsh package --target web -o /private/tmp/keel-781-before-pkg` | `app.5ab0e4a4ec.js` | `d310c3bfd180ddb7d441079170f334fe957f087e088b0405cf290706291d29bc` | `4ea1e4ff2c012ced129f6081ae2ed62def26674a1536ffb4c28218509e737454` |
| after | `c1986f8b8f2f04306b86542166b18c83a24894a9` (fix commit: long-model mid clip; the production code differs from `ac0cf9626` only by the model-chip clip style) | `cd web && nsh package --target web -o /private/tmp/keel-781-after` | `app.a83e6add40.js` | `2b939538ac71890b96dd5c4aa77e02ad9b1e664b1e92ad24a99498918e78d446` | `210fae6f6a3c150f2420439351d8f67df7c14d9d01ec2567eda5f55278e52925` |

The after package was built from `c1986f8b8` with a clean `web/` tree. Later
commits on this branch touch only `openspec/changes/keel-composer-dock-en-evidence/`
evidence/docs and tests, never production code (the web bundle is unchanged
since `c1986f8b8`). The capture script refuses to bind evidence when
`git status --porcelain -- web` is non-empty or when the code head is not an
ancestor of the checked-out head (`provenance` block in `summary.json`).

Chrome: `/Applications/Google Chrome.app/Contents/MacOS/Google Chrome`
`159.0.8154.113`; Playwright `playwright-core` from
`/private/tmp/hive-audit-tools/node_modules/playwright-core/index.mjs`.

## Reproduce

```bash
# 1) before package (clean eabaec896 worktree)
git -C /private/tmp/keel-781-before rev-parse HEAD   # eabaec89646395...
(cd /private/tmp/keel-781-before/web && nsh package --target web -o /private/tmp/keel-781-before-pkg)

# 2) after package (this branch's code head, clean web tree)
git rev-parse HEAD                                   # c1986f8b8f2f04...
(cd web && nsh package --target web -o /private/tmp/keel-781-after)

# 3) capture (one nsh process at a time; ports 13715/13716, closed in finally)
node openspec/changes/keel-composer-dock-en-evidence/evidence/capture.mjs \
  --before /private/tmp/keel-781-before-pkg/Keel \
  --after /private/tmp/keel-781-after/Keel
```

Every capture run stores `pid` (the Node process that owned both loopback
servers), `stopped: true` and `portFreeAfter: true` per package in
`summary.json` → `servers`. The Chrome process is closed in `finally` before
the servers. Ports 13715/13716 are inside the project's 13610–13799 range.

## Matrix

- **11 window widths** (both locales, both packages): 320, 390, 480, 640, 768,
  900, 1024, 1100, 1200, 1280, 1440 (height 844 for ≤ 480, else 900).
- **mid-boundary widths, both locales** (both packages): 436, 440, 451, 456
  → composer 380, 384, 395, 400.
- 60 runs (before 30 + after 30), 713 checks, 0 failures (`summary.json`,
  `checks.json`).
- For every run the access mode is switched from the fixture default `Ask` to
  `Full access` / `完全访问` through the real menu before the "full" measurement;
  the run records both the before-switch (`before`) and after-switch (`full`)
  rectangles. Screenshot: `shots/<package>/<locale>-<width>-full-composer.png`.

## What the before build records (defects this change fixes)

Headless geometry (`cd web && nsh test src/screens/composer-dock-layout-geometry.test.tsx`,
the CI gate) measured the en defects the review reported:

- **en 320 + Full access**: stacked context block only 71 px wide; `2%` at
  x 166..179 overlapped the access button at x 164..279 (headless text
  metrics: button 115 px). In Chrome the same defect is visible:
  `before/en/320`: context `89..169 (80 px)`, percent `158..176`, access
  `173..279` (Full access 106 px) — the percent is drawn over the button's
  left edge (`shots/before/en-320-full-composer.png`).
- **en mid 380–384**: row 1 needs model 237 + gap 8 + Full access 115 =
  360 px while the dock controls are 354 px (composer 380) / 358 px
  (composer 384) → overflow 6 / 2 px. Headless geometry fails on the old
  layout: `expected 401 <= 396` (380) and `expected 401 <= 400` (384). In
  Chrome the narrower en text metrics (237→222, 115→106) hide the overflow at
  380/384; the old layout still renders the mid two-row form there
  (`shots/before/en-440-full-composer.png`), and the fix moves 380–399 to the
  narrow tier instead (`shots/after/en-440-full-composer.png`).

## Before → after (Chrome DOM rectangles, px, Full access state)

| locale | window | composer | tier before → after | context before → after | percent before → after | access before → after |
|---|---|---|---|---|---|---|
| en | 320 | 264 | narrow → narrow | `89..169 (80)` → `89..214 (125)` | `158..176` → `196..214` | `173..279 (106, "Full access")` → `218..279 (61, "Full")` |
| en | 390 | 334 | narrow → narrow | `89..239 (150)` → `89..239 (150)` | `221..239` → `221..239` | `243..349 (106)` → `243..349 (106)` |
| en | 436 | 380 | mid → narrow | `41..395 (354)` → `89..285 (196)` | `325..343` → `267..285` | `289..395 (106)` → `289..395 (106)` |
| en | 440 | 384 | mid → narrow | `41..399 (358)` → `89..289 (200)` | `329..347` → `271..289` | `293..399 (106)` → `293..399 (106)` |
| en | 451 | 395 | mid → narrow | `41..410 (369)` → `89..300 (211)` | `340..358` → `282..300` | `304..410 (106)` → `304..410 (106)` |
| en | 456 | 400 | mid → mid | `41..415 (374)` → `41..415 (374)` | `345..363` → `345..363` | `309..415 (106)` → `309..415 (106)` |
| en | 480 | 424 | mid → mid | `41..439 (398)` → same | `369..387` → same | `333..439 (106)` → same |
| en | 768 | 289 | narrow → narrow | `516..621 (105)` → `516..666 (150)` | `603..621` → `648..666` | `625..731 (106, "Full access")` → `670..731 (61, "Full")` |
| en | 900 | 363 | narrow → narrow | `574..753 (179)` → same | `735..753` → same | `757..863 (106)` → same |
| en | 1024 | 479 | mid → mid | `530..983 (453)` → same | `913..931` → same | `877..983 (106)` → same |
| en | 1280 | 735 | wide → wide | `760..1125 (365)` → same | `1055..1073` → same | `1133..1239 (106)` → same |
| zh-CN | 320 | 264 | narrow → narrow | `89..186 (97)` → same | `168..186` → same | `190..279 (89, 完全访问)` → same |
| zh-CN | 390 | 334 | narrow → narrow | `89..256 (167)` → same | `238..256` → same | `260..349 (89)` → same |
| zh-CN | 480 | 424 | mid → mid | `41..439 (398)` → same | `364..382` → same | `350..439 (89)` → same |
| zh-CN | 768 | 289 | narrow → narrow | `516..638 (122)` → same | `620..638` → same | `642..731 (89)` → same |
| zh-CN | 1024 | 479 | mid → mid | `530..983 (453)` → same | `908..926` → same | `894..983 (89)` → same |
| zh-CN | 1280 | 735 | wide → wide | `744..1142 (398)` → same | `1067..1085` → same | `1150..1239 (89)` → same |

All 11 zh-CN base rows are byte-identical before/after (`geometry.json`); the
zh-CN compact-label threshold keeps `完全访问` (its short form is identical).
The narrow tier moving 380–399 from mid to narrow does change the zh-CN
boundary rows (436/440/451/456 → composer 380/384/395/400), now captured for
zh-CN too:

| locale | window | composer | tier before → after | context before → after | percent before → after | access before → after |
|---|---|---|---|---|---|---|
| zh-CN | 436 | 380 | mid → narrow | `41..395 (354)` → `89..302 (213)` | `320..338` → `284..302` | `306..395 (89)` → same |
| zh-CN | 440 | 384 | mid → narrow | `41..399 (358)` → `89..306 (217)` | `324..342` → `288..306` | `310..399 (89)` → same |
| zh-CN | 451 | 395 | mid → narrow | `41..410 (369)` → `89..317 (228)` | `335..353` → `299..317` | `321..410 (89)` → same |
| zh-CN | 456 | 400 | mid → mid | `41..415 (374)` → same | `340..358` → same | `326..415 (89)` → same |

Every zh-CN boundary row keeps `完全访问` inside the controls and shares the
same narrow one-row structure; at 380/384/395 the context block widens from
354/358/369 px (row 2) to 213/217/228 px (narrow fill) with no overlap, and
400 stays the unchanged mid two-row layout. The en mid-boundary rows
(436/440/451/456) are in the main table above.

## After checks (713 checks total: 2 before-defect checks + 711 after checks, 0 failures)

Per width/locale in the Full-access state:
- every control visible, inside `composer-surface` and inside `composer-dock-controls`;
- no model↔context or context↔access overlap; value and percent on the first
  context line; percent and remaining inside the context block;
- narrow: one ≤ 44 px row, icon-only 44 px model, 44 px access floor on touch
  layouts (window ≤ 767), context fills between the two controls (adjacent gaps
  ≤ 8 px), meter > 20 px;
- mid: row 1 holds model + access with ≥ 8 px gap, row 2 context below
  `composer-dock-row-top`, inline meter > 60 px;
- wide: one ≤ 32 px row, model→context gap ≤ 12 px, context→access gap ≤ 12 px,
  meter > 100 px;
- compact access label: en 320 and en 768 show `Full`; all other widths show
  `Full access` / `完全访问`;
- tier: composer 380/384/395 narrow one-row and 400 mid two-row, checked in
  both en and zh-CN; 768 two-pane (289 px composer) narrow;
- no page/console errors.

The before build only records the defect it reproduces (`before/en/320`: the
percent overlaps the access control). The headless gate does not exist in the
before build (the test file is new), so it cannot run there; the negative
control for the old layout is the geometry test run against the old code
(`eabaec896` layout + controls, the same 6 new en cases): 3 of 6 en cases
fail — en 320 first on `expected "Full access" to be "Full"` (the compact
label assertion), en 380 on `expected 401 <= 396` and en 384 on
`expected 401 <= 400` (row 1 overflow); en 390 (composer 334, the full label
fits) and en 395/400 pass on the old layout as well. After the fix all 17
headless geometry cases pass.

## Limitations

- Fixture mode (`?fixture=1`): in-memory development transport, so these
  numbers prove the shipped control geometry and copy against the fixture
  tenant, not a live server.
- Chrome's text metrics are ~5–10% narrower than headless for the en labels
  (`Full access` 106 px Chrome vs 115 px headless; model `DeepSeek V4.1 Flash ·
  High` 222 px Chrome vs 237 px headless). The headless geometry test asserts
  the wider numbers; this browser run records the shipped numbers. Both agree
  on the tier boundaries and the compact label at 320/768.
- Only dark appearance and the `发布准备周报` fixture session are captured (the
  review asked for dark; the before/after comparison is geometry, not pixels).
- No native/macOS window was measured; native WebView font metrics may differ
  by 1–2 px, covered by the ±1 px tolerance of the geometry assertions.
- The packaged capture covers the standard fixture model name only. The
  overlong-model-name mid branch (`flexShrink` + clipped/left-aligned chip) is
  verified in the headless geometry test (`mid composer 400 with an overlong
  model name`, both locales, 17/17 total) and in an `nsh test --target web`
  screenshot probe during this review round, not in this Chrome matrix.
