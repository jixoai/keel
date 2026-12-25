# client-shell Specification

## ADDED Requirements

### Requirement: The desktop window uses a hidden title bar overlay

The native client MUST launch its main window with
`titleBar: { style: "hidden", height: 48 }` from `nsh.json`'s `window` options,
so the app's 48pt system bar starts at the window's top edge. On macOS it MUST
set `controlsOffset` to `{ x: 8, y: 16 }` so the system's traffic lights are
vertically centered in the 48pt bar. The window MUST keep the system frame
(hidden title bar, not frameless); eight-way resize MUST remain the platform's
native resize, and the app MUST NOT draw edge views that fake resize handles.

The system bar MUST be a `nsh/base` `TitleBar`: pressing and dragging it moves
the window and double-clicking it does what the system title bar does, while
the controls inside it keep their presses.

#### Scenario: macOS hidden title bar

- **WHEN** the macOS client opens its main window
- **THEN** there is no separate 32pt system title bar above the app bar
- **AND** `titleBar()` reports height 48 and a non-zero left control width
- **AND** the traffic lights are centered in the 48pt row
- **AND** the app's brand starts after `titleBar().left` plus one small gap

#### Scenario: Windows hidden title bar

- **WHEN** the Windows client opens its main window with the hidden bar
- **THEN** `titleBar().right` is non-zero and the system caption buttons stay
  over the right end of the app bar
- **AND** the app's right-hand actions end before that reserved width

#### Scenario: drag and double-click

- **WHEN** the reader drags the system bar
- **THEN** the window moves
- **AND** double-clicking performs the system title bar's default action

#### Scenario: native resize

- **WHEN** the reader drags a window edge or corner
- **THEN** the window resizes as the platform does
- **AND** no app-drawn resize handle is present

### Requirement: Window controls are drawn only without system controls

The app MUST draw minimize, maximize and close only when the host exposes a
hidden title bar and reserves no native control width: `titleBar().height > 0`
and `titleBar().left === 0` and `titleBar().right === 0`. When the hidden bar
reserves native control width (macOS traffic lights, Windows/Linux caption
buttons) it MUST NOT draw duplicate controls. On the web, in a terminal and
with the system title bar it MUST draw none and MUST NOT call window-control
APIs.

When it does draw them, each control MUST carry `desktop={{ windowControl }}`
so the platform performs the press; the app MUST NOT run a second JS handler.

#### Scenario: macOS and Windows hidden bars

- **WHEN** the hidden bar reports a non-zero left or right control width
- **THEN** `system-bar-window-controls` is absent
- **AND** the only controls are the system's own

#### Scenario: full screen without system controls

- **WHEN** the hidden bar reports a height and both control widths are zero
- **THEN** the bar may draw minimize, maximize and close
- **AND** each press is carried out by the platform through `windowControl`

#### Scenario: web and terminal

- **WHEN** the app runs on the web or in a terminal
- **THEN** the system bar shows no window buttons
- **AND** it makes no window-control call
