# Tasks: keel-window-controls-overlay

## 1. Hidden title bar (W1–W2)

- [x] 1.1 Add the main window's launch options to `web/nsh.json`:
      `window.titleBar = { style: "hidden", height: 48,
      controlsOffset: { x: 8, y: 16 } }`. Keep the rest of the window defaults
      (size, placement) untouched.
- [x] 1.2 Confirm the runner applies them before the first frame: no light
      AppKit title bar, no light flash, `titleBar()` reports height 48 while
      the window is shown.
- [x] 1.3 macOS: confirm the traffic lights are vertically centered in the
      48pt app bar (16pt buttons at y=16, x=8/31/54 in the acceptance
      baseline) and the left inset is `titleBar().left` (78pt) plus the kit's
      small gap.

## 2. TitleBar shell (W3, W6)

- [x] 2.1 Wrap `SystemBar` in `nsh/base`'s `TitleBar` so the whole 48pt row
      drags the window and double-clicks it like the system title bar; the
      bar's buttons, plugin panels and inputs still take presses.
- [x] 2.2 Move the drag region from the inner `books-top` row to the
      `TitleBar` wrapper and keep the plugin top-band slot intact.
- [x] 2.3 Keep the window with its native frame (hidden title bar, not
      `frame: "none"`): eight-way resize stays the platform's. Do not add edge
      views that fake resize handles.

## 3. Insets and window controls (W4–W5)

- [x] 3.1 Pad both edges from `titleBar()`: `left` (macOS traffic lights) and
      `right` (Windows/Linux caption buttons) plus one small gap; the kit
      gutter applies when the host reports no hidden bar.
- [x] 3.2 Keep `windowControlsAvailable()` semantics: true only for a hidden
      bar (`height > 0`) with no native control width (`left === 0 &&
      right === 0`); false on web, TUI and the system title bar.
- [x] 3.3 Verify macOS hidden (`left = 78`, `right = 0`) and Windows hidden
      (`left = 0`, `right = 138`) both draw no app buttons; the full-screen
      branch (height with no controls) may draw them.

## 4. Tests

- [x] 4.1 Unit-test the pure inset and controls decision for: macOS hidden,
      Windows hidden, system title bar, full screen, web/TUI.
- [x] 4.2 Open the real `SystemBar` headless with a faked `nsh/desktop`
      module: macOS hidden and Windows hidden show no
      `system-bar-window-controls`, and the brand/actions clear the reserved
      widths by layout bounds.
- [x] 4.3 TUI/web app tests: the system bar exists, no window buttons, no
      window-control API calls; the plugin/drag area and the five system
      actions are unchanged.
- [x] 4.4 `cd web && nsh check`; `nsh test` for the system-bar test and the
      books/TUI tests; `openspec validate keel-window-controls-overlay
      --strict`.

## 5. Evidence and delivery

- [x] 5.1 Capture macOS before/after from an isolated app: before from the
      acceptance report (`17-titlebar-vs-systembar.png`,
      `29-wco-gap-annotated.png`), after from this build; record the traffic
      light, bar and content origins and the window-control test id.
- [x] 5.2 If a native run is not possible in this environment, record the
      web/TUI evidence and state the native verification that remains; never
      fake a screenshot.
- [x] 5.3 Commit, push `feat/window-controls-overlay`, open a PR that
      references #8 and W1–W6; do not merge.
