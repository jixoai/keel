# Tasks: keel-native-header-auth

## 1. Server header auth

- [x] 1.1 Replace the human session cookie/CSRF scheme with a signed
      `keel_sess_...` bearer: `internal/auth` issues/verifies it, login and
      password change return `token` in the body, and every `/v1` request reads
      `Authorization: Bearer`.
- [x] 1.2 Remove CSRF checks from the API edge; login, bootstrap and the
      anonymous session probe need no prior token. Machine keys keep their
      existing bearer paths.
- [x] 1.3 Scope the remaining `keel_plugin_session` cookie to `/plugins/`
      WebView assets only; the retired `keel_session` cookie is expired on
      login/logout and is rejected on `/v1`.
- [x] 1.4 CLI logs in for a bearer and sends it on every request; no
      `X-Keel-CSRF`.
- [x] 1.5 Mint short-lived audience-bound `keel_wvt_...` tickets
      (`POST /v1/auth/webticket`) and accept them only on the four browser
      subresource families: plugin bridge, MCP App view, file/attachment
      reads, realtime upgrade. Wrong audience, expiry, unknown session and
      any other route answer 401.

## 2. Client transport

- [x] 2.1 `KeelHttp` captures `token` from login/password, attaches
      `Authorization` to requests and the transport used by SSE, and clears it
      on logout/401.
- [x] 2.2 Persist the bearer via NSH `Storage` on non-terminal hosts; hydrate it
      before the first session probe.
- [x] 2.3 Media, attachments and the plugin page probe use the same bearer; no
      API path depends on cookies.
- [x] 2.4 Session parsing exposes `token`; tests and fixtures no longer read
      `csrfToken`.
- [x] 2.5 The client mints tickets for the MCP App document (gated until the
      ticket resolves), the attachment thumbnail/download (`file:<id>`, fresh
      at click time), the plugin page URL (template bridge calls carry it) and
      the realtime handshake (host appends it to the WebSocket URL).

## 3. Error copy

- [x] 3.1 `Toast` danger tone renders a copy button for title + description;
      the label becomes `已复制错误` only when `Clipboard.writeText` did not
      resolve `"failed"`.
- [x] 3.2 Overlay TUI harness/test asserts the copied text and the label.

## 4. Verification

- [x] 4.1 `nsh check` and targeted TUI/data tests are green.
- [ ] 4.2 Package a macOS native app from this branch and complete
      login → new session → send a message with the Magpie free model.
- [ ] 4.3 Package a Windows native archive and hand it to the Owner for the
      same flow (new session must succeed; danger toast copy available).
- [x] 4.4 Update `docs/WEBUI.md`, `docs/RELEASE.md`, `docs/RUNBOOK.md` and
      `docs/HARNESS.md` for header auth; record command/screenshots/SHA.

Residual (tracked outside this change's archive gate): native packaging
acceptance (4.2 macOS, 4.3 Windows) runs in the v0.10.0 release and the
Owner's real-machine check (jixoai/keel#8). Server, web, CLI, plugin pages and
the browser-subresource tickets are delivered and verified here.
