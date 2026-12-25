# Header auth end-to-end evidence — 2026-12-03

Built `keel` with the SQLite backend from branch `feat/native-csrf-toast`
(header-auth implementation), started a real `keel serve` with
`auth = "required"` and `KEEL_BOOTSTRAP_TOKEN`, then drove the auth surface
without any cookie jar.

## Environment

- Binary: `go build -tags sqlite -o /tmp/keel-header-auth ./cmd/keel`
- Project: `/tmp/keel-auth-e2e/keel.toml` (SQLite, `127.0.0.1:13763`,
  `auth = "required"`, tenant `11111111-1111-1111-1111-111111111111`)
- No `Cookie` header was sent or stored.

## Results

1. `GET /v1/auth/session` (anonymous):
   `{"authenticated":false,"bootstrapRequired":true,"mode":"required"}`
2. `POST /v1/auth/bootstrap` with the one-time setup token → 200:
   `{"account":{"id":"…","username":"root"},"bootstrapped":true,"mustChangePassword":false}`
3. `POST /v1/auth/login` → 200 with
   `token: "keel_sess_v1.n_8CNcITSDag_r18UIaXWA.BJ-XfBYzZkZ41jS6daoeLH3L0v9ZpnnwRquKvePCtFw"`
   (prefix `keel_sess_v1`; `sessionId`, `expiresAt`, tenant and account
   present).
4. `GET /v1/auth/session` with `Authorization: Bearer <token>` → 200,
   `authenticated: true`, same session/account.
5. `POST /v1/sessions` with `Authorization: Bearer <token>` → **201 Created**,
   `{"sessionId":"65e9972f-…"}`.
6. `POST /v1/sessions` without `Authorization` → **401 Unauthorized**,
   `Www-Authenticate: Bearer realm="keel"` and
   `{"code":"authentication_required","error":"authentication required"}`.

## Tests

- `go test ./... -count=1` — all packages pass.
- `cd web && nsh test --target tui` — full TUI suite exit 0.
- `openspec validate keel-native-header-auth --strict` — valid.
- Targeted: `http.identity.test.ts` 11/11, `http.credentials.test.ts` 2/2,
  `identity.test.ts` 10/10, `store.auth.test.ts` 4/4,
  `login.harness.test.ts` 9/9, `overlay.test.tsx` 9/9.

## Notes

- API cookies and `X-Keel-CSRF` are gone from `/v1`. The only remaining cookie
  is `keel_plugin_session`, scoped to `/plugins/` WebView assets and rejected on
  `/v1`.
- Native packaging/Windows verification is still pending; this evidence covers
  the server + client transport.
