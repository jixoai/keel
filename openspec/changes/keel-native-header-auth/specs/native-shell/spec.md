# native-shell (delta)

## ADDED Requirements

### Requirement: Human API auth is a bearer header

A human login MUST return a signed `keel_sess_...` bearer in the response body.
Every authenticated `/v1` request MUST present it as
`Authorization: Bearer <token>`. The server MUST re-check the session row named
by the token on every request, and MUST NOT require a CSRF token for any API
write. Login, bootstrap and the anonymous session probe MUST be callable
without a prior token exchange.

#### Scenario: new session from a native window
- **WHEN** a signed-in native window sends `POST /v1/sessions`
- **THEN** the request carries `Authorization: Bearer keel_sess_...`
- **AND** the server answers 201, not `401` or `403 csrf_failed`

#### Scenario: expired or cleared bearer
- **WHEN** the session expires, is revoked, or the client logs out
- **THEN** later requests answer 401 and the client clears its stored bearer.

### Requirement: Plugin WebView assets use a scoped cookie

The signed `keel_plugin_session` cookie MAY be set only for `/plugins/<id>/`
asset requests, because a WebView module graph cannot attach an Authorization
header. It MUST be HttpOnly, MUST use `Path=/plugins/`, and MUST NOT
authenticate any `/v1` request. The retired `keel_session` cookie MUST be
expired on login/logout and MUST never be accepted. API requests with only a
plugin cookie MUST answer 401.

#### Scenario: plugin asset after login
- **WHEN** a WebView requests `/plugins/vendor.panel/ui/panel.js`
- **THEN** the scoped `keel_plugin_session` cookie authenticates the asset request
- **AND** the same cookie on `/v1/sessions` is rejected.

### Requirement: Browser subresources use audience-bound tickets

Loads that cannot attach `Authorization` MUST authenticate with a short-lived
`keel_wvt_...` ticket minted by `POST /v1/auth/webticket` from a human session.
The ticket MUST name the session, one audience and an expiry, and the edge MUST
derive the same audience from the request. The closed audience list is
`plugin:<id>` (`/v1/plugins/<id>/bridge/...`), `mcpapp:<id>`
(`GET /v1/mcp/apps/<id>/view`), `file:<uuid>`
(`GET/HEAD /v1/files/<uuid>[/thumbnail|/meta]` and
`GET /v1/sessions/<sid>/attachments/<fileId>/part`) and `realtime:<uuid>`
(`GET /v1/realtime?session_id=<uuid>`). A ticket MUST NOT authenticate any
other route, MUST fail after expiry, and MUST resolve through the same session
row so revocation applies. The client MUST mint tickets for the MCP App
document, attachment thumbnail/download, plugin page URL and realtime
handshake, and append them to the URL (or `X-Keel-Ticket`) before the load.

#### Scenario: MCP App document without a header
- **WHEN** the host mounts an app iframe with `?ticket=` for `mcpapp:<id>`
- **THEN** the document GET answers 200 with the session's tenant
- **AND** the same ticket on another app, a file or `/v1/sessions` answers 401.

#### Scenario: attachment thumbnail and download
- **WHEN** an image row loads `/v1/files/<id>/thumbnail` and the reader clicks
  download
- **THEN** both URLs carry a fresh `file:<id>` ticket and return the bytes
- **AND** a local-only deployment without a session still works anonymously.

### Requirement: The client persists and attaches the bearer

The web/native client MUST store the bearer across launches on non-terminal
hosts, attach it to API, media, attachment and SSE requests, and clear it on
logout or a 401. The CLI MUST log in and use the same header. No client may
send `X-Keel-CSRF` or depend on `csrfToken`.

#### Scenario: app relaunch
- **WHEN** a native or web client relaunches with a stored bearer
- **THEN** its first session probe carries `Authorization: Bearer`
- **AND** a valid session skips the login gate.

#### Scenario: logout
- **WHEN** the reader logs out or a request answers 401
- **THEN** the stored bearer is removed and later requests carry no
  Authorization header.
