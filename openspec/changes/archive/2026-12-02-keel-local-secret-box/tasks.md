# Tasks: keel-local-secret-box

## 1. Local key provisioning

- [x] 1.1 Add `ensureLocalSecretKey()`: explicit env wins; read/validate an
      existing `$KEEL_HOME/secret.key`; otherwise generate 32 random bytes,
      write a 0600 temp file, and publish it with `link` so a concurrent first
      start reads a complete key instead of overwriting it.
- [x] 1.2 Call it from `runStartCmd` and pass the key through `serveOptions`
      (`SecretKey`, `SecretKeyPersistent`) so auth and the tenant secret box
      use it without exporting `KEEL_SECRET_KEY` to child processes.
- [x] 1.3 Fail closed on an unreadable, invalid, symlink or non-regular
      existing key; re-secure a loose 0600 mode; never overwrite silently.

## 2. Tests and acceptance

- [x] 2.1 Unit tests: first start creates 0600 key; second start reuses it;
      explicit `KEEL_SECRET_KEY` wins; invalid file is rejected.
- [x] 2.2 `go test ./cmd/keel`; run the local app with no `KEEL_SECRET_KEY`,
      confirm `settings.secrets.available=true` and a `PUT
      /v1/settings/secrets/TEST_KEY` returns a preview.
- [x] 2.3 Released v0.9.1; the downloaded full binary created `secret.key`
      (0600), reported `settings.secrets.available=true`, accepted a PUT, and
      the native client process had no `KEEL_SECRET_KEY` in its environment.
