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

The signed `keel_session` cookie MAY be set only for `/plugins/<id>/` asset
requests, because a WebView module graph cannot attach an Authorization header.
It MUST be HttpOnly, MUST use `Path=/plugins/`, and MUST NOT authenticate any
`/v1` request. API requests with only that cookie MUST answer 401.

#### Scenario: plugin asset after login
- **WHEN** a WebView requests `/plugins/vendor.panel/ui/panel.js`
- **THEN** the scoped cookie authenticates the asset request
- **AND** the same cookie on `/v1/sessions` is rejected.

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
