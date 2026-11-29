# Proposal: owner-bot-bootstrap

## Why

A fresh Keel deployment currently provisions the first super admin but no Bot.
Creating any further Bot requires a Role, Profile and Bot account, so the first
admin has to assemble that chain by hand before asking an agent to create the
rest of the team. The product design already calls for a first-boot "管家 Bot"
(`design/PRODUCT-DESIGN.md` J1/J4); this change implements that seed as
**Owner Bot**, an independent high-authority Bot account.

The Owner Bot is the first agent an operator can talk to. It owns no super-admin
flag: a super admin is a deployment fact, not something delegated to a Bot. It
receives every tenant-scope permission and every tool the deployment currently
serves, so it can create Bots, create TeamBots, configure permission groups and
start work through the same APIs a human admin uses.

## What Changes

- Provide an idempotent `ensureOwnerBot` provisioning step that creates, when
  absent:
  - one independent `kind=bot` account (`owner-bot`) for the Owner Bot;
  - the built-in `Owner` role and a Profile binding that account;
  - membership in the built-in `tenant-admin` permission group (all
    tenant-scope keys; never the super-admin flag);
  - the Bot `owner` named `Owner Bot`, with every tenant-scope permission in its
    Harness narrowing, every currently served tool, and the deployment's default
    model as its default model.
- Run the step on local-only/off startup, on auth=required startup when a super
  admin already exists, and after a successful first-super-admin bootstrap.
- Skip creation (with an operator-readable warning) when the deployment has no
  complete default model; a later restart after model configuration retries the
  same idempotent step. Never overwrite an existing `owner` Bot or its account.
- Keep the existing authority model: Owner Bot is a normal Bot. Its capabilities
  are its account grants ∩ Harness permissions; TeamBot and Bot creation still
  use the same endpoints and audit trail as a human actor.
- No new HTTP route, no auto-issued plaintext bot key. An operator issues a key
  through the existing Bot page/CLI when an external agent needs one.

## Impact

- Code: `cmd/keel/owner_bot.go`, `cmd/keel/auth.go`, `cmd/keel/serve.go`.
- Tests: `cmd/keel/owner_bot_test.go` (real PostgreSQL; skipped without
  `KEEL_TEST_DSN`).
- Specs: `identity-access` gains the first-boot Owner Bot requirement.
- No storage migration: the seed uses existing accounts/roles/profiles/bots/
  permission-group tables.
