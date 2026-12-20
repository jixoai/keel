# Tasks — keel-ui-sg-as-is (S1)

Issue #528 (Refs #485). S1 removes the 2B-1 Keel visual layer from
Button/IconButton/Badge and consumes `sg-v1.5.3` as-is. S2–S4 are direction only
in this change.

## 0. Setup

- [x] 0.1 `git fetch origin`; worktree `/…/.worktrees/keel-sg-asis`, branch
  `feat/sg-as-is` from `origin/main` `eabdd083`, then rebased onto the
  `sg-v1.4.0` bump (`ff3cc5f`), then onto the `sg-v1.5.3` zero-fallback
  closeout (`7f7ddfb`).
- [x] 0.2 `git submodule update --init third_party/nsh-solid-glass`; developed
  against `ff3cc5f` (`sg-v1.4.0`, 141 Lucide names), then verified on
  `7f7ddfb` (`sg-v1.5.3`, 144 Lucide names: `filter`, `eye`, `eye-off`).

## 1. OpenSpec

- [x] 1.1 Add `openspec/changes/keel-ui-sg-as-is/` with `proposal.md`,
  `tasks.md` and the `solid-glass-adoption` spec delta.
- [x] 1.2 Record S1 plus the S2 (Shell), S3 (remaining primitives) and S4
  (delete old kit styles/tokens/files) direction.
- [x] 1.3 `pnpm exec openspec validate keel-ui-sg-as-is --strict` is valid.

## 2. S1 implementation

- [x] 2.1 `button.tsx`: delete `glassSizeOf` (surface-family), `SQUARE_PX`,
  `surfaceOf`, `inkOf` faces, `hoverFaceOf`, `activeFaceOf`, the `styleOf`
  geometry, the Keel label Text, the native `nsh/base` disabled/destructive/
  focus branches and the 0.5 disabled fade.
- [x] 2.2 `button.tsx`: keep variant/size translation (`sm`→sm, `default`/`field`
  →md, `lg`→lg, `icon`→sg IconButton), icon mapping (56/56 direct through
  `glassIconName`; no fallback slots), sg native tooltip (one-line hint),
  hover/active wrappers (API adaptation), `invalidRing`, 44px touch,
  loading/onPress/disabled/selected/a11y/testID and `ButtonGroup`; keep remount
  keys.
- [x] 2.3 `badge.tsx`: delete `surfaceOf`, `borderOf`, `inkOf`, the fixed
  20px/12px/4px/1px pill and Keel label Text; render sg `Badge` at `size="md"`
  with sg's `toneInk`.
- [x] 2.4 `badge.tsx`: keep `TONE` (`info`/`ghost`→`secondary`), the interactive
  outer View, `truncate`, the layout/visual style split, icon mapping
  (56/56 direct through `glassIconName`), and dim disabled badges; do not shim
  the model-picker `borderColor`.
- [x] 2.5 `icon-alias.ts`: total exhaustive map; 56/56 names resolve to sg,
  `filter`/`eye`/`eye-off` map directly, and no Keel glyph fallback remains.
- [x] 2.6 No Button/IconButton/Badge import, variant, size or label changes.
  Four one-line `tooltip` values move from `<Tooltip label>` to sg's native
  string (session-list ×1, model-picker ×3); the controlled Tooltip harness
  keeps a wrapper.

## 3. Tests and evidence expectations

- [x] 3.1 `board.web.test.tsx`: the shortcut Button (desktop label) reads sg md
  34 instead of the old 28.
- [x] 3.2 `table-geometry.tui.test.tsx`, `settings-about.tui.test.tsx`,
  `settings-storage.test.tsx`: re-run against the sg Badge; no threshold needed
  a change for the current fixture widths (the measured thresholds still hold).
- [x] 3.3 Evidence `capture.mjs`: assert sg's measured sizes/type/opacity/
  selected state; do not assert the deleted Keel metrics.
- [x] 3.4 Contrast: measure every Button variant and Badge tone; assert
  light/dark all >=4.5 with no allowlist; a below-threshold pair fails and is
  reported upstream rather than coloured in Keel.

## 4. Verification

- [x] 4.1 `cd web && nsh check` — exit 0.
- [x] 4.2 `cd web/kit && nsh check` — exit 0; `nsh test` — 61 passed.
- [x] 4.3 Affected kit TUI suites (basic, p0, container, overlay, alignment,
  toolbar-followup, p1-batch2, p1-batch3, p1-coverage, icon-alias) — all pass.
- [x] 4.4 `board.web.test.tsx --target web` (15/15) — pass; affected screen
  suites (table-geometry 3/3, settings-about 3/3, settings-storage 15/15) — pass.
- [x] 4.5 Gates: `gen-registry --check`, `pages-coverage --check`,
  `kit-imports`, `solid-glass-imports`, `table-columns`, `ui-alignment`,
  `kit-icon-lint`, `kit-size-vocabulary`, `kit-size-lint`, `preview-boundary`,
  `web-tests-shards --check`, `theme-stock-equivalence` — all clean.
- [x] 4.6 `git diff --check` — clean.
- [x] 4.7 Evidence: before `1f9acd54` (sg-v1.4.0 bump) vs after head,
  1280/390 × light/dark: 216 kit pairs + 52 screen pairs + 4 icon matrices + 60
  interaction states; Board/Records/Teams/TeamsDetail/Settings-Models/
  Settings-About/Plugins/Login/Work navigation/System bar/Composer/
  ComposerSelected/Model picker; scripted HTML/JSON, `UNCOVERED=0`,
  `sourceDirtyAtCapture=[]`, contrast min 7.82 light / 11.08 dark (no pair
  below 4.5).

## 5. Delivery

- [x] 5.1 Commit `🤖jixoai/keel@wedge1⌨️` + `🤖 wedge1` trailer; push
  `feat/sg-as-is` (`4d7ccc2b` code/spec, `9e5e66a8` evidence).
- [x] 5.2 Open https://github.com/jixoai/keel/pull/533 with `Refs #528`,
  `Refs #485`, the deleted list, the kept adapter list, the visual changes, the
  >=4.5 contrast result and the evidence path. It is open and not merged.

## 6. Review fixes (NO-MERGE round)

- [x] 6.1 P1: remove the Badge disabled `opacity: 0.5` override. `disabled`
  is interaction/a11y only; sg Badge has no disabled paint.
- [x] 6.2 P1: Composer evidence opens a session unconditionally and adds
  `ComposerSelected` (workspace shell crop) so the selected model chip is
  visible; no empty-state shot.
- [x] 6.3 P2: fallback destructive glyph ink uses `toneInk("destructive")`
  (matches sg `buttonInk`), and Button's unreachable `GlassIcon` branch is
  deleted.
- [x] 6.4 P2: contrast probe asserts the exact 8 Badge / 6 Button key set, so
  a renamed/removed testID fails.
- [x] 6.5 P2: report gates add `theme-stock-equivalence`; TUI adds
  `icon-alias`; main-screen summary names Work navigation/System bar/Composer/
  Model picker; codeCommit note records that later commits only stamp evidence.
- [x] 6.6 P2: after-only model-picker tenantNotSet warning state shot; Badge
  `truncate` recorded API-only; 8 Button/IconButton `focusStyle` call sites
  recorded; `books/shell.tsx` selected/accent stays and moves to S2 cleanup.
- [x] 6.7 Re-capture evidence with the P1/P2 source, push #533 and report the
  new head; do not merge.

## 7. sg-v1.5.3 zero-fallback closeout (review round)

- [x] 7.1 Pin the submodule at `sg-v1.5.3` (`7f7ddfb`); nsh stays 0.10.1 and
  the theme stays identical.
- [x] 7.2 `icon-alias.ts` is 56/56 direct; the Button/Badge Keel glyph
  fallback branches and metrics are deleted; `icon-alias.test.ts` asserts zero
  fallbacks plus a type-level key-set equality against `IconName`.
- [x] 7.3 Evidence: before `e8ce5957` vs after, 20 screen/kit pairs + 4
  before/after icon matrices (56 names × 3 controls = 168 canvases each),
  4 changed Board pairs / 16 identical screen-kit pairs / 4 changed icon
  matrices; `UNCOVERED=0` by the project definition (every changed file has
  before/after evidence or one of the three allowed exemptions; it is NOT
  capture-row count); report + `capture.mjs` + `BUILD.md` persisted under
  `evidence/2026-12-19-sg-v1.5.3/`.
- [x] 7.4 `openspec validate keel-ui-sg-as-is --strict` is valid.

## 8. P2 follow-ups (#535)

- [x] 8.1 `ComposerSelected` now opens a session, selects an explicit session
  model (Magpie `group/free`) and closes the picker before the shot; the script
  asserts the chip's label/accessibility name and selected glass background
  changed on 1280 and 390 (the 390 icon-only chip forwards `selected` too).
- [x] 8.2 `model-picker`'s `tenantNotSet` warning uses the call-site
  `Badge variant="warning"` (sg warning tone + `toneInk`, no outline/border
  override); the warning state shot asserts contrast ≥4.5:1.
- [x] 8.3 `capture.mjs` `bundleHash` hashes every JavaScript chunk plus
  `index.html`/`manifest.webmanifest` instead of only the largest app chunk,
  so a changed `kit.<hash>.js` is detectable.
- [x] 8.4 Badge disabled regression: the TUI basic test asserts effective
  opacity 1 for default/disabled/interactive-disabled; the evidence probe
  asserts wrapper/pill/label opacity 1 and computed face equality with the
  default Badge in every viewport/theme.
- [x] 8.5 `sourceDirtyAtCapture` filters only
  `openspec/changes/keel-ui-sg-as-is/evidence/`; proposal/spec/tasks edits
  stay visible.
- [x] 8.6 Report Notes state `codeCommit` is the last source commit and later
  commits are evidence/docs-only, no source change.
- [x] 8.7 Report Notes explain that old evidence `D` entries in
  `gitStatusAtCapture` are the evidence regenerated, not dirty source.
- [x] 8.8 Verification: `web nsh check`, `web/kit nsh check`, kit 61/61,
  affected TUI suites (basic 4/4, p0 3/3, container 3/3, overlay 10/10,
  p1-coverage 3/3, p1-batch2 3/3, p1-batch3 8/8, toolbar-followup 3/3,
  alignment 4/4, icon-alias 1/1, settings-about 3/3, settings-storage 15/15,
  table-geometry 3/3), all static gates (including `gen-registry --check`,
  `pages-coverage --check` after syncing #540's retired `bots` route
  inventory, `theme-stock-equivalence`) and `git diff --check` — clean.
- [x] 8.9 Evidence regenerated from clean source head: 216 kit pairs, 52
  screen pairs, 4 icon captures, 60 interaction states; `errors=0`,
  `UNCOVERED=0`, `sourceDirtyAtCapture=[]`; contrast min 7.82 light / 11.08
  dark; `model-picker-warning` 7.82–11.72; ComposerSelected selected-state
  probe recorded on 1280/390 light/dark; bundle hashes cover all chunks.
