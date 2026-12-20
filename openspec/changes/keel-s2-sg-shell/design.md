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
    `sidebarBlur`; a `sg-v1.7.0` bump is therefore not required to start
    NativeShell product work, but is required for `AppShell`'s v1.7.0
    `fullBleed`/`topBar`/`topBarPlacement` and `PanelTabs` additions.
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
    and no `transparent` field.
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
| `NativeShell` | present by `sg-v1.5.3` (v1.4 workspace options); unchanged in `sg-v1.7.0` | Two adjacent native `TitleBar` panes (sidebar band with traffic lights + toolbar band ending at caption buttons); grouped ~192pt sidebar with brand/search/collapse; windows horizontal nav strip; narrow-desktop drawer; phone bottom bar (`mobileNavMax`, More sheet); `items/activeId/onNavigate/brand/title/subtitle/headerMeta/headerActions/toolbarLeading/toolbarActions/toolbarSearch/railFooter/sidebarHeader/sidebarSearch/languageControl`; `contentMode:"scroll"|"fill"`; `secondaryNav`; `statusBar`; `onAppearanceChange` + built-in `appearanceToggle`; `labels`; `nativeGlass`; `sidebarBlur*`; optional `floatingCanvas`/`floatingPanels`. **Gaps:** no `onCollapsedChange`/controlled collapse; no right-pane slot except floating panels; no nav-footer slot; no dedicated plugin top-band slot; no app-drawn window-control fallback. | **Selected for product** (native macOS/Windows, web browser and TUI): closest match to Keel's system-bar + primary rail + mobile 3+More + content columns; split titlebar/traffic-light handling and native material are already in the contract; supports `secondaryNav` for settings and `contentMode="fill"` for the workspace's inner columns. Use **classic** (`floatingCanvas` false) to avoid changing the product's flat chrome and to keep the right status pane/content behavior. |
| `AppShell` | present by `sg-v1.5.3`; `sg-v1.7.0` adds `contentMode:"padded"|"fullBleed"`, `topBar` (JSX or `(activeId)=>JSX`), `topBarPlacement:"center"|"replaceTitle"` | Full-width `TitleBar`; glass rail 232/64 (drawer 264); one scrolling content region; bottom status dock + ramp (`statusLeft`/`statusRight`/`showStatusDock`); `railFooter`, `appearanceToggle`/`onAppearanceChange`, `languageControl`, `renderPage`, `floatingCanvas`/`floatingPanels`. No `secondaryNav`, no phone bottom tabs (rail/drawer model). | **Selected for gallery/preview hosts** (`/kit` `KitGallery`, `ComponentsPreview`): persistent rail + status dock is the intended dev-tool/gallery shell; v1.7.0 `fullBleed`/`topBar` let preview own its scrolling/canvas without double scroll. Not the product shell: no native split titlebar/sidebar band, no `secondaryNav`, status dock would add a row Keel does not have. |
| `UnifiedShell` | `sg-v1.6.0`+ only | No top bar; full-height 240pt sidebar (or overlay below 760), strictly binary collapse; native `TitleBar` panes float over sidebar/main; `toolbarLeading/sidebarHeader/sidebarSearch/railFooter/languageControl/appearanceToggle/onCollapsedChange/defaultCollapsed/ambientLight/contentMaxWidth/renderPage/labels/nativeGlass`; same `ShellItem` contract. No `secondaryNav`, `statusBar`, `contentMode:fill`, `floatingCanvas`. | **Not selected.** Removing the top bar drops the host for Keel's plugin top-band, brand/breadcrumb/global system actions and workspace header; no `secondaryNav`/status bar; 240pt binary sidebar does not match Keel's 192pt grouped sidebar + workspace inner columns. `onCollapsedChange` is noted as an API precedent for the NativeShell collapse gap, not a reason to switch shell. |

**Window transparency and title bar (INTEGRATION.md lines 604–627, 696–704):**

- `nsh.json` must carry:
  ```json
  {
    "window": {
      "titleBar": { "style": "hidden", "height": 44 },
      "transparent": true
    }
  }
  ```
- **Do not set `titleBar.controlsOffset`** when using either layout: both
  shells measure the runtime's `titleBar().left` / `titleBar().right` and
  reserve the room from the pane owning each edge (`NativeShell`'s sidebar band
  owns the macOS traffic lights; its toolbar band ends at the Windows caption
  buttons).
- `transparent: true` is what lets the macOS `behindWindow` sidebar/rail
  material and Windows 11 system blur show through; without it the layout roots
  stay transparent but the window is opaque, so the sidebar has no material.
- `NativeShell` uses `windowBarHeight(desktop, titleBar().height, insets().top)`
  with `APP_BAR_HEIGHT = 44`; the existing Keel `48` height + `controlsOffset`
  is replaced by this contract in S2-A.

## 3. Selection decision

| Host | Shell | Reason |
|---|---|---|
| NSH native desktop (macOS/Windows) | `NativeShell` (classic) | Native split `TitleBar` + sidebar vibrancy/traffic-light band + Windows caption handling; grouped sidebar, `items`, `secondaryNav`, `contentMode="fill"`, `statusBar`, mobile/touch modes; `nativeGlass` default handles macOS/Windows materials and web fallback. |
| Web browser (product) | `NativeShell` (classic) | `NativeShell` explicitly supports fallback backends (token fill + `backdropFilter` for sidebar/panels); using the same shell preserves one IA across desktop/web/TUI. `AppShell` would add a status dock and a different titlebar/rail model. |
| TUI (`--target tui`) | `NativeShell` (terminal branch) | `NativeShell` has explicit `platform.idiom === "terminal"` branches (view bar instead of `TitleBar`, `APP_BAR_HEIGHT`). Text labels remain readable; see TUI icon caveat below. |
| `/kit` gallery + preview hosts | `AppShell` | Dev-tool/gallery surface with persistent rail and status dock; `sg-v1.7.0` `contentMode="fullBleed"`/`topBar` fit canvas/review content. Not product IA. |
| `ShellPreview` internal layers | Not re-skinned in S2 | Preview-only five-layer model is a specimen inside the preview host; it is not the product shell and is left for S3/S4 review (recorded non-goal). |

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
change/PR (with NOTICE + smoke `SG_VERSION` update), never an untagged `main`
pin. S2-A/B/C can start on the current `sg-v1.5.3` pin because the NativeShell
props they use exist there; S2-D's `AppShell` additions require the bump (or
an explicit `sg-v1.7.0` pin before S2-D).

## 4. Keel → sg mapping table

### 4.1 Slots at a glance

| Keel surface | sg target (NativeShell unless noted) | Notes |
|---|---|---|
| Global top bar / window drag / brand / plugin top-band / actions | `NativeShell` toolbar (`brand`, `title`, `subtitle`, `headerMeta`, `headerActions`, `toolbarLeading`, `toolbarActions`, `toolbarSearch`) + sidebar brand row | No custom `TitleBar`, no `SystemBar`; native two-pane titlebar owns drag/caption insets. |
| Primary navigation (Workspace/Board/Teams/Settings) | `NativeShell` `items`, `activeId`, `onNavigate`, `group`, `labels` | `ShellItem` requires `icon` + `group`; settings becomes the last item/group (sg has no footer-nav slot; documented delta). |
| Phone primary navigation | `mobileNav`, `mobileNavMax={3}`, `forceMobile` tied to Keel ≤767 | Preserves 3 daily tabs + More sheet with Settings in the sheet. `forceMobile` is required because sg's default phone threshold is non-desktop `<600` and a narrow desktop would otherwise be a drawer. |
| Workspace session list (`WorkNavigation`) | Content column inside `NativeShell` `contentMode="fill"` | **Not** `secondaryNav`: WorkNavigation is a rich business composite (modes/search/filters/rosters/projects). |
| Workspace main conversation / draft / employee detail | `NativeShell` content (`contentMode="fill"`) | Page owns its scroll/columns; no outer `Scroll`/padding (`native-shell-scroll` absent, `native-shell-fill` present). |
| Workspace right status pane (`SessionStatusPane`) | Optional third content column inside fill page | NativeShell has no right-pane slot; content owns optional pane, toggle and auto-collapse. |
| Workspace header (title/state/model/share/side-pane toggle/back) | `title`, `subtitle`, `headerMeta`, `headerActions`, `toolbarLeading` | Exact slot assignment in §4.2 and S2-C. |
| Settings group/section navigation | `NativeShell` `secondaryNav` (groups) + content-internal section tabs | Desktop shows primary sidebar + settings groups secondary column + content; phone hides `secondaryNav` and keeps groups/sections reachable in content. |
| Settings content card / rails | `NativeShell` content / secondary column | Remove `ResizablePane` rails and custom card material chrome in S2-B. |
| Status row | `NativeShell` `statusBar` **unused** in S2 | Keel has no existing bottom status row; do not invent one. Gallery/preview AppShell uses status dock for counts. |
| Workspace auto-collapse | NativeShell owns sidebar collapse; content owns right-pane auto-collapse | Sidebar <360 auto-collapse cannot be driven without controlled-collapse API; recorded residual. |
| Window / material | `web/nsh.json` `transparent:true`, hidden 44; NativeShell view materials | Remove `installWindowMaterial()` and custom window controls; no `controlsOffset`. |
| Root overlays | Siblings at app root, not shell slots | `CommandPalette`, notification/sound panels, toasts, delete/share/bot/freeze/model dialogs unchanged. |

### 4.2 File/component mapping

| Keel file/component | Current role | sg target / prop | Disposition |
|---|---|---|---|
| `web/App.tsx` | Global `SystemBar` + routes + overlays; boot restore; root material/background | One `NativeShell` around authenticated routes: `items`, `activeId={store.route()}`, `onNavigate`, `title`/`subtitle` (route/session-derived), `brand` (`logo` can carry `KeelMark`), `labels`, `headerMeta`, `headerActions`, `toolbarLeading`, `contentMode` (`"fill"` for workspace, default scroll for chapters/settings), `secondaryNav` (settings groups only), `mobileNav`, `mobileNavMax={3}`, `forceMobile={singleColumn()}`, `defaultCollapsed={primaryNavCollapsedNow()}`, `appearanceToggle`, `onAppearanceChange={applyAppearance}`, `contentMaxWidth`, `children` | Keep route `If`s, boot restores, root overlays; delete custom root material/background and `installWindowMaterial` call; keep `restoreAppearance`/`restorePrimaryNavCollapsed`. S2-A; settings keeps its internal frame until S2-B. Risk: global sidebar appears on settings during S2-A; AuthGate renders inside shell. |
| `web/src/screens/system-bar.tsx` | 52px `TitleBar` chrome: brand, breadcrumb, connection notice, plugin top-band, actions, window controls; overlays | `brand`/`logo`; route/session `title`/`subtitle`; `headerMeta` ← `PluginTopPanels` + `ConnectionNotice` + (desktop) breadcrumb/context; `headerActions` ← sound menu, notifications, command palette, settings door on plugins/kit; built-in `appearanceToggle` replaces theme button; `toolbarLeading` ← workspace back/context if needed | Delete `SystemBar`, custom `TitleBar`, `BrandMark` wrapper, `SystemBreadcrumb` chrome, `WindowControls`/`WindowButton`, `windowControlsAvailable`, bar insets/material; keep `systemBarConnectionNotice` pure projection (move/update tests) and `SystemBarOverlays`/NotificationPanel/SoundSettingsDialog at root. Extract reusable header slot elements to a small Keel content module (e.g. `app-chrome.tsx`) if needed; no style overrides. S2-A. Risk: `headerActions` has no overflow on phone; verify 390 fit and move non-critical items to `toolbarActions`/More as needed (still sg slots). |
| `web/src/screens/system-bar-metrics.ts` | titlebar room / window-control availability | None; NativeShell reads `titleBar().left/right` and owns two `TitleBar` panes | Delete with the custom bar/window controls in S2-A; remove/update its tests; no app-drawn controls. |
| `web/src/screens/books/plugin-top-panels.tsx` | `BrandMark`; `PluginTopPanels` + `keel.ui.top-band` slot | `brand.logo` ← `KeelMark`; `PluginTopPanels` rendered in `headerMeta` (desktop toolbar; NativeShell moves `headerMeta` into compact overflow popover/mobile More sheet) | Keep plugin registry/contribution contract and testIDs (`books-top`, `plugin-top-panels`, `plugin-top-band-*`); remove Keel panel styling if it is shell chrome (panel node styling is plugin contribution); no blank panel when empty. S2-A. |
| `web/src/screens/books/shell.tsx` | `PrimaryNav`, `PrimaryNavRow`, `BottomBar`, `BooksChrome`, side effects; `Paper`/`IndexColumn`/`SummaryBand`/`BackToIndex` | Nav rows → NativeShell `items`/sidebar; `BottomBar` → `mobileNav`/`mobileNavMax=3`; `BooksChrome` wrapper → NativeShell content; `Paper`/`IndexColumn` etc. remain content | Delete `PrimaryNav`/`BottomBar`/`BooksChrome` and their row/rail/tab styles; move `identityStream`/`botAccess` sync effects to App/root; keep `openPrimaryNavEntry`/content helpers. S2-A. No Keel accent rail/selected pill remains. |
| `web/src/screens/books/nav-model.ts`, `nav-state.ts` | One nav table, capability keys/features, mobile 3+More partition, collapse persistence | Adapter `primaryNavItems(): ShellItem[]` (`id/title/icon/group`, labels via `t()`), `openPrimaryNavEntry`; visibility predicate unchanged; `mobileNavMax=3`; `defaultCollapsed` from `keel:shell:primary-nav-collapsed` | Keep one table + capability gates; add `group` (e.g. main items + settings group) because sg `ShellItem.group` is required; delete obsolete partition/toggle/narrow helpers once consumers are updated; retain restore read for `defaultCollapsed`, but **restore must complete before NativeShell's first mount** (NativeShell initializes its `pinned` signal from `defaultCollapsed` once; gate shell render on a `navPreferenceRestored` signal, and test stored `"1"` at launch); write-through toggle cannot persist (NativeShell has no `onCollapsedChange`; residual). S2-A. |
| `web/src/desktop/window-material.ts` | Applies Keel window material plan via `currentWindow().set` at boot | None; `nsh.json` static `transparent:true`; sg view-level `macos`/`windows`/`ios` materials inside `NativeShell`/`AppShell` | Delete `installWindowMaterial`/import in S2-A; verify macOS vibrancy `behindWindow`, Windows 11 blur, and web fallback; note old Windows Mica window `backdrop:"window"` is replaced by sg's view material contract. |
| `web/nsh.json` | hidden `titleBar` height 48 + `controlsOffset`; no `transparent`; stock theme | `window: { titleBar: { style:"hidden", height:44 }, transparent:true }`, no `controlsOffset`; keep theme/capabilities | S2-A; cite INTEGRATION lines 604–627/696–704; update docs/specs/tests that pinned 48/controlsOffset. `web/kit/nsh.json`/preview canvas window config in S2-D if native preview run. |
| `web/src/ui/kit/layout/materials.ts` | Keel material plan for nav/topbar | Not used by product shell; sg owns shell materials | Remove imports from product shell files in S2-A/B/C; keep helper only for preview-only `shell-preview` until S4 (or migrate preview); update `materials.test.ts` source-call guard. No Keel `resolveShellMaterial` overrides on sg shell. |
| `web/src/ui/kit/layout/workspace-shell.tsx` | `WorkspaceShell` three-column chrome, header, sidebar, side pane, auto-collapse, material; `ShellColumn` | NativeShell `contentMode="fill"` page; header content → NativeShell toolbar slots; content page owns WorkNavigation/main/SessionStatusPane columns | S2-A keeps `WorkspaceShell` inside NativeShell content temporarily; S2-C deletes `WorkspaceShell`/`ShellColumn`/`SidePane` shell chrome and moves header content to slots; right-pane auto-collapse/toggle retained in content; sidebar <360 auto-collapse and custom collapse strip lost (residual); no custom material/header chrome. |
| `web/src/ui/kit/layout/sidebar.tsx` | Workspace session sidebar `ResizablePanel` + collapse strip + material + width persistence | WorkNavigation stays content column inside fill; width/split via kept content `resizable.tsx` (or content columns) | S2-C deletes `Sidebar`/`SidebarCollapseStrip` custom chrome; preserve session-list width behavior if content split kept; NativeShell sidebar is primary nav only. |
| `web/src/ui/kit/layout/resizable.tsx`, `resizable-pane.tsx` | Split wrappers over nsh/base; settings 3-column container | Settings rails removed in S2-B; workspace content columns may keep thin `resizable.tsx`; `resizable-pane.tsx` becomes unused | S2-B removes `ResizablePane` from settings (delete `resizable-pane.tsx` if no consumer); S2-C keeps `resizable.tsx` as a content-only utility (not sg chrome; deletion review in S4). Risk: Keel handle band styling remains in workspace content; if Owner requires zero old kit styling in S2-C, replace with raw `nsh/base`/Scroll columns and record the resize behavior delta. |
| `web/src/screens/settings-frame.tsx`, `settings.tsx`, `settings-nav.ts` | `SettingsFrame` group rail + section rail + `ResizablePane`/content card; 768/1280 branches; phone master-detail | NativeShell `secondaryNav` ← groups (`{id,title,icon,detail,activeId,onNavigate}`; selecting group opens default section); sections ← content-internal `SectionTabs`; content ← current section/home/tabs/breadcrumb/back (scroll mode or fullBleed as appropriate) | S2-B keeps `settings-nav.ts` single source, URL deep links, permission gates; removes GroupRail/SectionRail/ResizablePane/card/glass chrome and 3-column branches; global primary sidebar remains visible; phone secondaryNav hidden → content home groups/back preserved. Risk: 1280 layout becomes global sidebar + groups secondary column + tabbed content (no separate section column); accept/document or revisit upstream. |
| `web/src/ui/kit/layout/settings-shell.tsx` | Legacy 68/268 rail + card; zero product callers (kit gallery/preview only) | None | S2-B deletes file/export + kit manifest/preview manifest/generated registry entries; update coverage; record in PR. |
| `web/src/screens/work-navigation.tsx`, `session-status-pane.tsx` | Workspace list and status pane business composites | Content columns inside NativeShell `contentMode="fill"`; not `secondaryNav` | Keep behavior/component styles (business content, not sg shell); ensure independent scroll owners; single-column list remains main content; no change in S2-A/B. |
| `web/src/screens/books/chapters.tsx`, `identity.tsx`, `records.tsx`, `teams.tsx`, `common.tsx` | Chapter content via `Paper`/`IndexColumn`; `BooksChrome` wrapper/effects | Content inside NativeShell; `Paper`/`IndexColumn` remain content | Remove `BooksChrome` usage; preserve routes/permissions/gates and `Paper` content; non-primary routes (identity/records) pass explicit `title` because they are not items. Update Books/Board harnesses that wrap `BooksChrome`. S2-A. |
| `web/src/screens/system-bar.tsx` overlays; `command-palette.tsx`; `auth-gate.tsx` | Root overlays; global CommandPalette; web login/native local-admin gate | Stay root overlays; AuthGate renders as route content inside NativeShell | Keep `CommandPalette` root overlay and `SystemBarOverlays`; verify login/local-admin gate inside shell at 390/1280 and native; no behavior change. S2-A. |
| `web/src/ui/appearance.ts` | `applyAppearance` persists `keel:appearance`; `restoreAppearance` boot | NativeShell `appearanceToggle` + `onAppearanceChange={applyAppearance}`; remove custom SystemBar theme action | Verify toggle persists and drives `setColorScheme`; light/dark evidence; no color override. S2-A. |
| `web/kit/KitGallery.tsx` | Custom gallery Header + groups + Scroll (product `/kit`) | `AppShell`: `items` = `KIT_GROUPS` (id/title/icon/group), `activeId` group state, `onNavigate` scroll/filter, `contentMode="fullBleed"`, `showStatusDock` + `statusLeft`/`statusRight` inventory/theme counts, `brand`/`title`/`labels`, `appearanceToggle`+`onAppearanceChange` | S2-D; keep inner kit cards/content for S3; `/kit` route unchanged; tests/gates. |
| `web/kit/ComponentsPreview.tsx`, `web/kit/App.tsx`, `web/kit/KitGalleryHarness.tsx`, `web/kit/preview/**` | Review host, `mode=kit|canvas|shell`, in-page review toolbar; `ShellPreview` preview-only layers | `AppShell` host for preview modes: `items` = `PREVIEW_SECTIONS` (+ `all`), `activeId=sectionFilter`, `onNavigate=selectSection`, `contentMode="fullBleed"`, `topBar`/`topBarPlacement` (v1.7.0) for review controls if needed, status dock counts; `mode=kit` renders `KitGallery` (no nested AppShell); `ShellPreview` internal five-layer specimen remains content | S2-D; requires `sg-v1.7.0`; preserve manifest/generated registries/import boundaries/pages-coverage; `web/kit/nsh.json` window config if native evidence; `ShellPreview` own shell layers not migrated (S3/S4 residual). |
| `web/src/screens/board/harness.tsx`, `books/*.harness.tsx`, `web/src/embed/chat-view.harness.tsx` | Harnesses mounting `BooksChrome`/`WorkspaceShell` | Use the NativeShell/content wrapper per slice (or keep testing component directly) | Update harnesses/tests in each slice; no production behavior change. |
| `web/src/open-intelligent/**` | Vendored catalog / plugin UI | Not touched | Out of S2 scope; S3/S4 or separate. |

## 5. Window / title bar / material plan (S2-A)

- `web/nsh.json`:
  - `window.titleBar = { style: "hidden", height: 44 }`.
  - `window.transparent = true`.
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
  background: `NativeShell` is transparent on native glass and paints the token
  background on web/fallback; `macos={{ backdrop: { material: "sidebar",
  blending: "behindWindow" } }}`, `windows={{ backdrop: { material: "blur" } }}`
  and `ios` materials are applied inside sg. Evidence must state which hosts
  were actually captured (macOS native if available; Windows code path if not)
  and repeat the sg caveat that Windows blur requires Windows 11 +
  `transparent: true`.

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
  style overrides on sg components; run
  `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web`
  where applicable.
- **Gates/tests**: `nsh check` in `web` and `web/kit`; affected TUI/web suites
  updated for the new shell testIDs; `gen-registry --check`,
  `pages-coverage --check`, `kit-imports`, `solid-glass-imports`,
  `theme-stock-equivalence`, `ui-alignment`, `web-tests-shards --check`,
  `git diff --check`. TUI keeps text labels (no Keel icon fallback).

### S2-A — global NativeShell chrome, primary navigation, window config (~15 files)

- **Preconditions**: `sg-v1.7.0` tag verified (done). Dependency bump is a
  separate PR; this slice can run on current `sg-v1.5.3` (`NativeShell` props
  exist there) or after the bump.
- **Scope**: `App.tsx` NativeShell wrapper + slot props; `system-bar.tsx`
  split/deletion + overlay retention + `app-chrome` action/plugin slot content;
  `books/shell.tsx` PrimaryNav/BottomBar/BooksChrome removal (keep Paper/
  IndexColumn/effects move); `nav-model.ts`/`nav-state.ts` ShellItem adapter,
  `mobileNavMax=3`, `forceMobile`; `nsh.json` window config; remove
  `installWindowMaterial` call and custom window controls/metrics; built-in
  `appearanceToggle` + `onAppearanceChange`; update tests/harnesses
  (`system-bar*`, `books*.tui`, `App.tui`, `settings-ia.tui` shell entry,
  `i18n-english.tui`, `plugins/slots.tui`, board harness/books harness) and
  `materials.test.ts`; update conflicting base specs (`client-shell` hidden
  titlebar/system bar; `app-shell` primary nav/mobile).
- **Keep**: `WorkspaceShell` and `SettingsFrame` content mounted inside
  NativeShell until S2-B/C; `CommandPalette` and all root overlays unchanged;
  plugin top-band contract; all routes/permissions.
- **Acceptance**: all above general gates + `NativeShell` sidebar/rail/nav
  at 390/768/1024/1440, 3 daily tabs + More with Settings in More at 390,
  theme persistence `keel:appearance`, plugin top-band visible/reachable, no
  horizontal overflow, native titlebar traffic-light/caption behavior (macOS
  capture; Windows code path documented), TUI labels pass, A/B/C + vision PASS,
  changed-file evidence `UNCOVERED=0`; no custom SystemBar/TitleBar/window
  controls/styles remain.

### S2-B — settings secondary navigation + remove legacy settings shell (~15 files)

- **Preconditions**: S2-A merged/approved; `SettingsFrame` still current
  content.
- **Scope**: `SettingsScreen` content + `App.tsx` builds NativeShell
  `secondaryNav` from `SETTINGS_GROUPS` when route is settings (`id,title,icon,
  detail`, `activeId=group`, `onNavigate` opens default section or group home);
  `SettingsFrame` becomes content-only: remove `GroupRail`, `SectionRail`,
  `ResizablePane`/`settings-split`, 1280/768/phone rail branches and glass
  card chrome; keep `SettingsHomeGroups` in content for phone/home, keep
  `SectionTabs` in content for sections (use existing tabs until sg Tabs in
  S3), breadcrumb/back affordances for phone; remove `ResizablePane` and
  legacy `settings-shell.tsx` (+ manifest/generated registry/preview coverage);
  update `settings-ia`/settings tests (`settings-groups` →
  `native-secondary-nav`, content testIDs preserved) and `settings.tsx` props.
- **Keep**: `settings-nav.ts` single source, section permissions, URL
  deep links, group→first-section mapping, account/team/secrets/models/
  storage/checkpoints/devices/skills/about sections, back paths, theme
  appearance behavior.
- **Acceptance**: general gates + 1280 global sidebar + settings groups
  secondary column + tabbed content; 768 groups reachable; 390 one-column
  content with secondaryNav hidden, groups/sections reachable and back path;
  deep links `/settings/about` etc.; permission faces; no settings group/section
  Keel rail/card chrome; A/B/C + vision PASS; changed-file evidence
  `UNCOVERED=0`; base `app-shell`/`pane-resize`/`ui-kit` settings clauses
  updated.

### S2-C — workspace `contentMode="fill"`, header slots, remove WorkspaceShell/Sidebar

- **Preconditions**: S2-A (NativeShell) approved; S2-B not strictly required
  but recommended to avoid concurrent settings/workspace edits.
- **Scope**: workspace route uses NativeShell `contentMode="fill"` (no outer
  scroll/padding; `native-shell-fill`); content page owns inner columns:
  `WorkNavigation` (existing business composite) + main (`KeelHarnessChatView`
  / draft / employee detail / single-column list) + optional
  `SessionStatusPane`; preserve right-pane toggle, `sidePaneFits` (>1024),
  width restoration/keyboard/reset via kept `resizable.tsx` (content utility)
  or documented raw-column delta; workspace header content moves to NativeShell
  slots: back → `toolbarLeading` (single column), session title → `title`,
  run-state/model facts → `subtitle`/`headerMeta` (mobile More keeps
  `headerMeta`), share + side-pane toggle + `SessionModelChip` →
  `headerActions`/appropriate slot; remove `WorkspaceShell`/`ShellColumn`/
  `SidePane` shell chrome and `Sidebar`/`SidebarCollapseStrip`; delete
  `workspace-shell.tsx`/`sidebar.tsx`; update workspace/embed/chat harnesses
  and shell tests; preserve `workspace-main`/`workspace-side-pane` content
  testIDs where possible; update base `app-shell`/`ui-kit`/`pane-resize`
  requirements for deleted shell chrome.
- **Residual/decision**: NativeShell has no `onCollapsedChange` or sidebar
  auto-collapse hook; sidebar <360 auto-collapse and custom collapse strip are
  replaced by NativeShell's own collapse/drawer rules; record as accepted delta
  or upstream request. Right-pane <480 auto-collapse remains content policy.
  If retaining `Resizable` content split, label it content utility (no sg
  override) and defer deletion to S4.
- **Acceptance**: general gates + 1280 three content columns (list/main/right)
  with independent scrolling and no nested outer scroll; `contentMode="fill"`
  verified via `native-shell-fill` and no `native-shell-scroll`; 390 list/chat
  single column with back/session navigation and ModelChip/share reachable in
  slots/More; draft + employee detail routes; right-pane toggle + width
  persistence + auto-collapse; long-history scroll guard; TUI; no
  WorkspaceShell/Sidebar custom chrome; A/B/C + vision PASS; evidence
  `UNCOVERED=0`.

### S2-D — gallery/preview AppShell (~8–12 files)

- **Preconditions**: S2-A recommended; requires `sg-v1.7.0` pin (separate bump
  merged) for `AppShell` `contentMode="fullBleed"`/`topBar`/`topBarPlacement`
  and `PanelTabs` support.
- **Scope**: `KitGallery.tsx` wrapped in `AppShell` (`items` from `KIT_GROUPS`,
  active group/scroll, `contentMode="fullBleed"`, status dock counts,
  `brand`/`labels`, `appearanceToggle`/`onAppearanceChange`); remove its custom
  Header/chrome shell; keep kit cards for S3. `ComponentsPreview.tsx`/`web/kit/App.tsx`
  host wrapped in `AppShell` for review modes (`items` = `PREVIEW_SECTIONS` +
  `all`, `activeId=sectionFilter`, `onNavigate=selectSection`,
  `contentMode="fullBleed"`, `topBar` for review actions where appropriate,
  status counts, no nested AppShell when `mode=kit`); preserve `CanvasChromeApp`
  content and `?mode=canvas|shell` entry, generated registries, import
  boundaries and pages coverage; add `window` config to `web/kit/nsh.json` /
  preview hosts if native gallery evidence runs; keep `ShellPreview` internal
  layer simulator as preview-only content (not migrated in S2, recorded
  residual).
- **Acceptance**: general gates + `/kit`, `?mode=kit`, default preview,
  `?mode=canvas`, `?mode=shell` load; shell is `AppShell` components as-is
  (no style overrides); no double scroll; 390/768/1024/1440 × light/dark;
  gallery/preview kit tests/gates (`gen-registry --check`,
  `pages-coverage --check`, `preview-boundary`, `ComponentsCanvas`/gallery
  tests); A/B/C + vision PASS; changed-file evidence `UNCOVERED=0`.

## 7. Explicit non-goals (not in S2)

- S3 remaining kit component migrations (Card/Empty/Alert/Avatar/Separator/
  Skeleton/Spinner/Progress/Kbd/Input/Textarea/Select/Combobox/Switch/Checkbox/
  RadioGroup/Dialog/AlertDialog/Sheet/Tooltip/DropdownMenu/ContextMenu/Command/
  Tabs/Segmented/Collapsible/Breadcrumb/ScrollArea/Table etc.) — untouched.
- S4 old kit deletion/style-token cleanup beyond the explicitly superseded
  shell files in each slice: `tokens.ts`/`styles.tsx` reduction, `materials.ts`
  removal, `resizable.tsx`/`shell-preview`/old kit files cleanup deferred;
  `web/src/open-intelligent/**` untouched.
- No production code, no submodule pin change, no `theme.solid-glass.json`
  change, no new product feature/route/API/schema/permission/behavior scope,
  no new status row, no custom window controls, no app-drawn shell chrome.
- No issue #528 edit; no merge to main; no other evidence regeneration in this
  planning change.
- `ShellPreview` five-layer internal simulator and the preview-only canvas
  chrome are not reimplemented as product sg shell; only their host uses
  `AppShell` in S2-D. Native macOS/Windows material evidence is honest about
  which host paths were actually captured.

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
   Owner/review confirmation.
3. **Mobile breakpoint/`forceMobile`**: NativeShell's built-in phone mode is
   non-desktop `<600`; Keel's single-column breakpoint is ≤767 across native/
   web/TUI. S2 uses `forceMobile={isMobile()}` + `mobileNavMax={3}`. Confirm
   this is acceptable sg API adaptation (not a style override), and verify
   390/768/1024/1440 on each host. At 390 TUI/naked tests labels must remain
   readable even though sg `Icon` Canvas does not render in a cell grid.
4. **Header action fit on 390**: NativeShell `headerActions` has no overflow
   container; sound/notifications/command/settings + model chip/share must fit
   or be split between `headerActions`/`toolbarActions`/More without custom
   shell styling. Verify in S2-A/C; if not, make a smaller critical set in
   `headerActions`.
5. **Plugin top-band placement**: `headerMeta` is the closest slot; it is
   hidden in compact desktop toolbar (moved into overflow popover) and on
   phone toolbar (moved into More sheet). Verify plugin top-band reachability
   and no blank panel; record placement change.
6. **Right pane / resizable content**: NativeShell has no right-pane slot;
   S2-C keeps `SessionStatusPane` as an inner content column and keeps
   `resizable.tsx` as content utility unless Owner accepts plain content
   columns. `Resizable` handle/band styling remains Keel content until S4;
   confirm that is outside the "no shell style override" boundary.
7. **Existing specs/tests conflict**: `client-shell` (48pt bar/controlsOffset/
   app-drawn controls/208px rail), `app-shell` (custom material plan/gradient,
   4+More wording, 208px rail), `pane-resize` (left/secondary/right rail
   contract) and `ui-kit` (WorkspaceShell/SettingsShell parameters) name the
   old shell; each slice must update those specs and test expectations in the
   same PR. This planning change records the supersession but does not pretend
   implementation happened.
8. **Windows/Mica visual verification**: old `installWindowMaterial` used
   window `backdrop:"window"` Mica; sg uses view-level `windows` blur on a
   transparent window. If no Windows runner is available, evidence marks the
   Windows path as code-path/UNCOVERED with reason (never claims a capture).
9. **`sg-v1.7.0` dependency bump**: tag exists; no blocker. Separate bump PR
   must pin `sg-v1.7.0` (`66ab972`), update NOTICE/smoke `SG_VERSION`, and
   re-run `nsh check`/tests; do not pin untagged main. S2-D must wait for it.
