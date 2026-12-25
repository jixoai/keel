# Design

## Scope and ownership

This slice extracts the three P0 missing shadcn-nsh v0.20.0 components into
`web/src/ui/kit/components/**` and registers them in the preview manifest.
It follows the existing kit conventions: `nsh/base` owns behavior, role and
keyboard semantics; the kit supplies tokenized styling (solid-glass helpers,
`web/theme.json` tokens, 4px spacing, lucide-style `Icon` names); public
components are re-exported from `web/src/ui/kit/components/index.ts`; every
public runtime/type export is classified by `web/kit/gen-registry.mjs`.

Owned paths: `web/src/ui/kit/components/{toggle,link,nav-stack}.tsx`,
`web/src/ui/kit/components/index.ts`, kit tests/harnesses, `web/kit/kit-manifest.tsx`,
`web/kit/preview/shadcn-nsh-coverage.md`, generated registries, and this
change's openspec/evidence files. No production screen or route edits.

## Component extraction

### Toggle / ToggleGroup (upstream `packages/ui/toggle.tsx`)

- Wrap `nsh/base` `Toggle` and `ToggleGroup`; keep upstream controlled /
  uncontrolled behavior (`pressed` / `defaultPressed`, `value` inside a group,
  `multiple`, `deselectable`, `orientation`, `inset`, `disabled`, `value`).
- Context provides group value and press; standalone toggles keep local signal
  state. `onPressedChange` reports the requested next value.
- Variants: `default` (bare off, solid primary on), `outline` (field edge off,
  solid primary on), `tint` (field edge off, 12% primary wash on, foreground
  ink in both states). Sizes map to kit control heights 24/28/32 and control
  radii. Optional leading `Icon` and `disabled` opacity / focus ring follow kit
  styles.

### Link (upstream `packages/ui/link.tsx`)

- Wrap `nsh/base` `Link` (link role, keyboard activation, disabled, current,
  openWith/onOpen/onPress, hit slop, title).
- Expose kit props: `label` or children, `href`, `quiet`, `current`, `visited`,
  `inline`, `icon` external arrow, disabled, accessibility label/hint, focus
  ring and disabled opacity. Ink derives from theme tokens (`color.link`,
  muted foreground, foreground, disabled muted); the label carries the
  underline unless quiet/disabled.

### NavStack / NavPage / PageHeader (upstream `packages/ui/nav-stack.tsx`)

- Wrap `nsh/base` `NavStack` and `NavPage`. `NavStack` provides a page-depth /
  back slot context and accepts either a caller-owned `state`
  (`createNavStack`) or an optional `initialRoutes` convenience used by
  preview/gallery demos; it also re-exports `createNavStack`.
- `NavPage` renders the kit `PageHeader` on desktop/web when no custom `header`
  is supplied, keeps `title`/`headerRight`/`headerStyle` pass-through for
  native system headers, and implements `onBackPress` + `popOnBack` ordering.
- `PageHeader` draws a 48px tokenized bar with back `IconButton` when a page is
  below (default label `返回`), a single-line title, and a trailing `right`
  slot. Custom `header` functions receive the `NavPageSlot` so their own Back
  behaves like the built-in header.

## Preview manifest and coverage

- Add kit manifest entries:
  - `Toggle` (form): variants default/outline/tint/sm/lg/icon; states
    default/press/disabled/empty.
  - `ToggleGroup` (form): compose child `Toggle`; variants horizontal/vertical/
    multiple; states default/disabled/empty.
  - `Link` (overlay/navigation): variants default/quiet/current/visited/
    external; states default/disabled/empty; `openWith="app"` + no-op `onOpen`
    so preview interaction cannot navigate away.
  - `NavStack` (overlay/navigation): compose child `NavPage`; base two routes
    so the top page shows the back button; variants stacked/deep/root; states
    default/empty (one-page stack without back).
- `PageHeader` is classified as a composite child of `NavPage`; `createNavStack`
  is excluded as a non-renderable state factory; exported prop/slot types carry
  the existing type-only exclusion rationale format.
- Coverage table: covered 40→43, missing 34→31, P0 3→0; update the three rows
  with exact export/file:line evidence and refresh Apple catalog wording for
  the two modules now covered in the kit.

## Verification

- Kit TUI tests exercise Toggle standalone/group presses, Link onOpen/disabled,
  and NavStack push/back/custom header behavior.
- Gates: `cd web && nsh check`, `cd web/kit && nsh check && nsh test`,
  Apple `nsh check`, `node web/kit/gen-registry.mjs --check`,
  `node scripts/preview-boundary.mjs`, `git diff --check`, strict OpenSpec
  validation.
- Evidence: packaged `web/kit` standalone build captured at 1280×800 and
  390×844 in dark/light for Toggle, Link, NavStack (default and supported
  states); script writes `evidence/report.json`, `evidence/report.html`, and
  screenshots with UNCOVERED=0.
