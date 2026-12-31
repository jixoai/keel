# Operations

This page is the runbook for a Harness deployment: how to start it, how to look
at it, where its artifacts live, and how to upgrade it without losing a
session. Every surface named here ships in this repository; where a part is
narrower than the contract (the TUI has no packaged artifact, `permissions.fs` is
not mediated), the page says so.

## 1. `keel serve` — the Harness host

```bash
export KEEL_SERVE_TENANT=<tenant-uuid>          # default tenant for keel admin below
export KEEL_SECRET_KEY='<32-byte base64/hex>'   # signs the session + CSRF cookies

cat > keel.toml <<'TOML'
version = 1

[server]
addr = "127.0.0.1:13750"
auth = "required"
tenant = "<tenant-uuid>"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"
TOML

keel admin bootstrap --project . --tenant "$KEEL_SERVE_TENANT"   # empty database, once
keel serve --project .
```

The effective deployment document is global `<project>/keel.toml` <
`<project>/keel.local.toml`. Listener, auth, tenant, storage mounts, assembly, MCP
and module topology come only from that document; `keel serve`/`keel daemon`
reject the legacy topology flags and env (`--dsn`, `--tenant`, `--auth`, `--addr`,
`KEEL_DSN`, `KEEL_SERVE_TENANT`, `KEEL_CONFIG_FILE`, `KEEL_BOARD_*`, ...).

For an external PostgreSQL database, declare a second mount and bind a non-core
namespace (for example `board`) to it with `keel storage bind board <mount>`
(`dsn_env` names the environment variable; the DSN itself is never written to the
document). `core_mount` must stay SQLite; a PostgreSQL core is rejected at
config load. See
[Storage mounts](https://github.com/jixoai/keel/blob/main/docs/STORAGE-MOUNTS.md).

| Variable / flag | Meaning | Default |
| --- | --- | --- |
| `--project <dir>` | project directory containing `keel.toml` | `.` |
| `--config <path>` | global deployment config (lowest precedence layer) | `$KEEL_HOME/config.toml` or `~/.keel/config.toml` |
| `[server].addr` | listen address | `127.0.0.1:13750` |
| `[server].auth` | `required`, `local-only` or `off` | `required` |
| `[server].tenant` | the single tenant this process acts as (required when auth is on) | — |
| `[server].insecure` | explicit acknowledgement for `auth = "off"` | `false` |
| `[storage].core_mount` | name of the `[[storage.mounts]]` entry that holds core | — |
| `[[storage.mounts]]` | `name`, `engine = "sqlite" \| "postgres"`, `path` or `dsn_env`/`schema`/`profile` | — |
| `[assembly].file` | tenant assembly `config.toml` (the old `--config-file` role) | — |
| `KEEL_SECRET_KEY` | 32-byte base64/hex key for cookie + CSRF signing; also enables AES-256-GCM tenant secret storage | required (`auth=required`) |
| `KEEL_BOOTSTRAP_TOKEN` | one-time setup token for a container-like first boot | — |
| `KEEL_SERVE_WEB_DIR` / `--web-dir` | static web build directory | `web/dist` |
| `KEEL_MODEL` / `KEEL_PROVIDER` / `KEEL_BASE_URL` / `KEEL_PROTOCOL` / `KEEL_API_KEY` | model selection (fake provider when unset) | — |
| `KEEL_MODELS_CONFIG` / `--models-config` | tenant models document (providers/rules/selection) | — |
| `--plugins-root` / `KEEL_PLUGINS_ROOT` | managed plugin package root (one directory per plugin id; created on first install) | `$KEEL_HOME/plugins` |
| `KEEL_HOME` | home for the defaults above | `~/.keel` |
| `KEEL_SKILLS_ROOTS` | OS path list of skill roots (PI-compatible) | — |
| `KEEL_RUNTIME_ID` | runtime identity written into claims/audit (handoff) | hostname-pid |

(Operational flags and env are in `cmd/keel/main.go`; the layered document is
loaded and validated by `internal/deploymentconfig`. `keel admin` reads
`KEEL_SERVE_TENANT` by default and gets storage from `--project <dir>` (or the
global config) — it no longer reads `KEEL_DSN`.)

Operational facts worth knowing before you expose the port:

- **Authentication is a network middleware, not an API concern**: a human
  exchanges username + password for an HMAC-signed HttpOnly cookie and sends
  `X-Keel-CSRF` on writes; a machine presents a Bot-bound `keel_bot_...` key.
  The middleware injects the tenant and strips any client-supplied
  `X-Tenant-ID` (`internal/harnessapi/api.go`, `cmd/keel/auth.go`).
- **An empty database has no super admin.** `keel admin bootstrap` mints a
  one-time setup token; the browser completes setup and enters the app directly.
  Only a CLI/admin password reset leaves a temporary credential that must be
  changed at first login. There is no first-visitor-becomes-admin path.
- `local-only` answers loopback only. The local client enters as the built-in
  local-admin through `POST /v1/auth/local-session` (loopback only; CLI/curl must send `X-Keel-Local-Session: 1`, a cross-site request gets 403 `local_session_preflight_required`; a real,
  auditable, revocable session; `auth = "required"` answers 409
  `local_session_unavailable`). An explicit logout or a password login ends the
  local entry: anonymous loopback requests then answer 401 and a reload stays at
  the login gate (with the explicit "continue as local administrator" entry)
  instead of silently re-claiming the super admin. A remote peer presenting a
  local session token, cookie or forwarded header is refused with 403
  `loopback_only`. `off` keeps the always-on loopback mapping (development
  profile) and additionally requires `[server].insecure = true` and refuses a
  public bind (`cmd/keel/auth.go`).
- `keel serve` is **single-tenant** (`[server].tenant` in the project config);
  multi-tenant reuse needs the multi-tenant front (that is a product decision,
  not a flag).
- The process is stateless: every fact is in the core mount (SQLite files only; PostgreSQL is
  an external mount for non-core namespaces) plus the CAS for large blobs, so
  `kill -9` is a supported failure mode, not an incident
  (`docs/ARCHITECTURE.md` §3). A SQLite deployment is single-process: stop the
  old process before the new binary starts.
- Repository convention: development ports live in **13610–13799**; `keel
  serve` uses 13750 by default and the TUI assumes the same origin
  (`cmd/keel/serve.go:71`).

### Static UI

`keel serve` serves the NSH web build from the configured directory; NSH
packages into a nested root (`…/web/<app>/<App>/index.html`) and the handler
resolves it once at boot rather than guessing per request
(`cmd/keel/static.go:16`). When the build is missing, non-API paths answer a
JSON 404 that names the missing artifact and the build command — never a blank
page (`cmd/keel/static.go:13`).

## 2. `keel tui`

```bash
# a Bot-bound key (machine client); a human uses an account session instead
keel tui --url http://127.0.0.1:13750 --token "$KEEL_AGENT_TOKEN"
# or inspect the resolved command without running it:
keel tui --print
```

The TUI is the same client (same TSX, same Harness API) rendered in a terminal
host; it is not a second implementation (`docs/WEBUI.md`). There is **no
packaged TUI artifact** in this build: NSH 0.9 added `nsh package --target tui`
(`web/README.md:298`), but the release does not ship one, so the TUI runs from a
development host (`nsh run --target tui`) or an embedded `nsh-platform-tui`. `KEEL_TUI_BIN`
points at a user-supplied TUI binary and `KEEL_AGENT_URL` at the running host
(`cmd/keel/tui.go:25`). It deliberately does not render plugin UIs — plugin
rows open a web URL instead ([Plugin UI](/harness/plugins/ui)).

## 3. Plugin directory and lifecycle API

The plugins root is the **managed directory** `<plugins-root>/<id>/`: packages
are copied into it at install, content-hashed, and never referenced in place
([Manifest](/harness/plugins/manifest)). Back it up like any other state
directory; the ledger does not contain plugin binaries.

| Aspect | What ships |
| --- | --- |
| Where plugins come from | bundled manifests embedded in the binary (`internal/pluginpkg/builtin/`, twelve of them) **plus** packages discovered under the plugins root at boot |
| Install / update | `POST /v1/plugins/install` `{path}`; `POST /v1/plugins/{id}/update` `{path?}` — two-phase: `202` opens a durable approval (`POST /v1/plugin-approvals/{decisionId}` answers it), then the retry with `decisionId` answers `201`; a refusal is `409` |
| Enable / disable / uninstall | `POST /v1/plugins/{id}/enable` (likewise `disable`, `uninstall`); uninstall requires `disabled` and no enabled dependents; bundled plugins are disabled, never uninstalled |
| State | persisted in the `plugins` table (`internal/store/schema.sql:1001`): `installed`/`enabled`/`disabled`/`failed`/`invalid`; the row keeps its state when the package goes missing so the reason stays visible |
| Audit | `GET /v1/plugins/audit` (`internal/store/schema.sql:1026`): every lifecycle action and every refused approval or permission denial, keyset-paginated by `after` |
| Visible at | `GET /v1/plugins` (`internal/harnessapi/plugins.go:56`) + the web plugin page; the plugin's UI at `/plugins/<id>/` for enabled plugins |
| Persistence rule | a persisted disable survives restarts; only a first boot applies a bundled plugin's default enablement |

A root that is empty disables installs (there is nowhere to copy) while bundled
plugins keep working — the deployment still answers `GET /v1/plugins` with the
assembled surface.

## 4. Diagnostics

| Surface | What it answers |
| --- | --- |
| `keel doctor` | build identity, config pairing (secret/tenant/auth mode), storage mount/engine/schema, web artifact, TUI artifact; with `--db`: core reachability and schema presence. Read-only — never migrates, never writes, never starts the worker (`cmd/keel/doctor.go`) |
| `keel version` | module version, VCS revision (+dirty), Go toolchain (`cmd/keel/main.go:188`) |
| `GET /v1/health` · `GET /v1/live` | process liveness (the latter never touches a store) |
| `GET /v1/ready` | store readiness (migrations applied); `ready_state` + per-probe `durations_ms`, cached 1.5s on success and ≤0.2s on failure |
| `GET /v1/metrics` (JSON) and `GET /metrics` (Prometheus) | stream/scheduler/admission counters, run metrics |
| `GET /v1/plugins` | inventory: root, revision, generation, per-plugin state/source/path/content hash, tools, prompt sections, hooks summary, diagnostics |
| `GET /v1/plugins/audit` | lifecycle trail plus refused approvals and permission denials |
| `GET /plugins/<id>/…` | the enabled plugin's hosted UI (404 when not installed, 403 when not enabled) |
| `GET /v1/triggers` · `GET/POST/PATCH/DELETE /v1/triggers/{id}` | trigger inventory + audit windows, and the dynamic-trigger CRUD the BFF maps its schedule document onto (`internal/harnessapi/ext.go:63`); Keel persists no definition |
| `GET /v1/sessions/{id}/run` and `/run/loadout` | run row (status/attempts/cursor/lastError) and the pinned loadout (`docs/LOADOUT.md` §5) |
| `POST /v1/runtime/drain`, `GET /v1/runtime/status` | drain control and observability (`docs/HANDOFF.md`) |
| `POST /v1/runtime/stop` | graceful desktop stop: shutdown drain, then exit (desktop loopback needs no admin key; 501 without a stop path) |
| `GET /v1/sessions/{id}/decisions` | open/answered/timed-out approvals |

Logs are structured (`log/slog`); kernel rejections are projected into
structured audit fields with rate limiting, so "why did this commit fail" is a
log query, not a debugging session (`internal/servicehost/audit.go`,
`docs/LOADOUT.md` §6).

## 5. Upgrade and rollback

The **handoff** shift change is a `cmd/runtime` feature: two `cmd/runtime`
processes share one **SQLite** control database (`internal/handoff/runtime_process_test.go:1`;
`cmd/runtime/main.go:232` builds the handoff registry from `st.ControlDB()`) and the coordinator is
wired as the HTTP `Control` surface (`cmd/runtime/main.go:691`; full protocol in
`docs/HANDOFF.md` and
[Recovery and compaction](/harness/recovery-and-compaction) §3). `keel serve`
never sets `httpapi.Config.Control` (`cmd/keel/serve.go:1997`), so
`POST /v1/runtime/drain` and `GET /v1/runtime/status` answer 503 there
(`internal/httpapi/runtime.go:211`, `:225`).

```bash
# 1) start the new cmd/runtime against the same SQLite control DB (distinct KEEL_RUNTIME_ID)
# 2) drain the old runtime (cmd/runtime admin key)
curl -sS -X POST "$OLD/v1/runtime/drain" \
  -H "Authorization: Bearer $KEEL_ADMIN_KEY" \
  -d '{"mode":"handoff","deadlineMs":30000}'
# 3) watch it stop claiming and drain in-flight runs
curl -sS "$OLD/v1/runtime/status" -H "Authorization: Bearer $KEEL_ADMIN_KEY"
# 4) SSE clients reconnect on `event: drain` and resume from Last-Event-ID
```

With the default **SQLite** deployment (`keel serve` / the desktop product),
there is no runtime control surface and no cross-process lease in practice: stop
the old process, replace the binary and start it again. Never point two writers
at the same SQLite files.

Mandatory discipline:

- **never let two writers coexist** — old binaries bypass the fence; drain the
  old process before the new one takes over, on upgrades *and* rollbacks
  (`docs/HANDOFF.md`, `internal/kernel/cutover_test.go`);
- `handoff` settles in-flight runs at their commit boundary and clears leases;
  `shutdown` (SIGTERM) abandons them and the new process waits out one lease
  TTL;
- rollback = drain → stop new → start old; **do not roll back data** — the
  ledger is append-only and old binaries skip unknown kinds when reading
  (`docs/HANDOFF.md`, the "rollback manual" section).

## 6. Capacity notes

The Harness inherits the Core's budget (2GB, ~1000 concurrent sessions) and the
stream path is the usual place to look first: new streams are token-bucket
admitted (429 + `Retry-After`), the scheduler separates control frames from
bulk blobs, and slow clients are cut by write/progress deadlines
([Streaming and partials](/harness/streaming-and-partial) §3). For sizing
evidence and the measured 1000-session run see `README.md` and
`docs/ARCHITECTURE.md` §8.
