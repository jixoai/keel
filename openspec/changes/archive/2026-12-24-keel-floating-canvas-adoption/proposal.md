# Proposal: keel-floating-canvas-adoption

> Owner request 2026-12-23, issue [#602](https://github.com/jixoai/keel/issues/602):
> 「你为什么不对接 NSH-Solid-Glass 的 AppShell/NativeShell 搭配那个 floatCanvas 的风格，那个会适合 Keel」
> — adopt sg's `floatingCanvas` style. Baseline `origin/main` `4b2d5efc`;
> pinned sg `sg-v2.2.0` (`third_party/nsh-solid-glass` gitlink `731782b05e6abdec38ca6fd8d95dec727470655e`,
> `INTEGRATION.md` §floating canvas at lines 414–482).
>
> **Pin note (2026-12-23, after `chore/sg-v2.3.0-bump`; pin note 2026-12-24,
> after `chore/sg-v2.4.0-bump`; pin note 2026-12-24, after
> `chore/sg-v2.4.1-bump`; pin note 2026-12-24, after
> `chore/sg-v2.4.2-bump`):** the current pin is now
> `sg-v2.4.2` (`8a4b6b5f…`, nsh 0.11.0 unchanged; prior pin `sg-v2.4.1`
> (`aa85fcdb…`, nsh 0.11.0 unchanged), `sg-v2.4.0` (`ea1dc514…`, nsh 0.11.0
> unchanged) and `sg-v2.3.0` (`eaa9a674…`) + nsh 0.11.0); `floatingCanvas`
> is unchanged on that
> surface, and the baseline anchors below remain against `4b2d5efc` / `sg-v2.2.0`.
>
> **Design-only. This change implements no product code and changes no sg pin or
> theme.** All implementation tasks below are unchecked until a slice PR lands
> with its evidence. The contract is written as ADDED requirements in
> `specs/app-shell/spec.md` and `specs/client-shell/spec.md` (validated
> `--strict`); the slices implement them, and archive moves them into
> `openspec/specs` only after delivery.

## Why

Keel already runs the product on pinned `NativeShell`, but every shell consumer
passes the classic layout: `web/App.tsx` `ProductShell` renders `NativeShell`
with `contentMode="fill"` (`:700`), `secondaryNav` for settings (`:701-705`),
`nativeGlass={false}` (`:714`), `mobileNav` (`:715`), `defaultCollapsed`
(`:718`), `appearanceToggle` (`:719`) and never passes `floatingCanvas`.
`KitGallery` (`web/kit/KitGallery.tsx:434`) and the `ComponentsPreview` review
shell (`web/kit/ComponentsPreview.tsx:125`) wrap `contentMode="fill"` `AppShell`
the same way. The result is the flat `top bar / rail / content` split, while
the pinned sg layer ships an opt-in one-chrome + one-floating-card language for
all three shells (`INTEGRATION.md:414-447`).

`floatingCanvas` is additive in sg: when absent, the classic branch, testIDs,
fills and `nativeGlass` handling are unchanged (`INTEGRATION.md:416-421`).
It gives Keel: one full-window chrome layer that owns the material
(`native-chrome` / `sg-shell-chrome`), one 18 pt-corner inset card
(`native-canvas` / `sg-shell-canvas`, inset 12 pt desktop or 8 pt compact),
ambient light and the status bar/dock inside the card, and no divider lines
between the chrome and the card (`INTEGRATION.md:442-447, 461-478`). That is
the style the Owner asked for, with no Keel style overrides.

Two boundaries decide the shape of this change:

1. **Keel's workspace already owns three columns inside `fill`.** A floating
   card narrows that content at every desktop width by the card inset (24 pt at
   1440/1280/1024; 16 pt at 768/390 (compact inset < 960)). Breakpoints and floors written against
   the window width (`WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX=767`,
   `PANE_BREAKPOINT_DESKTOP_PX=1024`, the 480 px conversation floor) MUST be
   re-audited against the card's measured content width, not assumed equal.
2. **Keel's window is deliberately opaque (`nativeGlass={false}`).** With that
   prop, sg's floating fallback paints an opaque `background` chrome tint (no
   blur) and an opaque elevated card (`INTEGRATION.md:470-475`,
   `shell-core.tsx:517`). That is still the floating-canvas geometry; Windows 11
   Mica (`windowBackdrop="window"`) is a separate future decision, not claimed
   here.

## What Changes

### 1. Product shell: `NativeShell` gets `floatingCanvas`

`ProductShell` (`web/App.tsx:683-726`) keeps every existing prop and slot
(`items`, `activeId`, `onNavigate`, `brand`, `title`, `subtitle`, `headerMeta`,
`headerActions`, `toolbarLeading`, `labels`, `contentMode="fill"`,
`secondaryNav`, `nativeGlass={false}`, `mobileNav`, `mobileNavMax`,
`forceMobile`, `defaultCollapsed`, `appearanceToggle`, `onAppearanceChange`) and
adds `floatingCanvas` only. No Keel style is passed to `NativeShell`; the
theme stays `web/theme.solid-glass.json`; no sg component is wrapped in a Keel
style override. `AuthGate` stays outside the shell; `/kit` still bypasses
`NativeShell` (`ReadyRoute`, `web/App.tsx:731-737`).

Under `floatingCanvas` the `NativeShell` split native `TitleBar` panes, sidebar,
toolbar, Windows nav strip, drawer and mobile bar remain sg's own (`barFrame`,
`native-shell.tsx:845-857`; `topRow`, `:896-899`; `navStrip`, `:922-934`), and
the page and status row move inside `FloatingCard` (`:1079-1093`;
`shell-core.tsx:566-609`). The chrome layer is pointer-inert
(`FloatingChromeLayer`, `shell-core.tsx:530-560`).

### 2. Settings `secondaryNav` stays native secondary nav, inside the card

`secondaryNav` (`settings-secondary-nav.ts:29-50`, passed only on
`app.route()==="settings"` at `web/App.tsx:701-705`) is a `NativeShell` option;
sg already supports it in the floating branch: `FloatingCard`'s `leading` slot
mounts `secondaryPanel` inside the card, drops its own fill and keeps a hairline
(`native-shell.tsx:530-571`, `:1084`). Keel MUST keep `secondaryNav` for
settings (not remap groups to `floatingPanels.right`) and verify the six group
rows remain selectable and readable inside the card at 1440/1280/1024/768; the
phone layout still hides the column (`native-shell.tsx:353`). No settings IA
change.

### 3. Right pane decision: keep `SessionStatusPane` in the fill columns

`SessionStatusPane` (`session-status-pane.tsx:368`) stays the right column of
`WorkspaceColumns` (`workspace-columns.tsx:63-335`) inside the card's
`contentMode="fill"` page. It MUST NOT be remapped to `floatingPanels.right` in
this change:

- `useFloatingPanels` mounts panels only when `floating && platform.desktop &&
  width >= collapseBelow` (`shell-core.tsx:459-466`), and sg's own tests record
  that a web host is not a desktop and iOS gets no panels
  (`shell-core.test.ts:99-104`, `native-shell.test.tsx:384-400`). Keel's web
  target would silently lose its status pane.
- A `floatingPanels.right` pane has a fixed `rightWidth` and wraps content in a
  `Scroll` with 10 pt margin/12 pt padding (`shell-core.tsx:596-604`); it
  cannot host Keel's resizable right column (264–560 px, stored
  `keel:pane:extension-rail-width-px`, keyboard/drag/double-click reset) or the
  <480 px conversation auto-collapse policy (`resizable-pane.tsx:51,70`,
  `workspace-columns.tsx:170-201`).
- Its `collapseBelow` default 1100 differs from Keel's `sidePaneFits() > 1024`
  gate (`web/App.tsx:292`); adopting it would change when the pane exists.

The same section MUST re-audit the pane geometry against the card's measured
content width (see Design §3): the 1024/1025 `sidePaneFits` gate and the 480 px
conversation floor were tuned to the classic 192 px-rail content width. At 1280
a floating card is 1064 px wide, so a stored 300 px pane leaves a 466 px
conversation (below the 480 floor; the resize policy would close it) and at
1025 it leaves 211 px; the 480 floor holds only from window ≈1294. The slice
MUST pick and document one policy (recommended: keep the 480 px reading floor
and make `sidePaneFits()` card-content-aware rather than window-width-only) and
update the affected tests/evidence accordingly.

### 4. Gallery and preview `AppShell` adopt `floatingCanvas`

`KitGallery` (`web/kit/KitGallery.tsx:434-474`) and `ComponentsPreview`'s
`ReviewShell` (`web/kit/ComponentsPreview.tsx:125-146`, default and
`?mode=canvas`; `?mode=kit` still returns `KitGallery`) add `floatingCanvas` and
keep `contentMode="fill"`, `nativeGlass={false}`, labels, status slots,
appearance settings and `?mode=shell` untouched (`ComponentsPreview.tsx:187-198`).
The status dock now sits inside the card (sg `StatusDock` overlay,
`layout.tsx:699-710`); the existing inner Scroll bottom padding
(`KitGallery.tsx:461`) and preview Scroll bottom padding
(`ComponentsPreview.tsx:166`) MUST be re-checked against the dock-inside-card
geometry. No `floatingPanels` on either.

### 5. Page surface audit (content, not sg styling)

With `contentMode="fill"` the page fills the card to its edge. Keel pages that
paint an opaque `color.background` (or `color.sidebar`/`color.panel`) at their
root cover the card's `floatingSurface()` tint and ambient light inside the card:
`workspace-columns.tsx:214,240,267,290`, `conversation.tsx:558`,
`books/common.tsx:488`, `plugins.tsx:1324`, `ComponentsPreview.tsx:157`,
`preview/components-canvas.tsx:756,810`, and similar route roots listed in
Design §4. The slice MUST audit every route mounted under the product shell and
both gallery hosts: every route root painted directly under `FilledContent`
MUST become transparent so the card surface shows (inner cards, rows, columns
and inputs keep their own surfaces; the `color.sidebar`/`color.panel` column
fills stay only if corners clip cleanly and contrast stays AA). This is Keel content reading its own tokens; it MUST
NOT restyle an sg component or pass style overrides to sg. Harness and embed
mounts that rely on a page root fill (e.g. `KeelHarnessChatView` in a host
window) MUST keep an explicit surface at their host wrapper.

### 6. Window material and Mica: explicit boundary

Keel keeps the opaque hidden-title-bar window (`web/nsh.json` window unchanged;
no `transparent: true`, `titleBar: { style: "hidden", height: 44, controls: "system" }`)
and MUST keep `nativeGlass={false}` on the product `NativeShell` and gallery
`AppShell` (app-shell spec: opaque window requires explicit fallback opt-in).
With `nativeGlass={false}`, `micaWindow()` is false regardless of
`windowBackdrop` (`shell-core.tsx:498-506`), so this change MUST NOT pass
`windowBackdrop="window"` and MUST NOT claim Windows 11 Mica or macOS vibrancy.
The fallback chrome is `floatingChrome(true)` (opaque background, no blur;
`INTEGRATION.md:470-475`) with the floating card still readable and elevated.
Windows 11 Mica is recorded as a separate future change (it needs an explicit
`<Window transparent={false} backdrop="window">` mount, `capabilities.windows`,
and the Windows native-glass path; sg demo `App.tsx:56-66`).

### 7. Window drag and issue #603

Floating canvas does not change the drag surface: `NativeShell` still renders
its two `TitleBar` panes in the floating branch (`native-shell.tsx:845-857`,
`896-899`), and the full-window chrome layer is `pointerEvents: "none"`. This
change MUST NOT assume the in-flight #603 header-buttons bug is fixed, MUST NOT
fix it here, and MUST re-exercise header `headerMeta`/`headerActions` presses in
a native floating run (or record the failure as the known #603 blocker) once
#603 lands. Merge order in Design §7 places #603 before #602's native
acceptance evidence.

### 8. Evidence and acceptance contract

Each behavior slice ships script-generated before/after evidence bound to its
real diff: matrix 1440/1280/1024/768/390 × light/dark covering workspace (list,
conversation, right pane open), settings (secondary nav), `/kit` KitGallery and
ComponentsPreview default + `?mode=canvas`; `s3-evidence-template --check` PASS
with `UNCOVERED=0`, `sourceDirtyAtCapture=[]`, `codeCommit` and `base` recorded;
non-vacuous assertions (card present and inset geometry, chrome present, no
outer scroll, internal columns scrollers, settings group row press changes
content, right pane restore/policy, theme switch). TUI and web tests
(`nsh test --target tui`, `nsh test --target web` for geometry-bearing tests)
plus `nsh check`, `nsh check`/`nsh test` in `web/kit`, `solid-glass-imports`,
`sg-no-style-override`, `kit-disposition`, `gen-registry --check`,
`pages-coverage --check`, `preview-boundary`, `web-tests-shards --check`,
`lint-solid-glass --root web`/`web/kit`, `check-citations` (1506 unchanged) and
`git diff --check`. Independent A/B/C review gates from
`fde2e-delivery-gates`; P0/P1 zero; Owner as-is rule cited; `kit-disposition`
remains unaffected (no kit manifest component added/removed).

## Impact

- Product code (design only here; the slices): `web/App.tsx`,
  `web/src/screens/workspace-columns.tsx`, `web/src/screens/settings-frame.tsx`
  (only if width audit needs it), route root surface files listed in Design §4,
  `web/kit/KitGallery.tsx`, `web/kit/ComponentsPreview.tsx`,
  `web/kit/preview/components-canvas.tsx`, affected TUI/web tests and
  evidence/scripts.
- No sg pin bump, no `web/theme.solid-glass.json` change, no `web/nsh.json`
  change, no backend/protocol change, no change to `openspec/specs` (delta lands
  with slice 1), no change to issue #603 or #601.
- Evidence directories under
  `openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/evidence/<date>-<slice>/`
  (script-generated only), plus any change-local capture scripts.

## Non-goals

- No `UnifiedShell`; no `floatingPanels.right`/`bottom` in product shell or
  gallery; no bottom panel.
- No Windows 11 Mica / `windowBackdrop="window"`; no macOS vibrancy; no
  transparent window; no `nativeGlass` flip.
- No Keel style override on any sg shell component or its internal rows, and no
  reimplementation of sg's card/chrome.
- No fix for #603, no #601 timestamp/loading work, no workspace IA change, no
  right-pane redesign beyond the card-width policy audit, no theme change.
- No AI Elements migration (#604) in this change; ordering is recommended in
  Design §7.

## Acceptance summary

- Floating card geometry asserted at 390/768/1024/1280/1440 in light/dark for
  product shell (workspace + settings) and both gallery hosts; `native-chrome`/
  `native-canvas` (or `sg-shell-chrome`/`sg-shell-canvas`) present, card inset
  12 pt desktop / 8 pt compact, no outer shell scroll, internal columns own
  their scroll.
- Settings secondary nav selectable inside card; right pane keeps stored width
  within the new policy, auto-collapse and >1024 gate documented and tested;
  gallery/preview preserve inventory dock, rail sections and canvas modes.
- `s3-evidence-template --check` PASS bound to the real diff; `UNCOVERED=0`;
  `sourceDirtyAtCapture=[]`; `check-citations` 1506; `kit-disposition` unchanged;
  TUI/web/`nsh check`/gates green; independent A/B/C reviews with P0/P1 zero;
  PR cites the Owner 2026-12-23 as-is direction.
