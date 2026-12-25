# Design

## Scope and ownership

This change owns exactly five production files — the overlay-spacing split
from #438 — plus its OpenSpec documents and script-generated evidence:

```
web/src/ui/kit/components/dialog.tsx
web/src/ui/kit/components/popover.tsx
web/src/ui/kit/components/context-menu.tsx
web/src/ui/kit/components/dropdown-menu.tsx
web/src/ui/kit/components/tooltip.tsx
openspec/changes/feat-overlay-spacing-open-evidence/**
```

The branch is rebased onto `origin/main` (`def5b287`) before evidence capture.
The baseline for every before/after pair is that main commit; the after side is
the evidence-bound head commit of this branch.

## Spacing model

The kit's ladder is 4 / 8 / 12 / 16. The patch applies one Gestalt rule: the
outer frame is one step wider than the sections it frames, and separated
surfaces sit one grid step away from their anchor.

| File | Property | Before | After | Token |
|---|---|---|---|---|
| `dialog.tsx` | card section gap | 16 | 12 | `space.lg` |
| `popover.tsx` | popup offset | 6 | 4 | `space.sm` |
| `popover.tsx` | popup safe margin | 8 | 4 | `space.sm` |
| `popover.tsx` | popup outer padding | 12 | 16 | `space.xl` |
| `popover.tsx` | inner content gap | 8 | 12 | `space.lg` |
| `dropdown-menu.tsx` | popup offset | 6 | 4 | `space.sm` |
| `dropdown-menu.tsx` | popup safe margin | 8 | 4 | `space.sm` |
| `context-menu.tsx` | popup offset | 6 | 4 | `space.sm` |
| `context-menu.tsx` | popup safe margin | 8 | 4 | `space.sm` |
| `tooltip.tsx` | popup offset | 6 | 4 | `space.sm` |
| `tooltip.tsx` | inline padding | 8 | 12 | `space.lg` |

`popupSurface()` adds a 1px glass border, so a measured popup inset is
`token + 1` in the NSH web player (e.g. 12 + 1 = 13 before, 16 + 1 = 17
after). The evidence script asserts those exact measured values rather than
raw CSS `gap` strings, because the NSH layout engine positions children
absolutely and does not project `gap` into computed CSS.

## Evidence architecture

`evidence/capture.mjs` (new file inside this change, script-generated output,
never hand-written) does three passes per phase (baseline `def5b287` and the
code head `55dd2fae`):

1. **Preview open-state pass.** Serves the packaged canonical canvas bundle
   built by `scripts/preview-canvas-build.mjs` on an ephemeral loopback port.
   For Dialog / DropdownMenu / Tooltip / Popover it navigates to
   `?mode=canvas&theme=<theme>&overlay=<Name>:open`, which the existing
   chrome effect turns into a real `preview.presentRequest` with
   `open: true`; the presentation player mounts the real component with
   `initialOpen`. ContextMenu uses a real secondary click on its trigger.
   Captures 1280×800 and 390×844 × dark/light and measures:
   - Dialog: card section gap (direct children of the `region` card), padding,
     and the unchanged header stack.
   - Popover: anchor offset, outer padding, and the safe-area margin under a
     clamped placement (390 right variant).
   - DropdownMenu: anchor offset, start alignment, and clamped safe margin.
   - ContextMenu: pointer-open offset and clamped safe margin.
   - Tooltip: anchor offset, horizontal padding, vertical padding.
   Plus a TUI layout supplement for Popover's inner gap (the canonical
   preview scenario has one child, so the browser cannot observe the inner
   gap; the existing two-child overlay harness measures it on the TUI target).
2. **Production regression pass.** Serves fresh production web packages built
   from the same two commits. For `/kit?fixture=1` and `/kit` at 1280×800 and
   390×844 × dark/light it records route markers, localStorage keys, console/
   page/HTTP errors, and document horizontal overflow.
3. **Report pass.** Writes `report.json` and `report.html` with source commit,
   source/package SHA-256, every check and measurement, error matrix, and the
   per-file audit (each of the five files maps to its own screenshots and
   assertions). `report.html` is generated from `report.json`; no screenshot
   pair is claimed without its file mapping.

## Verification

- Package the canonical canvas and both production apps from clean worktrees
  (baseline `def5b287`, after = code head `55dd2fae`); package hashes recorded.
- Run the evidence script from the change directory; it starts ephemeral
  loopback servers and closes them before exit.
- Gates: `cd web && nsh check`, `cd web/kit && nsh check && nsh test`,
  `node web/kit/gen-registry.mjs --check` (when applicable),
  `node scripts/preview-boundary.mjs`, `git diff --check`, and
  `openspec validate feat-overlay-spacing-open-evidence --strict`.
- No merge: independent review decides.
