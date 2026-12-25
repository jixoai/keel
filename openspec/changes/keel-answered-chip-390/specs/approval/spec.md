# Approval answered chip Specification

## ADDED Requirements

### Requirement: Answered chip fits the conversation column

The answered decision chip MUST NOT extend past the conversation viewport at
any supported width. When the answer is wider than the column, the chip MUST
cap at the column width and the status line MUST wrap so the answer body and
the trailing `· 已记录你的选择` remain readable, and the chip's right corner
radius remains inside the column. The desktop (1280) chip MUST keep its
compact one-line shrink-to-fit layout.

#### Scenario: Phone long answer

- **WHEN** an answered free-text decision with an answer wider than the 390
  conversation column renders at 390×844
- **THEN** the status text wraps inside the chip, the full status line and the
  answer body are unclipped, and the chip's right edge is inside the viewport

#### Scenario: Desktop unchanged

- **WHEN** the same answered decision renders at 1280×900
- **THEN** the chip remains one line and shrink-to-fit, ending before the
  column's right edge, with no clipping

#### Scenario: Decision contract untouched

- **WHEN** the chip renders in any state
- **THEN** the answer label, the `· 已记录你的选择` status, the decision status
  truth, and the #301/#322 free-text and pause/resume behavior are unchanged
