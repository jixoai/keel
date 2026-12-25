# macOS evidence — hidden title bar overlay

Build: worktree `feat/window-controls-overlay` at main `7e45797e`, nsh 0.8.1
(`nsh 0.8.1 (98b97b1)`), macOS 27.2.1 (26B131) arm64.

Method: `nsh run --target macos --background --window-size 1200x832` from
`web/`, with `nsh.json`'s app id temporarily changed to
`com.fde2e.keel.wcopro` so the development host wrote no preferences or
storage into the user's running `com.fde2e.keel` instance. The product
`nsh.json` (app id `com.fde2e.keel`) is what the branch commits. The window
opened without an API (the login gate's offline state is expected); the top
strip and the window chrome are the subject.

## Before

From the acceptance report on main `7e45797e`, §4:

- `before-titlebar-vs-systembar.png`: a 32pt light AppKit title bar above the
  48pt dark app bar.
- `before-wco-gap-annotated.png`: the traffic lights sit 32pt above the app
  bar; the brand sits 12pt from the window's left edge because
  `titleBar().left` was 0.

## After

`after-native-top.png` (window 1200×832, captured with `screencapture -l`).

Accessibility tree (AX, points; window at 360,61 1200×832):

| Element | Position | Size | Meaning |
|---|---|---|---|
| `keel-system-bar` | 360, 61 | 1200×48 | The app bar starts at the window's top edge; no 32pt system strip above it. |
| `books-top` (brand/drag/plugin) | 442, 73.5 | 910×22 | 82pt from the window's left edge: clears the traffic lights with the 12pt gap. |
| close button | 367, 76 | 16×16 | Centered in the 48pt bar (bar 61..109, center 85; button 76..92, center 84). |
| minimize button | 390, 76 | 16×16 | Same row. |
| full-screen button | 413, 76 | 16×16 | Same row. |
| `system-bar-window-controls` | — | — | Absent: macOS keeps the system controls, so the app draws no duplicates. |
| `system-bar-sound` … `system-bar-command` | 1360..1520, 70.5 | 28×28 | The six system actions are unchanged and inside the bar. |

The system bar's right side is at 1560 (window right), so on macOS
`titleBar().right` is 0 and the base gutter applies there.

## What the native run caught

The first build cached `barInsets()` in the component body; NSH components run
once, so the bar froze the pre-window value (`titleBar()` all zeros) and the
brand stayed at 12pt under the traffic lights. Moving the reads inline in the
`style` attribute (the pattern the old `barPaddingLeft()` used) made the AX
value 82pt, as recorded above. The committed code has the inline form.

## Not covered here

- Windows real-machine run (Owner's acceptance): the `titleBar().right`
  reservation is tested through the pure metrics and the headless harness
  (`right = 138`, actions end before 150pt), and nsh 0.8.1's Windows source
  reports `caption_buttons × 46` on `right`.
- Drag/double-click and native edge resize were not driven by synthetic
  events; the bar is the `nsh/base` `TitleBar` component (which owns both) and
  the window keeps its system frame (no `frame: "none"`), so resize remains
  the platform's.
