# Proposal: feat-overlay-spacing-open-evidence

## Why

Issue #446 split five overlay-spacing files out of #438 because that PR could
not prove their visual effect: `dialog.tsx`, `popover.tsx`,
`context-menu.tsx`, `dropdown-menu.tsx`, and `tooltip.tsx` change spacing that
only exists while the overlay is open. The generic page screenshots in #438
never opened a Dialog, Popover, ContextMenu, DropdownMenu, or Tooltip, so the
review could not distinguish the old values from the new ones. The split branch
`task/kit-overlay-spacing-followup` already carries the five-file patch
(overlay patch at `6574bf56`, code head `55dd2fae`, on top of `def5b287`), but it has no OpenSpec change
and no open-state evidence.

## What changes

Align the five overlays to the 4px token ladder (`space.sm = 4`,
`space.md = 8`, `space.lg = 12`, `space.xl = 16`) and prove the difference in
their real open state:

- `web/src/ui/kit/components/dialog.tsx` — card section gap `space.xl` (16px)
  becomes `space.lg` (12px) inside the unchanged 16px padding, so the frame is
  one step wider than the section rhythm.
- `web/src/ui/kit/components/popover.tsx` — popup `offset` 6 → `space.sm` (4),
  `margin` 8 → `space.sm` (4), outer `padding` `space.lg` (12) → `space.xl`
  (16), and the inner content stack gap `space.md` (8) → `space.lg` (12).
- `web/src/ui/kit/components/dropdown-menu.tsx` — `offset` 6 → `space.sm` (4),
  `margin` 8 → `space.sm` (4).
- `web/src/ui/kit/components/context-menu.tsx` — `offset` 6 → `space.sm` (4),
  `margin` 8 → `space.sm` (4).
- `web/src/ui/kit/components/tooltip.tsx` — `offset` 6 → `space.sm` (4), and
  inline padding `space.md` (8) → `space.lg` (12); block padding stays
  `space.sm` (4).

The matching evidence package opens each real overlay in the packaged
ComponentsPreview canvas (`?mode=canvas&overlay=<Name>:open` or a real
trigger), captures before (`def5b287`) and after (code head `55dd2fae`) at 1280×800 and
390×844 in dark/light, asserts the measured geometry per file, and records a
production regression over `/kit?fixture=1` and `/kit` for storage keys,
console/page/HTTP errors, and horizontal overflow.

## Non-goals

- No other production file changes: the diff stays at the five kit components
  plus this change's documents/evidence.
- No new preview features, manifest entries, or tokens; the existing overlay
  URL control and canonical canvas are used as-is.
- No changes to #438's 12-file carve-out or to #433's coverage inventory.
- No semantic/behavior change: placement, closing policy, roles, and
  accessibility labels are untouched; only spacing tokens change.

## Owner acceptance

Each of the five files has a real open-state before/after screenshot pair at
1280×800 and 390×844 in dark/light, a measured geometry assertion traceable to
that file, and an UNCOVERED=0 report. Production regression shows unchanged
storage keys, zero console/page/HTTP errors, and no new horizontal overflow.
Strict OpenSpec validation and the kit/web gates pass; the change remains open
for independent review and is not self-merged.
