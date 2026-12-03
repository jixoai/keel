# native-shell (delta)

## ADDED Requirements

### Requirement: Native API requests carry the session cookies

The native client's API origin is not its document origin. Every API request
made from a native shell MUST use `credentials: "include"` when the configured
base is absolute, so the session and CSRF cookies reach the loopback server.
A browser page whose base is relative MUST keep `credentials: "same-origin"`.

#### Scenario: new session from a native window
- **WHEN** a signed-in native window sends `POST /v1/sessions`
- **THEN** the request carries the session and `keel_csrf` cookies plus the
  matching `X-Keel-CSRF` header
- **AND** the server answers 201, not `403 csrf_failed`

#### Scenario: browser page
- **WHEN** the web target calls the same API with a relative base
- **THEN** the request keeps the same-origin credential default.
