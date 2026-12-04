# Proposal: keel-admin-project-storage

## Why

`keel admin reset --username <name>` opens storage through `KEEL_DSN` only and
forces `store.BackendPostgres`. A project whose `keel.toml` selects
`storage.backend = "sqlite"` therefore has no CLI recovery path: when the only
super admin forgets the password, an operator has to edit
`data/tenants/<uuid>.db` by hand. That bypasses the temporary-password,
session-revocation and audit semantics the reset command exists to provide
(issue #22).

## What Changes

- `keel admin bootstrap|reset|tenant|quota` accept `--project <dir>` and the
  optional `--config <path>`, and load the effective project document with the
  same layered loader `keel serve` uses (`global < keel.toml <
  keel.local.toml`).
- The command opens the storage backend declared by `[storage]`: SQLite opens
  the project's control database and tenant directory; PostgreSQL opens the
  DSN resolved from `dsn_env`. A `--project` without `[storage]` fails instead
  of silently falling back to `KEEL_DSN` or the local development cluster.
- When `--project` is present, `[server] tenant` becomes the default tenant for
  commands that used to default to `KEEL_SERVE_TENANT`; an explicit `--tenant`
  still wins.
- `keel admin tenant list` gains a SQLite implementation through the existing
  semantic store surface (control-database query inside the adapter, not SQL in
  `cmd/keel`).
- Reset semantics are unchanged and shared by both backends: temporary
  password, every `auth_sessions` row of the account revoked, `password.reset`
  audit event, forced change at next login.
- The legacy `KEEL_DSN` path is unchanged and stays PostgreSQL-only; nothing
  else changes the default driver, `go.mod`, build tags or #30 spike artifacts.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `ops-runtime`: operator commands select storage from the project document.
- `identity-access`: local password recovery works on every configured storage
  backend with identical revocation and forced-change semantics.

## Impact

- Affected code: `cmd/keel/admin.go`, `cmd/keel/main.go` (admin usage),
  `internal/store/tenant_rows.go`, `internal/store/sqlite_subset.go`,
  `internal/store/sqlite_backend.go`.
- Tests: `cmd/keel/admin_auth_test.go`, a new `cmd/keel/admin_sqlite_test.go`
  (`-tags sqlite`), and the SQLite store surface tests.
- No dependency, schema, wire or default-backend change.
