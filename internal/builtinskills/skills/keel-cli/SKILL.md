---
name: keel-cli
description: "Built-in Keel manual: the keel CLI commands and subcommands, flags, authentication (KEEL_ACCOUNT_USERNAME/PASSWORD, KEEL_AGENT_TOKEN, KEEL_SERVE_ADDR), and how to choose the right command for a task."
license: MIT
---

# Keel CLI

## What it is

`keel` is one binary with three kinds of commands:

- **Host/deployment commands** — `start`, `stop`, `serve`, `daemon`, `install`, `uninstall`,
  `tui`, `admin`, `storage`, `desk`, `update`, `doctor`, `version`, `help`. They read layered
  deployment config and/or operate the local install; they do not call a running server.
- **Client commands** — `bot`, `team-bot`, `model`, `skills`, `project`, `session`, `device`,
  `sandbox`, `board`, `permission`. They are thin HTTP clients of a running `keel serve`: the
  server owns validation, permissions and the tenant boundary.
- **Entry command** — running `keel` with no arguments behaves like `keel start`.

## When to use

- When you are a human or a host-side agent operating a running Keel from a shell.
- When a manual tells you to read or write a surface and the model-facing tool for it does not
  exist (for example tenant models document, skills library, projects, devices, board reads).
- Inside a session sandbox: do **not** rely on `keel` being available in bash. The virtual shell
  does not inject `keel`, and the host executable `keel` is not in the default wrapped command
  set. Use model tools (`owner`, `skills`, `tasks`, `approve`, `read`/`write`/`edit`, `bash`) or
  the settings HTTP API from a Host-side process.

## How to use

### Authentication and server address

Client commands resolve one credential:

| Env | Meaning |
| --- | --- |
| `KEEL_ACCOUNT_USERNAME` + `KEEL_ACCOUNT_PASSWORD` | Human account login via `POST /v1/auth/login`; returns a `keel_sess_` bearer. |
| `--username <name>` / `--password-file <path>` | Override the env pair; the password file's trailing newline is stripped. |
| `KEEL_AGENT_TOKEN=keel_bot_...` | Bot key presented directly as `Authorization: Bearer`; never logs in. Cannot be combined with account credentials. |
| `KEEL_SERVE_ADDR` | Server address for client commands; default `127.0.0.1:13750`. `--server <addr>` overrides it. Accepts `host:port` or a URL. |
| `KEEL_AGENT_URL` | Used by `keel tui` and native/desktop client launch (Harness API base URL); it is **not** the client-command server flag. |

Rules enforced by the CLI: `--password` is refused (visible in `ps`); `KEEL_SERVE_PASSWORD` is
retired and refused; a loopback `local-only`/`off` server accepts an anonymous request as the
built-in local admin, while `auth = required` answers 401.

### Top-level commands

| Command | Purpose |
| --- | --- |
| `keel start [--addr addr] [--no-open] [--yes]` | One-command local product: local SQLite mount at `$KEEL_HOME/data/keel.db`, embedded web UI, opens browser/native window. |
| `keel stop [--addr addr]` | Stop a running local Keel gracefully and wait for the port release. |
| `keel serve [flags]` | Host one project (`/v1` Harness API, web UI, SSE). |
| `keel daemon [flags]` | Host every project declared by the global config. |
| `keel install [--force]` / `keel uninstall [--purge]` | Register/remove the platform app (macOS `.app`; no notarization). |
| `keel tui [--url url]` | NSH TUI client against a running `keel serve` (uses `KEEL_AGENT_URL`; binary from `KEEL_TUI_BIN`). |
| `keel admin ...` | Operator provisioning: tenants, bootstrap/reset, quotas, usage (direct store access; `--project` or `--config`). |
| `keel storage ...` | Inspect/change storage engines, mounts, bindings, reset-core (local, never a running server). |
| `keel desk ...` | Pair/status/rotate/revoke the local Desk computer-use token. |
| `keel update [--check] [--force] [--manifest url] [--mirror prefix]` | Self-update from GitHub releases. |
| `keel doctor [--addr addr]` | Diagnose config and build artifacts. |
| `keel version` | Print version, commit, Go, Harness API contract version. |
| `keel help` | Top-level usage. |

`keel serve` flags include `--project <dir>` (default `.`), `--config <file>`, `--web-dir`,
`--cas`, `--oar-journal-dir`, `--runs`, `--no-worker`, `--model`, `--provider`, `--base-url`,
`--protocol`, `--api-key`, `--system-prompt`, `--skills-roots`, `--skills-root`,
`--skills-source-root`, `--loadout-id`, `--loadout-revision`, `--models-config`,
`--example-bot-id`, `--example-interval`, `--plugins-root`, `--subagent-max-depth`,
`--subagent-max-children`. Deployment topology comes only from the layered project config
(`global < keel.toml < keel.local.toml`); legacy flags/vars are refused.

### Client command groups

```text
keel bot list|show|create|update|archive|start|keys|key-create|key-revoke
keel team-bot list|show|create|update|archive|roster|start
keel model providers|list|show|catalog|lookup
keel model provider list|show|add|update|remove|test
keel skills list|show|install|update|pin|unpin|remove
keel skills sources list|subscribe|unsubscribe
keel project list|show|create|update|archive
keel project member list|add|remove
keel project session list|add|remove
keel session pin|unpin|pins|reorder
keel session sandbox list
keel device list|add|remove|deps|probe
keel sandbox list|show|create|delete|grant|revoke
keel board status|channels|tasks|task|messages
keel permission policy list|show|set|delete
keel admin bootstrap|reset
keel admin tenant create|list|show
keel admin quota set|show
keel admin usage show
keel storage engines|mounts|status|test|bindings|bind|reset-core
keel desk pair|status|rotate|revoke
```

Every client command accepts common flags: `--server <addr>`, `--username <name>`,
`--password-file <path>`, `--json`.

### Examples

```sh
# Local product (starts the server; local-only auth maps loopback to local admin)
keel start

# From another terminal against that server
export KEEL_SERVE_ADDR=127.0.0.1:13750
keel model providers
keel skills list
keel bot list --include-archived
keel team-bot list
keel board status
keel session pins
```

```sh
# Acting through a bot key (cannot log in, never needs a password)
export KEEL_AGENT_TOKEN=keel_bot_xxxxxxxx
keel model list --json
```

```sh
# Human account login (password from env or file, never a flag)
KEEL_ACCOUNT_USERNAME=owner-bot KEEL_ACCOUNT_PASSWORD='<secret>' \
  keel skills list --server 127.0.0.1:13750
```

```sh
# Operator (direct store; not a tenant HTTP surface)
keel admin tenant list --project ./project
keel admin bootstrap --project ./project --tenant <uuid>
keel storage mounts --project ./project
keel doctor
```

The full `keel` environment list is printed by `keel --help`. Important ones: `KEEL_HOME`,
`KEEL_SERVE_ADDR`, `KEEL_AGENT_URL`, `KEEL_AGENT_TOKEN`, `KEEL_ACCOUNT_USERNAME`,
`KEEL_ACCOUNT_PASSWORD`, `KEEL_SECRET_KEY`, `KEEL_SKILLS_ROOT`, `KEEL_SKILLS_ROOTS`,
`KEEL_SKILLS_SOURCE_ROOT`, `KEEL_MODELS_CONFIG`, `KEEL_SANDBOX_HOST_PATH`,
`KEEL_SANDBOX_HOST_COMMANDS`, `KEEL_SANDBOX_HOST_ROOTS`.

## Boundaries and forbidden

- **Never pass a password on the command line** (`--password` is refused; use
  `--password-file` or `KEEL_ACCOUNT_PASSWORD`).
- **Never print or log `KEEL_AGENT_TOKEN` or secret values.** `keel bot key-create` prints a key
  once; do not echo it into chat or files unless the owner explicitly asked for it.
- **Do not run `keel admin`/`keel storage` from a session** to bypass tenant permissions: they are
  operator surfaces holding the deployment credential and are not tenant-scoped HTTP routes.
- **Do not use `KEEL_AGENT_URL` as `--server`**; client commands read `KEEL_SERVE_ADDR` (or
  `--server`). Use `keel tui`/desktop env for `KEEL_AGENT_URL`.
- **Do not run destructive commands** (`remove`/`delete`/`archive`/`uninstall`/`update`/`reset-core`)
  without explicit user intent and a read of current state first.
- **`keel bot create` requires explicit profile/model flags** (`--profile`, `--model-kind`,
  `--provider`, `--model`); overwriting a Bot's Harness requires passing the full desired tool and
  permission sets, because the API replaces them.
- **`keel model provider remove`** refuses a provider still bound by an agent or team and requires
  `--repoint-selection` if the default selection names it; it is operator-human destructive and not
  a model tool action.
- **No literal credential** in any CLI flag value for providers: use `--env NAME` or
  `--ref secret:NAME`; a `--base-url` containing embedded credentials is refused by validation.
- **In session bash** the virtual shell has no network commands (`curl`/`wget` are absent) and does
  not inject `keel`; don't write scripts that assume them.

## Example commands

```sh
keel --help
keel bot --help
keel model --help
keel skills --help
keel board --help
keel permission --help
keel admin --help
keel storage --help
```

```sh
# Read the live capability document (public probe on local-only; auth header otherwise)
curl -s http://127.0.0.1:13750/v1/capabilities
# Health/readiness
curl -s http://127.0.0.1:13750/v1/health
curl -s http://127.0.0.1:13750/v1/ready
```

## On failure

- `KEEL_SERVE_ADDR` unset/empty: `no server address: set KEEL_SERVE_ADDR or pass --server`.
- `401 authentication_required` / `login ... refused`: set the right credential pair or bot key;
  never both. `KEEL_SERVE_PASSWORD` must be unset.
- `server refused (403 ...)`: the message names the missing permission key (permission CLI and
  policy commands include `requiredKey`/`scope`). Ask for the grant; do not retry with a different
  credential.
- `server refused (409 ...)`: read the current document/list, then retry with the current revision
  (model/skill writes are revision- or pin-guarded).
- `server refused (400 field issues)`: fix the named field path; provider/model issues are listed
  as `{field, message}` and no config was stored.
- `keel admin` errors `no --project and global config ...`: pass `--project` or `--config`.
- `command not found` in session bash: the virtual registry has no such command; use the matching
  model tool or settings HTTP route.
- `keel update` cannot find an asset: run `keel update --check` and report the release/asset name;
  do not fabricate an install.
- Any unknown command: run `keel <group> --help` for the closed grammar; unknown verbs exit 2
  without making a request.
