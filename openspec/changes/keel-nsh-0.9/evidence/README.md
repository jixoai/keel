# Evidence: keel-nsh-0.9 — web target on nsh 0.9.0

Build: nsh 0.9.0 (24aaed6), macOS arm64 (26B131), Chrome headless 1280×844.
Site: `scripts/package-web.sh` output (`nsh package --target web` + version injection +
`theme.json`), served by `python3 -m http.server` on `127.0.0.1:18882`, loaded with `?fixture=1`
(the development transport, no backend).

## What was loaded

| Page | Render | Console |
|---|---|---|
| `/?fixture=1` (root, workspace + session list + greeting) | 18 canvases, 503 chars of UI text, no `nojs` fallback | `evidence/console-root.txt` — empty |
| `/` after opening a session (conversation with tool card + composer) | 32 canvases, 633 chars, tool text present | `evidence/console-conversation.txt` — empty |

Both pages were captured after `waitUntil: "networkidle"` plus 2.5–4 s. `page.on("pageerror")`,
`page.on("console")` and `page.on("requestfailed")` recorded **zero** entries, so the 0.9.0 web
bundle mounts, renders and stays error-free in a real browser. Screenshots:

- `web-root-1280.png` (root: session list, status chips, greeting, suggestion chips, composer)
- `web-conversation-1280.png` (conversation: user turn, thinking row, tool card, final text,
  composer with queue/guide modes)

This exercises the paths 0.9.0 reshaped: component-only linking (the editor, list, tool card
components are linked on demand), the trimmed module set, and the app's `<List each>` conversation
rows (`web/src/screens/conversation.tsx:405`, an array source, so the new non-array `TypeError`
does not apply).

## Not covered here

`nsh test --target web` cannot run on 0.9.0: `nsh-testing` 0.9.0 gates `Screen::chain` behind
`#[cfg(not(target_arch = "wasm32"))]` while the ungated `hit_pointer_for` calls it
(`nsh-testing-0.9.0/src/screen.rs:2789`), so the wasm build fails with
`error[E0599]: &screen::Screen is not an iterator`. The browser load above is the substitute
evidence for the web target; it is not a substitute for the browser-driven test suite, which
stays blocked until nsh fixes that crate.
