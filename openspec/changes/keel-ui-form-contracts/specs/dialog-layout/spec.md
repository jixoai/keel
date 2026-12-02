# dialog-layout Specification

## Purpose

Defines the dialog frame: a fixed header, one scrollable body and a fixed
footer, with an optional fixed left navigation and scrollable right body.

## ADDED Requirements

### Requirement: Header and footer never scroll

A dialog MUST render its title/description/close header and its footer outside
the scrolling region. Only the body content may scroll. Scrolling the body MUST
NOT move the header or footer out of view.

#### Scenario: long body
- **WHEN** a dialog's body content is taller than the available card height
- **THEN** the body scrolls
- **AND** the header and footer remain visible

#### Scenario: short body
- **WHEN** the body fits inside the card
- **THEN** the dialog stays content-sized (unless `fill` or a bounded height is
  requested)
- **AND** no unnecessary scroll container is visible

### Requirement: Left navigation stays fixed

When a dialog declares a left navigation, the navigation MUST stay fixed and
only the right body MUST scroll. The navigation MUST NOT scroll with the body.

#### Scenario: settings dialog with navigation
- **WHEN** the reader scrolls a long right-hand form
- **THEN** the left navigation remains in place
- **AND** only the right body moves

### Requirement: Existing dialog behavior is preserved

The frame change MUST preserve `maxHeight`, `fill`, safe-area bottom padding,
Escape/backdrop close, accessibility labeling and existing test IDs. Existing
call sites that pass `children` MUST keep working without passing a new body
component.

#### Scenario: existing provider dialog
- **WHEN** the provider editor opens with its existing `maxHeight`
- **THEN** the same dialog and fields render
- **AND** the body scrolls while title and actions stay fixed

### Requirement: Regions are testable

The dialog MUST expose stable IDs for its header, body, optional navigation and
footer so a UI harness can assert scroll behavior without screenshots.

#### Scenario: harness assertion
- **WHEN** the harness measures the body scroll offset
- **THEN** the header and footer offsets are unchanged
