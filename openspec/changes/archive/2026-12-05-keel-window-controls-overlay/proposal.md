# Proposal: keel-window-controls-overlay

## Why

Issue #8 asks the native client for a Window Controls Overlay (WCO) window:
one hidden title bar that the app draws from the window's top edge, with the
system's own controls (macOS traffic lights, Windows caption buttons) floating
over the app's 48pt system bar.

The macOS acceptance report for main `7e45797e`
(`/tmp/keel-mac-accept-53885/evidence/REPORT.md` §4) measured the gap:

- a 32pt light AppKit title bar sits above the app's 48pt dark system bar,
  splitting the top of the window into two color bands;
- the traffic lights stay at y=77 in the system bar, 32pt above the app bar;
- `titleBar()` is all zeros, so `windowControlsAvailable()` is false and the
  app draws no buttons — correct today, but there is no hidden-bar layout at
  all;
- Windows has the same gap (W4/W5): once hidden, the system caption buttons
  take `titleBar().right` (3 × 46pt), but the app bar only pads its left edge,
  so its actions would sit under the system buttons.

The six gaps in the report are the scope of this change: W1 hidden title bar,
W2 macOS controls offset, W3 title-bar drag/double-click and native resize,
W4/W5 Windows right reservation, W6 the app-drawn controls gate.

## What Changes

- `web/nsh.json` gains the main window's launch options:
  `window.titleBar = { style: "hidden", height: 48, controlsOffset: { x: 8, y: 16 } }`.
  The runner reads them before the first frame, so there is no light title bar
  flash and no app-side `set()` race.
- `SystemBar` becomes a `nsh/base` `TitleBar`: the whole 48pt row drags the
  window and double-clicks it like the system title bar, while its buttons keep
  their presses.
- The bar pads both edges from `titleBar()`: `left` (macOS traffic lights) and
  `right` (Windows/Linux caption buttons) plus the kit's small gap. Without a
  hidden bar the kit gutter stays; on the web and in a terminal the host
  reports no area and nothing changes.
- `WindowControls` keeps its meaning: the app draws minimize/maximize/close
  only when a hidden bar exists and the host reserves no native control width
  (`height > 0 && left === 0 && right === 0`). macOS/Windows hidden bars keep
  their system controls, so the app draws none; full screen, where macOS can
  hide the lights, is the branch that draws them.
- The window keeps the native frame: hidden title bar is not frameless, so
  eight-way resize stays the platform's. The app does not add edge views that
  fake resize handles.
- Web and TUI do not enable a hidden title bar and never show window buttons.

## Impact

- Affected specs: `client-shell` (desktop system bar / window chrome).
- Affected code: `web/nsh.json`, `web/src/screens/system-bar.tsx`, a small
  pure-metrics module beside it, and its tests.
- No server, wire, storage or dependency change.
- Native acceptance on Windows remains with the Owner; macOS evidence is
  captured from an isolated app in this change.

## Out of scope

- Custom-drawn traffic lights or caption buttons that replace the system's
  (the report's W6 keeps the system buttons floating over the app bar).
- Frameless (`frame: "none"`) windows. Keel stays with the system frame so
  resizing, shadows and window controls remain the platform's.
- A Windows real-machine run (the same `titleBar().right` contract is derived
  from nsh 0.8.1's Windows source and tested through the pure metrics).
