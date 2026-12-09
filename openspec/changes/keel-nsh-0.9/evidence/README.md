# Evidence: keel-nsh-0.9 — web target on nsh 0.9.0

Build: nsh 0.9.0 (24aaed6), macOS arm64 (26B131), Chrome headless 1280×844.

## Provenance

Exact packaging command (worktree `task/nsh-0.9`; run through the real path so the version
injector's `isMain` check matches — a symlinked path silently skips injection):

```bash
RUSTBIN="$(rustc --print sysroot)/lib/rustlib/$(rustc -vV | sed -n 's/^host: //p')/bin"
PATH="/tmp/wbroot/bin:${RUSTBIN}:${PATH}" \
  ./scripts/package-web.sh /tmp/keel-nsh09-prov2
```

Toolchain facts at packaging time:

```
$ nsh --version
nsh 0.9.0 (24aaed6)

$ rustc --version
rustc 1.100.1 (20ddd0171 2026-11-25)

$ wasm-bindgen --version
wasm-bindgen 0.2.129
```

Packaging log (verbatim):

```
✓ built App.tsx (1.8 MB js, 4 chunks, 648ms)
✓ ran wasm-bindgen 0.2.129 on the web runtime (968ms)
✓ packaged /tmp/keel-nsh09-prov2/Keel, 14.5 MB (14.6s)
inject-web-version: index.html ← keel 0.12.0, nsh 0.9.0
web root: /tmp/keel-nsh09-prov2/Keel (theme.json + injected build versions included)
```

Packaged-root fingerprint — the files the browser actually loaded, with byte size and sha256.
This is the build-tree identity record; the 24 MB tree itself is not kept:

| File | Bytes | sha256 |
|---|---|---|
| `index.html` | 4,858 | `74cf937962b65e30c8dccf8b9ff4e9c63866eecbf9c9773e7d7b2c95ae5e73e1` |
| `nsh-start.df96592e3d.js` | 6,799 | `df96592e3db62013504c8df3a5d37e5fe953b0a06917b316e5f061b6d5aa9a04` |
| `app.6b3212ffd4.js` | 1,874,507 | `6b3212ffd469b94f1ea2aba2032c296696e3167e30e4ca61d539574228123c1a` |
| `host.902071e615.js` | 56,849 | `902071e6157d987a62c6f4d3c333c2c743d94e2949800baf9f33dc4dde314de5` |
| `nsh.6a9945d6e9.wasm` | 8,473,581 | `6a9945d6e964d3dcafc2b7fc8f6d19f92fb2d6eb7b83da82e8801ce883511dc2` |
| `keel-build-info.js` | 79 | `48716ae42b529ce092210b34938916e052b7d81140ac1429e0a61cbb2d7c455c` |

`keel-build-info.js` is the packaged page's own toolchain record:

```
globalThis.__KEEL_VERSION__="0.12.0";
globalThis.__KEEL_NSH_VERSION__="0.9.0";
```

The full file list is reproducible with
`find /tmp/keel-nsh09-prov2/Keel -maxdepth 1 -type f -exec shasum -a 256 {} +`.

Serving command:

```bash
cd /tmp/keel-nsh09-prov2/Keel && python3 -m http.server 18883 --bind 127.0.0.1
```

Browser: `/Applications/Google Chrome.app/Contents/MacOS/Google Chrome` driven by
`playwright-core` 1.65.1, headless, viewport 1280×844, `waitUntil: "networkidle"` plus 3 s settle.

## What was loaded

| Page | Render | Console |
|---|---|---|
| `/?fixture=1` (root: workspace + session list + greeting) | 18 canvases, 503 chars of UI text, no `nojs` fallback | `console-root.txt` — no entries |
| `/` after opening a session (conversation with tool card + composer) | 32 canvases, 633 chars, tool text present | `console-conversation.txt` — no entries |

`page.on("pageerror")`, `page.on("console")` and `page.on("requestfailed")` recorded **zero**
entries on both pages. The two console files are 1 byte: they contain only the trailing newline
the writer appended, i.e. no entries — not an empty file and not a truncated log. Screenshots
(both `PNG image data, 1280 x 844`, non-blank):

- `web-root-1280.png` (root: session list, status chips, greeting, suggestion chips, composer)
- `web-conversation-1280.png` (conversation: user turn, thinking row, tool card, final text,
  composer with queue/guide modes)

This exercises the paths 0.9.0 reshaped: component-only linking (editor, list, tool-card
components linked on demand), the trimmed module set, and the app's `<List each>` conversation
rows (`web/src/screens/conversation.tsx:405`, an array source, so the new non-array `TypeError`
does not apply).

## Not covered here

`nsh test --target web` cannot run on 0.9.0: `nsh-testing` 0.9.0 gates `Screen::chain` behind
`#[cfg(not(target_arch = "wasm32"))]` while the ungated `hit_pointer_for` calls it
(`nsh-testing-0.9.0/src/screen.rs:2789`), so the wasm build fails with
`error[E0599]: &screen::Screen is not an iterator`. The browser load above is the substitute
evidence for the web target; it is not a substitute for the browser-driven test suite (and
`board.web.test.tsx` clipping assertions), which stay blocked until nsh fixes that crate.
