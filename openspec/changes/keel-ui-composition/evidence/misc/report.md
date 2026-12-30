# Misc screens Weight decomposition — evidence (#717)

- Branch: `task/weights-misc-cleanup` (PR #740)
- Base commit: `876166eff` (origin/main; rebased)
- Code commit: `16ad8de79a3477b0389c555b2b1861ae2807addf`
- Domains touched: `web/src/weights/books/` (+10 machines) and `web/src/weights/workspace-nav/` (+5 machines); 15 machines, 95 registered weights total (6 domains).
- Screens: `web/App.tsx`, `web/src/screens/{cli-capability,command-palette,delete-dialog,login,plugins,sandbox-grants,sandbox-tree,system-bar,workspace-columns}.tsx` (+ `command-palette-states.harness.tsx`).
- Generated: 2026-12-30

## Delivered

- All bare `signal(...)` in the scoped screens removed: drafts/measured widths/payloads are controller inputs on the runtime seam (`createWeightInput` in `web/src/weights/runtime.ts` + domain `*-state.ts` modules); visible faces derive from pure machines (`web/src/weights/books/*.machine.ts`, `web/src/weights/workspace-nav/*.machine.ts`). No state moved into `web/src/data/`.
- Workspace-nav TUI state gate covers all 17 weights: `faces.tsx` adds AppShell/SingleScreen/SidePane/Toasts/WorkspaceWidths faces; `fixtures.ts` adds `*_FACTS`; `weights.harness.tsx` mounts them; `FACE_PREFIX` lists the 5 new prefixes; every declared state asserts the derived marker present and a forged sibling absent.
- `ui-composition-lint`: 0 fresh / 0 structural; baseline tightened 360 -> 317 (+0 / -43 own entries; other lanes' 72 resolved kept).
- `web/src/data/*.ts` signals audited in PR body (15 files, 318 declarations; stores + 10 module-level cells) — findings only, no relocation.
