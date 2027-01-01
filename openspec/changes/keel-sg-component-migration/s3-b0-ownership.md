# S3 B0.5 — per-batch block ownership, intra-kit dependencies and merge protocol

Generated from the origin/main `82616bbc` product call-site audit (web/src excluding
`web/src/ui/kit/**` and `web/src/open-intelligent/**`, tests/harnesses excluded).
This file is the B0.5 lock list every batch PR cites: a batch edits only its own
files and blocks; shared screens follow the block-level owner table below and the
B0 merge coordinator serializes registry-touching merges.

## 1. Block-level ownership (shared screens, authoritative)

| Screen / host | Block owner | Rule |
|---|---|---|
| `web/src/screens/settings.tsx` | B2 form blocks; B1 display blocks; B4 dialog/sheet blocks; B3 table/collapsible blocks | each batch edits only the JSX block of its own components in that file; preserve the other blocks verbatim; one merge coordinator rebases |
| `web/src/screens/command-palette.tsx` | B4 (Command/Dialog); B1 for the `Empty` block inside it | B4 owns the dialog/command surface; B1 owns only the `Empty` call block (and must rebase on B4 if B4 lands first) |
| `web/src/screens/work-navigation.tsx` | B3 (Tabs/ScrollArea/Collapsible); B1 for Empty/Skeleton/Avatar blocks; B2 for Checkbox/Input/Textarea blocks; B4 for ContextMenu/Sheet blocks | B3 is the screen owner; other batches touch only their block and rebase |
| `web/src/screens/session-status-pane.tsx` | B1 | B1 owns the whole pane (Alert/Skeleton/Spinner); B3 (ScrollArea) edits only its ScrollArea block |
| `web/src/screens/system-bar.tsx` and root overlay hosts (`web/App.tsx`, `web/src/screens/delete-dialog.tsx`, `share-dialog.tsx`, `session-freeze.tsx`, `model-picker.tsx`) | B4 | root dialogs/sheets/context menus; B2 owns only the Switch/Input blocks in system-bar (one call site each) |
| `web/src/screens/board/*`, `web/src/screens/books/*`, `web/src/surfaces/*` | block-level per batch (see §2) | a batch edits only its component JSX blocks; shared files are serialized by the merge coordinator |
| `web/src/ui/kit/components/toolbar.tsx` | B4 (bounded overflow-menu block only) | the only cross-component exception; the Toolbar family stays with its owner / wait-consume |

## 2. Call-site file lock lists (per batch)

Each entry is `<file> — <batch components imported there>`. A batch may edit the
listed component blocks in that file; it never rewrites another batch's block in
the same file. `shared` marks a file touched by more than one batch (block-level
ownership applies; merge coordinator serializes).

### B1 display/static: alert, avatar, card, empty, separator, skeleton, spinner, progress, kbd, label

Files touched: **45** (shared with another batch: **33**).

| File | Batch components imported | Shared with |
|---|---|---|
| `web/src/embed/collaboration-rail.tsx` | skeleton | yes |
| `web/src/plugins/chunks/oar-run.tsx` | card, separator, spinner | — |
| `web/src/plugins/chunks/open-intelligent-render.tsx` | card | — |
| `web/src/plugins/slots.tsx` | alert, spinner | — |
| `web/src/screens/attachment-row.tsx` | alert, card, skeleton, spinner | — |
| `web/src/screens/auth-gate.tsx` | card, empty, spinner | — |
| `web/src/screens/board/automation.tsx` | skeleton | yes |
| `web/src/screens/board/page.tsx` | skeleton | yes |
| `web/src/screens/board/queue.tsx` | empty, skeleton | yes |
| `web/src/screens/board/sync.tsx` | card, empty, skeleton | yes |
| `web/src/screens/board/task.tsx` | card, empty, progress | yes |
| `web/src/screens/books/accounts.tsx` | avatar | yes |
| `web/src/screens/books/bot-mark.tsx` | avatar | — |
| `web/src/screens/books/chapters.tsx` | empty | — |
| `web/src/screens/books/common.tsx` | avatar, empty, skeleton | yes |
| `web/src/screens/books/groups.tsx` | avatar | yes |
| `web/src/screens/books/records.tsx` | empty, skeleton | yes |
| `web/src/screens/books/run.tsx` | skeleton | yes |
| `web/src/screens/command-invocation.tsx` | card | — |
| `web/src/screens/command-palette.tsx` | empty, spinner | yes |
| `web/src/screens/composer-commands.tsx` | card | yes |
| `web/src/screens/composer-completion.tsx` | card | — |
| `web/src/screens/composer.tsx` | card, kbd | yes |
| `web/src/screens/conversation.tsx` | skeleton | — |
| `web/src/screens/login.tsx` | card, empty, spinner | yes |
| `web/src/screens/messages.tsx` | avatar, card, empty, separator, spinner | yes |
| `web/src/screens/model-picker.tsx` | card, separator, spinner | yes |
| `web/src/screens/plugins.tsx` | card, empty, skeleton | yes |
| `web/src/screens/sandbox-grants.tsx` | card, empty, spinner | yes |
| `web/src/screens/sandbox-tree.tsx` | card, empty, separator, spinner | yes |
| `web/src/screens/session-freeze.tsx` | card | yes |
| `web/src/screens/session-list.tsx` | empty, skeleton | yes |
| `web/src/screens/session-status-pane.tsx` | alert, skeleton | yes |
| `web/src/screens/settings-checkpoints.tsx` | card, empty, separator, skeleton | yes |
| `web/src/screens/settings-devices.tsx` | card, empty, separator, spinner | yes |
| `web/src/screens/settings-skills.tsx` | card, empty, separator, skeleton | yes |
| `web/src/screens/settings-storage.tsx` | alert, card, empty, separator, skeleton | yes |
| `web/src/screens/settings.tsx` | card, empty, kbd, label, progress, separator, skeleton, spinner | yes |
| `web/src/screens/share-dialog.tsx` | spinner | yes |
| `web/src/screens/work-navigation.tsx` | avatar, empty, skeleton | yes |
| `web/src/surfaces/image/index.tsx` | card, empty, separator, skeleton, spinner | yes |
| `web/src/surfaces/realtime/components/transcript-row.tsx` | card | — |
| `web/src/surfaces/realtime/index.tsx` | empty | yes |
| `web/src/surfaces/speech/index.tsx` | card | yes |
| `web/src/surfaces/unsupported/index.tsx` | empty | — |

### B2 forms: checkbox, combobox, field, input, number-input, radio-group, select, switch, textarea (+ input-group evaluation)

Files touched: **30** (shared with another batch: **29**).

| File | Batch components imported | Shared with |
|---|---|---|
| `web/src/screens/board/automation.tsx` | select, switch, textarea | yes |
| `web/src/screens/board/page.tsx` | checkbox, input, select, textarea | yes |
| `web/src/screens/board/queue.tsx` | select | yes |
| `web/src/screens/board/sync.tsx` | switch | yes |
| `web/src/screens/board/task.tsx` | checkbox, input, radio-group, select, textarea | yes |
| `web/src/screens/books/accounts.tsx` | field, input, select | yes |
| `web/src/screens/books/bots.tsx` | checkbox, field, input, select, textarea | yes |
| `web/src/screens/books/groups.tsx` | checkbox, field, input | yes |
| `web/src/screens/books/persona-editor.tsx` | textarea | — |
| `web/src/screens/books/records.tsx` | input, select | yes |
| `web/src/screens/books/teams.tsx` | checkbox, field, input, select, textarea | yes |
| `web/src/screens/composer-commands.tsx` | field, input, select, switch, textarea | yes |
| `web/src/screens/login.tsx` | field, input | yes |
| `web/src/screens/messages.tsx` | input | yes |
| `web/src/screens/model-picker.tsx` | radio-group | yes |
| `web/src/screens/sandbox-grants.tsx` | field, select | yes |
| `web/src/screens/session-freeze.tsx` | input | yes |
| `web/src/screens/session-list.tsx` | input | yes |
| `web/src/screens/settings-checkpoints.tsx` | field, input, select | yes |
| `web/src/screens/settings-credential.tsx` | combobox, field, input, select | yes |
| `web/src/screens/settings-devices.tsx` | field, input, switch | yes |
| `web/src/screens/settings-skills.tsx` | field, input, select, switch, textarea | yes |
| `web/src/screens/settings-storage.tsx` | field, input, select | yes |
| `web/src/screens/settings.tsx` | checkbox, field, input, radio-group, select, switch, textarea | yes |
| `web/src/screens/share-dialog.tsx` | select | yes |
| `web/src/screens/system-bar.tsx` | switch | yes |
| `web/src/screens/work-navigation.tsx` | checkbox, input, textarea | yes |
| `web/src/surfaces/image/index.tsx` | field, input | yes |
| `web/src/surfaces/realtime/index.tsx` | input | yes |
| `web/src/surfaces/speech/index.tsx` | field, input, select, textarea | yes |

### B3 navigation/layout: breadcrumb, collapsible, scroll-area, segmented, tabs, table

Files touched: **27** (shared with another batch: **27**).

| File | Batch components imported | Shared with |
|---|---|---|
| `web/src/embed/collaboration-rail.tsx` | scroll-area | yes |
| `web/src/screens/board/automation.tsx` | scroll-area | yes |
| `web/src/screens/board/page.tsx` | scroll-area | yes |
| `web/src/screens/board/queue.tsx` | scroll-area, tabs | yes |
| `web/src/screens/board/sync.tsx` | scroll-area | yes |
| `web/src/screens/board/task.tsx` | collapsible, scroll-area | yes |
| `web/src/screens/books/accounts.tsx` | scroll-area, table, tabs | yes |
| `web/src/screens/books/bots.tsx` | scroll-area, segmented, tabs | yes |
| `web/src/screens/books/common.tsx` | scroll-area, segmented, table | yes |
| `web/src/screens/books/groups.tsx` | scroll-area, table | yes |
| `web/src/screens/books/records.tsx` | scroll-area, segmented, table | yes |
| `web/src/screens/books/run.tsx` | scroll-area, segmented | yes |
| `web/src/screens/books/task-panel.tsx` | scroll-area, segmented | yes |
| `web/src/screens/books/teams.tsx` | scroll-area, segmented, table | yes |
| `web/src/screens/composer.tsx` | tabs | yes |
| `web/src/screens/messages.tsx` | collapsible | yes |
| `web/src/screens/model-picker.tsx` | scroll-area | yes |
| `web/src/screens/plugins.tsx` | collapsible, scroll-area, table | yes |
| `web/src/screens/session-list.tsx` | scroll-area, tabs | yes |
| `web/src/screens/session-status-pane.tsx` | scroll-area | yes |
| `web/src/screens/settings-credential.tsx` | segmented | yes |
| `web/src/screens/settings-devices.tsx` | segmented | yes |
| `web/src/screens/settings-skills.tsx` | segmented | yes |
| `web/src/screens/settings.tsx` | collapsible, table | yes |
| `web/src/screens/work-navigation.tsx` | scroll-area, tabs | yes |
| `web/src/surfaces/image/index.tsx` | breadcrumb, collapsible, scroll-area, tabs | yes |
| `web/src/surfaces/speech/index.tsx` | scroll-area, tabs | yes |

### B4 overlays: alert-dialog, command, context-menu, dialog, dropdown-menu, sheet, tooltip (+ bounded toolbar.tsx overflow-menu block)

Files touched: **32** (shared with another batch: **27**).

| File | Batch components imported | Shared with |
|---|---|---|
| `web/App.tsx` | alert-dialog | — |
| `web/src/screens/app-chrome.tsx` | dropdown-menu | — |
| `web/src/screens/board/automation.tsx` | alert-dialog, sheet | yes |
| `web/src/screens/board/page.tsx` | sheet | yes |
| `web/src/screens/board/queue.tsx` | sheet | yes |
| `web/src/screens/board/sync.tsx` | alert-dialog, sheet | yes |
| `web/src/screens/board/task.tsx` | alert-dialog, dialog, sheet | yes |
| `web/src/screens/books/accounts.tsx` | alert-dialog, dialog, dropdown-menu, tooltip | yes |
| `web/src/screens/books/bots.tsx` | alert-dialog, dialog, dropdown-menu, sheet | yes |
| `web/src/screens/books/groups.tsx` | alert-dialog, dialog, sheet, tooltip | yes |
| `web/src/screens/books/records.tsx` | sheet | yes |
| `web/src/screens/books/run.tsx` | alert-dialog, sheet | yes |
| `web/src/screens/books/task-panel.tsx` | sheet | yes |
| `web/src/screens/books/teams.tsx` | alert-dialog, dialog, dropdown-menu, sheet, tooltip | yes |
| `web/src/screens/command-palette.tsx` | command, dialog | yes |
| `web/src/screens/composer.tsx` | tooltip | yes |
| `web/src/screens/delete-dialog.tsx` | alert-dialog | — |
| `web/src/screens/model-picker.tsx` | dialog | yes |
| `web/src/screens/sandbox-grants.tsx` | sheet | yes |
| `web/src/screens/sandbox-tree.tsx` | sheet | yes |
| `web/src/screens/session-freeze.tsx` | dialog | yes |
| `web/src/screens/session-list.tsx` | context-menu, dropdown-menu | yes |
| `web/src/screens/settings-devices.tsx` | alert-dialog, dialog | yes |
| `web/src/screens/settings-skills.tsx` | alert-dialog, dialog | yes |
| `web/src/screens/settings-storage.tsx` | alert-dialog | yes |
| `web/src/screens/settings.tsx` | alert-dialog, dialog | yes |
| `web/src/screens/share-dialog.tsx` | alert-dialog, dialog | yes |
| `web/src/screens/system-bar.tsx` | dialog | yes |
| `web/src/screens/work-draft-panel.tsx` | alert-dialog | — |
| `web/src/screens/work-navigation.tsx` | context-menu, sheet | yes |
| `web/src/surfaces/image/index.tsx` | dialog, tooltip | yes |
| `web/src/surfaces/mcp-app/view.tsx` | dialog | — |

## 3. Intra-kit dependency edges (recorded and protected)

| From | To | What is used | Rule |
|---|---|---|---|
| `toolbar` | `dropdown-menu` | `DropdownMenu`, `DropdownMenuLabel`, `DropdownMenuSeparator`, event-shaped `onOpenChange`, `margin`, `accessibilityLabel` | **B4 migrates the bounded overflow-menu block in the same PR** and deletes the legacy `DropdownMenu`/`DropdownMenuLabel`/`DropdownMenuSeparator` exports; no compatibility adapter or dual export; the Toolbar family itself is NOT migrated |
| `toolbar` | `button` | `IconButton` only (no `Toggle`; toolbar renders its tools, Toggle is not imported) | B1 does not change `IconButton` semantics; B4's toolbar block keeps using the same component |
| `field` | `label` | `Label` (label/invalid/disabled mapping) | B1 migrates `label` first; B2 (`field`) consumes the migrated Label or its props; `Field` must not paint its own label |
| `password-input` | `input-group` | `InputGroup`, `InputGroupAddon`, `InputGroupButton`, `InputGroupInput` | both retained/frozen: neither B2 nor any batch changes them; B2.10 evaluates `input-group` only, no implementation change |
| `listbox` | `item` | `Item`, `ItemProps` | both retained/frozen: no batch changes either |
| `table` | `table-layout` | `tableRowLayout`, `tableCellLayout`, `assertTemplateFitsRow` | B3 may keep `table-layout.ts` as the no-paint business layout wrapper (template/geometry); `scripts/table-columns.mjs` pins the mechanism and must stay green |
| `empty` parts | `empty` | `EmptyMedia`/`EmptyTitle`/`EmptyDescription`/`EmptyContent` (compound) | B1 migrates the parts to sg `Empty` data props + no-paint a11y wrapper; after B1, the part exports are deleted from the barrel/manifests/registries |
| `menus` | menu item parts | `ContextMenuItem` re-exports `DropdownMenuItem`; `ContextMenuSeparator` re-exports `DropdownMenuSeparator`; `DropdownMenuItem`/`DropdownMenuSeparator` use nsh/base `MenuItem`/`MenuSeparator` today | B4 migrates dropdown-menu and context-menu together (one PR): both thin adapters go through sg `MenuItem`/`MenuSeparator`, and `ContextMenu` no longer re-exports from `dropdown-menu` after the migration; item testID/a11y handling follows design §3.1/§3.2 |
| `alert-dialog` | `button` | `Button`, `type ButtonSize` | B4 adapter uses the S1 `button` adapter unchanged (no B1 change) |
| `nav-stack` | `button` | `IconButton` | nav-stack: on pinned sg-v2.14.1 (and v1.10.1/v1.11.1/v2.1.0/v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.9.1/v2.9.3/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0/v2.11.0/v2.12.0/v2.13.0/v2.13.1/v2.13.2/v2.14.0/v2.14.1) it left the retained list (NavStack/NavPage/createNavStack exported; PageHeader shipped on v2.2.0) — still frozen, not migrated by B1–B4 |
| `input-group` | `button` | `Button`, `type ButtonVariant` | retained/frozen |

## 4. Shared aggregator protocol (serialized registry merges)

- `web/kit/kit-manifest.tsx`, `web/kit/preview/preview-manifest.tsx`, `web/kit/kit-registry.generated.tsx`, `web/kit/preview/preview-registry.generated.tsx`, `web/kit/preview/pages-registry.generated.tsx`, `web/kit/preview/pages-coverage.generated.ts` are whole-file outputs.
- **Only one registry-touching PR merges at a time.** Recommended order: **B0 → B1 → B4 → B2 → B3** (B4 may precede B3; B3 waits for S2-C; B4's settings blocks wait for S2-B). Each PR rebases on latest main and re-runs `node web/kit/gen-registry.mjs --check` and `node scripts/pages-coverage.mjs --check` before review.
- A batch updates only its own manifest/preview entries, then regenerates the registry/pages outputs (`node web/kit/gen-registry.mjs`, `node scripts/pages-coverage.mjs --write` when pages.md changes); it never hand-edits a generated file.
- `web/src/ui/kit/components/index.ts` (barrel): a batch removes/renames only its own component exports; no cross-batch export renames.
- `web/src/ui/kit/components/styles.tsx` / `web/src/ui/kit/tokens.ts` are S4: a batch removes a helper only after its own batch deleted the last caller and records it. `style` helpers used by another batch stay.
- New test files: adding a `*.test.ts(x)` under `web/` requires `node scripts/web-tests-shards.mjs --check` to place it (auto-assignment for undeclared files; run `--generate` only to record it).
- No batch edits another batch's component; a discovered cross-batch issue is recorded in the batch PR and handled by the owning batch.

## 5. S2/S4 coordination

- S2-A merged (`f41775ca`); S2-B/C/D are not yet merged. B1/B2/B4 settings **blocks** wait for S2-B; B1/B3 workspace/work-navigation blocks wait for S2-C; preview/gallery regeneration coordinates with S2-D (`KitGallery`/`ComponentsPreview`).
- No S2 shell or `web/src/ui/kit/layout/**` (`resizable*`, workspace/sidebar/settings-shell/materials) file is edited by an S3 batch.
- **B0 merge coordinator** (the B0 subagent / a named reviewer) serializes registry-touching merges, rebases the next batch and re-runs regeneration + gates. No batch merges itself.
