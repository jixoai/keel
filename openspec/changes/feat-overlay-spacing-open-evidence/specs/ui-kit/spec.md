# ui-kit Specification

## ADDED Requirements

### Requirement: Overlay spacing MUST align to the 4px token ladder

The five overlay components MUST express their internal spacing through the
kit's 4px ladder (`space.sm` 4, `space.md` 8, `space.lg` 12, `space.xl` 16),
with no raw numeric offset/margin/gap that leaves the grid. Dialog section gaps
MUST sit one step inside the card padding; anchored popups MUST offset from
their anchor and safe area by one grid step; tooltip and popover padding MUST
use a ladder token.

#### Scenario: A dialog frames its sections
- **WHEN** an open `Dialog` renders a header and body inside its card
- **THEN** the card keeps its 16px padding, the direct section gap is 12px, and
  the header title/description stack keeps its 4px gap

#### Scenario: A popover frames its content
- **WHEN** an open `Popover` renders its popup
- **THEN** the popup sits 4px from its trigger and 4px from the safe area, its
  outer padding is 16px (one step above the 12px content stack), and its inner
  content children are separated by 12px

#### Scenario: A menu or tooltip anchors to its trigger
- **WHEN** an open `DropdownMenu`, `ContextMenu`, or `Tooltip` renders
- **THEN** the surface sits 4px from its anchor/pointer and 4px from the safe
  area, and the tooltip keeps 12px inline padding with 4px block padding

### Requirement: Overlay spacing changes MUST carry per-file open-state evidence

Each of the five overlay files MUST carry its own before/after open-state
evidence at 1280×800 and 390×844 in dark and light, with measured geometry
mapped to that file. The packaged ComponentsPreview canvas is the default
surface; `ContextMenu` MAY use the packaged production workspace where its real
trigger is drawn. A generic screenshot MUST NOT be shared across files.

#### Scenario: A reviewer audits the five overlay files
- **WHEN** the reviewer opens the change's evidence report
- **THEN** Dialog, Popover, ContextMenu, DropdownMenu, and Tooltip each show
  their own real open-state before/after screenshots and geometry assertions
  for the values changed in that file
- **AND** the report binds the baseline commit (`def5b287`), the code-head
  commit, the source/package hashes, and the capture-script hash, with
  UNCOVERED=0 or an explicit per-item explanation
- **AND** the docs-only evidence commit is recorded as a child of the code head,
  so the evidence is traceable without pretending the report can contain its
  own commit hash

#### Scenario: Production surfaces are regression-checked
- **WHEN** the reviewer examines the production regression section
- **THEN** `/kit?fixture=1` and `/kit` at 1280×800 and 390×844 in dark/light
  keep the same storage keys, report zero console/page/HTTP errors, and show
  no horizontal overflow on the after package
- **AND** `/kit` without fixture is a fallback/login-gate check only and MUST
  NOT be claimed as verification of the kit surface; the kit surface is
  verified by `/kit?fixture=1`
