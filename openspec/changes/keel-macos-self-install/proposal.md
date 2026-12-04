# Proposal: keel-macos-self-install

## Why

On Windows a bare `keel` (double-click or a downloaded binary) registers the
app for the current user before starting. On macOS the same binary only starts
the server: the user must discover and run `keel install`, and a downloaded
binary leaves no `~/Applications/Keel.app` and no `keel` command on PATH.
Owner expects the first launch itself to install both.

## What Changes

- A bare `keel` on macOS, when the build has installable assets and is not
  already running from the installed app, calls the existing `installMacApp`
  with `noOpen=true` before `keel start`.
- Idempotent: an existing `~/Applications/Keel.app` is never replaced
  automatically; `keel install --force` remains the explicit upgrade path.
- The existing CLI shim (`~/.local/bin/keel`) is installed by the same call; if
  that directory is not on PATH the installer already prints the exact line.
- No change to `keel install`, `keel start` flags, Windows behavior or the
  release workflow.

## Impact

- Affected spec: `distribution` (first-run registration).
- Affected code: `cmd/keel/start.go` (`runDefaultCmd`), `cmd/keel/install.go`
  (one path helper) and `cmd/keel/install_test.go`.
- No server, storage, wire or dependency change.
