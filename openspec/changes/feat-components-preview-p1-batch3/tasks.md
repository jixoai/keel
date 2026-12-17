# Tasks

- [x] Extract shadcn-nsh v0.20.0 P1 `listbox` into the Keel kit:
  - [x] `web/src/ui/kit/components/listbox.tsx` — `Listbox` / `ListboxItem` / `ListboxItemIndicator` / `ListboxGroup` / `ListboxGroupLabel` / `ListboxSeparator` + change/orientation/activation types
  - [x] single/multiple, controlled/uncontrolled, `deselectable`, `readOnly`, `loop`, `orientation`, `activation`, `disabled`
  - [x] listbox/option/group roles, `aria-selected`, one tab stop, arrows/Home/End/Page Up-Down/Space/Return, Shift ranges, Ctrl/Cmd+A, typeahead, row registry add/remove
  - [x] export from `web/src/ui/kit/components/index.ts`
- [x] Register preview coverage:
  - [x] `Listbox` entry in `web/kit/kit-manifest.tsx` with group/label/separator/indicator rows and deferred children
  - [x] variants `single`/`multiple`/`automatic`/`horizontal`, states `default`/`disabled`/`empty`, tags in `web/kit/preview/preview-manifest.tsx`
  - [x] classify runtime children and type-only exports in `EXCLUDED_KIT_EXPORTS`; regenerate `kit-registry.generated.tsx` / `preview-registry.generated.tsx`
- [x] Update `web/kit/preview/shadcn-nsh-coverage.md`: `listbox` covered with file:line, covered 49 / page-fitted 13 / missing 25 / total 87, P1 11→10, Apple catalog 6 missing + 8 kit-covered + 7 page-fitted.
- [x] Add kit TUI harnesses/tests (`harness-p1-batch3.tsx`, `-nav.tsx`, `-dynamic.tsx`, `p1-batch3.test.tsx`) covering selection, keys, focus, dynamic rows, groups and horizontal orientation.
- [x] Run deterministic gates and record exit codes: `cd web && nsh check`; `cd web/kit && nsh check && nsh test`; `node web/kit/gen-registry.mjs --check`; `node scripts/preview-boundary.mjs --web web --kit web/kit`; `node scripts/kit-imports.mjs --web web`; `node scripts/kit-size-lint.mjs --web web`; `node scripts/kit-icon-lint.mjs --web web`; `node scripts/ui-alignment.mjs --web web`; `node scripts/web-tests-shards.mjs --check`; `git diff --check`; strict openspec validate.
- [x] Build the packaged kit preview and capture 1280×800 / 390×844 × dark/light screenshots for all `Listbox` variants/states + browser interaction checks; script-generated `evidence/20261217-p1-b3/report.{json,html}`: derived checks/shots, 0 console/page/HTTP errors, dark/light screenshot hashes differ, UNCOVERED=0, sourceDirty=false, sourceCommit bound to the code head this package was built from.
- [x] Commit with 🤖 marker, open PR (`Refs #433`, `Refs #361`), wait for CI green; do not merge. (PR #469)
