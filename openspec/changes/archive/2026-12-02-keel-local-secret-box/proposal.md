# Proposal: keel-local-secret-box

## Why

`keel start` is the zero-config desktop path. When `KEEL_SECRET_KEY` is unset
it generates an ephemeral auth key, so login works, but tenant secret storage
stays disabled because `serve.go` still reads the environment. The credential
field therefore shows “密钥存储未启用” and refuses “服务密钥”, forcing every
local user to use an environment reference or configure a key by hand.

A local desktop must work out of the box without weakening the rule that
credentials are never stored in plaintext.

## What Changes

- On `keel start` (local-only desktop), if `KEEL_SECRET_KEY` is unset, generate
  a 32-byte key once and persist it at `$KEEL_HOME/secret.key` with mode 0600.
- Export the persisted key through `KEEL_SECRET_KEY` before `runServe`, so auth
  cookies, CSRF tokens and the tenant secret box use the same durable key.
- **Correction (implementation):** do not export it process-wide. Pass it via
  `serveOptions`; browser helpers, PostgreSQL, MCP servers, hooks and update
  helpers must not inherit the deployment secret.
- An explicit `KEEL_SECRET_KEY` always wins and is never overwritten.
- An existing but invalid `secret.key` fails closed with an actionable error;
  it is never silently replaced (that would orphan stored secrets).
- `keel serve` production behaviour is unchanged: a deployment that needs the
  secret box must configure the key explicitly.

## Impact

- `cmd/keel/start.go`, new `cmd/keel/local_secret.go`, unit tests.
- `openspec/changes/keel-local-secret-box/specs/local-secrets/spec.md`.
- No UI change: the existing credential field becomes usable because the
  server reports the secret store as available.
