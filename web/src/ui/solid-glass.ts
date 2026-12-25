// The one import of the vendored Solid Glass layer (issue #488, slice 1).
//
// `third_party/nsh-solid-glass` is a git submodule pinned to a public tag;
// `src/sg/index.ts` is its versioned public entry (see INTEGRATION.md §1).
// Nothing else in `web/src` may import `third_party/nsh-solid-glass/src/sg/**`
// directly: the import gate (`scripts/solid-glass-imports.mjs`) fails on a
// second door.
//
// The submodule lives at `third_party/`, not under `web/`: `nsh test` discovers
// every `*.test.ts(x)` under an app root regardless of tsconfig/.gitignore, so a
// copy under `web/` would run the upstream demo tests in Keel's suite and break
// `scripts/web-tests-shards.mjs --check`. It is not under a root `vendor/`
// either: Go treats any root vendor/ as a vendored module tree and fails
// go vet/build without modules.txt. The public `src/sg/**` is still compiled —
// `nsh check` follows this import.
//
// `export *` deliberately mirrors the upstream public entry, not a curated
// subset. Its transitive surface therefore includes the release metadata
// (`SG_VERSION` / `SG_RELEASE` / `SG_RELEASES_URL` from `src/sg/version.ts`),
// the AI kit (`src/sg/kit/ai.tsx`, `src/sg/kit/solid-ai.tsx`) and the effects
// kit (`src/sg/kit/effects.tsx`). Keel consumes `SG_VERSION` in its smoke test
// and, since #604 (change keel-ai-elements-adoption), the AI kit's transcript
// components (`Message*`, `Bubble*`, `Reasoning`, `Tool`, `Trace`, `Marker`,
// `TurnStatus`) from `screens/messages.tsx`; the effects kit stays reachable
// through this barrel by design. Do not add another specifier or re-export a
// demo/private module; `scripts/solid-glass-imports.mjs` pins this one door.
export * from "../../../third_party/nsh-solid-glass/src/sg/index";
