# Misc screens Weight decomposition — evidence (#717)

- Branch: `task/weights-misc-cleanup` (PR #740)
- Base commit: `b34185218218e5424b60db30aad902113bcda926` (origin/main, #739 books merged; rebased)
- Code commit: `3ca91c41b82e91550fe92e8e79cfdd033c7b4624`
- Domains touched: `web/src/weights/books/` (+10 machines) and `web/src/weights/workspace-nav/` (+5 machines); 15 machines (10 books + 5 workspace-nav), 110 registered weights total (6 domains: books 36, workspace-nav 17, board 14, settings 18, workspace-chat 24, example 1).
- Screens: `web/App.tsx`, `web/src/screens/{cli-capability,command-palette,delete-dialog,login,plugins,sandbox-grants,sandbox-tree,system-bar,workspace-columns}.tsx` (+ `command-palette-states.harness.tsx`).
- Generated: 2026-12-30

## Delivered

- All bare `signal(...)` in the scoped screens removed: drafts/measured widths/payloads are controller inputs on the runtime seam (`createWeightInput` in `web/src/weights/runtime.ts` + domain `*-state.ts` modules); visible faces derive from pure machines (`web/src/weights/books/*.machine.ts`, `web/src/weights/workspace-nav/*.machine.ts`). No state moved into `web/src/data/`.
- Workspace-nav TUI state gate covers all 17 weights: `faces.tsx` adds AppShell/SingleScreen/SidePane/Toasts/WorkspaceWidths faces; `fixtures.ts` adds `*_FACTS`; `weights.harness.tsx` mounts them; `FACE_PREFIX` lists the 5 new prefixes; every declared state asserts the derived marker present and a forged sibling absent.
- `ui-composition-lint`: 0 fresh / 0 structural; baseline 256 -> 213 in the merged tree (+0 / -43 own entries; 72 pre-existing other-lane resolved kept).
- `web/src/data/*.ts` signals audited in PR body (15 files, 318 declarations; stores + 10 module-level cells) — findings only, no relocation.
