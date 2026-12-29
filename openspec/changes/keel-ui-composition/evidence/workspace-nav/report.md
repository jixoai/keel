# workspace-nav Weight decomposition — evidence (#717)

Branch: `refactor/weights-workspace-nav` (based on `feat/ui-composition-doctrine`).
Domain: `web/src/weights/workspace-nav/` (12 pure machines, manifest, kit faces) +
`web/src/data/work-navigation-view.ts` (view seam) + 5 domain screens consuming
the machines.

## Pure state machines (`import type` only)

| Weight id | Machine file | States |
|---|---|---|
| `workspace-nav.work-navigation` | `work-navigation.machine.ts` | denied, loading, unavailable, error, empty, ready |
| `workspace-nav.work-mode` | `work-mode.machine.ts` | bots, projects, sessions |
| `workspace-nav.roster` | `roster.machine.ts` | denied, error, loading, teams-unreadable, teams-failed, teams-slow, empty, ready |
| `workspace-nav.roster-entry` | `roster-entry.machine.ts` | collapsed, permission, loading, error, empty, ready |
| `workspace-nav.project-create` | `project-create.machine.ts` | closed, open, submitting, error, icon-unavailable |
| `workspace-nav.work-draft-panel` | `work-draft-panel.machine.ts` | closed, open, submitting, error, created-retry, denied, abandon-confirm |
| `workspace-nav.session-list` | `session-list.machine.ts` | loading, ready, empty, search-empty, error, denied, refreshing |
| `workspace-nav.session-source` | `session-source.machine.ts` | all, mine, shared |
| `workspace-nav.session-status-pane` | `session-status-pane.machine.ts` | empty, ready, plugins-loading, plugins-denied, plugins-error, deliverables-loading, deliverables-denied, deliverables-error, deliverables-empty, preview-open |
| `workspace-nav.workspace-columns` | `workspace-columns.machine.ts` | single-column, split, split-with-side-pane |
| `workspace-nav.row-interaction` | `row-interaction.machine.ts` | rest, hover, focus, menu-open |
| `workspace-nav.project-bot-group` | `project-bot-group.machine.ts` | collapsed, expanded, auto-expanded |

Manifest: `web/src/weights/workspace-nav/manifest.ts` exports
`domainWeights: WeightMeta[]`; every machine state is mapped to a
solid-glass `PreviewStateId` (bidirectional, asserted by the machine test and
the composition lint). Registry updated via `node scripts/gen-weight-registry.mjs`.

## Components

- `web/src/weights/workspace-nav/faces.tsx` — kit-only Weight faces driven by
  `createWeightController` (WorkNavigationFace, RosterFace, RosterEntryFace,
  WorkModeFace, ProjectCreateFace, SessionListFace, SessionStatusPaneFace,
  RowInteractionFace, ProjectBotGroupFace).
- `web/src/screens/work-navigation.tsx`, `work-draft-panel.tsx`,
  `session-list.tsx`, `session-status-pane.tsx`, `workspace-columns.tsx` —
  Page-Content screens that sync live facts into the machines
  (`untracked` dispatch in effects), read the derived state for every face,
  and route mutations through machine events (mode select/query change/sandbox
  open-close/roster toggle-expand/load-more/abandon flow/refresh/source
  select/plugin + deliverables facts/pane toggle/width persist/row interaction/
  project group toggle).

## Tests (run in this worktree)

- `web/src/weights/workspace-nav/machines.test.ts` — 18 table-driven cases:
  every machine's states/initial, meta mapping bidirectional, every
  `(state, event)` transition, rejected-path codes, effects and reachability.
- `web/src/weights/workspace-nav/weights.tui.test.tsx` — 7 TUI cases mounting
  the production faces per machine state (incl. negative control).
- Domain screens: `work-navigation.test.tsx` (18), `workspace-s2c.web.test.tsx`
  (10), `session-freeze.tui.test.tsx` + `share.tui.test.tsx` (8),
  `app-shell-s2a.tui.test.tsx` + `work-icon-tickets.test.tsx` (23) — all pass.

## Gates

- `cd web && nsh check` → No type errors.
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations
  (13 registered Weights; 20 stock baseline entries resolved by this domain's
  moved signals; baseline untouched since the doctrine PR owns it).
- `node scripts/gen-weight-registry.mjs --check` → up to date.
- `node scripts/i18n-lint.mjs --web web` → fresh 0, structural 0.
- `node scripts/kit-size-lint.mjs --web web` → clean.
- `node scripts/kit-icon-lint.mjs --web web` → clean.
- `node scripts/kit-imports.mjs --web web` → clean.
- `git diff --check` → clean.

## UNCOVERED / residuals

- The status pane's deliverables error/denied/empty faces are machine-derived
  in the screen branch (`phase() === "deliverables-*"`); the pane's TUI
  fixtures cover the empty + plugins/deliverables loading faces, while
  deliverables error/denied remain covered by the machine table and the
  existing `workspace-s2c` deliverable checks (not a fresh per-state TUI
  fixture for this pane in this change).
- WorkspaceColumns retains four per-instance layout signals (measured widths
  + restore flag) because layout measurement is per-mount and must not leak
  across instances; the layout phase (`single-column` / `split` /
  `split-with-side-pane`) and pane-intent/width-persist effects are machine
  derived. The composition baseline keeps those prior entries (the domain's
  other 20 signal declarations were removed).
- `data/work-navigation-view.ts` is the injected seam for non-enumerable view
  facts (expanded employee, paging limits, row hover/focus/menu facts, project
  group facts, sheet submitting flag, sandbox target id, list query/filter,
  abandon dialog flag). It preserves prior durable behavior (`teamsSlow`
  grace, logout clearing via the store-owned `workNavigation.*`).
