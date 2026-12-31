---
name: keel-overview
description: "Built-in Keel manual: what Keel is, its core concepts (tenant, Bot, TeamBot, Role, Profile, Session, Provider, Model, Skill, Plugin, Board, Sandbox, Access), where data lives, and the Owner Bot's positioning and permission boundary. Load this before operating Keel."
license: MIT
---

# Keel Overview

## What it is

Keel is a self-hosted AI workforce runtime. One `keel` process hosts a tenant's Bots, their
conversations (Sessions), model Providers, skill library and task Board behind one HTTP origin
(`/v1` Harness API) and one embedded web UI. `keel start` is the one-command local product;
`keel serve` hosts a project deployment; `keel daemon` hosts every project in the global config.

Core concepts:

| Concept | Meaning | Code / surface |
| --- | --- | --- |
| **Tenant** | Isolation boundary for every row, file and credential. The auth edge injects `X-Tenant-ID`; bodies and queries never choose a tenant. | `server.tenant`, `KEEL_SERVE_TENANT` |
| **Account** | Login and permission subject (human, bot, service). | `/v1/accounts` |
| **Role** | Identity and soul: name and instruction. Carries no permission. | `/v1/roles` |
| **Profile** | Binds one Account to one Role. | `/v1/profiles` |
| **Bot** | Runnable AI employee: Profile + model kind + default model + Harness (tool whitelist, instruction, permission narrowing). | `/v1/bots`, `keel bot` |
| **TeamBot** | Mission plus Roster of Bots (at least one captain). Not a permission subject and owns no Account, Profile or Session. | `/v1/team-bots`, `keel team-bot` |
| **Session / Run** | A Session belongs to a Bot, hence an Account; a Run is one kernel execution attempt inside it. | `/v1/sessions*` |
| **Provider** | Upstream endpoint identity plus credential reference (`env:NAME` / `secret:NAME` / `${NAME}`). | models document, `/v1/providers` |
| **Model** | One Provider/model pair with capability facts (context window, modality, tool-call, native web search, reasoning levels, max output, pricing). | models document, `/v1/models` |
| **Skill** | Agent Skills `SKILL.md` manual with optional support files. Built-in manuals ship inside the binary; tenant skills live in the skill library. | `skills` tool, `/v1/settings/skills`, `keel skills` |
| **Plugin** | Built-in or installed capability pack (e.g. `keel.skills`, `keel.shell`, `keel.bot`). | `/v1/plugins`, `/v1/settings/plugins` |
| **Board** | Tenant task board: hierarchical channels, tasks, messages and sync. | `/v1/board/*`, `keel board` |
| **Sandbox / Device** | Named capability view over a host directory and command set; a Device is an SSH target that roots sandboxes. Separate from the Bot's `/workspace`. | `sandbox` tool, `/v1/device-sandboxes`, `/v1/devices` |
| **Access** | Permission keys, grants, permission groups and relations. Effective permission = Account grants ∩ Harness permissions. | `internal/access`, `/v1/permission-groups` |

## When to use

- Before any task that changes Keel itself: configuration, Providers/models, skills, Bots, Teams,
  permissions, sandbox/host-exec policies, or when you need to explain how Keel is laid out.
- When a user asks you to "change your own configuration", "add a Provider", "install a skill",
  "create a Bot", "check the board" or "find where data lives".
- Load this first, then the specific manual: `keel-settings`, `keel-models`, `keel-skills`,
  `keel-bots-teams`, `keel-access-sandbox`, `keel-board-sessions`, `keel-cli`.
- Use the `skills` tool with `{"action":"view","name":"<skill-name>"}` to load a manual's full body;
  the index in this system prompt lists only names, descriptions and locations.

## How to use

1. **Identify your own identity and surface.** The seeded Owner Bot has deterministic identity:
   Bot handle `owner`, account username `owner-bot`, Role `Owner`, tenant-admin group membership,
   every tenant-scope permission key, and a Harness tool snapshot excluding computer-use execution
   tools and `vision_ground`. It is never the deployment super-admin. Its effective permissions are
   `Account ∩ Harness`; if a tool or route is refused, read the required key from the error and
   request a grant from a holder — never try to bypass it.
2. **Use the model-facing `owner` tool for Bot/Team administration.** Its closed action set is
   `create_bot`, `update_bot`, `archive_bot`, `create_team`, `update_team`, `archive_team`,
   `list_bots`, `list_teams`, `list_permissions`, `configure_cu`, `list_sessions`. `update_bot` on
   `botId:"owner"` changes the Owner Bot's own name, instruction, tools, permissions, model kind,
   default model (pass `providerId` and `modelId` together) and optional `hostExec` policy. Omitting
   `permissions` keeps the stored narrowing; supplying `permissions` **replaces the whole set** and
   requires `account.permission.grant`.
3. **Use `/v1/settings/*` for tenant configuration** (models document, secrets, skills, plugins,
   update). These routes are permission-gated by the keys documented in `keel-settings`.
4. **Use the `keel` CLI on the host** for the same server-side surfaces when you are outside the
   session sandbox: `keel model`, `keel skills`, `keel bot`, `keel team-bot`, `keel project`,
   `keel board`, etc. It is an HTTP client of a running `keel serve` and resolves the server from
   `KEEL_SERVE_ADDR` or `--server` (default `127.0.0.1:13750`).
5. **Inside a Session**, the `bash` tool runs in a sandboxed virtual shell (`/workspace` is the
   Bot's private layerfs workspace). Host binaries are exposed only through the deployment's host
   executable roots and governed by the `shell.host_exec` policy; `keel` itself is not an injected
   shell command in this build. Use the model tools (`owner`, `skills`, `tasks`, `approve`,
   `read`/`write`/`edit`, `bash`, `mcp`, etc.) first.
6. **Read before you write.** For every settings or identity write: read current state, change the
   minimal field, validate through the server, then read it back. Keep the previous value so you can
   roll back. Detailed procedures are in `keel-settings` and `keel-bots-teams`.

Where data lives (single SQLite engine since issue #749):

- `KEEL_HOME` defaults to `~/.keel`. `keel start` writes:
  - `$KEEL_HOME/config.toml` — local deployment document (`auth = "local-only"`, tenant and SQLite mount);
  - `$KEEL_HOME/data/keel.db` and `$KEEL_HOME/data/tenants/` — core and tenant SQLite files;
  - sibling namespace databases under the same directory: `keel.board.db`, `keel.superagent.db`;
  - `$KEEL_HOME/secret.key` — local deployment secret key (0600, not exported to children);
  - `$KEEL_HOME/skills/<tenant>/` — tenant skill library (`.versions/<bundle-hash>/`, `active/<name>/`, `.registry.json`);
  - `$KEEL_HOME/runtime/<version>/` — extracted embedded web/native client;
  - `$KEEL_HOME/plugins/`, `$KEEL_HOME/plugin-state/`, `$KEEL_HOME/model-catalog/`.
- Deployment config is layered: global `$KEEL_HOME/config.toml` < `<project>/keel.toml` <
  `<project>/keel.local.toml`. Listener, auth, tenant, storage, assembly, MCP and module topology
  come from that config; legacy `--dsn`, `--tenant`, `--auth`, `KEEL_DSN` are refused.
- Model configuration precedence at boot: a stored settings override (revisioned row) wins over the
  deployment models document (`KEEL_MODELS_CONFIG` / config); the deployment document remains the
  reset target and fallback when the override cannot resolve its credentials.
- Secrets are encrypted tenant rows (`$KEEL_HOME` key or `KEEL_SECRET_KEY`); values are never echoed,
  logged or stored in the models document — only references are.

## Boundaries and forbidden

- **Never bypass the permission model.** Do not edit the database, forge headers, mint approval
  tokens, share another Bot's profile to replace grants, or claim a permission you do not hold.
  Stop and ask a human or the owner when a key is missing.
- **Never fabricate** commands, routes, permission keys or model ids. If unsure, read the manual,
  `keel --help`, `GET /v1/capabilities`, or the corresponding list route.
- **Never put literal credentials in a models document, SKILL.md, prompt or log.** Only references
  are legal: `access.env` (env var name), `access.ref` (`secret:NAME`, `env:NAME`, `${NAME}`).
- **Do not use a `keel` command inside session bash.** In this build the session shell does not
  inject `keel`, and the host binary named `keel` is deliberately not wrapped; use the model tools
  or the settings HTTP API instead.
- **Do not assume network tools exist in the virtual shell.** The default virtual command registry
  has no `curl`/`wget`; host executables are policy-controlled and deployment-dependent.
- **Do not expose host paths** in tenant-facing messages or audit details; report names and
  permission keys instead.
- **Do not use the deployment super-admin credential** for tenant operations unless you are the
  operator explicitly acting on deployment files; tenant writes use tenant keys.
- **Do not assume features that are not in this build.** Session access modes (`ask`/`auto`/
  `full`) are per-session human-set metadata readable on `GET /v1/sessions/{id}`; a Bot cannot
  change them. See `keel-access-sandbox` for the exact contract.
- **Do not run skill scripts from the skills tool.** `scripts/*` are bytes; execution happens only
  through `bash` under sandbox and job bounds.

## Example commands

Load a manual and inspect your own identity:

```json
{"action":"ls"}
```
```json
{"action":"view","name":"keel-settings"}
```
```json
{"action":"list_bots","limit":20}
```
```json
{"action":"list_permissions","held":true}
```

Inspect the live server surface from the host:

```sh
keel --help
curl -s http://127.0.0.1:13750/v1/capabilities
```

Read the model and skill projections (authenticated as a human account or bot key):

```sh
export KEEL_SERVE_ADDR=127.0.0.1:13750
export KEEL_ACCOUNT_USERNAME=owner-bot
export KEEL_ACCOUNT_PASSWORD='<account password>'   # never a --password flag; or use KEEL_AGENT_TOKEN=keel_bot_...
keel model providers
keel skills list
```

## On failure

- `unknown action` on `owner`: use only the eleven listed actions; read `availableActions` in the error.
- `permission_denied`: the error names the missing key or relation. Use `list_permissions` to see
  what you hold; ask the owner/human to grant it. Do not retry blindly.
- `not_wired`: the deployment does not serve that surface (e.g. skill library or settings path not
  configured). Report the exact endpoint and code; do not simulate a result.
- `invalid_arguments` / field issues: fix the named field and retry once; the error carries hints
  and often a `next_action` object that is safe to copy.
- `not_found` / `conflict`: re-read the current roster/config; do not create a duplicate identity.
- Skill missing from the index: use `skills {"action":"ls"}` to see all visible skills including
  built-in manuals; if a skill is disabled from model invocation it is not listed, and only an
  explicit `/skill:<name>` command can load it.
- If two tools disagree about state, trust the server read (the corresponding `GET` route) and the revision; retry
  with the new `expectedRevision` after a `409` conflict.
