---
name: keel-bots-teams
description: "Built-in Keel manual: Bots, TeamBots, Roles, Profiles, Accounts and permission groups — the identity model, roster/captain rules, session start and assignment, and the owner tool's create/update/archive/list actions."
license: MIT
---

# Keel Bots & Teams

## What it is

Identity model (each concept is a stored row; effective permission = **Account grants ∩ Harness
permissions**):

- **Account** — login and permission subject; kinds `human`, `bot`, `service`. Bot and service
  accounts never log in through the browser; a Bot uses a bot-bound API key (`keel_bot_...`).
- **Role** — identity and soul (`name`, `instruction`). It grants nothing.
- **Profile** — binds one Account to one Role. A Profile shared by two Bots cannot be used with
  `owner update_bot permissions` (the grant replacement would revoke the other Bot).
- **Bot** — `Profile + ModelKind + default model + default reasoning + avatar + Harness(tools,
  instruction, permissions)`. `ModelKind` is one of `text`, `image`, `decision`, `realtime`.
  `Harness.tools` is a whitelist (empty grants nothing); `Harness.context.permissions` narrows the
  account grants. A Bot has a deterministic/unique handle (`botId`) and a default model
  `{providerId, modelId}`.
- **TeamBot** — `Mission + Roster` of existing Bots with roles `captain` or `member`; at least one
  active captain is required. It owns no Account, Profile or Session and is not a permission
  subject. Whether a Bot can be seated/invoked is decided by `bot.invoke` on that Bot.
  Captain policy: `modelKind=text`, default model family `llm`, enabled/executable, default
  reasoning `off` unless specified; a decision/realtime model or `modelKind != text` is refused.
- **Permission groups** — named sets of (permission key, scope) grants; built-in groups are
  `super-admin`, `tenant-admin`, `bot-operator`, `viewer`, `auditor`. Membership grants its keys
  to the member account.
- **Session / Run** — a Session belongs to one Bot (hence one Account) and records ownership
  (`bot_id`, `account_id`, `created_by_account_id`). Starting a Bot or TeamBot creates/opens a
  session and starts a run; a Team run is answered by the captain, which may delegate to members
  via the `agent` tool.

Seeded Owner Bot (default deployment / `keel start`):

- Bot handle `owner`, name `Owner Bot`; Account username `owner-bot` (kind `bot`, not super-admin);
  Role `Owner`; deterministic Profile; member of `tenant-admin`; Harness permissions = every
  tenant-scope permission key; Harness tools = the deployment's served tool names minus
  computer-use execution tools and `vision_ground`. It is a configuration identity: never a CU
  executor.
- On boot it is reconciled to the current role instruction/tools/permissions; an operator-created or
  archived Owner Bot is left alone. On a fresh local install with no provider it starts with the
  visible `fake/fake` placeholder until a real default model is configured.

## When to use

- When the user asks to create, inspect, update, archive, start or key-manage a Bot or TeamBot.
- When you (Owner Bot) need to create a team, add/remove a captain or member, or discover which
  permission keys you hold / what roster looks like.
- When starting a Session on behalf of a Bot or team, or diagnosing why a Bot/team cannot start.

## How to use

### The model-facing `owner` tool (closed action set — the ONLY supported operations)

`create_bot {name, instruction?, botId?, modelKind?, providerId?, modelId?, permissions?, tools?,
hostExec?}` — provisions an independent bot Account, Role, Profile, grants, then the Bot. Defaults:
model = caller Bot's default; `modelKind` = `text`; tools = builtin set the deployment serves;
omitted `permissions` with non-empty `tools` derives the needed keys (`read`→`file.read`,
`write`/`edit`→`file.write`, `bash`→`shell.exec`, `skills`→`skill.read`+`skill.manage`,
`tasks`→`task.read`+`task.write`, `mcp`→`mcp.use`, `agent`→`bot.invoke`, etc.) and intersects them
with the caller's grants. Explicit empty `permissions: []` with tools is refused (deny-all is not
inheritance) naming the needed keys. Requested permissions must be within the caller's effective
grants; `account.permission.grant` (and `account.manage`, `bot.create`, `role.manage`,
`profile.manage`) is required. Creating an existing `botId` returns `conflict` with a `next_action`
pointing at `update_bot`.

`update_bot {botId, name?, instruction?, tools?, permissions?, modelKind?, providerId?, modelId?,
hostExec?}` — repairs an existing Bot in place. Supplying `permissions` replaces the whole stored
narrowing (requires `account.permission.grant`, each grant within caller's set); omitting it keeps
the stored narrowing. Supplying `tools` replaces the tool list; changing tools without permissions
is refused for tools outside the builtin catalog (their key cannot be derived). Changing
`providerId`/`modelId` requires both together. `update_bot {botId:"owner", ...}` changes the Owner
Bot's own model/instruction/tools/permissions (CU tools are refused on the seeded Owner Bot).
Successful `update_bot` returns `state {changed, values:{botId, tools, effectivePermissions,
permissionsAvailable}}`.

`archive_bot {botId}` — one-way retire; archived Bots stay readable (`includeArchived:true`) and
refuse new sessions. Never `delete`.

`create_team {name, mission, roster:[{botId, role}], teamBotId?}` — seals a roster of existing,
invocable Bots (roles `captain`|`member`, at least one captain; omitted roster seats the calling Bot
as captain). Returns per-member diagnostics `{botId, effectiveTools, unusableTools,
missingPermissions}` and refuses if every member is unusable. `update_team {teamBotId, roster?,
mission?, name?, expectedRevision?}` re-seals (CAS on revision). `archive_team {teamBotId}` retires
one-way.

`list_bots {includeArchived?, limit?}` — visible Bots with `defaultModel`, tools and effective permissions.
`list_teams {includeArchived?, limit?}` — visible TeamBots with roster and revision.
`list_permissions {held?}` — the permission catalog with display names, risk, scopes and whether
the caller holds each key; call it before choosing permissions.
`list_sessions {botId?, limit?, includeArchived?}` — caller-visible sessions (newest first, bounded),
filtered by `session.read` relation; read-only.
`configure_cu {idempotencyKey?, runId?, expectedRevision?, deskProfiles?, teamBotId?, name?,
mission?, roster?}` — initializes the CU workspace baseline (Owner Bot model must be a real text
llm; needs `cu.configure`; reconciles Owner Bot tool surface minus CU tools, ensures default team
`cu-workspace`, reports ASR/TTS readiness, ensures Desk profiles with idempotency). It never
executes screen/input actions.

Every refusal carries `hint` and often `next_action {tool, action, example}`; every successful
mutation carries `state {changed, values}`.

### Host CLI (`keel bot`, `keel team-bot`)

```text
keel bot list [--include-archived] [--json]
keel bot show <botId> [--json]
keel bot create --name <text> --profile <uuid> --model-kind text --provider <id> --model <id> \
  [--bot-id <handle>] [--tools bash,mcp] [--permissions session.read] [--instruction <text>] [--json]
keel bot update <botId> [--name ...] [--profile <uuid>] [--model-kind ...] [--provider ...] \
  [--model ...] [--tools ...] [--permissions ...] [--instruction ...] [--archived] [--json]
keel bot archive <botId>
keel bot start <botId> [--text <message>] [--session <uuid>] [--request-id <id>]
keel bot keys <botId> [--json]
keel bot key-create <botId> [--label ...]
keel bot key-revoke <botId> <keyId>

keel team-bot list [--include-archived] [--json]
keel team-bot show <teamBotId> [--json]
keel team-bot create --name <text> --mission <text> [--team-bot-id <handle>] \
  [--roster bot1:captain,bot2:member] [--json]
keel team-bot update <teamBotId> [--name ...] [--mission ...] [--expected-revision <n>] [--json]
keel team-bot archive <teamBotId>
keel team-bot roster <teamBotId> --bot <botId> [--role captain|member]
keel team-bot start <teamBotId> [--text <message>] [--session <uuid>] [--request-id <id>]
```

`keel bot update` is a read-modify-write: omitted flags keep the current document; `--tools` and
`--permissions` replace their whole lists. `keel team-bot roster` reads the team, updates/replaces
the seat and sends the full roster with `expectedRevision`.

### HTTP identity routes (same APIs humans use; permission keys apply)

`GET/POST /v1/bots`, `GET/PATCH/DELETE /v1/bots/{id}`, `POST /v1/bots/{id}/archive`,
`POST /v1/bots/{id}/invoke`, `GET/POST /v1/bots/{id}/keys`, `DELETE /v1/bots/{id}/keys/{keyId}`,
`GET/POST /v1/bots/{id}/shares`, `POST /v1/bots/{id}/shares/revoke`;
`GET/POST /v1/team-bots`, `GET/PATCH /v1/team-bots/{id}`, `POST /v1/team-bots/{id}/archive`,
`POST /v1/team-bots/{id}/roster`, `POST /v1/team-bots/{id}/start`, shares routes;
`GET/POST /v1/accounts`, `PATCH /v1/accounts/{id}`, disable/password-reset/groups/keys;
`GET/POST /v1/roles`, `GET/PATCH/DELETE /v1/roles/{id}`;
`GET/POST /v1/profiles`, `GET/PATCH/DELETE /v1/profiles/{id}`;
`GET/POST /v1/permission-groups`, `GET/PATCH/DELETE /v1/permission-groups/{id}`, member and grant
sub-routes. HTTP PATCH replaces `defaultModel` and the whole Harness; carry over the other half
(the CLI does this for you). `keel bot create` with the HTTP route needs an existing Profile; the
model-facing `owner create_bot` provisions Account/Role/Profile for you.

### Session start and assignment

- `POST /v1/sessions` creates a session (selection may name `botId` or `teamBotId`); or
  `POST /v1/bots/{id}/invoke` / `POST /v1/team-bots/{id}/start` create/open a session and submit.
- A session's owner is a Bot; a Team session's captain answers and may delegate to members. A
  selection with both `botId` and `teamBotId` is a team fact (the team decides the captain).
- `owner list_sessions` lets you see sessions you are allowed to read; `list_bots` shows what Bots
  exist. Use `keel bot start` / `keel team-bot start` from the host to submit a first message.

## Boundaries and forbidden

- **These are the ONLY owner actions.** `delete`/`remove` a Bot or Team → `archive_bot`/
  `archive_team`. Modify an existing Bot → `update_bot`, **never** `create_bot` with an existing
  `botId`. Rename/re-seal a team → `update_team`. Permissions → `update_bot`/`create_bot` with
  `permissions`. Discover keys → `list_permissions`. Find handles → `list_bots`/`list_teams`.
- **Never grant more than you hold.** A Bot cannot grant a permission it does not itself hold; the
  caller's effective grants bound every grant. Super-admin delegation is capped at tenant scope.
- **Never create a deny-all Bot.** Empty permissions with declared tools is refused; carry the
  required keys from `list_permissions`/error hints.
- **Never replace a permission set from memory.** `permissions` replaces the stored set; list the
  existing keys plus your change.
- **Never use a shared Profile for grant replacement**; give a Bot its own profile/account.
- **Never assign CU execution tools to the seeded Owner Bot**; they belong to Captain/member Bots
  (`configure_cu` reports `cuCapable=false` until one is seated).
- **Never use a TeamBot as a permission subject** or expect it to own a session/account.
- **Never start a session as an archived Bot** or on a decision-family model; refuse and explain.
- **Never expose bot keys** (`keel bot key-create` prints once); never hand a key to a different Bot.
- **Never bypass `bot.invoke` / `bot.manage` / `account.permission.grant`**; a missing key is an ask
  for the owner, not a workaround.

## Example commands

Owner Bot changes its own default model and instruction (keep permissions out to preserve them):

```json
{"action":"update_bot","botId":"owner","providerId":"my-gateway","modelId":"deepseek-v4.1-flash"}
```
```json
{"action":"update_bot","botId":"owner","instruction":"You are the tenant owner's standing agent. Load keel-overview when operating Keel."}
```

Discover keys, then create a Bot:

```json
{"action":"list_permissions","held":true}
```
```json
{"action":"create_bot","name":"Research Bot","instruction":"Research carefully.","tools":["read","write"],"permissions":["file.read","file.write"]}
```

Create a team around existing Bots and fix a roster:

```json
{"action":"create_team","name":"Research Team","mission":"Answer research questions.","roster":[{"botId":"research","role":"captain"},{"botId":"writer","role":"member"}]}
```
```json
{"action":"update_team","teamBotId":"research-team","roster":[{"botId":"research","role":"captain"}],"expectedRevision":1}
```

CLI:

```sh
keel team-bot roster research-team --bot writer --role member
keel team-bot start research-team --text "Summarize this week"
keel bot update research --tools read,write,owner --permissions file.read,file.write,bot.manage,account.permission.grant
```

## On failure

- `unknown action`: use the eleven actions; `availableActions` names them. A `next_action` object
  is safe to copy, but when it carries `permissions` include every existing key plus the new ones.
- `conflict` on `create_bot` (existing botId): use `update_bot`. `conflict` on team revision:
  re-read `list_teams`/`GET /v1/team-bots/{id}`, use the current `expectedRevision`.
- `permission_denied`: error names the missing key/relation. Run `list_permissions`; request the
  grant; never retry with a different identity.
- `invalid_arguments` (`incoherent bot harness`): the Bot declares tools whose required keys are not
  in its permissions; the hint names the tool/key pair — adjust tools or permissions.
- `invalid_arguments` (`providerId and modelId must be supplied together`): pass both.
- `shared profile` refusal: give the Bot its own profile/account via `create_bot` or identity API.
- `every roster member is unusable`: none can invoke any declared tool; grant missing permissions
  (hints list per member) or seat a capable Bot, and ensure at least one captain.
- Captain validation error: the captain must be `modelKind:"text"` with an executable `llm` default
  model and default reasoning `off`; fix the captain or choose another seat.
- `not_found`: read `list_bots`/`list_teams` first; do not invent a handle.
- Session start refused (`archived`, `decision_model_not_session_subject`, missing model): re-read
  the Bot; unarchive is not supported — create a new Bot; choose a session-capable family.
- `owner configure_cu` `real_text_model_required`: configure an executable text `llm` default model
  first (`keel-settings`), then rerun.
