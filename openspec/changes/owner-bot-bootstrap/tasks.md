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

## 2. Tests and evidence

- [x] 2.1 `cmd/keel/owner_bot_test.go`: seed creates account/role/profile/group/
      bot, idempotent second pass, no super-admin flag, tenant grants and model
      populated; existing `owner` is untouched; no-model skips.
- [x] 2.2 `go build ./...`, `go test` on affected packages, `openspec validate
      owner-bot-bootstrap --strict`.

## 3. Close

- [ ] 3.1 Independent review P0/P1=0.
- [ ] 3.2 Archive the change; `openspec validate --specs --strict`.
