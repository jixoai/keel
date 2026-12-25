# Board work-first layout

## Why

The `/board` route allocates most of its viewport to surrounding panels and chrome, leaving the task queue crowded and difficult to read. Issue #296 identified this as both a page defect and a gap in whole-application visual walkthroughs.

## What changes

- Make queue/task work the primary surface at desktop and mobile widths.
- Put secondary board panels behind keyboard-reachable disclosure controls, collapsed initially, and persist those local preferences.
- Keep fixed chrome to approximately one third of the viewport or less at 1280×900 and 390×844.
- Establish clear title, body, and metadata typography using the existing kit tokens.
- Add layout interaction/geometry coverage and before/after evidence, including a whole-app route walkthrough checklist.

## Non-goals

No board data, API, permission, or task-state behavior changes. No new visual primitives outside the kit.

## Owner acceptance

Issue #296: at 1280×900 and 390×844, in dark and light themes, the work surface remains primary, secondary panels are stowable, fixed chrome is at most about one third, controls are keyboard reachable, typography is legible, and no data or permission semantics change.
