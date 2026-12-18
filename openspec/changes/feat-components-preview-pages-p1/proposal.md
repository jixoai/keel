# Proposal: feat-components-preview-pages-p1

## Why

Issue #464 inventoried ComponentsPreview against the Owner's final scope —
show **every** page, page-level composite and component. At `origin/main`
`d94a2748` the standalone preview still has only three preview-only composite
entries (`ContainerProof`, `ListPreview`, `ShellPreview`) plus the kit
components; no production route or page-level composite renders in the
standalone preview, and there is no page/composite coverage inventory. Issue
#478 is the P-1 slice: make the inventory, the manifest model and the first
real page/composite previews exist before later slices fill the remaining
pages.

## What changes

- Add the page/composite coverage single source
  `web/kit/preview/pages-coverage.md`: every `Route` in
  `web/src/data/route.ts` plus the auth gate, and every page-level composite
  named by #464, is either a `preview` row naming its real preview entry or an
  `uncovered` row with a non-empty reason and owner.
- Add `scripts/pages-coverage.mjs`: it reads the real markdown, the real
  preview manifest source, the generated preview registry and the real route
  union, computes `UNCOVERED` dynamically (no hand-written count), writes
  `web/kit/preview/pages-coverage.generated.ts`, and `--check` fails when the
  generated data is stale, a `preview` row's entry/renderer is missing, a
  route row is missing, a row is duplicated, or an `uncovered` row lacks its
  reason/owner.
- Extend the preview manifest model:
  - `PreviewSource` gains `page` and `composite`; `PreviewCategory` gains
    `page`; every entry declares its `section` (`pages` / `composites` /
    `components`).
  - `previewEntry` and a new page-entry helper support real
    variant/state/support declarations for page entries.
  - ComponentsPreview and both canvas surfaces group/filter by
    **Pages / Composites / Components** while keeping `?entry=`, `?state=`,
    `?variant=`, `?theme=`, `mode=canvas|shell|kit`, search and overlay
    controls unchanged.
- Add the first real page/composite previews, rendered by production screens
  with a real fixture store (not bitmaps):
  - `Conversation` (page): real `Conversation` screen; `Messages` / `TurnRow`
    / tool rows / `ApprovalCard` / `Composer` come from a real
    `ConversationView` fixture; states default/loading/empty/error/frozen/
    success.
  - `WorkNavigation` (page-level composite): real `WorkNavigation` screen with
    real sessions, modes and fixture `WorkApi`; states
    default/loading/empty/error/permission-denied/success.
  - `SessionList` (page-level composite): real `SessionList` screen; states
    default/loading/empty/error/permission-denied/success.
  Unsupported states carry an explicit `UNSUPPORTED` explanation; the
  preview never renders a substitute while claiming the requested state.
- Add kit tests for the new manifest shape, sections, support matrix, page
  entry rendering, dynamic coverage data and route coverage; add a capture
  script that generates 1280×800 / 390×844 × dark/light screenshots and
  `report.{json,html}` for the new entries with real assertions.

## Non-goals

- No product route/screen behavior changes. The wrappers live under
  `web/kit/preview/pages/**` and only the standalone preview imports them.
- No other page/composite is claimed as previewed in this slice: settings,
  board, plugins, the books chapters, login/auth gate, command palette, model
  picker, dialogs, sandbox tree, markdown/attachment rows and the embed chat
  view stay `uncovered` with P-2/P-3 owner notes.
- No hand-written coverage counts, no static screenshots standing in for a
  renderer, no fake support for a state the real screen cannot enter.
- No merge, no release, no changes to PR #472's worktree.

## Owner acceptance

`web/kit/preview/pages-coverage.md` names every route and page-level
composite; the preview manifest and ComponentsPreview group entries by
Pages/Composites/Components; Conversation, WorkNavigation and SessionList
render and interact for every supported variant/state; `scripts/pages-coverage.mjs
--check`, `gen-registry --check`, the boundary, kit and web gates and strict
OpenSpec validation are green; script-generated evidence binds to the new
commit with `sourceDirty=false`, dynamic `UNCOVERED`, dark/light screenshot
hashes that differ, zero console/page/HTTP errors and no horizontal overflow.
