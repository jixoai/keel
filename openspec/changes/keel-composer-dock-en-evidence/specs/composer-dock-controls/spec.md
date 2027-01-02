# composer-dock-controls delta (keel-composer-dock-en-evidence)

## ADDED Requirements

### Requirement: Composer dock fits the English locale and first frame is narrow

The composer dock MUST fit English at every tier: at 320 and 390 with "Full
access" the context value/percent and the access control MUST NOT overlap and
MUST stay inside the composer, and the mid-tier boundary MUST NOT overflow the
first row. Before the width is measured (width 0) the dock MUST take the narrow
tier so a narrow device does not flash the wide layout. This supersedes
keel-composer-dock-row-layout's old 379/380 band and width-0-wide rule.

#### Scenario: English narrow widths fit

- **WHEN** the shell renders with locale en at 320 and 390 and the access mode
  is Full access
- **THEN** the context block, percent and access control are visible, inside
  the composer, and do not overlap, and the narrow row stays within its height
  budget
- **AND** under a 300 px composer the access trigger shows the compact visible
  label (`Full`) while its accessible name and the menu rows keep
  `Full access`; opening the menu shows the `Full access` row (visible text
  and accessible name) and the trigger still reads `Full`

#### Scenario: mid boundary fits in both locales

- **WHEN** the composer is 380–399 px wide (the old mid band) or 400 px (the
  first mid composer after the fix), in en or zh-CN
- **THEN** no tier overflows: 380–399 stay on the narrow one-row tier with the
  icon-only model and context filling between, and 400 opens the mid two-row
  tier with the first row (model + access mode) inside the controls and the
  composer width, with the full access label visible

#### Scenario: overlong model name yields in mid

- **WHEN** the composer is 400 px (controls 374 px) in the mid tier and the
  model name is wider than the row (e.g. `DeepSeek V4.1 Flash Preview
  Experimental 2027 · High`, 358 px headless)
- **THEN** the model control shrinks before the access button, its label is
  left-aligned and clipped at the control edge (never painted under the access
  control), the access control stays full-width inside the dock controls and
  keeps its full accessible name, and the inline usage line keeps a readable
  meter (> 60 px)

#### Scenario: first frame does not flash wide

- **WHEN** a narrow window (390) mounts the composer before the width is
  measured (width 0)
- **THEN** the dock renders the narrow tier, not the wide one, and settles to
  the measured tier on the next frame
