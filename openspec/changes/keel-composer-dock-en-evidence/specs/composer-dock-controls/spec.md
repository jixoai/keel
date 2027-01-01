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

#### Scenario: English mid boundary fits

- **WHEN** the composer is 380–395 px wide with English labels
- **THEN** the first row (model + access mode) does not overflow the controls
  or the composer width

#### Scenario: first frame does not flash wide

- **WHEN** a narrow window (390) mounts the composer before the width is
  measured (width 0)
- **THEN** the dock renders the narrow tier, not the wide one, and settles to
  the measured tier on the next frame
