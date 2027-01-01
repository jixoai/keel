# client-shell delta (keel-windows-tray-lnk-launch)

## ADDED Requirements

### Requirement: Close-to-hide applies to the mounted main window

The desktop shell MUST wire the close-to-hide policy after the app's main
window exists, not from a module-evaluation read of `windows()`. It MUST pick
the implicit main window (`win.main`, else the first open window) through a
tracked window-list read, set `closeOnPress: false` on it and bind
`closePress` to `hide()`. Closing the window MUST hide it while keeping it in
`windows()`, and the app MUST NOT quit.

#### Scenario: first close hides, not destroys (Windows and macOS)

- **WHEN** the shell is installed before `mount(App)` and the app closes its
  main window with the close button
- **THEN** `windows()` still lists `main`, its state shows `visible: false`,
  and the app still runs
- **AND** `Application.on("reopen")` (a second launch) shows and focuses the
  same window again
- **AND** a second close/reopen cycle keeps the same behavior
- **AND** the install's cleanup removes the `closePress` listener and clears
  the wired set, so a stale listener does not outlive the install and a
  re-installed shell wires the window again

### Requirement: Wake actions resolve the current main window

Tray menu 显示 Keel, tray click, the wake shortcut, `reopen`, `secondInstance`
and `UrlScheme.open` MUST resolve the current main window from the live window
list on every call, so they show and focus the existing window whether it is
hidden, minimized or newly reopened. They MUST NOT depend on a window handle
captured at install time.

#### Scenario: tray wake after close

- **WHEN** the main window is hidden after a close press and the user picks
  显示 Keel or a second launch arrives
- **THEN** the existing main window is shown and focused
- **AND** no second window or process is created
