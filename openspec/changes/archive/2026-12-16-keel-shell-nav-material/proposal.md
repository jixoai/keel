# Proposal: keel-shell-nav-material

## Why

Issue #381 (0.21.0 体验报告) items 1 and 2 are one shell line:

1. the primary navigation and the top bar still paint an opaque fill
   (`color.sidebar` / `alpha(color.panel, 0.97)`), so the shell reads as a web
   page with painted panels instead of a desktop app whose chrome belongs to
   the window;
2. the left navigation does not follow the macOS sidebar references the Owner
   attached (Fig 2 expanded, Fig 3 collapsed): there is no labelled primary
   list, no real collapsed state, and no phone "4 + 更多" pattern.

The runtime already exposes the system materials the report asks for — the
window's `transparent` / `backdrop` attributes (`Backdrop = "none" | "window" |
"sidebar" | "popover" | "hud"`, mapped by each platform to macOS visual-effect
materials and Windows 11 Mica/Mica Alt/Acrylic), a view's
`macos={{ backdrop }}` (`NSVisualEffectView`) and
`windows={{ backdrop: { material: "blur" } }}`, and a `glassEffect` style
(iOS 26 / macOS 26 Liquid Glass) — so this change wires those instead of
inventing any native API. Web and Linux have no system material and get the
explicit gradient fallback the Owner asked for.

Item 3 (settings information architecture) is **not** in this change: the
Owner put it on hold pending clarification, and the settings grouping is left
untouched.

## What Changes

1. **Material shell surfaces** — the global system bar and the workspace
   header stop painting opaque backgrounds; the primary and secondary
   navigation stop painting `color.sidebar`. A new kit module
   (`web/src/ui/kit/layout/materials.ts`) resolves one plan per host:
   - macOS 26+ → Liquid Glass (`glassEffect` + `glassTintColor`);
   - macOS < 26 → Vibrancy (`macos.backdrop.material` `sidebar` / `headerView`,
     `blending: "behindWindow"`, `followsWindowActiveState`);
   - Windows 11 → Mica through `currentWindow().set({ transparent, backdrop:
     "window" })`, with the runtime's view-level `windows.blur` material;
   - Linux and any host without a system material → the CSS gradient fallback
     (no blur, no fake glass): light stays a bright, non-white gradient, dark
     its analogue, both distinct from the main surface and WCAG-checked;
   - web → the same gradient fallback; the app root keeps the theme background
     so nothing claims a material the browser does not have.
2. **Left navigation per the macOS reference** — the primary navigation becomes
   a labelled list (`paneWidth.leftNav` 208px, its 168px floor on a 768–1023px
   desktop) with a small section caption, icon + label rows, and one selected
   pill, exactly the Fig 2 pattern; the secondary navigation (session index)
   keeps its own structure on the same material. Collapsed (Fig 3) hides the
   primary list completely, keeps the secondary navigation, and restores it
   from a system-bar toggle; the choice is persisted. Routes, capability gates
   and the settings page's grouping are unchanged.
3. **Phone primary navigation** — the bottom bar shows at most four entries
   plus 「更多」; 「更多」 opens a bottom sheet with the complete primary
   navigation list (unbounded, scrollable), so every future entry overflows
   into the sheet instead of squeezing the bar. Settings is one of the list's
   entries and therefore lives in 「更多」 on a phone.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `app-shell`: the shell IA requirement gains the labelled, collapsible
  primary list and the phone 4 + 更多 contract; new requirements cover the
  material resolution and the collapsed/expanded navigation states.

## Impact

- `web/src/ui/kit/layout/materials.ts` (new) + the kit layout barrel
- `web/src/ui/kit/layout/sidebar.tsx`, `workspace-shell.tsx`
- `web/src/screens/system-bar.tsx`, `web/src/screens/books/shell.tsx`,
  `web/src/screens/books/nav-model.ts` (new), `web/src/screens/books/nav-state.ts` (new)
- `web/theme.json` (shell surface tokens), `web/App.tsx` (root surface + window
  material boot), `web/src/desktop/shell.ts`
- tests: `web/src/ui/kit/layout/materials.test.ts`,
  `web/src/screens/books/nav-model.test.ts`, TUI app/shell cases, the shard
  manifest
- docs/site citations that point into the touched shell files
- `scripts/keel-shell-nav-material-evidence.mjs` (new) and
  `openspec/changes/keel-shell-nav-material/evidence/`
