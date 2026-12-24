# Design: keel-floating-canvas-adoption (#602)

Baseline: `origin/main` `4b2d5efcbac55d3f223a8a9382497a5ab54caca8`; pinned sg
`sg-v2.2.0` (`731782b05e6abdec38ca6fd8d95dec727470655e`, matching the
submodule gitlink); NSH 0.10.1. All `file:line` anchors are against that
baseline. **Since 2026-12-23 (`chore/sg-v2.3.0-bump`) the pin is `sg-v2.3.0`
(`eaa9a674…`) + nsh 0.11.0, since 2026-12-24 (`chore/sg-v2.4.0-bump`)
`sg-v2.4.0` (`ea1dc514…`, nsh 0.11.0 unchanged), since 2026-12-24
(`chore/sg-v2.4.1-bump`) `sg-v2.4.1` (`aa85fcdb…`, nsh 0.11.0 unchanged) and
since 2026-12-24 (`chore/sg-v2.4.2-bump`) `sg-v2.4.2` (`8a4b6b5f…`, nsh 0.11.0
unchanged; `floatingCanvas` unchanged there too); anchors are
kept against the baseline.** This is design only; slice 1 updates the anchors and the spec delta.

## 1. What sg's floating canvas is (verified source facts)

- `INTEGRATION.md:414-482` documents `floatingCanvas?: boolean` (default
  `false`) for all three shells and `floatingPanels?: { right?, bottom?,
  rightWidth?, bottomHeight?, collapseBelow? }`; classic layout, testIDs, fills
  and `nativeGlass` are unchanged when the prop is absent.
- `NativeShell` (`native-shell.tsx:307-318`): `floating` is
  `props.floatingCanvas === true`; `floatingInset` is 12 pt, or 8 pt when
  `width < RAIL_COMPACT_BREAKPOINT` (960, `window.ts:64`) or the size class is
  compact; `floatingPadding` = inset + `leftExtra` (safe-area left when no
  docked rail) + `rightInset` (safe-area right); `panels` comes from
  `useFloatingPanels`.
- `FloatingChromeLayer` (`shell-core.tsx:530-560`) is an absolute,
  `pointerEvents: "none"`, full-window layer carrying the platform material.
  `floatingChromeStyle` (`:509-519`): `nativeGlass` true → platform material;
  `nativeGlass={false}` (or terminal / no blur) → `floatingChrome(true)`, an
  opaque `background` tint with no blur; otherwise `floatingChrome()`, a 78%
  `background` tint + `BLUR.pane` (`materials.ts:349-365`).
- `FloatingCard` (`shell-core.tsx:566-609`): outer padding view, then a row
  with `floatingSurface()` (18 pt corners, `card` over `background`, rim/edge/
  shade; `materials.ts:336-347`) and `overflow: "hidden"`; optional `leading`
  column (the NativeShell secondary nav), the content column with `contentTestID`,
  optional bottom panel and right panel (each `floatingPanel()`, 10 pt gap
  `FLOATING_PANEL_GAP`, own `Scroll`, 12 pt padding). `NativeShell` passes
  `testID="native-canvas"`, `contentTestID="native-content"`,
  `bottomTestID="native-panel-bottom"`, `rightTestID="native-panel-right"`
  (`native-shell.tsx:1080-1092`); `AppShell` passes `sg-shell-canvas` and
  `sg-shell-panel-*` (`layout.tsx:741-752`).
- `useFloatingPanels` (`shell-core.tsx:459-466`): panels exist only when
  `floating && platform.desktop && windowSize().width >= collapseBelow`
  (default 1100). sg tests pin that a web host is never a desktop
  (`shell-core.test.ts:99-104`) and iOS gets no panels
  (`layout.test.ts:186-210`, `native-shell.test.tsx:384-400`).
- Panel mounting and geometry: NativeShell tests pin 12 pt inset after the
  192 pt sidebar (`native-shell.test.tsx:353-383`), 1000 → panels absent
  (`:384-400`), 420 phone → 8 pt inset and floating bottom nav
  (`:402-412`), `nativeGlass={false}` opaque chrome and corner radii
  (`:413-424`), Mica wash only on Windows native glass `windowBackdrop="window"`
  (`:425-451`), light/dark card color (`:453-463`).
- `contentMode="fill"` in floating: `FilledContent` keeps the page filling the
  card's remaining height with no outer Scroll/padding/cap; side safe areas are
  dropped because the card owns them; the status bar and phone nav stay inside
  the card (`native-shell.tsx:983-1060`; `INTEGRATION.md:187-194, 461-464`).

## 2. Current Keel shell consumers (verified source facts)

- `web/App.tsx:683-726` `ProductShell`: `NativeShell` with `contentMode="fill"`
  (`:700`), `secondaryNav` only for settings (`:701-705`, from
  `settings-secondary-nav.ts:29-50`), `nativeGlass={false}` (`:714`),
  `mobileNav` (`:715`), `mobileNavMax` (`:716`), `forceMobile={singleColumn() ?
  true : undefined}` (`:717`), `defaultCollapsed` (`:718`), `appearanceToggle`
  (`:719`), `headerMeta`/`headerActions`/`toolbarLeading` (`:696-698`). No
  `floatingCanvas`.
- `web/kit/KitGallery.tsx:434-474`: `AppShell` `contentMode="fill"` (`:441`),
  `nativeGlass={false}` (`:442`), `appearanceToggle` + `onAppearanceChange`
  (`:443-444`), `headerActions` for `kit-exit` (`:445-449`), `statusLeft`/
  `statusRight` (`:450-451`), inner `Scroll` `kit-gallery-scroll` with
  `paddingBottom + DOCK_HEIGHT + DOCK_RAMP_HEIGHT` (`:453-461`).
- `web/kit/ComponentsPreview.tsx:123-146` `ReviewShell`: `AppShell`
  `contentMode="fill"` (`:133`), `nativeGlass={false}` (`:134`),
  `appearanceToggle={false}` (`:139`), status slots (`:140-141`). `?mode=kit`
  returns `KitGallery` directly (`:187`); default and `?mode=canvas` share
  `ReviewShell` (`:188-198`). **Slice 4:** both `AppShell` call sites now pass
  `floatingCanvas`; the measured geometry is in §8.8.
- `web/src/screens/workspace-columns.tsx:63-335`: the fill page's own
  `ResizablePanelGroup` with `workspace-sidebar` (`:226-258`, WorkNavigation,
  `color.sidebar` + right border at `:239-243`), `workspace-main`
  (`:260-272`, `color.background`), optional `workspace-side-pane` (`:274-315`,
  `color.panel` + left border at `:290-293`). Root paints `color.background`
  (`:214`). Single column at `windowSize().width <= 767`
  (`WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX`, `resizable-pane.tsx:40`, `:69`).
- Right pane geometry: `paneWidth.secondaryNav` 296/264/400,
  `paneWidth.extensionRail` min 240 max 560, `paneMaxRatio.extensionRailDefault`
  0.45 (`tokens.ts:524-546`); `PANE_BREAKPOINT_DESKTOP_PX = 1024`
  (`resizable-pane.tsx:32`);
  `CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX = 480` (`:51`, decision
  `:64-71`), `autoCollapseDecision` run on mount and 300 ms after resize
  (`workspace-columns.tsx:170-201`); stored widths
  `keel:pane:secondary-nav-width-px` / `keel:pane:extension-rail-width-px`
  (`resizable-pane.tsx:215-219`); `sidePaneFits()` is `!singleColumn() &&
  windowSize().width > 1024` (`web/App.tsx:292`).
- `SessionStatusPane` (`session-status-pane.tsx:368-549`) is a bounded column
  with its own sections (run state, model, reasoning, usage, tool calls,
  plugins, deliverables) and its own padding/border; it is not a floating
  panel-shaped body.
- Settings: `SettingsFrame` (`settings-frame.tsx:81-426`) is the content inside
  the settings route with its own breadcrumb, section tabs and reading column;
  `settings-secondary-nav.ts:29-50` builds the six groups as
  `NativeShellSecondaryNav` (no `detail`, icon + title, accessibility label
  `settings.title`).
- `web/nsh.json:8-14`: opaque window, `titleBar: { style: "hidden", height: 44,
  controls: "system" }`; no `transparent`, no `backdrop`. The app-shell spec
  (`openspec/specs/app-shell/spec.md:209-240`) pins `nativeGlass={false}` for
  this opaque window and records native material as unverified residual.
- Tests that assert shell structure/geometry today:
  - `web/src/screens/app-shell-s2a.tui.test.tsx`: fill on all routes
    (`:132-157`), opaque sidebar/root (`:112-128`), 1280 workspace shell slots
    and side-pane toggle (`:197-231`), 390 no side-pane toggle (`:233-260`),
    `/kit` bypass/AuthGate (`:31-61`), 768 desktop vs 390 phone (`:85-106`).
  - `web/src/screens/workspace-s2c.web.test.tsx`: 1280 fill only, split, main
    width (`:43-58`), 768 fill = 576 px with 192 px rail (`:62-77`), stored
    300 px pane restored and policy closes at 1100 (`:80-108`), 390 single
    column with main right edge ≤ 391 (`:110-130`), 1280 permission face
    (`:132-160`).
  - `web/src/screens/conversation.web.test.tsx`: 390 header.x === 0 and
    header.width === 390, viewport.x === 0 and viewport.width === 390
    (`:286-289`); 390 welcome/composer gutter 19–22 and right edge ≤ 371
    (`:529-540`); 1280 status pane open composer controls fit (`:476-508`);
    header/viewport/dock vertical relations throughout (`:102-135`, `:331-345`).
  - `web/kit/KitGallery.test.tsx:13-56`: one `sg-shell`, `sg-shell-fill`
    present, `sg-shell-scroll` absent, `kit-gallery-scroll` present, one
    inventory count in the dock; `web/kit/ComponentsPreviewShell.test.tsx:19-50`:
    same for default and `?mode=canvas`, rail sections switch.
  - `web/src/screens/settings-ia.tui.test.tsx:60-220`: `native-secondary-nav`
    present at desktop widths, content width ≤ 392.5 at phone (`:141-144`),
    group rows selectable.
  - `web/src/screens/conversation.tui.test.tsx:35-63`, `conversation.mounts.test.tsx:19`
    pin 1000-message bounded item mounting and viewport below the header.

## 3. Breakpoint and geometry budget (390 / 768 / 1024 / 1280 / 1440)

NativeShell card geometry per width with `floatingCanvas` and `nativeGlass={false}`:

| Width | Shell mode (`native-shell.tsx:273-281`) | Chrome | Card x / width (approx) | Card inset | Notes |
| --- | --- | --- | --- | --- | --- |
| 1440 | full sidebar 192 (+safe 0) | bar 44 top; sidebar 192 | x=204, w≈1224 | 12 | `floatingInsetFor(false)` 12; card `layout().x` is 204 in sg native test (`native-shell.test.tsx:370`) |
| 1280 | full 192 | same | x≈204, w≈1064 | 12 | content width drops from 1088 to 1064 (−24) |
| 1024 | full 192 | same | x≈204, w≈808 | 12 | content width drops from 832 to 808 (−24); card is already narrower than the 1024 breakpoint |
| 768 | full 192 (≥760) | same | x≈200, w≈560 | 8 (width < 960) | content width drops from 576 to 560 (−16); `floatingInsetFor(width < RAIL_COMPACT_BREAKPOINT)` (`native-shell.tsx:308-309`) |
| 390 | mobile (`forceMobile=true` when ≤767) | top bar 44; bottom nav 56+inset | x=8, w=374 | 8 | card inset 8 compact; bottom nav floats over card (sg test `native-shell.test.tsx:402-411` expects x=8 for 420) |

`webkit`/web/terminal hosts use the same 1280/1024/768/390 rows; `platform.desktop`
is false on web, so only `floatingPanels` is gated, not the card itself.

Audit consequences to resolve in the behaviour slices:

1. **`sidePaneFits` gate (resolved in slice 3).** Keel's classic gate was
   window width > 1024 (`web/App.tsx:292`). With the floating card the
   measured content page is 1224/1064/884/809/808 px at 1440/1280/1100/
   1025/1024 (not 1088–… window minus 192 rail). A stored 300 px pane plus
   the 296 px list column left the conversation at 809 − 296 − 300 − 2 =
   211 px at 1025 and 1064 − 296 − 300 − 2 = 466 px at 1280 (below the
   480 px reading floor), so the window gate allowed a pane that could not
   hold the floor.
   **Implemented policy (slice 3, approved 2026-12-24):**
   - **Card-content gate:** the header toggle is shown only while the
     measured card content width (`WorkspaceColumns.shellWidthPx`, from
     `onLayout`; NOT `windowSize().width`) is ≥ resolved list width +
     480 px conversation floor + 240 px pane floor + 2 separators. With
     the 296 px default list that is **1018 px** (986 px at the 264 px
     list floor). `WorkspaceColumns` reports the decision through
     `onSidePaneFitsChange`; `App.tsx` keeps it in `workspaceSidePaneFits`
     and `sidePaneFits()` is `!singleColumn() && workspaceSidePaneFits()`.
     A measured page that cannot hold the pane clears the open intent
     through the same `onSidePaneOpenChange(false)` channel as the
     auto-collapse without rewriting storage. Toggle visible at 1440/1280
     (1224/1064 ≥ 1018); hidden at 1100 (884), 1025 (809) and 1024 (808),
     so the old window gate at 1025/1100 would fail the new tests.
   - **Display clamp to the reading floor:** the pane's width range keeps
     the 480 px conversation floor (`sidePaneRangeWithinConversationFloor`
     → `paneRange(..., mainMinWidthPx = 480, ...)`). At 1280 the stored
     300 px shows as 286 px (1064 − 296 − 480 − 2) and the conversation is
     480 px; at 1440 the stored 300 px restores exactly (626 px
     conversation). The clamp is display-only: `keel:pane:extension-rail-width-px`
     keeps 300, so a wider page or the next launch restores it.
   - **Unchanged:** the 480 px auto-collapse policy on resize (300 ms
     idle), the mount policy (`<480` conversation closes the pane),
     drag/keyboard/Home-End/double-click reset (steps that cannot move the
     clamped pane are no-ops and do not rewrite storage), and the 390
     no-toggle/no-pane rule.
   - **Rejected:** lowering the 480 floor (breaks the product's reading
     floor and leaves 211 px at 1025); keeping the window-width gate
     (opens a pane that cannot fit); closing at 1280 instead of clamping
     (loses the reader's stored width at the main desktop work width and
     leaves a 466 px conversation at the default workbench width); lowering
     the main-column floor to 320 with a 240 pane (ignores the 480 px
     reading floor, the exact defect this slice fixes).
2. **`WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX = 767`** stays keyed on window
   width: `forceMobile` at ≤767 makes NativeShell mobile (`native-shell.tsx:272`);
   at 768 the shell is desktop full sidebar and the card 560 px wide (8 pt
   inset because width < 960). The workspace content at 768 must still fit
   sidebar floor 264 + main floor 320 = 584 > 560. Existing `sidebarFitMaxPx`
   (`workspace-columns.tsx:97-100`) caps the list column to
   `splitWidthPx − 320 − 2` and `sidebarVisibleMinPx` drops at 560; the
   rendered sidebar therefore shrinks from 254 (576 − 320 − 2) to 238
   (560 − 320 − 2) and the main keeps 320. This is expected, but the 768 test
   (`workspace-s2c.web.test.tsx:62-77`) MUST assert the card and measured
   content width instead of the old fill width; verify no clipped text in the
   list column at 238 px.
3. **390 card width 374 px.** `conversation.web.test.tsx:286-289` asserts
   header/viewport x === 0 and width === 390; with the 8 pt card inset the
   page-wide header is 374 wide at x=8 (or x=8 inside the card's coordinate
   space 0). Update these to read the card bounds and assert alignment (header
   x == card content x, header width == card content width) rather than the
   literal 390. The 20 px gutter assertions (`:529-540`) are page-local
   paddings, so they remain valid in card-local coordinates; verify.
4. **Card inset vs column `color.sidebar`/`color.panel` fills.** The workspace
   list column currently paints `color.sidebar` and the right pane
   `color.panel` (`workspace-columns.tsx:240,290`), with hard 1 px borders
   (`:241-242,291-292`). Inside the floating card these full-height side fills
   reach the card's rounded clip edge and conflict with the card's elevation
   language (no divider lines between chrome and card: `INTEGRATION.md:463-464`).
   The page root MUST be transparent at every route root
   (`workspace-columns.tsx:214` and the routes in §4) so the card's
   `floatingSurface()` face and ambient light show through the page; the
   content columns keep their `color.sidebar`/`color.panel` token fills
   (`:240,290`) only if the card corners clip cleanly and contrast remains AA,
   otherwise they fall back to the card surface with their existing hairlines
   (record the chosen form per file in slice 1 evidence). Either way it is
   Keel content style, not an sg component override; the card has
   `overflow: hidden` (`shell-core.tsx:581`), so inner fills are clipped by
   the card corners but must not hide the card rim; verify in light/dark
   screenshots.
5. **Bottom dock / status bar inside the card.** Gallery/preview inner Scrolls
   already reserve `DOCK_HEIGHT + DOCK_RAMP_HEIGHT` at the bottom
   (`KitGallery.tsx:461`, `ComponentsPreview.tsx:166`). In floating mode the
   dock is inside the card (`layout.tsx:698-710`) and the ramp overlays the
   scroll; verify the last row is not hidden at 1440 and at 390 where the dock
   is hidden? (sg `StatusDock` has no phone branch; check the 390 evidence and
   adjust only if a real overlap is measured — not by overriding sg styles).
6. **Window title bar drag.** `NativeShell` keeps two `TitleBar` panes in the
   floating branch (`native-shell.tsx:845-857`, `896-899`); the chrome layer is
   `pointerEvents: "none"` (`shell-core.tsx:547`). No Keel action changes the
   drag surface. `Web`/TUI have no window drag; native macOS/Windows drag and
   double-click remain sg/nsh owned. Issue #603 (header buttons dead in native
   windows) is independent: this change MUST NOT assume it is fixed, MUST NOT
   fix it, and its native evidence MUST re-check headerMeta/headerActions
   presses and record either pass or the known #603 blocker.

## 4. Page surface audit (route roots that paint a fill)

With `contentMode="fill"` a route's root `color.background` (etc.) covers the
card's `floatingSurface()` tint and ambient light inside the card. Audit list
(all product routes mounted under `ProductShell`, plus gallery hosts):

| File | Lines | Surface | Proposed action |
| --- | --- | --- | --- |
| `web/src/screens/workspace-columns.tsx` | 214, 240, 267, 290, 327 | root `background`; list `sidebar`; main `background`; pane `panel` | root (`:214`) transparent mandatory; column fills (`:240,290`) per §3.4 clip/contrast check; inner main (`:267,327`) surfaces audited |
| `web/src/screens/conversation.tsx` | 558 | panel root `background` | transparent inside card (column content has its own surfaces); keep embed/host wrapper explicit |
| `web/src/screens/books/common.tsx` | 488 | `object-spine` `background` | route root: transparent (inner sections carry surfaces); verify at 1440/390 |
| `web/src/screens/plugins.tsx` | 1324 | `plugins-page` root `background` | transparent; verify header band border still reads |
| `web/src/screens/board/task.tsx` | 625 | `board-composer` `background` | keep: it is an inner composer bar with a top border, not a full-page root |
| `web/src/screens/settings*.tsx` | none at root (`SettingsFrame` has no root fill) | — | no change |
| `web/kit/ComponentsPreview.tsx` | 157 | default review content root `background` | audited (slice 1, verified slice 4): root is transparent (`rgba(0,0,0,0)` computed at every viewport/theme); controls band (panel fill) and preview entry card (card fill, 12 pt radius) keep their fills |
| `web/kit/preview/components-canvas.tsx` | 756, 810, 520, 906 | `canvas-root` and `canvas-viewport` `background`; cards | canvas is a tool surface, not a route root: keeps its own fill (same token as the card face); fills the card exactly at all widths, clipped by the 18 pt corners; corner hit-test behind the card, corner pixel equals the chrome, straight-edge pixels are page content, no unclipped spills |
| `web/kit/KitGallery.tsx` | none (Scroll content only) | — | no change (gallery Scroll content; cards keep their fills) |
| `web/src/screens/books/groups.tsx`, `books/run.tsx`, `books/teams.tsx`, `books/bots.tsx`, `board/page.tsx` | `groups.tsx:739`, `run.tsx:791,1107,1581`, `teams.tsx:741`, `board/task.tsx` above | inner panels/composers, not route roots | inspect each in slice 1; keep inner bars, make only route roots transparent |

The audit rule: a **route root** sits directly under `FilledContent` (inside
`PageStack fill`); an **inner surface** (card, bar, composer, list column)
keeps its own fill. Embed hosts (`KeelHarnessChatView`) mount outside the
product shell and MUST keep their wrapper surface; `AuthGate` stays outside the
shell and keeps its root background. No sg component is restyled; the token
read is `color.background` from `web/theme.solid-glass.json` via
`web/src/ui/kit`.

## 5. Decisions (with rejected alternatives)

| Question | Decision | Rejected alternative and why |
| --- | --- | --- |
| Enable `floatingCanvas` on product `NativeShell`? | Yes, one boolean prop, all other props unchanged | Custom card wrapper or CSS override: violates as-is rule and duplicates sg's card/chrome |
| Enable on `KitGallery` and `ComponentsPreview` `AppShell`? | Yes, on both `AppShell` call sites (`KitGallery.tsx:434`, `ComponentsPreview.tsx:125`); `?mode=shell` preview-only untouched; `?mode=kit` still returns `KitGallery` | Only product shell: Owner asked for both NativeShell and AppShell; `?mode=shell` is a preview-only simulator, not a real shell |
| Settings `secondaryNav` under floating? | Keep `secondaryNav` (sg mounts it inside the card via `FloatingCard.leading`, `native-shell.tsx:1084`, drops its fill `:542-551`) | `floatingPanels.right`: loses the native secondary-nav slot, changes width/semantics; phone still needs secondary hidden |
| `SessionStatusPane` → `floatingPanels.right`? | No, keep it as `WorkspaceColumns`' right column in the fill page | `floatingPanels` web-hosted false (`platform.desktop` false on web; `shell-core.test.ts:99-104`), fixed width 300 default, no resize/persistence, different collapse threshold (1100 vs Keel 1024/480), wrapped in its own Scroll; also `SessionStatusPane` already has its own sections |
| Right pane width policy under card | Keep the 480 px conversation reading floor; make `sidePaneFits()` card-content-aware (slice 3), update 1280/1100 tests + evidence | Lowering the 480 floor: breaks specified reading floor and 1025 leaves 211 px; keeping window-width gate: opens a pane that cannot fit |
| `windowBackdrop` / Mica | Omit; keep `nativeGlass={false}`, opaque window, fallback chrome + opaque card | Pass `windowBackdrop="window"`: ignored with `nativeGlass={false}` (`shell-core.tsx:498-506`); flipping `nativeGlass` needs `<Window>` Mica + Windows native verification and is out of scope |
| Page root `color.background` inside card | Make route roots transparent so card surface/ambient shows; keep inner surfaces; document per-file audit in slice 1 evidence | Leaving route roots opaque: card tint/ambient invisible inside the page, card reads as a flat window with rounded corners |
| Title drag / #603 | No change to drag; do not depend on #603; native floating evidence checks header buttons and records pass or the known blocker | Treating #603 as fixed in this plan: false assumption; fixing #603 here: out of scope and duplicate |
| Test strategy | Extend existing TUI/web tests to assert floating structure (chrome/card/inset/no outer scroll) and update width literals to card-relative assertions; add new tests for card geometry 390/768/1024/1280/1440 and settings nav-in-card | Replacing suites or writing a parallel harness: duplicates state and weakens regressions |

## 6. Test and evidence plan

Behavior slices (see tasks):

- **TUI (`nsh test --target tui`)**: `native-chrome` + `native-canvas` +
  `native-content` present at 1440/1280/1024/768 on product shell; absent
  `native-shell-scroll`; `sg-shell-chrome`/`sg-shell-canvas` on `/kit` and
  preview; settings `native-secondary-nav` inside `native-canvas` and its rows
  switch content; workspace columns and right pane still mount inside
  `native-canvas`; `AuthGate` and `/kit` bypass unchanged; theme toggle
  light/dark keeps card.
- **Web (`nsh test --target web`)**: card inset/geometry (1440 x≈204/w≈1224,
  1280 x≈204/w≈1064, 1024 w≈808, 768 x≈200/w≈560, 390 x=8/w=374), card corners 18,
  card `overflow: hidden`, no horizontal overflow at 390, 768 columns fit the
  card (list ≈238, main = 320) and route roots transparent so the card face
  shows, 1280 right pane policy per slice decision, 390
  header/viewport aligned to card content width, gallery/preview inner Scroll
  bottom clearance vs dock, canvas viewport bounded.
- **`nsh check`** in `web`, `web/kit`, `web/kit/preview/canvas/apple`.
- **Gates**: `node scripts/solid-glass-imports.mjs --web web`,
  `node scripts/sg-no-style-override.mjs --web web`,
  `node scripts/kit-disposition.mjs --web web` (unchanged), `gen-registry
  --check`, `pages-coverage --check`, `preview-boundary`,
  `web-tests-shards --check`, `lint-solid-glass --root web` / `web/kit`
  (record pre-existing hits as before), `git diff --check`,
  `node site/scripts/check-citations.mjs` (1506).
- **Evidence**: script-generated capture per slice under
  `openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/evidence/<date>-<slice>/`
  with coverage.json/report.json/report.html and shots; matrix 1440/1280/
  1024/768/390 × light/dark × surfaces:
  - product workspace list, workspace conversation (right pane closed and
    open where width allows), settings home + one section (secondary nav),
  - `/kit` KitGallery (`?fixture=1`) and the standalone kit harness,
  - preview default and `?mode=canvas` (kit harness with theme),
  - before = baseline `4b2d5efc` packaged builds, after = slice head; binding
    `base`/`codeCommit`, `sourceDirtyAtCapture=[]`, `UNCOVERED=0`, template
    `--check` PASS. Assertions non-vacuous: each shot's card/chrome presence,
    card geometry, text present, theme differs between pairs, nav press
    changes the after-screen content.
- **Native**: `nsh test --target macos` / native smoke where the environment
  provides it; #603 caveat per §3.6; no Mica claim.

## 7. Shared-file conflicts and merge order

- `web/App.tsx` is touched by #601 (chat timestamp/loading: likely
  `messages.tsx`/`conversation.tsx`, not App), #603 (`app-chrome.tsx`/
  `native-shell` press path, maybe App slots), #602 (ProductShell one prop +
  possibly `sidePaneFits`), and #604 (chat screens only, not App unless slots
  change). `web/kit/KitGallery.tsx` and `web/kit/ComponentsPreview.tsx` are
  also touched by any in-flight kit/preview PRs. `web/src/screens/workspace-columns.tsx`
  and `session-status-pane.tsx` may be touched by #602 only.
- Recommended order: **#603 → #601 → #602 → #604** (or #601 then #603 then
  #602 then #604 if #603 needs a native fix).
  - #603 first because #602's native acceptance and header slot evidence
    depend on working header buttons; #602 does not fix #603.
  - #601 before #602 because #601 edits chat rows/scroll/loading inside the
    fill page that #602 narrows; landing #601 on classic lets its tests and
    evidence settle before #602 changes widths/insets. #602 does not duplicate
    #601.
  - #604 last because it migrates chat surfaces (`messages.tsx`,
    `conversation.tsx`, `composer.tsx`, `message-markdown.tsx`) inside the
    #602 floating card; its geometry/evidence must run on the final shell,
    and #602 must not be blocked on chat migration.
  - If #603 and #601 are not ready, #602 slice 1 (gallery/preview AppShell
    floating) and slice 2 (product shell flip minus native evidence) can land
    separately; the product native pass waits for #603.
- Internal slices of #602: S1 product `NativeShell` flip + surface audit; S2
  settings secondary nav verification/fixes; S3 right-pane width policy; S4
  KitGallery/ComponentsPreview; S5 evidence + A/B/C review. Each slice is a
  separate PR or a clearly isolated commit set with its own evidence and
  before/after (S4 has its own gallery evidence; S1 has workspace/settings).

## 8. Residuals and open questions

1. **Right-pane policy** (§3.1): resolved in slice 3 (PR #626): card-content-aware
   gate (measured card page ≥ resolved list column + 480 px reading floor +
   240 px pane floor + 2 separators; 1018 px with the 296 px default list,
   986 px at the 264 px floor) plus a display-only clamp of the pane's width
   to preserve the 480 px conversation floor (1280 → 286 px, stored 300
   preserved; 1440 → 300 px exact). The 480 px floor and pane defaults are
   unchanged; no Owner confirmation needed.
   **Known terminal-grid deviation (not changed by this slice):** the
   separator constant `PANE_SEPARATOR_LAYOUT_PX = 1` is the web/desktop flow
   width, while the TUI host lays each native splitter out at
   `paneSeparatorLayoutPx() = 8` (8 px per boundary; 2 boundaries = 16 px vs
   the web 2 px — the card-width arithmetic above is exact for web/desktop and
   off by ≈14 px on the terminal grid, where the gate/range still use the
   web-conservative 1 px constant). Not a regression of this slice; recorded
   as a residual rather than changing terminal behaviour.
2. **Column surfaces inside the card** (§3.4): route roots MUST be
   transparent (spec normative); the `color.sidebar`/`color.panel` column
   fills stay only if corners clip cleanly and contrast stays AA, else fall
   back to the card surface; decided by slice 1 contrast/visual evidence, no
   sg override.
3. **Mica** (§2, §5): out of scope; a future change would need opaque framed
   `<Window backdrop="window">`, `windowBackdrop="window"`, Windows native
   verification and a spec update. Recorded residual, not claimed.
4. **Native material** remains unverified in this repo's evidence (app-shell
   spec residual); floating fallback is the verified path.
5. **#603 dependency**: native header-button evidence is conditional; the PR
   must state whether the floating native check ran with #603 fixed or records
   the blocker.
6. **`?mode=shell` preview** stays a preview-only simulator; not AppShell and
   not part of floating adoption.
7. **`kit-disposition`** remains unaffected: no `web/kit` manifest component is
   added or removed, so no disposition registry row changes; the slice runs the
   gate to prove it.
8. **Gallery and preview floating (slice 4, PR pending).** Measured on the
   packaged web builds (base `bccd2aff3`; after product source `75f64c472`;
   evidence `report.json`/`coverage.json` `codeCommit` `e9608290d`; sg-v2.4.1
   + nsh 0.11.0): both AppShell hosts pass `floatingCanvas` only (every other prop
   unchanged; no `floatingPanels`; `?mode=shell` preview-only untouched). The
   AppShell floating card mirrors the product shell geometry: 1440/1280/1024
   x=244 y=56 w=1184/1024/768 h=832 (bottom 888; 232 rail + 12 pt inset);
   768 x=72 y=52 w=688 h=840 (bottom 892; 64 compact rail + 8 pt inset); 390
   x=8 y=52 w=374 h=784 (bottom 836; 8 pt inset). Dock-inside-card clearance:
   `kit-gallery-scroll` content reserves 74 pt at the end (pad 24 + dock 34 +
   ramp 16); scrolled to end the last block bottom is 814 (1440/1280/1024),
   818 (768), 762 (390) — 20+ pt above the ramp top (838/842/786) and 30+ pt
   above the dock top (854/858/802). `preview-review-scroll` content reserves
   66 pt (pad 16 + 34 + 16); its last line is at 676/693/689/723, above the
   ramp top at every width. Default review root computed `rgba(0,0,0,0)` under
   the card; controls band + preview card keep fills; the canvas root/viewport
   keep their own tool-surface fill filling the card exactly and clipped by the
   18 pt corners (no squared corners; no unclipped spills). Single-sourced
   inventory: `kit-status-counts`/`kit-status-runtime` print the manifest/
   registry counts (61 total, 61 rendered, 0 compound, 0 missing; runtime 220,
   detected 232, unlisted 147) once in the in-card dock while the summary card
   repeats no count; preview dock prints coverage 9/32 and exports 220/71 from
   the generated sources.
   **Recorded residual (pre-existing, unchanged):** the canvas status hint row
   draws under the AppShell dock in both phases at every width. Classic
   (before): status 876..900 under dock 866..900 at 1440/1280/1024/768 (24 pt
   row), status 805..844 under dock 810..844 at 390 (39 pt row). Floating
   (after): status 864..888 under dock 854..888 at 1440/1280/1024, status
   868..892 under dock 858..892 at 768, status 797..836 under dock 802..836 at
   390. It is a canvas-owned row, not a scroll; no sg override is added; same
   behaviour in classic and floating, so not a slice-4 regression.
9. **#603 on AppShell hosts.** The AppShell hosts are web/gallery builds; no
   native AppKit/Windows capture is claimed in slice 4 (the packaged web build
   is the floating fallback render, `nativeGlass={false}`); native header
   press re-check stays deferred as recorded in slices 1–2.
10. **Final state on main (slice 5, PR pending).** The end-to-end final matrix
    is `evidence/2026-12-24-s5-final/` (before = baseline `4b2d5efc` classic
    package, sg-v2.2.0 + nsh 0.10.1; after = final head floating package,
    sg-v2.4.2 + nsh 0.11.0): product workspace list/conversation/pane/stored
    request + settings home/models and `/kit` + preview default/canvas at
    1440/1280/1024/768/390 × light/dark, `UNCOVERED=0`,
    `sourceDirtyAtCapture=[]`, `s3-evidence-template --check` PASS. Measured
    product card: 1440 x=204 y=56 w=1224 h=832; 1280 204/56/1064/832; 1024
    204/56/808/832; 768 200/52/560/840; 390 8/52/374/784; kit card 244/56/
    1184|1024|768/832 at 1440/1280/1024, 72/52/688/840 at 768, 8/52/374/784 at
    390; 18 pt corners, clip, no outer scroll, no spills, no panels.
    **Native (5.3, macOS target only):** `web/src/screens/native-floating.test.tsx`
    (shard b) passes 3/3 on `nsh test --target macos` (nsh 0.11.0 +
    `KEEL_AGENT_URL`): AppKit floating card at all 5 viewports (same numbers
    as the web facts), both `TitleBar` panes are window-drag regions (double-
    press zooms 1440×900→2560×1317 and restores; toolbar pane alone at 390;
    non-drag content does not zoom), headerMeta/headerActions presses resolve
    (notifications + command pressed twice each, 4 panel opens; sound pressed
    once; model picker, share, status pane pressed once each; `mode:normal`
    asserted for the notifications/command/sound presses, not for
    headerActions; #603 closed-fixed re-checked live), settings secondary nav 6 rows at
    x=204 w=200 moves selection/content, theme dark↔light `#0d0d0dff`↔
    `#e4e6ebff` keeps 18 pt corners and live presses. Packaged `Keel.app`
    (arm64, adhoc) built and launched/terminated cleanly. Windows native/Mica
    not captured, not claimed.
    **P2-s5-01 (test-literal, fixed in slice 5):** slice 1's floating card at
    390 narrows page content 366→350 px, so the task card wraps taller (376 vs
    361 px) and `board.web.test.tsx:205`'s fixed `scroll("id:board-task-scroll",
    40)` left `copy-link` 7 px below the scroll viewport bottom (556..600 vs
    593); base `4b2d5efc` passes with nsh 0.10.1 and 0.11.0, slice 1
    `5a7cf9c15` and pre-rebase head `41e55b8ae` failed on macOS, CI Linux passed by font
    metrics. Fixed test-only with a bounded scroll-until-unclipped loop (all
    geometry + accessibility assertions kept); `board.web.test.tsx` 15/15 on
    macOS. Earlier "pre-existing" wording was relative to `8d1056988`, which
    already contained slice 1; corrected here.
    **Settings group press in S5:** the S5 special presses the already-selected
    group (`模型与 Provider`); its assertion is a content change only. Selected
    state movement is verified in slice-2 web evidence
    (`evidence/2026-12-24-s2-settings-nav/report.json`:
    `["模型与 Provider"] -> ["外观与动画"]`) and in the native settings test
    (`selected:技能与插件`).
    **Review gates (5.4 + 审查门禁) stay unchecked** until the parent ticks them
    after confirming the review delta; independent A/B/C review returned MERGE
    (P0/P1 = 0) and the P2/P3 accuracy/hygiene findings are fixed in the
    docs/evidence follow-up commit; `report.json` `review` carries the scope,
    evidence pointers, defect table (P0 0 / P1 0 / P2 1 = P2-s5-01) and
    `reviewDelta`.
