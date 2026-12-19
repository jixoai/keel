# Work IA evidence · build and capture

Captured from a clean commit. The report records `baseCommit`, `mainHead`,
`codeCommit`, `sourceDirtyAtCapture` and every screenshot's SHA-256 + mean
luminance; the checks are fail-able and the script exits non-zero on UNCOVERED.

## Prerequisites

- Node 22+ and the NSH CLI on `PATH`.
- Rust stable for the web runtime's wasm-bindgen step. This machine's rustup
  shim is broken, so the commands below put the toolchain first:
  `PATH=$HOME/.rustup/toolchains/stable-aarch64-apple-darwin/bin:$HOME/.cargo/bin:$PATH`
- A separate checkout of the base commit (`origin/main` before this branch)
  built for web; its static root is `BEFORE_BASE`.
- `playwright-core` and `pngjs` installed outside this repo (evidence tooling is
  not a product dependency); point `PLAYWRIGHT_CORE` and `PNGJS` at them.

## Build

```sh
cd web
PATH=$HOME/.rustup/toolchains/stable-aarch64-apple-darwin/bin:$HOME/.cargo/bin:$PATH \
  nsh package --target web -o dist/web/keel

PATH=$HOME/.rustup/toolchains/stable-aarch64-apple-darwin/bin:$HOME/.cargo/bin:$PATH \
  nsh package --target web src/screens/books/bots.harness.tsx -o dist/web/harness \
  --id com.fde2e.keel --name Keel --app-version 0.27.0 --build 35 --icon icon.png
```

## Capture

```sh
cd web
BEFORE_BASE=/path/to/base-checkout/web/dist/web/keel \
PLAYWRIGHT_CORE=/path/to/node_modules/playwright-core \
PNGJS=/path/to/node_modules/pngjs \
node scripts/work-ia-evidence.mjs
```

The script serves the base, this build and the harness on 13696–13698, captures
1440/1280/768/390 (1280/390 additionally light + English), asserts no horizontal
page overflow, verifies light/dark SHA + luminance pairs, the three footer
actions with Load more disabled at the end, the five detail tabs, the five
roster/detail states, and writes `report.json` + `report.html`.

`nsh test` suites are run by CI; this script does not claim test counts.
