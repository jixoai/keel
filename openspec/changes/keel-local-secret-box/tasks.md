# Tasks: keel-local-secret-box

## 1. Local key provisioning

- [x] 1.1 Add `ensureLocalSecretKey()`: explicit env wins; read/validate an
      existing `$KEEL_HOME/secret.key`; otherwise generate 32 random bytes and
      write base64 with mode 0600 through `O_EXCL` (a concurrent first start
      reads the winner instead of overwriting it).
- [x] 1.2 Call it from `runStartCmd` before `runServe`, so the auth layer and
      the tenant secret box both see the persisted key.
- [x] 1.3 Fail closed on an unreadable or invalid existing key; never
      overwrite it silently.

## 2. Tests and acceptance

- [x] 2.1 Unit tests: first start creates 0600 key; second start reuses it;
      explicit `KEEL_SECRET_KEY` wins; invalid file is rejected.
- [x] 2.2 `go test ./cmd/keel`; run the local app with no `KEEL_SECRET_KEY`,
      confirm `settings.secrets.available=true` and a `PUT
      /v1/settings/secrets/TEST_KEY` returns a preview.
- [ ] 2.3 Release patch version with the fix; verify the published macOS
      binary reports the key store available on a fresh `KEEL_HOME`.
