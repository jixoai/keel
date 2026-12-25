# composite-input Specification

## Purpose

Defines shared composition for fields that combine a text control with leading
or trailing addons, and the inline slot used by reference-style inputs.

## ADDED Requirements

### Requirement: An input group has one frame

A composite field MUST draw exactly one border and one focus ring. The inner
text control MUST not draw its own frame inside the group. Addons MUST sit at
`inline-start`, `inline-end`, `block-start` or `block-end` without changing the
group's outer geometry.

#### Scenario: leading select
- **WHEN** an input group contains an inline-start select and a text control
- **THEN** the focus ring surrounds the whole group once
- **AND** pressing the addon focuses the text control

### Requirement: Buttons in a group keep their own press

A button inside an addon MUST receive its own press and MUST NOT be swallowed
by the input's focus handling.

#### Scenario: trailing clear
- **WHEN** the reader presses a clear button in an inline-end addon
- **THEN** the button action runs
- **AND** the group does not open or focus the field as a side effect

### Requirement: Combobox supports an inline-start slot

The kit combobox MUST accept an inline-start slot (default: search icon) and an
inline-end slot without changing existing call sites. The text input MUST remain
the single editable control; the slot MUST NOT introduce a second input.

#### Scenario: existing search
- **WHEN** a combobox is used without slot props
- **THEN** it renders the current search icon
- **AND** existing tests and call sites behave unchanged

### Requirement: One-off composite fields are migrated or documented

Every repeated composite input MUST use the shared group/combobox vocabulary or
carry a comment explaining why it cannot. The migration MUST NOT change stored
formats, wire payloads or permission gates.

#### Scenario: audit exception
- **WHEN** a field cannot use the shared control (platform constraint)
- **THEN** the call site documents the reason
- **AND** a test still covers its focus and error behavior
