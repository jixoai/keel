# Tasks: keel-admin-project-storage

## 1. Project-aware admin storage

- [x] 1.1 Add `--project <dir>` and `--config <path>` to every local admin
      subcommand (`bootstrap`, `reset`, `tenant create|list|show`,
      `quota set|show`); load the effective document with
      `deploymentconfig.LoadProject` and the same global/env callbacks as
      `keel serve`.
- [x] 1.2 Open the store from `[storage]`: SQLite control path + tenant
      directory, or the PostgreSQL DSN resolved from `dsn_env`. A project
      without `[storage]` must fail with a clear error and never fall back to
      `KEEL_DSN` or the local development cluster.
- [x] 1.3 Use `[server] tenant` as the default tenant for bootstrap/reset when
      `--project` is set; an explicit `--tenant` or `KEEL_SERVE_TENANT` still
      wins. Update `keel admin` usage text.
- [x] 1.4 Keep the legacy `KEEL_DSN` path byte-for-byte behaviourally
      unchanged, including its PostgreSQL-only requirement.

## 2. Store surface

- [x] 2.1 Add `listTenants` to the SQLite backend and dispatch
      `Store.ListTenants` to it; the control-database SQL lives in
      `internal/store`, not in `cmd/keel`.
- [x] 2.2 Confirm the existing SQLite `resetAccountPassword` atomic path is
      the one used (temporary hash + all `auth_sessions` revoked +
      `password.reset` audit event) and leave it unchanged.

## 3. Tests

- [x] 3.1 SQLite CLI test (`-tags sqlite`): a `keel.toml` project with
      `storage.backend = "sqlite"`; bootstrap mints a token, reset with
      `--project` succeeds, the old password fails, the temporary password
      verifies, every old `auth_sessions` row is revoked and the account must
      change its password; `tenant list --project` reports the tenant.
- [x] 3.2 PostgreSQL CLI test: the same reset through `--project` against
      `KEEL_TEST_DSN` (skipped when unset), proving the project path does not
      regress PostgreSQL.
- [x] 3.3 Update existing SQLite tests that pinned `adminStore` /
      `ListTenants` as PostgreSQL-only.

## 4. Verification

- [x] 4.1 `go test ./cmd/keel ./internal/store/...` with the SQLite tag per
      repository convention, plus the PostgreSQL-backed run when
      `KEEL_TEST_DSN` is available.
- [x] 4.2 `go vet ./cmd/keel ./internal/store/...`.
- [x] 4.3 `openspec validate keel-admin-project-storage --strict`.
