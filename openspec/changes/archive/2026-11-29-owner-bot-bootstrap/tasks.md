# Tasks: owner-bot-bootstrap

## 1. Provisioning

- [x] 1.1 Add deterministic Owner Bot ids (account/role/profile) and the seed
      helper in `cmd/keel/owner_bot.go`.
- [x] 1.2 Create the independent `kind=bot` account, `Owner` role, Profile and
      `tenant-admin` membership idempotently; never touch an existing `owner`
      Bot.
- [x] 1.3 Build the Harness from every tenant-scope permission key and every
      currently served tool; store the default model from the active assembly.
- [x] 1.4 Wire local-only startup, auth=required existing-super-admin startup,
      and the successful bootstrap callback; skip with a readable warning when
      no complete default model exists.
- [x] 1.5 Register the product-extra `owner` aggregate tool
      (`create_bot`/`create_team`/`list_bots`/`list_teams`) and its permission
      map; the Owner Bot's tool snapshot includes it.
- [x] 1.6 Enforce delegation limits: `create_bot` requires the account/Role/
      Profile/Bot creation keys, requested grants must be a subset of the
      caller's effective grants at the caller's scope, and `create_team` checks
      `bot.invoke` for every roster seat.
- [x] 1.7 Reconcile only the deterministic seeded Owner Bot (tenant-admin
      membership, live Harness tools, tenant permissions, instruction,
      incomplete/fake model) and its reserved Role; verify the Profile RoleID
      and Account shape, and leave an operator-created, disabled or archived
      `owner` untouched.

## 2. Tests and evidence

- [x] 2.1 `cmd/keel/owner_bot_test.go`: seed creates account/role/profile/group/
      bot, idempotent second pass, no super-admin flag, tenant grants and model
      populated; existing `owner` is untouched; no-model skips.
- [x] 2.2 `go build ./...`, `go test` on affected packages, `openspec validate
      owner-bot-bootstrap --strict`.
- [x] 2.3 `cmd/keel/owner_tool_test.go`: a real Owner Bot session creates a
      worker Bot with a permission subset and a sealed TeamBot; unknown
      permissions are refused before any write; list actions return the visible
      roster.
- [x] 2.4 Unit tests pin the complete-default-model rule and the tool's closed
      action set / permission mapping.
- [x] 2.5 Reconciled seeded harness, partial-role repair, served-builtin default
      tools, normalized model kind, malformed-team shape errors, grant scope
      and escalation-no-write tests.

## 3. Close

- [x] 3.1 Independent review P0/P1=0 (initial PASS; delta PASS through
      c76ac7b7; final P2 fixes covered by tests).
- [x] 3.2 Archive the change; `openspec validate --specs --strict`.
