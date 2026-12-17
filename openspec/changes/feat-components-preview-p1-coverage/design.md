# Design

## Scope and ownership

This slice extracts three P1 missing shadcn-nsh v0.20.0 components into
`web/src/ui/kit/components/**` and registers them in the preview manifest. It
follows the existing kit conventions: `nsh/base` owns behavior, roles and
keyboard semantics; the kit supplies tokenized styling (solid-glass helpers,
`web/theme.json` tokens, the 4px space ladder, the type scale); public
components are re-exported from `web/src/ui/kit/components/index.ts`; every
public runtime/type export is classified by `web/kit/gen-registry.mjs`.

Owned paths: `web/src/ui/kit/components/{number-input,password-input,status}.tsx`,
`web/src/ui/kit/components/{index,input-group}.tsx`, `web/src/ui/icons.tsx`,
kit tests/harnesses, `web/kit/kit-manifest.tsx`,
`web/kit/preview/preview-manifest.tsx`,
`web/kit/preview/shadcn-nsh-coverage.md`, generated registries, and this
change's openspec/evidence files. No production screen or route edits.

## Component extraction

### NumberInput (upstream `packages/ui/number-input.tsx`)

- Wrap `nsh/base` `NumberInput`; typing, caret, spin-button keys, min/max
  clamping, step buttons and screen reader increment/decrement stay native.
- Keep upstream's `value` / `defaultValue` / `min` / `max` / `step` /
  `readOnly` / `invalid` and the `steps: "pair" | "split"` layouts. `pair`
  stacks chevrons at the well's end; `split` puts minus before the field and
  plus after it, with native `controlsRight` deciding the DOM.
- Draw the well from `glassField()`, `controlRadius(size)`, `corners()`,
  `focusRing()` / `invalidRing()`, `disabledOpacity`; the text uses
  `typeScale.base`, `controlPadding(size)`, theme inks and primary selection.
  Step buttons use the control ladder's icon sizes and theme hairline borders.
- Pass a `size` ladder (`sm`/`default`/`lg`/`field`) and an optional explicit
  `height` for the 44px touch floor; no production screen is touched.

### PasswordInput / PasswordInputToggle (upstream `packages/ui/password-input.tsx`)

- Compose the kit's `InputGroup` frame around a masked `InputGroupInput` and a
  trailing `InputGroupAddon` holding `PasswordInputToggle`, as upstream composes
  its InputGroup.
- `visible` / `defaultVisible` / `onVisibleChange` mirror upstream's
  controlled/uncontrolled visibility; `masked={!shown()}` is passed to the
  native input, so the platform owns masking.
- `value` / `defaultValue` / `onChange` (and the upstream-named
  `onValueChange`) pass through; `autoComplete` defaults to
  `"current-password"`; `invalid` and `disabled` reach the whole frame.
  `InputGroupInput` gains the native `autoComplete` pass-through it lacked.
- `PasswordInputToggle` is the eye button: lucide `eye` while masked,
  `eye-off` while shown, accessibility label "显示密码" / "隐藏密码", disabled
  with the frame. The icon catalog gains both glyphs.
- Testing conveniences `inputTestID` / `toggleTestID` sit beside the frame's
  `testID`; they are additive and do not change the visual API.

### Status (upstream `packages/ui/status.tsx`)

- A row of a round dot and a one-line word, `role="status"`, using
  `typeScale.caption`, `weight.medium` for a tinted tone and `weight.regular`
  for neutral. A dot-only mark (empty label) keeps the neutral accessible name
  "状态" for assistive tech.
- Tones mirror upstream: `neutral` stays on `color.mutedForeground`; `primary`,
  `success`, `warning`, `destructive` (the theme's danger ink) and `info` tint
  both the dot and the word. The dot is a 6px circle from a named constant,
  `borderCurve: "continuous"`.
- `dotStyle` / `labelStyle` replace upstream's `dotClass` / `labelClass` in the
  kit's token-only styling model.

## Preview manifest and coverage

- Kit manifest entries:
  - `NumberInput` (form): base number 3, min 0 / max 10 / step 1; variants
    `pair` / `split`; states default / disabled / error / empty.
  - `PasswordInput` (form): base masked value; variants `masked` / `visible`;
    states default / disabled / error / empty.
  - `Status` (base): base label/tone; variants neutral / primary / success /
    warning / destructive / info; states default / empty.
- Tags: `NumberInput` and `PasswordInput` are `form`; `Status` is
  `data-display` + `feedback`.
- Classification: `NumberInputSteps` and `StatusTone` are type-only
  exclusions; `PasswordInputToggle` is a composite child of `PasswordInput`
  (renderer relation, verified by `gen-registry.mjs`).
- Coverage table: covered 43→46, missing 31→28, P1 16→13; the three rows carry
  exact export/file:line evidence. The Apple catalog note keeps 21 rendered
  modules and now counts 9 missing + 5 kit-covered + 7 page-fitted, without
  claiming the remaining 19 missing slugs.

## Verification

- Kit TUI tests exercise NumberInput typing + native ArrowUp/ArrowDown
  stepping + max clamp + disabled/invalid, PasswordInput typing + eye toggle +
  controlled visibility + disabled eye, and Status roles/tones/empty label.
- Gates: `cd web && nsh check`, `cd web/kit && nsh check && nsh test`,
  `node web/kit/gen-registry.mjs --check`, `node scripts/preview-boundary.mjs`,
  `node scripts/kit-imports.mjs --web web`, `node scripts/kit-size-lint.mjs
  --web web`, `node scripts/kit-icon-lint.mjs --web web`,
  `node scripts/ui-alignment.mjs --web web`, `git diff --check`, and strict
  OpenSpec validation.
- Evidence: packaged `web/kit` standalone build captured at 1280×800 and
  390×844 in dark/light for every supported variant/state of the three
  entries, with interaction assertions and zero console/page/HTTP errors; the
  script derives the coverage counts from the coverage table and its own
  screenshots/checks, writes `report.json` + `report.html`, and reports
  UNCOVERED=0.
