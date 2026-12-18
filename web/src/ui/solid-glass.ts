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
export * from "../../../third_party/nsh-solid-glass/src/sg/index";
