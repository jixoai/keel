# Tasks: keel-macos-self-install

## 1. First-run registration

- [ ] 1.1 Add `needsMacInstall(exe, app)` and call `installMacApp("", true,
      false, ...)` from `runDefaultCmd` on darwin when the build has
      installable assets and the executable is not the installed app's
      `Contents/MacOS/keel`. Skip when the app already exists.
- [x] 1.2 Keep the CLI shim install and PATH hint inside `installMacApp`; do
      not duplicate them in `runDefaultCmd`.

## 2. Verification

- [x] 2.1 Unit-test `needsMacInstall` for the downloaded path, the installed
      path and case-insensitive comparison.
- [x] 2.2 `go test ./cmd/keel`, `go vet ./cmd/keel`, `openspec validate
      keel-macos-self-install --strict`; independent review P0/P1 = 0.
- [ ] 2.3 On this Mac, run the built binary bare and confirm
      `~/Applications/Keel.app` plus `~/.local/bin/keel` exist and `keel
      version` resolves to the installed app.
