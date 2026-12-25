# Proposal: keel-native-header-auth

## Why

The Windows NSH native client opens its native window, but its first write
(`POST /v1/sessions`) answered `403 csrf_failed`. The session and CSRF cookies
never reached the request: NSH 0.8 keeps `credentials` on the Request but does
not pass it to its network stack, macOS's NSURLSession has shared cookie
storage, and Windows' ureq agents have no cookie store.

Cookies are also the wrong shape for an agent-native deployment: ambient
credentials need CSRF, are hard to use from non-browser clients, and make the
native/web/CLI transports diverge. The Owner asked for a destructive move to
header authentication with no compatibility path.

A second reported gap: an error toast on a native window cannot be copied, so
the reader had to OCR the server message.

## What Changes

- Humans authenticate with `Authorization: Bearer keel_sess_...`. Login,
  password change and bootstrap return the token in the response body; every
  `/v1` request re-checks the session row named by the signed token.
- Remove API cookies and the CSRF double-submit entirely. A cross-site page
  cannot set an Authorization header, so no CSRF token is needed; login and
  bootstrap accept anonymous posts without a prior token exchange.
- Keep the machine credentials unchanged: `keel_bot_...` / `keel_svc_...`
  continue as bearers, still disjoint from human sessions.
- Keep the signed `keel_plugin_session` cookie **only** for `/plugins/<id>/`
  WebView asset requests, whose module graph cannot attach a header. It is
  rejected on `/v1`; it is a hosting detail, not API auth. The retired
  `keel_session` cookie is expired on login/logout and never accepted.
- Loads that cannot attach a header at all — an MCP App iframe document, an
  `<Image>` thumbnail or external download, a plugin WebView bridge fetch, a
  realtime WebSocket handshake — present a short-lived, audience-bound
  `keel_wvt_...` ticket minted from the session. The ticket names one resource
  and expires; it never authenticates another route.
- The web/native client stores the bearer (NSH `Storage` on non-terminal hosts),
  attaches it to API/media/attachment/SSE requests, mints the tickets above
  before each browser load, and clears the bearer on logout or 401. The CLI
  logs in and uses the same bearer.
- `Toast` gains a copy button for danger toasts (title + description), claiming
  success only when `Clipboard.writeText` did not resolve `"failed"`; the toast
  stays readable.
- Tests pin token issuance/verification, header-only API auth, plugin cookie
  scoping, CLI login, and the danger-toast copy contents.

## Impact

- `internal/auth` (session token), `cmd/keel/auth.go`, `cmd/keel/cli_client.go`
- `web/src/data/http.ts`, `identity.ts`, `media.ts`, `attachments.ts`, store
- `web/src/ui/kit/components/toast.tsx` and its TUI harness/test
- Docs: `docs/WEBUI.md`, `docs/RELEASE.md`, `docs/RUNBOOK.md`, `docs/HARNESS.md`
- Breaking: old cookie sessions, `X-Keel-CSRF`, and `csrfToken` response fields
  are removed; clients must log in again for a bearer.
