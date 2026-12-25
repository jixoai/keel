# Design — keel-s2-sg-shell (S2 planning)

## 1. Baseline and verified facts (2026-12-20)

- Keel base: `origin/main` `54680d8e` (v0.28.0, includes #537 `sg-v1.5.3` and
  #540 work panel); `third_party/nsh-solid-glass` gitlink is
  `7f7ddfb4ed41f2c2de00afc44df4d7cbae6d4b41` (`sg-v1.5.3`); NSH is `0.10.1`.
  S1 (`91805ce3`, PR #533) already deleted the 2B-1 Button/IconButton/Badge
  visual layer and uses sg as-is; this change does not revisit S1.
- Upstream repository `jixoai/nsh-solid-glass` was cloned and inspected
  read-only:
  - `sg-v1.7.0` is an **annotated tag** (`54a343db0682047ff08bb7987aeac59dec2a3d21`)
    peeling to commit `66ab97244fd94f1df0b4664a00fb00663d4b9771`, which is the
    current main HEAD ("chore(release): archive sg-v1.7.0 OpenSpec changes").
  - PR #74 (`feat/sg-immersive-appshell`, merged 2026-12-19T17:23:58Z at
    `5eb9beaa81273fd06102965cc0cd7cfe5fdd5032`) is contained in that tag:
    commits `ae43bdc` (immersive `AppShell` `fullBleed`/`topBar` + `PanelTabs`
    status/tooltips), `6aea82d` (review fixes), `5eb9bea` (re-review P1 fixes)
    and `66ab972` (release archive).
  - `sg-v1.6.0` peels to `f709e9f0a784516682a049c3d891736751aef043`
    (`UnifiedShell` added in `sg-v1.6.0`; `AppShell`/`NativeShell` unchanged).
  - `sg-v1.7.0` `src/sg/version.ts` has `SG_VERSION = "1.7.0"`; `src/sg/index.ts`
    exports `AppShell`/`NativeShell`/`UnifiedShell`, their prop types and
    `window.ts` helpers.
  - `src/sg/native-shell.tsx` at `sg-v1.5.3` already has `contentMode`
    (`"scroll"|"fill"`), `secondaryNav`, `onAppearanceChange`, `statusBar`,
    `mobileNav`/`mobileNavMax`, `railFooter`, `headerMeta`/`headerActions` and
    `sidebarBlur`. Those props exist there, but **`sg-v1.7.0` is the S2
    baseline for every slice**: `scripts/lint-solid-glass.mjs` ships only in
    `sg-v1.7.0` (`sg-v1.5.3` has no such script, so running it there yields
    MODULE_NOT_FOUND), and `sg-v1.7.0` adds `AppShell`
    `fullBleed`/`topBar`/`topBarPlacement` and `PanelTabs` support required by
    S2-D. The bump is a separate prerequisite dependency change/PR; no slice
    claims a lint gate on `sg-v1.5.3`.
- Current Keel shell inventory (all read from `origin/main`):
  - `web/App.tsx`: global `<SystemBar />` above `<Routed />`; root
    background/material via `installWindowMaterial()` and
    `shellWindowSurface(currentShellHost())`; root overlays (`NoticeToasts`,
    `DeleteConfirm`, `ShareDialog`, `BotDialogs`, `FreezeDialog`,
    `SessionModelPicker`, `SystemBarOverlays`, `CommandPalette`); boot
    restores `keel:appearance`, `keel:shell:primary-nav-collapsed`, side-pane
    and sound preferences.
  - `web/src/screens/system-bar.tsx`: 52px (`workshop.systemBarHeight`)
    `nsh/base` `TitleBar`, brand (`BrandMark`/`KeelMark`), breadcrumb,
    connection badge, plugin top-band slot, sound dropdown, notifications,
    theme toggle, settings door (plugins/kit), command palette, and fallback
    window controls; `SystemBarOverlays` holds notification/sound dialogs.
  - `web/src/screens/books/shell.tsx`: `BooksChrome` wraps workspace and books
    chapters with `PrimaryNav` (208px, 168px narrow floor, 6 kicker + rows +
    footer settings), content, and mobile `BottomBar` (3 entries + `More`,
    `MOBILE_PRIMARY_MAX=3`; settings is the first overflow entry). It also
    syncs `identityStream`/`botAccess` effects. `Paper`, `IndexColumn`,
    `SummaryBand`, `BackToIndex` are content helpers used by chapters.
  - `web/src/screens/books/nav-model.ts` / `nav-state.ts`: `PRIMARY_NAV` table
    (`workspace`, `board`, `teams`, `settings`), capability gates,
    `MOBILE_PRIMARY_MAX=3`, collapse preference key
    `keel:shell:primary-nav-collapsed`.
  - `web/src/ui/kit/layout/workspace-shell.tsx`: `WorkspaceShell` header
    (`WorkspaceHeader` in `App.tsx`), `Sidebar` (264px default/min, 50% max,
    4/6px collapse strip, material, width persistence), `ResizablePanelGroup`,
    main (min 320), optional `SidePane` (45%, min 240, max 560), single-column
    drawer ≤767, auto-collapse conversation <480 / <360, `workspace-shell`
    testIDs and header material.
  - `web/src/ui/kit/layout/sidebar.tsx`, `resizable.tsx`, `resizable-pane.tsx`:
    custom splitter/handle chrome, keyboard/grip/persistence, and the
    settings `ResizablePane` three-column container.
  - `web/src/screens/settings-frame.tsx`: `SettingsFrame` with `GroupRail`,
    `SectionRail`, `ResizablePane` at ≥1280, group rail + `SectionTabs` at
    768–1279, one-column phone master-detail; content card with Keel glass
    chrome. `web/src/ui/kit/layout/settings-shell.tsx` is a legacy 68/268 rail
    with **zero product callers** (only kit manifest/preview).
  - `web/src/desktop/window-material.ts`: `installWindowMaterial()` calls
    `currentWindow().set({ transparent, backdrop })` at boot based on Keel's
    `materials.ts` plan; `web/nsh.json` has
    `window.titleBar: { style: "hidden", height: 48, controlsOffset: {x:8,y:16} }`
    and no `transparent` field (S2-A keeps the window opaque and changes the
    hidden height to 44 + `controls: "system"`).
  - `web/src/screens/settings.tsx` mounts `SettingsFrame`; `web/kit/KitGallery.tsx`
    and `web/kit/ComponentsPreview.tsx` draw their own gallery/review chrome;
    `web/kit/preview/shell-preview.tsx` is a preview-only five-layer simulator.

## 2. Upstream shell API evaluation

Source references: `nsh-solid-glass/src/sg/layout.tsx` (`AppShell`,
`AppShellProps`, `ShellItem`, `ShellLabels`, `FloatingPanels`),
`src/sg/native-shell.tsx` (`NativeShell`, `NativeShellProps`,
`NativeShellSecondaryNav`, `SecondaryNavItem`), `src/sg/unified-shell.tsx`
(`UnifiedShell`, `UnifiedShellProps`), `src/sg/window.ts` (`APP_BAR_HEIGHT=44`,
`windowBarHeight`, `toolbarControlInset`, `titleBarRoom`),
`src/sg/version.ts`, and `INTEGRATION.md` §§1–4/7–8.

| Shell | Version | Layout / contract | Keel fit |
|---|---|---|---|
| `NativeShell` | present by `sg-v1.5.3` (v1.4 workspace options); unchanged in `sg-v1.7.0` | Two adjacent native `TitleBar` panes (sidebar band with traffic lights + toolbar band ending at caption buttons); grouped ~192pt sidebar with brand/search/collapse; windows horizontal nav strip; narrow-desktop drawer; phone bottom bar (`mobileNavMax`, More sheet); `items/activeId/onNavigate/brand/title/subtitle/headerMeta/headerActions/toolbarLeading/toolbarActions/toolbarSearch/railFooter/sidebarHeader/sidebarSearch/languageControl`; `contentMode:"scroll"|"fill"`; `secondaryNav`; `statusBar`; `onAppearanceChange` + built-in `appearanceToggle`; `labels`; `nativeGlass`; `sidebarBlur*`; optional `floatingCanvas`/`floatingPanels`. **Constraints:** no `onCollapsedChange`/controlled collapse; no right-pane slot except floating panels; `railFooter` is only a content slot above the appearance toggle (no selectable/active-state nav-footer item); no dedicated plugin top-band slot; no app-drawn window-control fallback; mobile toolbar hides `headerMeta`/`toolbarActions`/`toolbarSearch` and the phone More sheet contains only `headerMeta` + nav list (not `headerActions`/`toolbarActions`); scroll mode wraps children in an auto-height `View` (it does not provide a bounded flex height); desktop `forceMobile={false}` overrides sg's own non-desktop mobile detection; built-in collapse/appearance controls are icon-only (`circleButton`/`appearanceButton` label only when full). | **Selected for product** (native macOS/Windows, web browser and TUI): closest match to Keel's system-bar + primary rail + mobile 3+More + content columns; split titlebar/traffic-light handling and native material are already in the contract; supports `secondaryNav` for settings and `contentMode="fill"` for full-height content. Use **classic** (`floatingCanvas` false) to avoid changing the product's flat chrome and to keep the right status pane/content behavior. |
| `AppShell` | present by `sg-v1.5.3`; `sg-v1.7.0` adds `contentMode:"padded"|"fullBleed"`, `topBar` (JSX or `(activeId)=>JSX`), `topBarPlacement:"center"|"replaceTitle"` | Full-width `TitleBar`; glass rail 232/64 (drawer 264); one scrolling content region; bottom status dock + ramp (`statusLeft`/`statusRight`/`showStatusDock`); `railFooter`, `appearanceToggle`/`onAppearanceChange`, `languageControl`, `renderPage`, `floatingCanvas`/`floatingPanels`. No `secondaryNav`, no phone bottom tabs (rail/drawer model). | **Selected for gallery/preview hosts** (`/kit` `KitGallery`, `ComponentsPreview` default/canvas review modes): persistent rail + status dock is the intended dev-tool/gallery shell; v1.7.0 `fullBleed`/`topBar` let preview own its scrolling/canvas without double scroll. Not the product shell: no native split titlebar/sidebar band, no `secondaryNav`, status dock would add a row Keel does not have. `?mode=shell` is a separate preview-only `ShellCanvasApp` entry rendering the old `ShellPreview` five-layer simulator; it is not an AppShell claim in S2. |
| `UnifiedShell` | `sg-v1.6.0`+ only | No full-width top-bar band: full-height 240pt sidebar (or overlay below 760), strictly binary collapse, native `TitleBar` panes floating over sidebar/main, internal `mainBar`; provides `brand`/`title`/`subtitle`/`toolbarLeading`/`headerActions`/`headerMeta`, `sidebarHeader`/`sidebarSearch`/`railFooter`/`languageControl`/`appearanceToggle`/`onAppearanceChange`/`defaultCollapsed`/`onCollapsedChange`/`renderPage`/`labels`/`nativeGlass`, same `ShellItem` contract. Lacks `toolbarActions`/`toolbarSearch`, `secondaryNav`, `statusBar`, `contentMode` fill/fullBleed (main is always scroll), and mobile bottom nav (`mobileNav`/`mobileNavMax`); `headerMeta` is hidden on narrow widths. | **Not selected.** Keel needs `secondaryNav` (settings groups), `contentMode="fill"` (full-height workspace/settings/board/chapters), a full-width top-bar band for plugin top-band/global system actions/workspace header, and the phone 3-tab+More bar; `UnifiedShell` lacks all four, and its 240pt binary sidebar does not match Keel's 192pt grouped sidebar + inner columns. It has more header/sidebar slots than previously noted and `onCollapsedChange` (an API precedent for NativeShell's collapse gap), but those do not offset the missing contracts. |

**Window title bar and material (INTEGRATION.md lines 604–627, 696–704; corrected for pinned nsh 0.10.1):**

- Keel keeps an **opaque** hidden-title-bar window (no `transparent: true`):
  ```json
  {
    "window": {
      "titleBar": { "style": "hidden", "height": 44, "controls": "system" }
    }
  }
  ```
  nsh 0.10.1's Windows platform treats `transparent: true` as **frameless**
  (`WS_POPUP`, no `WS_CAPTION`, `hidden_title_bar()` false): system caption
  buttons and `titleBar()` area disappear. Without `transparent`, a hidden
  title bar with `controls: "system"` enters the `!frameless && hidden` branch:
  Windows nsh draws the system caption buttons over the app and reports
  `titleBar().right`; macOS keeps the traffic lights and
  `FullSizeContentView`. sg's `behindWindow`/Windows blur materials need a
  transparent window; with an opaque window the sg shell only paints its
  token/fallback fills when the consumer passes `nativeGlass={false}` (without
  it macOS/Windows/iOS take the transparent-root nativeGlass branch and the
  sidebar has only the OS window background; INTEGRATION §5). Keel passes
  `nativeGlass={false}` on `NativeShell`; verified visually in web evidence;
  native host material remains a documented/window-verification gap.
- **Do not set `titleBar.controlsOffset`** when using either layout: both
  shells measure the runtime's `titleBar().left` / `titleBar().right` and
  reserve the room from the pane owning each edge (`NativeShell`'s sidebar band
  owns the macOS traffic lights; its toolbar band ends at the Windows caption
  buttons).
- `transparent: true` was sg's recommendation for macOS `behindWindow` sidebar/rail
  material and Windows 11 system blur; it is **not** used in Keel because on
  pinned nsh 0.10.1 it makes the Windows window frameless and removes caption
  buttons and `titleBar()`. The sg shell's fallback fills carry the sidebar in
  an opaque window only with explicit `nativeGlass={false}` (S2-A follow-up:
  App.tsx passes it; without it the sidebar would have only the OS window
  background, not a token fill); native material parity is a recorded follow-up.
- `NativeShell` uses `windowBarHeight(desktop, titleBar().height, insets().top)`
  with `APP_BAR_HEIGHT = 44`; the existing Keel `48` height + `controlsOffset`
  is replaced by this contract in S2-A.

## 3. Selection decision

| Host / surface | Shell | Reason |
|---|---|---|
| NSH native desktop (macOS/Windows), product | `NativeShell` (classic) | Native split `TitleBar` + sidebar vibrancy/traffic-light band + Windows caption handling; grouped sidebar, `items`, `secondaryNav`, `contentMode="fill"`, `statusBar`, mobile/touch modes; `nativeGlass` default handles macOS/Windows materials and web fallback. |
| Web browser (product) | `NativeShell` (classic) | `NativeShell` explicitly supports fallback backends (token fill + `backdropFilter` for sidebar/panels); using the same shell preserves one IA across desktop/web/TUI. `AppShell` would add a status dock and a different titlebar/rail model. |
| TUI (`--target tui`, product) | `NativeShell` (terminal branch) | `NativeShell` has terminal branches for bar frame/height. **No label-parity claim:** sg's built-in collapse/appearance controls are icon-only `Btn`s (see §2/§8); Keel content and nav titles keep text labels, and the built-in-control gap is an accepted residual/upstream request, not a pass. |
| Unauthenticated `AuthGate` (web login / native local-admin gate) | **No NativeShell** | Keel renders `AuthGate` as a full-surface root face before any product nav exists: no `items`, sidebar, toolbar, plugin top-band or bottom bar until `store.auth() === "ok"`. This removes the old SystemBar from the login/local-admin gate (declared visual delta) and avoids an empty shell. |
| `/kit` (`route === "kit"`) | `AppShell` in `KitGallery`, **never inside NativeShell** | `web/App.tsx` `NotPlugins` currently renders `<KitGallery />` directly. S2-A makes `route === "kit"` bypass `NativeShell` (App renders `<KitGallery />` directly; temporary bare page until S2-D); S2-D makes `KitGallery` own the `AppShell` host. No double shell. |
| `ComponentsPreview` default / `?mode=kit` / `?mode=canvas` | `AppShell` | Dev-tool/gallery surface with persistent rail and status dock; `sg-v1.7.0` `contentMode="fullBleed"`/`topBar` fit review content. `mode=kit` returns `KitGallery` without nesting a second AppShell. Not product IA. |
| `?mode=shell` (`ShellCanvasApp`) | **Preview-only, not AppShell** | A separate preview-canvas entry (`web/kit/preview/canvas/shell-app.tsx`) renders the old `ShellPreview` five-layer simulator. It is not part of `ComponentsPreview` mode handling, is not re-skinned in S2, and is not included in AppShell acceptance; S3/S4 residual. |
| `ShellPreview` internal layers | Not re-skinned in S2 | Preview-only five-layer model is a specimen; left for S3/S4 review (recorded non-goal). |

**As-is rule (Owner 2026-12-19):** all shell chrome, rail rows, selected pills,
topbar bands, mobile bar, menus and text metrics come from pinned sg
components. Keel may pass slots/content, data props, labels, accessibility and
persistence callbacks and may keep business content columns, but MUST NOT add
Keel surface/ink/hover/geometry overrides around or inside sg shell
components. `web/theme.solid-glass.json` remains the stock sg theme; no color
override returns.

**Version/pin decision:** `sg-v1.7.0` is tagged and verified, so S2 does not
wait for a tag. The pin bump `sg-v1.5.3 → sg-v1.7.0`
(`66ab97244fd94f1df0b4664a00fb00663d4b9771`) must be a separate dependency
change/PR (with NOTICE + smoke `SG_VERSION` update) and is a **precondition
for every S2 slice** (A/B/C/D): `scripts/lint-solid-glass.mjs` exists only in
`sg-v1.7.0` (running it on `sg-v1.5.3` fails MODULE_NOT_FOUND), and S2-D's
`AppShell` `fullBleed`/`topBar` requires v1.7.0. Never pin an untagged `main`.

## 4. Keel → sg mapping table

### 4.1 Slots at a glance

| Keel surface | sg target (NativeShell unless noted) | Notes |
|---|---|---|
| Global top bar / window drag / brand / plugin top-band / actions | `NativeShell` toolbar (`brand`, `title`, `subtitle`, `headerMeta`, `headerActions`, `toolbarLeading`, `toolbarActions`, `toolbarSearch`) + sidebar brand row | No custom `TitleBar`, no `SystemBar`; native two-pane titlebar owns drag/caption insets. Mobile toolbar hides `headerMeta`/`toolbarActions`/`toolbarSearch`; the phone More sheet includes ONLY `headerMeta` + nav list (not `headerActions`/`toolbarActions`). Put mobile-reachable non-critical actions in `headerMeta`, keep `headerActions` minimal, reserve `toolbarActions`/`toolbarSearch` for desktop-only extras; count the built-in 31pt appearance circle in 390 width budget. |
| Primary navigation (Workspace/Board/Teams/Settings) | `NativeShell` `items`, `activeId`, `onNavigate`, `group`, `labels` | `ShellItem` requires `icon` + `group`. `railFooter` is a content slot above the appearance toggle, NOT a selectable/active-state nav item; settings becomes the last item/group (documented delta). |
| Phone primary navigation | `mobileNav`, `mobileNavMax={mobilePrimaryMax(count)}`, `forceMobile={singleColumn() ? true : undefined}` | Preserves 3 daily tabs + More sheet with Settings in the sheet. Do NOT pass explicit `false`: `forceMobile={false}` overrides sg's own `!platform.desktop && (width<600 || compact)` detection. Draft route `hideBottomBar` delta: NativeShell has no hide-bottom-bar-only prop and `mobileNav={false}` disables mobile mode entirely, so the draft page keeps the bottom bar (accepted delta; content must stay non-overlapping). |
| Auth gate | **Outside NativeShell** | `AuthGate` renders as the root full-surface face when `store.auth() !== "ok"`: no items/sidebar/toolbar/bottom bar/plugin top-band; root theme background; native local-admin and web login faces unchanged. |
| `/kit` route | **Outside NativeShell**; `KitGallery` owns `AppShell` in S2-D | `App.tsx` `route === "kit"` bypasses NativeShell and renders `<KitGallery />` directly (temporary bare page in S2-A, AppShell host in S2-D); no NativeShell + AppShell nesting. |
| Workspace session list (`WorkNavigation`) | Content column inside `NativeShell` `contentMode="fill"` | **Not** `secondaryNav`: WorkNavigation is a rich business composite (modes/search/filters/rosters/projects). |
| Workspace main conversation / draft / employee detail | `NativeShell` content (`contentMode="fill"`) | All product NativeShell routes use `fill` during S2: page owns its scroll/columns; no outer `Scroll`/padding (`native-shell-scroll` absent, `native-shell-fill` present). |
| Workspace right status pane (`SessionStatusPane`) | Optional third content column inside fill page | NativeShell has no right-pane slot; content owns optional pane, toggle and auto-collapse. |
| Workspace header (title/state/model/share/side-pane toggle/back) | `title`, `subtitle`, `headerMeta`, `headerActions`, `toolbarLeading` | `headerActions` is a minimal critical set (session model chip; owner-only share; side-pane toggle only when >1024; built-in appearance circle counted). Desktop run-state/model facts/context in `headerMeta` (phone More keeps `headerMeta`; desktop-only breadcrumb gated `!isMobile()`). Exact assignment in §4.2 and S2-C. |
| Settings group/section navigation | `NativeShell` `secondaryNav` (groups) + content-internal section tabs | Desktop shows primary sidebar + settings groups secondary column + content; phone hides `secondaryNav` and keeps groups/sections reachable in content. Added in S2-B, not S2-A. |
| Settings content card / rails | `NativeShell` content (`contentMode="fill"`) / secondary column | Remove `ResizablePane` rails and custom card material chrome in S2-B; layout change is explicit (data/permission behavior preserved). |
| Full-height content / scroll ownership | All product `NativeShell` routes use `contentMode="fill"` in S2 | sg `scroll` mode renders children in an auto-height `View` (no `flex:1`/bounded height), collapsing `SettingsFrame`/`ResizablePane`, `board/page`, `Paper` chapters, workspace and other `flex:1`+internal-`Scroll` pages. `AppShell` gallery/preview uses `contentMode="fullBleed"` for the same reason. Pages keep owning their internal scroll; do not use scroll mode until a page is refactored and verified. |
| Status row | `NativeShell` `statusBar` **unused** in S2 | Keel has no existing bottom status row; do not invent one. Gallery/preview AppShell uses status dock for counts. |
| Workspace auto-collapse | NativeShell owns sidebar collapse; content owns right-pane auto-collapse | Sidebar <360 auto-collapse cannot be driven without controlled-collapse API; recorded residual. |
| Window / material | `web/nsh.json` hidden 44 + `controls: "system"`, opaque (no `transparent`); NativeShell view materials fallback | Remove `installWindowMaterial()` and custom window controls; no `controlsOffset`; system caption buttons stay the platform's (nsh draws Windows captions on an opaque hidden bar). |
| Root overlays | Siblings at app root, not shell slots | `CommandPalette`, notification/sound panels, toasts, delete/share/bot/freeze/model dialogs unchanged; still render for unauthenticated gate as today. |

### 4.2 File/component mapping

| Keel file/component | Current role | sg target / prop | Disposition |
|---|---|---|---|
| `web/App.tsx` | Global `SystemBar` + routes + overlays; boot restore; root material/background | App root structure: `Head` + overlays; if `auth !== "ok"` render `<AuthGate />` **outside any shell**; once authenticated, if `route === "kit"` render `<KitGallery />` directly (no NativeShell; S2-D makes KitGallery own AppShell), else render one `NativeShell` around route content with `items`, `activeId={store.route()}`, `onNavigate`, `title`/`subtitle`, `brand` (`logo` can carry `KeelMark`), `labels`, `headerMeta`, `headerActions`, `toolbarLeading`, **`contentMode="fill"` for all wrapped routes** (no `scroll` mode), `mobileNav`, `mobileNavMax={mobilePrimaryMax(count)}`, `forceMobile={singleColumn() ? true : undefined}`, `defaultCollapsed` (after pre-mount restore), `appearanceToggle`, `onAppearanceChange={applyAppearance}`, `contentMaxWidth`, `children`. `secondaryNav` is NOT passed in S2-A; it is added in S2-B for settings; workspace header/fill content is finalized in S2-C. Route `If`s, boot restores and root overlays stay; delete custom root material/background and `installWindowMaterial` call. `hideBottomBar` draft delta: NativeShell bottom bar remains on workspace draft at ≤767 mobile (no hide-only prop; `mobileNav={false}` disables mobile mode); verify no overlap. Risk: global sidebar appears on settings during S2-A (temporary until S2-B); AuthGate has no shell chrome (declared visual delta). |
| `web/src/screens/system-bar.tsx` | 52px `TitleBar` chrome: brand, breadcrumb, connection notice, plugin top-band, actions, window controls; overlays | `brand`/`logo`; route/session `title`/`subtitle`; **`headerMeta`** ← `PluginTopPanels` + `ConnectionNotice` + non-critical mobile-reachable global actions (sound menu, notifications, command palette, settings door on plugins/kit) + desktop-only breadcrumb/context wrapped in `If when={!isMobile()}`; **`headerActions`** ← minimal critical workspace controls (session model chip, owner-only share, side-pane toggle only when >1024; built-in appearance circle counted in 390 budget); `toolbarLeading` ← workspace back/context in single column; `toolbarActions`/`toolbarSearch` desktop-only extras if any; built-in `appearanceToggle` replaces custom theme button | Delete `SystemBar`, custom `TitleBar`, `BrandMark` wrapper, `SystemBreadcrumb` chrome, `WindowControls`/`WindowButton`, `windowControlsAvailable`, bar insets/material; keep `systemBarConnectionNotice` pure projection (move/update tests) and `SystemBarOverlays`/NotificationPanel/SoundSettingsDialog at root. Extract reusable header slot elements to a small Keel content module (e.g. `app-chrome.tsx`) if needed; no style overrides. S2-A. **Mobile rule:** `NativeShell` hides `headerMeta`/`toolbarActions`/`toolbarSearch` on phone toolbar; phone More sheet shows only `headerMeta` + nav list, so NEVER put mobile-needed actions in `toolbarActions`/`toolbarSearch`; mobile-reachable non-critical actions belong in `headerMeta`; `headerActions` must be minimal and fit 390 with appearance circle; desktop breadcrumb/context must be conditionally omitted on phone (`isMobile()`) so it does not appear in More. |
| `web/src/screens/system-bar-metrics.ts` | titlebar room / window-control availability | None; NativeShell reads `titleBar().left/right` and owns two `TitleBar` panes | Delete with the custom bar/window controls in S2-A; remove/update its tests; no app-drawn controls. |
| `web/src/screens/books/plugin-top-panels.tsx` | `BrandMark`; `PluginTopPanels` + `keel.ui.top-band` slot | `brand.logo` ← `KeelMark`; `PluginTopPanels` rendered in `headerMeta` (desktop toolbar; compact overflow popover; phone More sheet). Desktop-only breadcrumb/context is separate and `!isMobile()`-gated | Keep plugin registry/contribution contract and testIDs (`books-top`, `plugin-top-panels`, `plugin-top-band-*`); remove Keel panel styling if it is shell chrome (panel node styling is plugin contribution); no blank panel when empty. Verify plugin contribution reachable on phone via More without mixing desktop breadcrumb context. S2-A. |
| `web/src/screens/books/shell.tsx` | `PrimaryNav`, `PrimaryNavRow`, `BottomBar`, `BooksChrome`, side effects; `Paper`/`IndexColumn`/`SummaryBand`/`BackToIndex` | Nav rows → NativeShell `items`/sidebar; `BottomBar` → `mobileNav`/`mobileNavMax={mobilePrimaryMax(count)}`; `BooksChrome` wrapper → NativeShell content; `Paper`/`IndexColumn` etc. remain content | Delete `PrimaryNav`/`BottomBar`/`BooksChrome` and their row/rail/tab styles; move `identityStream`/`botAccess` sync effects to App/root; keep `openPrimaryNavEntry`/content helpers. S2-A. No Keel accent rail/selected pill remains. `hideBottomBar` (App passes `hideBottomBar={workDraft.botId() !== null}`; old shell hid phone BottomBar on draft): NativeShell has no hide-bottom-bar-only prop and passing `mobileNav={false}` would turn off mobile mode/drawer at 390, so draft page keeps NativeShell bottom bar as an accepted delta; ensure draft panel scroll/buttons stay above the bar (no overlap) and add to S2-A/C acceptance. |
| `web/src/screens/books/nav-model.ts`, `nav-state.ts` | One nav table, capability keys/features, mobile 3+More partition, collapse persistence | Adapter `primaryNavItems(): ShellItem[]` (`id/title/icon/group`, labels via `t()`), `openPrimaryNavEntry`; visibility predicate unchanged; `mobileNavMax={mobilePrimaryMax(count)}`; `forceMobile={singleColumn() ? true : undefined}`; `defaultCollapsed` from `keel:shell:primary-nav-collapsed` | Keep one table + capability gates; add `group` (e.g. main items + settings group) because sg `ShellItem.group` is required; `railFooter` exists only as content slot, not selectable nav footer, so settings stays last item/group; delete obsolete partition/toggle/narrow helpers once consumers are updated; retain restore read for `defaultCollapsed`, but **restore must complete before NativeShell's first mount** (NativeShell initializes its `pinned` signal from `defaultCollapsed` once; gate shell render on a `navPreferenceRestored` signal, and test stored `"1"` at launch); write-through toggle cannot persist (NativeShell has no `onCollapsedChange`; residual). `forceMobile` must be omitted (`undefined`) when singleColumn is false so sg's default narrow non-desktop detection still applies; explicit false suppresses it. S2-A. |
| `web/src/desktop/window-material.ts` | Applies Keel window material plan via `currentWindow().set` at boot | None; `nsh.json` opaque hidden title bar; sg view-level `macos`/`windows`/`ios` materials fall back on an opaque window | Delete `installWindowMaterial`/import in S2-A; verify web fallback; macOS vibrancy/Windows 11 blur require a transparent window and are recorded as native host gaps (pinned nsh makes transparent Windows frameless). |
| `web/nsh.json` | hidden `titleBar` height 48 + `controlsOffset`; no `transparent`; stock theme | `window: { titleBar: { style:"hidden", height:44, controls:"system" } }` (opaque; no `transparent`), no `controlsOffset`; keep theme/capabilities | S2-A; cite INTEGRATION lines 604–627/696–704; update docs/specs/tests that pinned 48/controlsOffset. `web/kit/nsh.json`/preview canvas window config in S2-D if native preview run. |
| `web/src/ui/kit/layout/materials.ts` | Keel material plan for nav/topbar | Not used by product shell; sg owns shell materials | Remove imports from product shell files in S2-A/B/C; keep helper only for preview-only `shell-preview` until S4 (or migrate preview); update `materials.test.ts` source-call guard. No Keel `resolveShellMaterial` overrides on sg shell. |
| `web/src/ui/kit/layout/workspace-shell.tsx` | `WorkspaceShell` three-column chrome, header, sidebar, side pane, auto-collapse, material; `ShellColumn` | NativeShell `contentMode="fill"` page; header content → NativeShell toolbar slots; content page owns WorkNavigation/main/SessionStatusPane columns | S2-A keeps `WorkspaceShell` inside NativeShell **fill** content temporarily (bounded height preserved); S2-C deletes `WorkspaceShell`/`ShellColumn`/`SidePane` shell chrome and moves header content to slots; right-pane auto-collapse/toggle retained in content; sidebar <360 auto-collapse and custom collapse strip lost (residual); no custom material/header chrome. Cleanup includes kit manifest/preview/registry/pages/fixtures (see §4.3). |
| `web/src/ui/kit/layout/sidebar.tsx` | Workspace session sidebar `ResizablePanel` + collapse strip + material + width persistence | WorkNavigation stays content column inside fill; width/split via kept content `resizable.tsx` (or content columns) | S2-C deletes `Sidebar`/`SidebarCollapseStrip` custom chrome; preserve session-list width behavior if content split kept; NativeShell sidebar is primary nav only. Cleanup includes `sidebar-collapse-affordance.fixture/test`, kit preview/registry (see §4.3). |
| `web/src/ui/kit/layout/resizable.tsx`, `resizable-pane.tsx` | Split wrappers over nsh/base; settings 3-column container | Settings rails removed in S2-B; workspace content columns keep `resizable.tsx`; `resizable-pane.tsx` keeps only its pure width policy | S2-B deletes the `ResizablePane` component, its fixtures/container tests/kit manifest/preview entries; `resizable-pane.tsx` remains policy-only because `workspace-shell.tsx`/`sidebar.tsx`/`App.tsx` still import its breakpoints and clamps until S2-C. S2-C keeps `resizable.tsx` as a content-only utility (not sg chrome; deletion review in S4). Risk: Keel handle band styling remains in workspace content; if Owner requires zero old kit styling in S2-C, replace with raw `nsh/base`/Scroll columns and record the resize behavior delta. |
| `web/src/screens/settings-frame.tsx`, `settings.tsx`, `settings-nav.ts` | `SettingsFrame` group rail + section rail + `ResizablePane`/content card; 768/1280 branches; phone master-detail | NativeShell `secondaryNav` ← groups (`{id,title,icon,activeId,onNavigate}` with the column `accessibilityLabel`; Vision P2 removed row `detail` and the visible column `title`; selecting group opens default section); sections ← content-internal `SectionTabs`; content ← current section/home/tabs/breadcrumb/back inside `contentMode="fill"` | S2-B keeps `settings-nav.ts` single source, URL deep links, permission gates, data/back semantics; removes GroupRail/SectionRail/ResizablePane/card/glass chrome and 3-column branches; global primary sidebar remains visible; phone secondaryNav hidden → content home groups/back preserved. **Layout explicitly changes** at 1280 (global sidebar + groups secondary column + tabbed content; no separate section rail/card); data/permission behavior unchanged, layout change declared and vision-reviewed. |
| `web/src/ui/kit/layout/settings-shell.tsx` | Legacy 68/268 rail + card; zero product callers (kit gallery/preview only) | None | S2-B deletes file/export + `layout/index.ts` exports + kit manifest/preview manifest/tags/composites/type entries/generated registry (`gen-registry`) + `components-canvas` branch + pages coverage notes; update `ComponentsCanvas`/preview tests; record in PR (§4.3). |
| `web/src/screens/work-navigation.tsx`, `session-status-pane.tsx` | Workspace list and status pane business composites | Content columns inside NativeShell `contentMode="fill"`; not `secondaryNav` | Keep behavior/component styles (business content, not sg shell); ensure independent scroll owners; single-column list remains main content; no change in S2-A/B. |
| `web/src/screens/books/chapters.tsx`, `identity.tsx`, `records.tsx`, `teams.tsx`, `common.tsx` | Chapter content via `Paper`/`IndexColumn`; `BooksChrome` wrapper/effects | Content inside NativeShell `contentMode="fill"`; `Paper`/`IndexColumn` remain content | Remove `BooksChrome` usage; preserve routes/permissions/gates and `Paper` content; non-primary routes (identity/records) pass explicit `title` because they are not items. Update Books/Board harnesses that wrap `BooksChrome`. S2-A. |
| `web/src/screens/system-bar.tsx` overlays; `command-palette.tsx`; `auth-gate.tsx` | Root overlays; global CommandPalette; web login/native local-admin gate | Overlays stay root siblings; `AuthGate` renders **outside NativeShell** as the full-surface root face when `store.auth() !== "ok"` (no items/sidebar/toolbar/bottom bar/plugin top-band); authenticated routes use NativeShell except `kit` bypass | Keep `CommandPalette` root overlay and `SystemBarOverlays`; verify login/local-admin gate at 390/1280/web/native with root theme background and centered card (no shell chrome); record removal of old SystemBar from login as declared delta; no behavior change to auth semantics. S2-A. |
| `web/src/ui/appearance.ts` | `applyAppearance` persists `keel:appearance`; `restoreAppearance` boot | NativeShell `appearanceToggle` + `onAppearanceChange={applyAppearance}`; remove custom SystemBar theme action | Verify toggle persists and drives `setColorScheme`; light/dark evidence; no color override. Note built-in appearance control is icon-only in collapsed/mobile/toolbar paths (TUI known gap §8). S2-A. |
| `web/kit/KitGallery.tsx` | Custom gallery Header + groups + Scroll (product `/kit`) | `AppShell`: `items` = `KIT_GROUPS` (id/title/icon/group), `activeId` group state, `onNavigate` scroll/filter, `contentMode="fullBleed"`, `showStatusDock` + `statusLeft`/`statusRight` inventory/theme counts, `brand`/`title`/`labels`, `appearanceToggle`+`onAppearanceChange` | S2-D; keep inner kit cards/content for S3; `/kit` route stays outside NativeShell (`App.tsx` renders `<KitGallery/>` directly); KitGallery itself owns AppShell so there is no double shell; tests/gates. |
| `web/kit/ComponentsPreview.tsx`, `web/kit/App.tsx`, `web/kit/KitGalleryHarness.tsx`, `web/kit/preview/**` | Review host; `ComponentsPreview` handles default/`mode=kit`/`mode=canvas`; `?mode=shell` is separate `ShellCanvasApp` entry rendering `ShellPreview` preview-only layers | `AppShell` host for ComponentsPreview default/canvas modes: `items` = `PREVIEW_SECTIONS` (+ `all`), `activeId=sectionFilter`, `onNavigate=selectSection`, `contentMode="fullBleed"`, `topBar`/`topBarPlacement` (v1.7.0) for review controls if needed, status dock counts; `mode=kit` renders `KitGallery` (no nested AppShell); `?mode=shell` (`ShellCanvasApp`/`ShellPreview`) remains preview-only, not AppShell, not part of S2-D acceptance | S2-D; requires `sg-v1.7.0`; preserve manifest/generated registries/import boundaries/pages-coverage; `web/kit/nsh.json` window config if native evidence; `ShellPreview`/`?mode=shell` shell layers not migrated (S3/S4 residual) and explicitly excluded from AppShell-as-is claim. |
| `web/src/screens/board/harness.tsx`, `books/*.harness.tsx`, `web/src/embed/chat-view.harness.tsx` | Harnesses mounting `BooksChrome`/`WorkspaceShell` | Use the NativeShell/content wrapper per slice (or keep testing component directly) | Update harnesses/tests in each slice; no production behavior change. |
| `web/src/open-intelligent/**` | Vendored catalog / plugin UI | Not touched | Out of S2 scope; S3/S4 or separate. |

### 4.3 Selector/i18n migration and deletion cleanup

**No per-row shell testIDs.** NativeShell has stable container/interactive IDs
(`native-shell`, `native-sidebar`, `native-sidebar-nav`, `native-secondary-nav`,
`native-secondary-nav-scroll`, `native-mobile-nav`, `native-more-panel`,
`native-drawer`, `native-nav-strip`, `native-toolbar`, `native-shell-title`,
`native-shell-subtitle`, `native-sidebar-header`, `native-toolbar-brand`,
`native-brand-mark`, `native-shell-fill`, `native-shell-scroll`,
`native-status-bar`), but `navRow`/`secondaryRow`/`mobileTab`/More rows have
**no per-row `testID`** (`native-shell.tsx` lines ~452–500, 895–927, 1143–1156).
They expose `accessibilityLabel`/visible localized text only. Therefore:

- Tests MUST replace old Keel per-item IDs (`books-chapter-*`, `books-settings`,
  `books-tab-*`, `books-more`, `books-more-entry-*`, `books-rail*`,
  `books-tabbar*`, `settings-group-*`, `settings-section-*`,
  `settings-groups`/`settings-sections`) with sg container IDs plus localized
  label/text/role selectors (e.g. `id:native-sidebar >> label:工作`,
  `id:native-mobile-nav >> label:设置`, `id:native-more-panel >> label:设置`,
  `id:native-secondary-nav >> label:<settings group title>`), and pass a
  complete localized `labels` object (collapseSidebar, expandSidebar, openMenu,
  closeMenu, light, dark, switchToLight, switchToDark, more,
  moreToolbarActions, allPages, close) so shell controls have stable
  localized labels/accessibility names.
- Keel content IDs that remain mounted (`workspace-main`, `workspace-side-pane`,
  `settings-*` content/section IDs, plugin/top-band IDs, overlay IDs) may stay;
  shell container IDs and title/subtitle change to sg IDs. Update i18n test
  expectations (zh-CN/en labels and built-in labels) in the same slice.
- Affected test/harness files from the baseline grep (update per slice; some
  disappear when their component is deleted):
  `web/src/screens/books/books.tui.test.tsx` (69 refs),
  `web/App.tui.test.tsx` (43),
  `web/src/screens/settings-ia.tui.test.tsx` (38),
  `web/src/screens/system-bar.test.tsx` (21),
  `web/src/screens/books/i18n-english.tui.test.tsx` (20),
  `web/src/screens/books/bots-teams.tui.test.tsx` (17),
  `web/src/screens/open-intelligent.tui.test.tsx` (11),
  `web/src/screens/books/table-geometry.tui.test.tsx` (9),
  `web/src/screens/board/board.tui.test.tsx` (8),
  `web/src/plugins/slots.tui.test.tsx` (8),
  `web/src/screens/settings-about.tui.test.tsx` (6),
  `web/src/screens/slice5-tui.evidence.test.tsx` (5),
  `web/src/screens/settings-models.web.test.tsx` (5),
  `web/src/screens/system-bar.tui.test.tsx` (4),
  `web/src/screens/settings-page-gate.test.tsx` (4),
  `web/src/ui/kit/layout/materials.test.ts` (2),
  `web/src/screens/share.tui.test.tsx`,
  `web/src/screens/command-palette.tui.test.tsx`,
  `web/src/screens/books/teams.web.test.tsx`,
  `web/src/screens/books/task-panel.tui.test.tsx`,
  `web/src/screens/board/board.web.test.tsx`,
  `web/src/screens/board/board.i18n.test.tsx`; plus harnesses mounting
  `BooksChrome`/`WorkspaceShell` (`books.harness.tsx`, `board/harness.tsx`,
  `chat-view.harness.tsx`, `run-subagent.harness.tsx`, etc.).
- **Deletion cleanup is part of the slice, not S4:** S2-B deleting
  `settings-shell.tsx` MUST also remove its `layout/index.ts` exports and
  `web/kit/kit-manifest.tsx` entry, `web/kit/preview/preview-manifest.tsx`
  entry/tags/composites/type entries, regenerate
  `web/kit/kit-registry.generated.tsx` (`gen-registry --check`), remove
  `web/kit/preview/components-canvas.tsx` special branch, and update
  `web/kit/preview/pages-coverage.generated.ts`/`.md`; deleting
  `resizable-pane.tsx` also removes `resizable-pane.fixture.tsx`/
  `resizable-pane-drag.fixture.tsx`/`resizable-pane.test.tsx` and preview
  entries. S2-C deleting `workspace-shell.tsx`/`sidebar.tsx` MUST also remove
  `WorkspaceShell`, `SidePane`, `Sidebar`, `SidebarCollapseStrip` and
  related types/constants from `layout/index.ts`/`kit-manifest.tsx`/
  `preview-manifest.tsx`, regenerate the kit registry, update
  `web/kit/preview/components-canvas.tsx` (`WorkspaceShell` branch),
  `web/kit/ComponentsCanvas.test.tsx` where it resolves those sources,
  `web/kit/preview/pages-coverage.generated.ts`/`.md` notes, and delete/retire
  `web/src/ui/kit/layout/sidebar-collapse-affordance.fixture.tsx` +
  `sidebar-collapse-affordance.test.tsx` (the old collapse strip is gone;
  either replace with NativeShell collapse coverage or remove with a recorded
  coverage note). Deleting `WorkspaceShell` also requires updating
  `web/src/embed/chat-view.harness.tsx` and workspace preview/composite refs.
  All slice PRs run `gen-registry --check`, `pages-coverage --check`,
  preview/ComponentsCanvas tests and `web-tests-shards --check`.

## 5. Window / title bar / material plan (S2-A)

- `web/nsh.json`:
  - `window.titleBar = { style: "hidden", height: 44, controls: "system" }`.
  - No `window.transparent` (opaque window; hidden title bar keeps the system
    frame so Windows caption buttons and macOS traffic lights remain).
  - Delete `window.titleBar.controlsOffset`.
  - Keep `theme: "theme.solid-glass.json"`, capabilities, `appearance: "dark"`,
    singleInstance, schemes.
- `NativeShell` renders the two native `TitleBar` panes:
  - sidebar band owns the macOS traffic lights (`titleBar().left`);
  - toolbar band ends before Windows caption buttons (`titleBar().right`);
  - off desktops both are 0 and safe-area top is added.
- Remove Keel `WindowControls`/`WindowButton`/`windowControlsAvailable` and
  `system-bar-metrics.ts`: the platform's native controls are the only
  controls; no app-drawn fake buttons on web/terminal/fullscreen. Existing
  `client-shell` requirements naming the 48pt system bar/`controlsOffset`/
  app-drawn fallback are superseded when S2-A lands (update that base spec in
  S2-A).
- Remove `installWindowMaterial()` and Keel root `shellWindowSurface`
  background: `NativeShell` paints its token/fallback background on every host
  when Keel passes `nativeGlass={false}`; the sg view materials
  (`macos={{ backdrop: { material: "sidebar", blending: "behindWindow" } }}`,
  `windows={{ backdrop: { material: "blur" } }}`, `ios`) still exist inside sg
  but the opaque window + `nativeGlass={false}` takes the token/fallback branch
  (Windows 11 blur needs `transparent: true`, which this slice rejects for the
  frameless caption loss). Evidence must state which hosts were actually
  captured (web only here; macOS/Windows native UNCOVERED) and must not claim
  NativeShell or `controls: "system"` owns the caption buttons.

## 6. Slice plan

Every slice is an independent PR/OpenSpec update with its own evidence and
independent A/B/C axes plus fresh-context vision review; no merge to main from
this planning change. Unless noted, slice acceptance is:

- **Three-axis independent review** (implementer cannot be any axis):
  - **A — security/red team**: route/auth/deep-link/permission/tenant behavior
    unchanged; no new window/host API calls beyond the declared sg contract;
    plugin top-band and webview boundaries unchanged; no secrets/new
    dependencies.
  - **B — functional/link red team**: real role journeys across workspace,
    board, teams, identity/records, settings, plugins, kit, command palette,
    notifications/sound, theme persistence, mobile More, deep links and TUI;
    no dead button/form; five states intact; upstream→downstream links visible.
  - **C — visual/device red team**: 390/768/1024/1440 × light/dark captures,
    no horizontal overflow, scroll owners correct (no nested outer scroll), 44px
    touch targets where applicable, contrast ≥4.5:1, native titlebar/caption
    safe areas, no Keel style overrides on sg.
- **Vision**: independent fresh-context vision reviewer reads generated
  before/after images and states PASS or P1/P2 findings; P0/P1 must be zero
  before any "done" wording.
- **Evidence**: script-generated HTML/JSON report (no hand-written report),
  one row per changed file with before/after images or an explicit allowed
  exemption; `UNCOVERED=0` by the project's changed-file definition; real
  packaged builds for before/after; same fixtures/data/viewport/state;
  `sourceDirtyAtCapture` recorded; no /tmp paths or production writes.
- **sg as-is**: cite Owner's 2026-12-19 rule in every PR; diff has no Keel
  style overrides on sg components; after the `sg-v1.7.0` bump (precondition
  for every slice), run
  `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web`.
  This script is absent in `sg-v1.5.3` (MODULE_NOT_FOUND), so it is not
  claimed on v1.5.3.
- **Scroll ownership**: all product NativeShell routes use
  `contentMode="fill"` during S2; `AppShell` gallery/preview uses
  `contentMode="fullBleed"`; sg `scroll` mode (auto-height wrapper) is not
  used for `flex:1`/internal-`Scroll` pages. Verify no zero-height page, no
  nested outer scroll, and page-internal scrolling at 390/768/1024/1440.
- **Gates/tests**: `nsh check` in `web` and `web/kit`; affected TUI/web suites
  migrated from Keel per-item testIDs to sg shell container IDs + localized
  label/text/role selectors and complete `labels` translations (§4.3);
  `gen-registry --check`, `pages-coverage --check`, `kit-imports`,
  `solid-glass-imports`, `theme-stock-equivalence`, `ui-alignment`,
  `web-tests-shards --check`, `git diff --check`. TUI keeps text labels on
  nav/title/content/More, but does NOT claim visible/addressable labels for
  sg's icon-only built-in collapse/appearance controls (known gap/upstream
  request §8; tests must not assert that unfulfilled parity).

### S2-A — global NativeShell chrome, primary navigation, window config (~15 files)

- **Preconditions**: `sg-v1.7.0` tag verified (done). S2-0 dependency bump
  (`sg-v1.5.3 → sg-v1.7.0`, separate PR) MUST be merged first: it supplies
  `AppShell` v1.7 APIs for later slices and is the only place
  `scripts/lint-solid-glass.mjs` exists; S2-A does not claim the lint gate on
  `sg-v1.5.3`.
- **Scope**: `App.tsx` root structure: `AuthGate` outside any shell when
  unauthenticated; authenticated `route === "kit"` bypasses NativeShell and
  renders `<KitGallery />` directly (temporary bare page until S2-D; no double
  shell); other authenticated routes render one `NativeShell` with
  `items`/`activeId`/`onNavigate`/`title`/`subtitle`/`brand`/`labels`/
  `headerMeta`/`headerActions`/`toolbarLeading`, **`contentMode="fill"`** for
  every wrapped route, `mobileNav`, `mobileNavMax={mobilePrimaryMax(count)}`,
  `forceMobile={singleColumn() ? true : undefined}`, `defaultCollapsed`
  (pre-mount restore), `appearanceToggle`/`onAppearanceChange`. Do NOT pass
  `secondaryNav` in S2-A (settings secondaryNav lands S2-B); settings/workspace
  keep their existing content mounted inside fill until S2-B/C. `system-bar.tsx`
  split/deletion + overlay retention + `app-chrome` action/plugin slot content
  (`headerMeta` = plugin top-band + connection + mobile-reachable non-critical
  actions + desktop-only breadcrumb gated `!isMobile()`; `headerActions` =
  minimal critical set; desktop-only extras may use `toolbarActions`/
  `toolbarSearch`, never mobile-needed actions because phone More only includes
  `headerMeta`); `books/shell.tsx` PrimaryNav/BottomBar/BooksChrome removal
  (keep Paper/IndexColumn/effects move); draft `hideBottomBar` delta accepted
  (draft keeps NativeShell bottom bar; verify non-overlap); `nav-model.ts`/
  `nav-state.ts` ShellItem adapter (has `railFooter` content slot only, no
  selectable footer item); `nsh.json` window config; remove
  `installWindowMaterial` call and custom window controls/metrics; built-in
  `appearanceToggle` + `onAppearanceChange`; update tests/harnesses per §4.3
  (`system-bar*`, `books*.tui`, `App.tui`, settings IA shell entry,
  `i18n-english.tui`, `plugins/slots.tui`, board/books harnesses,
  `materials.test.ts`); update conflicting base specs (`client-shell` hidden
  titlebar/system bar; `app-shell` primary nav/mobile).
- **Keep**: `WorkspaceShell` and `SettingsFrame` content mounted inside
  NativeShell **fill** until S2-B/C; `CommandPalette` and all root overlays
  unchanged (including on AuthGate); plugin top-band contract; all routes/
  permissions.
- **Acceptance**: general gates + `NativeShell` sidebar/rail/nav at
  390/768/1024/1440, 3 daily tabs + More with Settings in More at 390,
  `forceMobile` unset when >767 (sg default preserved), theme persistence
  `keel:appearance`, plugin top-band reachable from desktop header and phone
  More without desktop breadcrumb leaking into More, 390 header
  actions (including 31pt appearance circle) fit/no overflow, `AuthGate` renders
  outside shell with readable theme background at 390/1280/web/native,
  `/kit` renders directly without NativeShell (no nested shell), all full-height
  pages keep bounded height and internal scroll under `contentMode="fill"`,
  native titlebar traffic-light/caption behavior (macOS capture; Windows code
  path documented), TUI text-bearing shell/content checks with the built-in
  icon-only control gap explicitly recorded (not claimed as label parity), A/B/
  C + vision PASS, changed-file evidence `UNCOVERED=0`; no custom
  SystemBar/TitleBar/window controls/styles remain.

### S2-B — settings secondary navigation + remove legacy settings shell (~15 files)

- **Preconditions**: S2-0 bump merged and S2-A merged/approved; `SettingsFrame`
  still current content inside NativeShell `contentMode="fill"`.
- **Scope**: `SettingsScreen` content + `App.tsx` builds NativeShell
  `secondaryNav` from `SETTINGS_GROUPS` when route is settings (`id,title,icon`,
  no row `detail` and no visible column `title`, `accessibilityLabel` kept;
  `activeId=group`, `onNavigate` opens default section or group home);
  `SettingsFrame` becomes content-only inside the existing fill container:
  remove `GroupRail`, `SectionRail`, `ResizablePane`/`settings-split`,
  1280/768/phone rail branches and glass card chrome; keep `SettingsHomeGroups`
  in content for phone/home, keep `SectionTabs` in content for sections (use
  existing tabs until sg Tabs in S3), breadcrumb/back affordances for phone;
  remove `ResizablePane` and legacy `settings-shell.tsx` **plus their full
  cleanup** (§4.3: `layout/index.ts` exports, kit manifest, preview manifest/
  tags/composites/types, generated registry, `components-canvas` branches,
  pages coverage, fixtures/tests); update `settings-ia`/settings tests and
  selectors per §4.3 (sg container IDs + localized group labels instead of
  `settings-groups`/`settings-group-*`; content testIDs preserved where
  mounted) and `settings.tsx` props.
- **Keep**: `settings-nav.ts` single source, section permissions, URL
  deep links, data/navigation semantics (group→first-section mapping,
  account/team/secrets/models/storage/checkpoints/devices/skills/about
  sections, back paths, theme appearance behavior). **Layout explicitly
  changes** (declared outcome): at 1280 global primary sidebar + settings
  groups secondary column + tabbed content replaces the old group rail +
  section rail + card. 390 (NativeShell phone, refused by `forceMobile`) hides
  `secondaryNav` and keeps groups/sections/back in content; at 768–1023
  NativeShell is already non-mobile and shows the groups secondary column +
  content tabs (the pinned sg contract; declared as the S2-B layout delta, not
  a hidden column). Do not describe the layout change as "unchanged"; verify
  data/permission behavior unchanged and layout change vision-reviewed/
  evidence.
- **Acceptance**: general gates + 1280 global sidebar + settings groups
  secondary column + tabbed content (no separate section rail/card); 768
  groups reachable; 390 one-column content with secondaryNav hidden,
  groups/sections reachable and back path; deep links `/settings/about` etc.;
  permission faces; `settings-nav` tests; no remaining `SettingsShell`/
  `ResizablePane` manifest/registry/preview dangling references
  (`gen-registry --check`, `pages-coverage --check`); A/B/C + vision PASS;
  changed-file evidence `UNCOVERED=0`; base `app-shell`/`pane-resize`/`ui-kit`
  settings clauses updated.

### S2-C — workspace `contentMode="fill"`, header slots, remove WorkspaceShell/Sidebar

- **Preconditions**: S2-0 bump merged and S2-A (NativeShell with
  `contentMode="fill"`) approved; S2-B recommended to avoid concurrent
  settings/workspace edits.
- **Scope**: keep workspace on NativeShell `contentMode="fill"` (no outer
  scroll/padding; `native-shell-fill`, no `native-shell-scroll`); content page
  owns inner columns: `WorkNavigation` (existing business composite) + main
  (`KeelHarnessChatView`/draft/employee detail/single-column list) + optional
  `SessionStatusPane`; preserve right-pane toggle, `sidePaneFits` (>1024),
  width restoration/keyboard/reset via kept `resizable.tsx` (content utility)
  or documented raw-column delta; workspace header content moves to NativeShell
  slots: back → `toolbarLeading` (single column), session title → `title`,
  run-state/model facts → `subtitle`/`headerMeta` (desktop-only bits gated
  `!isMobile()`; mobile More keeps `headerMeta`), share + side-pane toggle +
  `SessionModelChip` → minimal `headerActions` (count appearance circle at
  390); draft route keeps NativeShell bottom bar (`hideBottomBar` delta, no
  overlap); remove `WorkspaceShell`/`ShellColumn`/`SidePane` shell chrome and
  `Sidebar`/`SidebarCollapseStrip`; delete `workspace-shell.tsx`/`sidebar.tsx`
  **plus full cleanup** (§4.3: `layout/index.ts`, kit manifest, preview
  manifest/registry, `components-canvas` WorkspaceShell branch,
  `ComponentsCanvas.test.tsx`, pages coverage notes,
  `sidebar-collapse-affordance.fixture.tsx`/`.test.tsx`, workspace harnesses);
  update workspace/embed/chat harnesses and shell tests/selectors per §4.3;
  preserve `workspace-main`/`workspace-side-pane` content testIDs where
  possible; update base `app-shell`/`ui-kit`/`pane-resize` requirements for
  deleted shell chrome.
- **Residual/decision**: NativeShell has no `onCollapsedChange` or sidebar
  auto-collapse hook; sidebar <360 auto-collapse and custom collapse strip are
  replaced by NativeShell's own collapse/drawer rules; record as accepted delta
  or upstream request. Right-pane <480 auto-collapse remains content policy.
  If retaining `Resizable` content split, label it content utility (no sg
  override) and defer deletion to S4.
  - **Implemented (2026-12-22)**: `screens/workspace-columns.tsx` owns the
    content split through `resizable.tsx`; the session-list column keeps
    drag/keyboard/reset/persistence but no collapse strip or <360 auto-collapse;
    the right pane keeps toggle/width restore/auto-collapse (<480). The header
    facts moved to NativeShell `title`/`subtitle`/`toolbarLeading`/
    `headerActions`; `workspace-header-*` slot controls keep their IDs while
    the old content title/model-facts/state nodes were removed.
- **Acceptance**: general gates + 1280 three content columns (list/main/right)
  with independent scrolling and no nested outer scroll; `contentMode="fill"`
  verified via `native-shell-fill` and no `native-shell-scroll`; 390 list/chat
  single column with back/session navigation and ModelChip/share reachable in
  slots/More; draft bottom-bar non-overlap; employee detail routes; right-pane
  toggle + width persistence + auto-collapse; long-history scroll guard;
  TUI text-bearing content/nav checks with built-in icon-only control gap
  recorded (no label-parity claim); no WorkspaceShell/Sidebar custom chrome;
  no dangling kit/preview/registry/fixture references (`gen-registry --check`,
  `pages-coverage --check`, `ComponentsCanvas`/gallery tests); A/B/C + vision
  PASS; evidence `UNCOVERED=0`.

### S2-D — gallery/preview AppShell (~8–12 files)

- **Preconditions**: S2-0 bump merged (mandatory: `AppShell` v1.7.0
  `contentMode="fullBleed"`/`topBar`/`topBarPlacement` + `PanelTabs` and
  `lint-solid-glass.mjs`); S2-A recommended (kit bypass exists).
- **Scope**: `App.tsx` kit bypass is part of S2-D scope and acceptance:
  `route === "kit"` renders `<KitGallery />` directly **outside NativeShell**
  (no double shell); `KitGallery.tsx` owns `AppShell` (`items` from
  `KIT_GROUPS`, active group/scroll, `contentMode="fullBleed"`, status dock
  counts, `brand`/`labels`, `appearanceToggle`/`onAppearanceChange`); remove
  its custom Header/chrome shell; keep kit cards for S3. `ComponentsPreview.tsx`/
  `web/kit/App.tsx` host wrapped in `AppShell` for default and `mode=canvas`
  review modes (`items` = `PREVIEW_SECTIONS` + `all`,
  `activeId=sectionFilter`, `onNavigate=selectSection`,
  `contentMode="fullBleed"`, `topBar` for review actions where appropriate,
  status counts, no nested AppShell when `mode=kit` returns `KitGallery`);
  preserve `CanvasChromeApp` content, generated registries, import boundaries
  and pages coverage; add `window` config to `web/kit/nsh.json`/preview hosts if
  native gallery evidence runs. **`?mode=shell` is a separate preview-only
  `ShellCanvasApp` entry that renders the old `ShellPreview` five-layer
  simulator; it is NOT handled by `ComponentsPreview` modes and is NOT
  re-skinned or claimed as AppShell in S2-D** — keep it preview-only and only
  smoke-load/screenshot it as preview-only content (S3/S4 residual).
- **Acceptance**: general gates + `/kit`, `?mode=kit`, default preview,
  `?mode=canvas` use `AppShell` as-is (no style overrides; `/kit` has no
  NativeShell wrapper); `?mode=shell` remains preview-only ShellPreview (not
  claimed as AppShell; loads/smoke only, labeled preview-only); no double
  scroll; 390/768/1024/1440 × light/dark; gallery/preview kit tests/gates
  (`gen-registry --check`, `pages-coverage --check`, `preview-boundary`,
  `ComponentsCanvas`/gallery tests); A/B/C + vision PASS; changed-file evidence
  `UNCOVERED=0`.

## 7. Explicit non-goals (not in S2)

- S3 remaining kit component migrations (Card/Empty/Alert/Avatar/Separator/
  Skeleton/Spinner/Progress/Kbd/Input/Textarea/Select/Combobox/Switch/Checkbox/
  RadioGroup/Dialog/AlertDialog/Sheet/Tooltip/DropdownMenu/ContextMenu/Command/
  Tabs/Segmented/Collapsible/Breadcrumb/ScrollArea/Table etc.) — untouched.
- S4 old kit deletion/style-token cleanup beyond the explicitly superseded
  shell files in each slice: `tokens.ts`/`styles.tsx` reduction, `materials.ts`
  removal, `resizable.tsx`/`shell-preview`/old kit files cleanup deferred;
  `web/src/open-intelligent/**` untouched. (Manifest/registry/preview/fixture
  cleanup required by deleting a shell file IS in its S2 slice, §4.3.)
- No production code, no submodule pin change, no `theme.solid-glass.json`
  change, no new product feature/route/API/schema/permission/behavior scope,
  no new status row, no custom window controls, no app-drawn shell chrome.
- No issue #528 edit; no merge to main; no other evidence regeneration in this
  planning change.
- `ShellPreview` five-layer internal simulator and `?mode=shell`/`ShellCanvasApp`
  are preview-only; they are not reimplemented as product sg shell and are not
  claimed as AppShell in S2-D. Native macOS/Windows material evidence is honest
  about which host paths were actually captured.
- Unauthenticated `AuthGate` shell-less full-surface face and draft-page
  `hideBottomBar` extra bottom bar are declared deltas, not new features.

## 8. Residual issues / open decisions for review

1. **`NativeShell` collapse persistence**: v1.7.0 has no `onCollapsedChange`/
   controlled-collapsed prop (only `UnifiedShell` has `onCollapsedChange`).
   `defaultCollapsed` can restore `keel:shell:primary-nav-collapsed` at mount
   **only if the async storage read finishes before NativeShell mounts**
   (`pinned` is initialized once from the prop; gate shell rendering on a
   restored signal and test a stored `"1"` launch), but user toggles cannot be
   written back in S2-A. Ask upstream for a callback/controlled prop; until
   then record initial-restore-only and the lost sidebar <360 auto-collapse as
   an explicit behavior delta (or gate S2-A acceptance on Owner accepting it).
2. **Settings IA choice**: recommended `NativeShell.secondaryNav` = settings
   groups, sections = content tabs, while global primary items remain in the
   NativeShell sidebar. At 1280 this replaces the old group rail + section rail
   + card with global sidebar + groups secondary + tabbed content (no separate
   section column). Alternative (settings groups as NativeShell `items` on the
   settings route, sections as tabs) would remove the global primary sidebar
   and make phone groups a bottom nav; rejected for product IA but needs
   Owner/review confirmation. S2-B PR must state data/permission behavior
   preserved vs declared layout delta.
3. **Mobile breakpoint/`forceMobile`**: NativeShell's built-in phone mode is
   non-desktop `<600`; Keel's single-column breakpoint is ≤767 across native/
   web/TUI. S2 passes `forceMobile={singleColumn() ? true : undefined}` +
   `mobileNavMax={mobilePrimaryMax(count)}`; passing explicit `false` would override sg's own
   `!desktop && (width<600 || compact)` detection and is forbidden. Verify
   390/768/1024/1440 on each host.
4. **Header action fit / mobile reachability on 390**: NativeShell hides
   `headerMeta`/`toolbarActions`/`toolbarSearch` on the phone toolbar; the More
   sheet renders only `headerMeta` + nav list (no `headerActions` or
   `toolbarActions`). Therefore mobile-reachable non-critical actions (sound,
   notifications, command palette, settings door on plugins/kit) MUST go in
   `headerMeta` (desktop toolbar + compact overflow popover + phone More sheet),
   not `toolbarActions`/`toolbarSearch`. `headerActions` stays a minimal
   critical set (session model chip; owner-only share; side-pane toggle only
   when >1024); count NativeShell's built-in 31pt appearance circle in the 390
   budget. Verify no horizontal overflow at 390/768/1024/1440.
5. **Plugin top-band / headerMeta on phone**: `headerMeta` is shown in the
   desktop toolbar, compact overflow popover and phone More sheet; desktop-only
   breadcrumb/context must be conditionally `!isMobile()` so More does not show
   desktop context on a phone. Verify plugin top-band reachability and no blank
   panel; record placement change.
6. **TUI built-in shell controls**: NativeShell's built-in controls are
   icon-only `Btn`s: toolbar collapse `circleButton` (line ~744), sidebar
   collapse `circleButton("panel-left", "Collapse sidebar")` (~799),
   `appearanceButton` has label only when `full()` (~630), mobile
   `appearanceCircle` icon-only (~765), and nav/mobile rows render `Icon` on
   Canvas. TUI cannot draw Canvas icons and keel's existing TUI tests cannot
   address icon-only views. S2 MUST NOT claim label parity for those built-in
   controls; ask upstream for terminal label/replaceable/hide-collapse API (or
   an explicit terminal variant) and record the gap in each slice's TUI report.
   Text-bearing shell content (title/subtitle, nav labels, More sheet) and
   Keel content remain testable; Keel must not add icon fallbacks.
7. **Right pane / resizable content**: NativeShell has no right-pane slot;
   S2-C keeps `SessionStatusPane` as an inner content column and keeps the
   content split through `resizable.tsx` + `resizable-pane.tsx`
   (`screens/workspace-columns.tsx`). `Resizable` handle/band styling remains
   Keel content until S4; it is content, not a style override of an sg
   component, so it stays outside the Owner as-is boundary. Decision taken
   2026-12-22 (no raw-column delta).
8. **Draft `hideBottomBar` delta**: old `BooksChrome hideBottomBar` hid the
   phone bottom bar while a work draft was open. NativeShell has no
   hide-bottom-bar-only prop; `mobileNav={false}` disables mobile mode entirely
   (falls to drawer/full at 390), so S2 accepts the bottom bar remaining on
   the draft route at ≤767. Verify draft content/actions stay above the bar
   and reachable; request upstream hide-bottom-bar/mobile-nav-slot API or
   revisit in S3/S4.
9. **`/kit` + preview shell boundaries**: `/kit` must never be wrapped by
   NativeShell; S2-A renders bare KitGallery (temporary until S2-D AppShell),
   S2-D has KitGallery own AppShell and App renders it directly. `?mode=shell`
   is separate preview-only `ShellCanvasApp`/`ShellPreview`, not AppShell.
   Verify no nested NativeShell/AppShell in any mode.
10. **Existing specs/tests conflict & selector migration**: `client-shell`
    (48pt bar/controlsOffset/app-drawn controls/208px rail), `app-shell`
    (custom material plan/gradient, 4+More wording, 208px rail), `pane-resize`
    and `ui-kit` (WorkspaceShell/SettingsShell parameters) name the old shell;
    each slice must update those specs and test expectations in the same PR.
    Keel per-item testIDs (`books-*`, `settings-group-*`, etc.) do not exist in
    sg rows; tests must migrate to sg container IDs + localized label/text/role
    selectors and pass complete `labels` translations (§4.3); affected files
    list is in §4.3.
11. **Deletion cleanup scope**: deleting `settings-shell.tsx` (S2-B) and
    `workspace-shell.tsx`/`sidebar.tsx`/`resizable-pane.tsx` (S2-C) requires
    cleaning `layout/index.ts`, `kit-manifest.tsx`, `preview-manifest.tsx`,
    generated registry, `components-canvas.tsx`, pages coverage, fixtures/tests
    and workspace/embed harnesses in the same slice (§4.3) — otherwise
    `gen-registry --check`/`pages-coverage --check`/preview tests fail.
12. **Windows/macOS native verification**: old `installWindowMaterial` used
    window `backdrop:"window"` Mica; sg's `windows`/`macos` view materials
    expect a transparent window, which pinned nsh 0.10.1 makes frameless on
    Windows. Keel therefore keeps an opaque hidden-title-bar window with
    `controls: "system"` (Windows nsh draws caption buttons; macOS traffic
    lights stay). If no native runner is available, evidence marks Windows and
    macOS as UNCOVERED/DOCUMENTED with reason (never claims a capture).
13. **`sg-v1.7.0` dependency bump**: tag exists; no blocker to planning, but
    the separate bump PR is a **precondition for S2-A/B/C/D** (also supplies
    `scripts/lint-solid-glass.mjs`, absent in v1.5.3). Pin `sg-v1.7.0`
    (`66ab972`), update NOTICE/smoke `SG_VERSION`, re-run checks/tests; do not
    pin untagged main; do not run lint-solid-glass on v1.5.3.
