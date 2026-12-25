# Design

## Scope and ownership

This slice owns the page/composite inventory, the preview manifest model and
rendering surface, the first three real page/composite previews, their tests
and script-generated evidence. Product files under `web/src/**` are imported,
never edited. Owned paths: `web/kit/preview/pages-coverage.md`,
`web/kit/preview/pages-coverage.generated.ts`,
`scripts/pages-coverage.mjs`, `web/kit/preview/preview-manifest.tsx`,
`web/kit/preview/pages/**`, `web/kit/ComponentsPreview.tsx`,
`web/kit/preview/components-canvas.tsx`,
`web/kit/preview/canvas/{world-app,chrome-app}.tsx` for grouping,
`web/kit/gen-registry.mjs` (split registry), `web/preview-app.tsx` (full
preview host), `web/kit/nsh.json` (preview app's `nsh-extra` dependency),
generated registries, kit tests, and this change's OpenSpec/evidence files.
No production screen/route behaviour changes.

## App roots and generated registries

The full preview host lives at `web/preview-app.tsx` because the page previews
import real production screens, and those transitively import
`web/assets/**`; NSH requires an app's files to live inside its app directory,
so the full host's app directory must be `web/`. Product `/kit` keeps the
kit-only host `web/kit/App.tsx` and never imports the full host or the page
registry (`scripts/preview-boundary.mjs` still proves the product graph does
not import `web/kit/preview/**`; the full host is not a product root).

`web/kit/gen-registry.mjs` therefore emits two preview registries:

- `preview-registry.generated.tsx` — the preview-only composites
  (`ContainerProof`, `ListPreview`, `ShellPreview`), consumed by
  `ComponentsPreview`/`components-canvas` and by the kit gate's app;
- `pages-registry.generated.tsx` — the wrappers under
  `web/kit/preview/pages/**`, consumed only by the full host
  (`web/preview-app.tsx`) and the page tests.

`--check` compares both generated files (plus the kit registry) byte for byte;
the summary names `core`/`pages` counts. This split keeps the kit app free of
production assets while the full host renders both registries. The canonical
split players (`preview/canvas/{world,chrome}-app`) keep their `web/kit` app
root, so their page/composite cards are explicitly BLOCKED (no renderer in the
kit-only registry); moving those players under the full host is P-2 work. The
single-item surface, `mode=canvas` in the full host, and the evidence run all
render the real pages.

## Coverage inventory (single source)

`web/kit/preview/pages-coverage.md` is the one table. Columns:

| id | kind | status | entry | owner | note |

- `kind` is `route`, `gate` or `composite`.
- `status` is `preview` (the row's `entry` must resolve to a real manifest
  entry and a generated preview renderer) or `uncovered` (the note is the
  reason and the owner is `P-2` / `P-3` plus the owner identity).
- `entry` is empty for `uncovered` rows.

The table covers every value of the `Route` union in
`web/src/data/route.ts`, the pre-app `AuthGate`/login gate, and the page-level
composites #464 names. Page-level composite rows may point at a real page
entry when that entry contains them live (Conversation's transcript rows,
approval card and composer), at a kit layout entry (`ComposerDock`) or be
`uncovered`.

`scripts/pages-coverage.mjs` is the gate and the only counter:

- parses the markdown table;
- parses the real `Route` union and requires one row per route;
- parses `PREVIEW_MANIFEST` in `web/kit/preview/preview-manifest.tsx` with the
  TypeScript compiler API to collect each entry's name/source/category;
- reads the generated `previewComponents` keys from
  `web/kit/preview/preview-registry.generated.tsx`;
- computes `preview` / `uncovered` counts and the `UNCOVERED` list, never a
  hand-written number;
- fails `--check` when the generated
  `web/kit/preview/pages-coverage.generated.ts` is stale, a `preview` row names
  a missing manifest entry or renderer, a route row is missing/duplicated, or
  an `uncovered` row has an empty reason/owner;
- prints the dynamic summary and exits non-zero on any failure.

The generated TS exports `PAGES_COVERAGE_ROWS` and
`PAGES_COVERAGE_SUMMARY` so kit tests and the preview header read the same
computed values instead of a second inventory.

## Manifest model

`PreviewSource = "kit" | "preview" | "page" | "composite"`:

- `kit` — a kit manifest entry;
- `preview` — a preview-only composite (`ContainerProof`, `ListPreview`,
  `ShellPreview`);
- `page` — a production page rendered by a preview wrapper;
- `composite` — a production page-level composite rendered by a preview
  wrapper.

`PreviewCategory = "primitive" | "composite" | "page"` and every entry carries
`section: "pages" | "composites" | "components"`:

- `source === "page"` → `pages`;
- `source === "preview" | "composite"` → `composites`;
- `source === "kit"` → `components`.

`PREVIEW_SECTIONS` is the display order and label source
(`Pages · 页面`, `Composites · 复合组件`, `Components · 组件`). The Components
section keeps the existing six kit groups; the canvas renders two extra
section rows before them and its camera/focus frames key on the same section
ids, so a page card centers, steps and searches like a kit card.

`previewEntry(entry, source)` keeps its existing kit behaviour and gains an
optional options object (`category`, `section`, `variants`, `scenarios`,
`support`); `pagePreview(...)` is a small helper for page/composite entries
that declares real variants and a state list. States not declared are
`supported: false` with a non-empty explanation that names the state. Page
entries explicitly list `uncovered` states (for example Conversation's
`permission-denied`) instead of silently inheriting a supported flag.

`ComponentsPreview` reads a `section` signal (URL `?section=` and a selector),
filters the entry selector by section and shows dynamic per-section counts.
`resolvedEntrySource` now reports the generated source for every non-kit
entry (preview/page/composite) instead of the historical
`preview/container-proof` constant.

## Page/composite wrappers

`web/kit/preview/pages/fixture.ts` is preview-only and boots a deterministic
fixture on the production store:

- identity/permissions (`session.read`, `project.read`, `project.manage`,
  `session.pin`, `session.delete`), signed-in auth and no boot probe;
- real `SessionSummary` rows (owned, shared, frozen, pending decision, queued)
  and a real `ConversationView` (completed turn with tool calls, user input,
  assistant markdown, a failed turn for the error state, an open decision and
  a queued guide);
- a fake `WorkApi`/`IdentityApi` transport so `WorkNavigation`'s real
  `ensureLoaded` reads resolve without the network;
- state appliers (`applyConversationState`, `applyWorkNavigationState`,
  `applySessionListState`) that set the production signals the real screens
  already read (`conversation`, `activeId`, `sessions`, `sessionsLoading`,
  `sessionsError`, `sessionFreeze`, `turnError`, permissions,
  `workNavigation.mode`). Every wrapper applies its state in an effect and
  restores the default on cleanup, so the single-item surface and the canvas
  can switch entries without leaking one entry's state into another.

Wrappers export exactly the manifest names (`Conversation`,
`WorkNavigation`, `SessionList`) from `web/kit/preview/pages/*.tsx`, so the
generator resolves them into `pageComponents` without a manifest import. The
manifest stays metadata-only: the boundary rule is unchanged. The full host
passes `pageComponents`/`pageComponentSources` into `ComponentsPreview`; the
kit-only host omits them, so the kit gate and kit tests never touch production
assets.

- `Conversation` accepts `wide?: boolean` and `state`. Real `/` screen at
  100% width/height with internal scroll; variants `wide`/`compact`; states
  default/loading/empty/error/frozen/success.
- `WorkNavigation` accepts `mode?: "bots" | "projects" | "sessions"` and
  `state`; variants are the three real modes; states
  default/loading/empty/error/permission-denied/success.
- `SessionList` accepts `wide?: boolean` and `state`; variants `wide`/
  `compact`; states default/loading/empty/error/permission-denied/success.

No production file imports these wrappers. The preview-only fixture imports
production data/screens, which the boundary permits.

## Evidence

`evidence/capture.mjs` expects a package of the full host
(`cd web && PATH=<rust-toolchain>:<wasm-bindgen>:$PATH nsh package --target web
preview-app.tsx -o /tmp/keel-pages-p1-preview`), serves it on a loopback
port in 13600–13799 (reserved ports skipped), and captures every
page/composite entry × supported state × variant × 1280×800/390×844 ×
dark/light. The expected matrix is parsed from the real
`PREVIEW_MANIFEST` (page/composite entries, their variants and states); the
coverage/UNCOVERED data is read from `scripts/pages-coverage.mjs`'s computed
output. Each capture asserts:

- `Components Preview` and the `scenario=<entry>:<variant>:<state>:rendered`
  line are present (an UNSUPPORTED state would fail the rendered assertion);
- the expected real marker exists (`conversation-panel` /
  `conversation-loading` / `conversation-list`, `work-navigation-scroll` /
  `work-load-error` / `work-permission`, `session-list` /
  `session-list-error` / `session-list-empty` / row testIDs);
- `scrollWidth <= innerWidth + 2`;
- theme title brightness (light text on dark vs dark text on light) and
  dark/light screenshot SHA differ;
- zero console/page/HTTP errors;
- interactions on the real screens (conversation scroll, composer typing,
  WorkNavigation mode switch, SessionList search/filter) change visible state.

The script derives the expected matrix from the real manifest + support
matrix + `pages-coverage.generated.ts`, keeps `sourceCommit` = HEAD,
`sourceDirty` false outside `evidence/`, computes `UNCOVERED` from missing
checks/shots, writes `report.json` + `report.html`, verifies port release and
exits non-zero on any failed check or uncovered item.

## Verification

- `cd web && nsh check`
- `cd web/kit && nsh check && nsh test`
- `node web/kit/gen-registry.mjs --check`
- `node scripts/pages-coverage.mjs --check`
- `node scripts/preview-boundary.mjs --web web --kit web/kit` and
  `--self-test`
- `node scripts/kit-imports.mjs --web web`
- `node scripts/kit-size-lint.mjs --web web`
- `node scripts/kit-icon-lint.mjs --web web`
- `node scripts/ui-alignment.mjs --web web`
- `node scripts/web-tests-shards.mjs --check`
- `openspec validate feat-components-preview-pages-p1 --strict`
- `git diff --check`
- `evidence/capture.mjs` (package + browser run above)
