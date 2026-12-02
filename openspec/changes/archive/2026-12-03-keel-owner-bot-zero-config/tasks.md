# Tasks: keel-owner-bot-zero-config

## 1. Local zero-config seed

- [x] 1.1 Allow `seedOwnerBotForBoot` to fall back to `fake/fake` only when the
      caller is the built-in local admin (local-only/off) and no complete
      default selection exists.
- [x] 1.2 Pass the local-admin flag from `serve.go`; keep `auth=required`
      deferred.
- [x] 1.3 Keep the existing reconcile path: a later complete default model
      replaces the fake placeholder.

## 2. Tests and acceptance

- [x] 2.1 Unit tests: local zero-config seeds the Owner Bot with fake/fake;
      auth-required without a model still defers; existing owner is not
      overwritten.
- [x] 2.2 `go test ./cmd/keel`; start a fresh local `KEEL_HOME`, confirm the
      Owner Bot appears in `GET /v1/bots` before any provider is configured.
- [x] 2.3 After configuring a real default model and restarting, confirm the
      Owner Bot's default model is reconciled off fake.

## 3. Release

- [x] 3.1 Shipped v0.9.2; a fresh installed app returned the Owner Bot in
      `GET /v1/bots` before any provider was configured.

