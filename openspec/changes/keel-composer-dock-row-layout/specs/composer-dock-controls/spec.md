# Composer dock controls delta (keel-composer-dock-row-layout)

## ADDED Requirements

### Requirement: Composer dock controls adapt to the composer width

The composer dock controls MUST choose their layout from the composer's
measured width in three tiers: narrow (<= 399 px, #781; was 379) one touch
row with the model icon only and the context filling the middle; mid
(400–639 px) two rows with model and access first and the context as one
inline usage line second; wide (>= 640 px) one balanced row. Before
measurement (width 0) the dock MUST take the narrow tier. No tier MAY keep
an unconditional `flex: 1` spacer before the context.

#### Scenario: 390 and 768 fit

- **WHEN** the composer renders at 390×844 or 768×900 (289 px two-pane
  composer)
- **THEN** the dock is one row <= 44 px, the model and access controls clear
  the 44 px touch floor, the context block fills between them (adjacent gaps
  <= 8 px), a control widening to 完全访问 stays inside the composer, and the
  768 busy toolbar keeps its single-row height budget (composer <= 164)

#### Scenario: mid widths split into two rows

- **WHEN** the composer is 480 or 1024 px wide
- **THEN** the model and access mode share the first row, the context block
  is one inline line on the second row spanning the composer width, and no
  horizontal empty gap larger than one row gap separates the model from the
  context

#### Scenario: wide row is balanced, not split

- **WHEN** the composer is 735 px wide (1280 window)
- **THEN** the dock is one row <= 32 px with the model at the start, the
  inline usage line filling the middle (meter > 100 px) and the access mode
  at the end, with at most 12 px between the model control and the context
  block (the old 281 px void is gone)

### Requirement: Context capacity reads as one usage unit

The context readout MUST keep its facts together: in the inline form
used/window, the meter, percent and remaining share one line with the meter
stretching in between; in the narrow stacked form value and percent share
the first line and the meter and remaining the second. A meter MUST NOT
collapse to zero width while its readout has room.

#### Scenario: inline usage line

- **WHEN** the composer is 480, 1024 or 1280 px wide
- **THEN** the value, meter, percent and remaining sit on one vertical band
  with the meter between the value and the percent, and the meter is wider
  than 60 px (100 px on the wide row)

#### Scenario: stacked narrow readout

- **WHEN** the composer is 390 or 768 px (narrow tier)
- **THEN** the value and percent share the first line and the meter and
  remaining share the second, with the block filling the row between the
  model control and the access mode
