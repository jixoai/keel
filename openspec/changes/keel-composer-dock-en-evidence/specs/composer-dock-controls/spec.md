# composer-dock-controls delta (keel-composer-dock-en-evidence)

## ADDED Requirements

### Requirement: Composer dock fits the English locale and first frame is narrow

The composer dock controls MUST fit the English locale at every tier: at 320
and 390 with "Full access" the context value/percent and the access control
MUST NOT overlap and MUST stay inside the composer, and the mid-tier boundary
MUST NOT overflow the first row with English labels. Before the composer width
is measured (width 0) the dock MUST take the narrow tier so a narrow device
does not flash the wide layout on the first frame.

#### Scenario: English narrow widths fit

- **WHEN** the shell renders with locale en at 320 and 390 and the access mode
  is Full access
- **THEN** the context block, percent and access control are visible, inside
  the composer, and do not overlap, and the narrow row stays within its height
  budget
- **AND** under a 300 px composer the access trigger shows the compact visible
  label (`Full`) while its accessible name and the menu rows keep
  `Full access`

#### Scenario: English mid boundary fits

- **WHEN** the composer is 380–399 px wide with English labels (the old mid
  band) or 400 px (the first mid composer after the fix)
- **THEN** no tier overflows: 380–399 stay on the narrow one-row tier and
  400 opens the mid two-row tier with the first row (model + access mode)
  inside the controls and the composer width

#### Scenario: first frame does not flash wide

- **WHEN** a narrow window (390) mounts the composer before the width is
  measured (width 0)
- **THEN** the dock renders the narrow tier, not the wide one, and settles to
  the measured tier on the next frame
