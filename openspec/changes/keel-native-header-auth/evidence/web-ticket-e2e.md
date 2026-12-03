# Header auth — browser subresource tickets (P1-1) and live E2E

Change: `keel-native-header-auth` (commit `f6c9abe2` on branch
`feat/native-csrf-toast`). Date: 2026-12-03.

## What was broken

After `7fc110b7` (header-only auth) the four loads below could not authenticate,
because a browser navigation/`<Image>`/WebSocket cannot set `Authorization` and
the API no longer accepts a cookie:

- MCP App iframe document `GET /v1/mcp/apps/{id}/view`
- attachment `<Image>` thumbnail and system-browser download
- plugin WebView bridge `/v1/plugins/{id}/bridge/*`
- realtime WebSocket `GET /v1/realtime?session_id=…`

## Fix

`POST /v1/auth/webticket` (human session only) mints
`keel_wvt_v1.<session|expiry|audience>.<hmac>`. The edge accepts it only on the
matching family and derives the audience from the request:

| audience | route |
|---|---|
| `plugin:<id>` | `/v1/plugins/<id>/bridge/...` |
| `mcpapp:<id>` | `GET /v1/mcp/apps/<id>/view` |
| `file:<id>` | `GET/HEAD /v1/files/<id>[/thumbnail\|/meta]`, `GET /v1/sessions/<sid>/attachments/<id>/part` |
| `realtime:<sid>` | `GET /v1/realtime?session_id=<sid>` |

TTL: 5 min (mcpapp/realtime), 15 min (file), 60 min (plugin bridge). The ticket
still resolves through `authenticateSession`, so revocation/expiry apply.

## Unit / integration

```
go test -tags sqlite ./internal/auth -run WebTicket -count=1
ok  github.com/jixoai/keel/internal/auth

KEEL_TEST_DSN=postgres://keel@127.0.0.1:13798/keel_test?sslmode=disable \
  go test -tags sqlite ./cmd/keel -run TestWebTicketE2E -count=1
ok  github.com/jixoai/keel/cmd/keel
```

`TestWebTicketE2E` covers: anonymous mint 401; plugin ticket authenticates
header and query forms; the edge replaces forged `X-Tenant-ID`; app ticket
cannot open a file or another app; file ticket opens bytes/thumbnail/part;
realtime ticket opens only the named session; ticket on `/v1/sessions` 401;
unknown session and expired ticket 401; arbitrary audience 400.

## Live `keel serve` (PostgreSQL 18, auth=required)

Server: `/tmp/keel-wt serve -config /tmp/keel-wt-auth/keel.toml -no-worker`
on `127.0.0.1:13767`, tenant `33333333-…`.

```
login token keel_sess_…: 200
GET /v1/auth/session (bearer): 200
POST /v1/auth/webticket file:<uuid>: 200 (audience echoed, expiresAt +15m)
GET /v1/mcp/apps/mcpapp_…/view (no ticket): 401
GET same view with a file ticket (wrong audience): 401
GET /v1/files/<uuid>/thumbnail?ticket=<file>: 404  (auth passed; no blob row)
GET /v1/sessions?ticket=<file>: 401                (ticket not a general bearer)
GET /v1/plugins/vendor.panel/bridge/state?ticket=<plugin>: 404 (auth passed)
GET /v1/realtime?session_id=<sid>&ticket=<realtime>: 503 (auth passed; provider unwired)
GET /v1/realtime?session_id=<other>&ticket=<realtime>: 401
POST /v1/auth/webticket with X-API-Key keel_bot_invalid: 401
```

## Web build

`cd web && nsh check` → exit 0.

`nsh test` on this branch: 616/627 pass. All 11 failures reproduce on `main`
`4e63ffac` in this local environment (NSH runtime drift: TUI `platform.idiom` /
disabled-input behavior), while CI for `4e63ffac` is green. Failing files:
`attachment-row.tui` 4/15, `slots.tui` 1/3, `bots-teams.tui` 1/29,
`run-subagent.tui` 1/6, `commands.tui` 1/7, `open-intelligent.tui` 3/6. They are
not caused by this change; CI is the acceptance gate for those suites.

## Known gap

The plugin page template reads `?ticket=` and appends it to bridge calls. A
third-party plugin page that hard-codes the old bridge URL without forwarding
the page's `ticket` query will fail its bridge calls with 401; the template and
the built-in `keel.*` plugins are updated, and the plugin host contract must
carry this requirement.
