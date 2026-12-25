# Proposal: keel-ui-icons

## Why

Issue #143: icons are characters. A handful of icons are Unicode symbols
(`↗`, `←`) sitting at the end of a label or a `<Text>` child, so they render in
the text face, cannot take the kit's tint, and break under a font fallback. The
first attempt's gate only caught same-line `>×<` and literal `label="…↗"`;
the review showed a template literal (``label={`${host} ↗`}``), multiline
children, `{'×'}`, `&#x2715;` and `children="✕"` all pass, and the `/`
separator let `打开 / ↗` through.

## What Changes

- The five stand-ins are replaced: `获取密钥 ↗` and `host ↗` become words plus
  the Button's `iconTrailing="external"`; the run graph's `← parent` becomes
  `上级 parent`.
- `scripts/kit-icon-lint.mjs` is rebuilt on a small JSX/string scanner: it
  covers a symbol child on one line or several, an expression child (`{'×'}`),
  HTML entities (`&#x2715;`, `&times;`), a symbol at either edge of a
  `label`/`text`/`title`/`children` value including inside a template literal,
  pressable `<Text>` spans, and inline SVG paths. Prose is judged by
  placement: a symbol with non-space characters on both sides is typography
  (`引擎 → 挂载`, `2 × 4`, `j / ↓ 下一行`); an edge symbol is an icon slot, so
  `打开 / ↗` fails too.
- The a11y half of #143 is decided and enforced: `Icon`'s `Canvas` is
  decorative (`accessibilityElementsHidden`); the press target or text carries
  the accessible name. The gate has a `canvas-without-a11y` rule on
  `web/src/ui/icons.tsx`.
- Evidence: the four representative surfaces (设置, 侧栏, 任务看板,
  Provider 列表) plus the five replacement hunks, with the gate's fail-before/
  pass-after proof.

## Impact

- `web/src/screens/settings.tsx`, `web/src/screens/books/run.tsx`,
  `web/src/ui/icons.tsx`
- `scripts/kit-icon-lint.mjs`, `docs/UI-ALIGNMENT.md` §9
- `.github/workflows/ci.yml`, `scripts/kit-gate.sh`
- No sizing changes: this PR is stacked on `keel-ui-sizing` and touches only
  the icon hunks, the icon gate and the a11y decision.
