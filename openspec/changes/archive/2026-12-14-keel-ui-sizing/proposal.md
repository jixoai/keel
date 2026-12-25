# Proposal: keel-ui-sizing

## Why

Issue #142: pages choose their own sizes. Every screen wrote its own `height`,
`gap`, `padding`, `fontSize`, radius and pane width, so two cards' rows differ
by 2px and a phone's 44px target regresses silently. The first attempt at a
gate kept a value allowlist built from the tree's debt; the review showed it
passes a new screen that copies the same numbers. A value allowlist cannot
distinguish `720` the token from `720` the copied debt — only a name can.

## What Changes

- `web/src/ui/kit/tokens.ts` is the one sizing vocabulary. It gains the named
  roles the screens needed (`column.seq/index/micro/risk/grant/source/gauge/
  scope/botGrant/scopeWide/key/factWide/reading/prosePanel/panel/matrix/thread`,
  `box.bar/glyph/chip/tile/mark/avatar/action/windowControl/success/thumbEmpty/
  editor/preview/thumb/panelPreview`, `bandHeight`, `overlay.compact/list/
  search/picker/settings`, `radius.hairline`, `touchTarget`, `space.dense`).
- Screens stop writing numbers at call sites. `width: 720`,
  `maxHeight={720}`, `gap: 2`, `fontSize: 16`, `borderRadius: 12` all become
  named reads (or a named shell constant for a page's own layout fact). The
  44px floor enters only through `touchStyle(compact)` /
  `touchTargetStyle(compact)` / `touchHeightProp(compact)`; `touchStyle` is a
  `minHeight` floor, not a `height` cap.
- Every non-pill rounded surface — kit *and* screens — carries
  `borderCurve: "continuous"` in its own style object (`corners()`). Pills stay
  circular by definition; a zero radius has no curve.
- New gate `scripts/kit-size-lint.mjs`: no value allowlist. A number at a size
  site fails; `0`/`1` and strings are structural; `Skeleton`'s placeholder
  `width`/`height` are the one documented content-stand-in exception. The
  scanner sees style-object properties *and* JSX numeric props. The corner rule
  is per style object, comment-insensitive, for kit and screens.
- `kit-imports.mjs` becomes callable: its two real baseline violations are fixed
  (attachment width → `column.attachment`, groups sheet height →
  `overlayHeight.scope`), the raw-colour rule stops firing on comments (issue
  references like `#146`) and on a comment that recorded a measured colour, and
  harness files are excluded as fixtures. No waiver is used.
- `scripts/ui-hygiene-evidence.mjs` compares x/y as well as w/h and fails a box
  that disappears. Evidence covers 设置·通用 (Switch rows), 设置·外观 (Radio
  rows), Provider 列表, 对话, 侧栏 and 任务看板 at 1280 and 390.

## Impact

- `web/src/ui/kit/tokens.ts`, `components/styles.tsx`, every rounded kit
  surface, `web/src/screens/**`, `web/App.tsx`
- `scripts/kit-size-lint.mjs`, `scripts/ui-hygiene-evidence.mjs`,
  `scripts/kit-imports.mjs`
- `.github/workflows/ci.yml`, `scripts/kit-gate.sh`, `docs/UI-ALIGNMENT.md` §8
- Provider logos are untouched (#144).
