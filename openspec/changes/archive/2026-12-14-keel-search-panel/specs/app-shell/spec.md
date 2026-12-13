# app-shell Specification

## ADDED Requirements

### Requirement: The command palette is a one-line search surface

The global command palette (Mod+K) MUST render every row on one line: a long
session title MUST ellipsize, never wrap inside its row, and MUST NOT draw over
the rows above or below. The drawn row and the native item MUST share one named
height. The search bar MUST be one surface: a transparent, borderless input
with one bottom rule inside the card. The card MUST meet the viewport with the
Dialog's own insets and MUST NOT clip a row or the search field at 1440, 1024,
768 or 390.

#### Scenario: a 60-rune session title

- **WHEN** a session whose derived title is at the server's 60-rune limit
  appears in the palette at 390 or 1440
- **THEN** the row is one line with an ellipsis
- **AND** the row's text box stays inside its row box, and the row starts at or
  after its predecessor's end

#### Scenario: a phone's touch floor

- **WHEN** the palette renders at 390
- **THEN** the search field and every row are at least 44px tall
- **AND** every row still spans the list's width as one press target

#### Scenario: shared row height

- **WHEN** the palette renders on a pointer layout or at 390
- **THEN** the drawn row and the native item share the named height, 32px on a
  pointer layout and the 44px touch floor below 768

#### Scenario: one search surface

- **WHEN** the palette's search bar renders
- **THEN** it is a transparent, borderless input with one bottom rule inside
  the card, not a form-field shell inside a second bordered bar

### Requirement: The palette covers its states and keeps the keys

The palette MUST have a designed face for idle, typing/results, loading,
empty and error. The search field MUST hold the keyboard focus on open; Up/Down
MUST move the visible highlight; Escape MUST clear a query first and close on
the next press. The palette MUST NOT change the session list's search semantics:
the local filter and the bounded message search's 250ms debounce stay as they
are.

#### Scenario: designed states

- **WHEN** the palette is idle, reading the command catalog, or the 命令
  group's read fails
- **THEN** idle shows all groups, loading shows the catalog read in the search
  suffix, and error shows the failed-read row
- **AND** typing shows the native label and keyword filter

#### Scenario: the empty state

- **WHEN** the query matches no row
- **THEN** the kit's empty state is shown with a next-step sentence
- **AND** the search field still holds the focus

#### Scenario: Escape in two stages

- **WHEN** the palette is open with a query and Escape is pressed
- **THEN** the query clears and the full list returns
- **WHEN** Escape is pressed again
- **THEN** the palette closes

#### Scenario: arrow keys move the highlight

- **WHEN** the palette is open and ArrowDown is pressed
- **THEN** the next row carries the highlight wash and the search field keeps
  the focus
- **WHEN** ArrowUp is pressed
- **THEN** the highlight returns to the previous row
