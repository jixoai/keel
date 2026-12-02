# Tasks: keel-native-windows

## 1. Windows payload and resolution

- [x] 1.1 Build the NSH Windows app directory with
      `nsh package --target windows` and record its exact layout (runner name,
      bundle directory, sibling files, ZIP root) for the embed contract.
- [x] 1.2 Add `cmd/keel/assets/client.zip` as the Windows embedded asset and
      keep `client.tar.gz` for macOS; both are generated and not committed.
- [x] 1.3 Make `nativeClientSignature`, `nativeClientExecutable`,
      `nativeClientAppPresent` and `ensureNativeClient` OS-aware: gzip/tar on
      macOS, ZIP on Windows, runner `Keel.exe`, same `.client-ready` marker
      keyed to the archive SHA-256.

## 2. Safe extraction

- [x] 2.1 Add ZIP extraction that refuses absolute paths, `..` traversal,
      drive/UNC prefixes and symlink entries.
- [x] 2.2 Stage the payload in `<root>.client.tmp-<pid>` and install with the
      existing `replaceDir`; remove staging on every failure.
- [x] 2.3 Verify a missing asset and a placeholder asset are no-ops, so source
      checkouts and Linux builds stay buildable with no native payload.

## 3. Launch and install

- [x] 3.1 `nativeClientLaunchFor`/`desktopLaunchFor` return a Windows launch
      when `<runtime>/client/Keel.exe` exists; set
      `KEEL_AGENT_URL=http://127.0.0.1:<port>` and `--api-base`.
- [x] 3.2 Keep the browser fallback only when no native client exists; no
      browser when the client is present.
- [x] 3.3 Keep the Windows installer's single `keel.exe` layout; the first
      start extracts the client under `$KEEL_HOME` (no LOCALAPPDATA copy).
- [x] 3.4 Launch the runner with its own directory as the working directory so
      the sibling bundle and DLLs resolve.

## 4. Release pipeline

- [x] 4.1 Add the Windows packaging step to the single `native-macos` job
      (one runner slot) that installs NSH 0.8.0, Rust 1.100.1 and
      `cargo-xwin`, packages `client-windows-amd64.zip`, and uploads it.
- [x] 4.2 Release job depends on `native-macos`, downloads the artifact, and
      copies it to `cmd/keel/assets/client.zip` for `GOOS=windows`; macOS keeps
      `client.tar.gz`.
- [x] 4.3 Restore both client assets after the build loop; keep the
      `web-client` job parallel while the macOS/Windows native builds stay in
      one queue slot.

## 5. Tests and acceptance

- [x] 5.1 Unit tests: ZIP extraction succeeds; traversal, absolute, drive and
      symlink entries are refused; staging is cleaned; matching marker reuses
      the tree; stale marker re-extracts; Windows launch args/env are exact.
- [x] 5.2 `go test ./cmd/keel`, `go vet ./cmd/keel`, and
      `GOOS=windows GOARCH=amd64 go build ./cmd/keel`.
- [x] 5.3 Confirm macOS tests still pass and the darwin path still resolves
      `Keel.app/Contents/MacOS/Keel` with the gzip tar asset.
- [ ] 5.4 Owner acceptance on a real Windows machine: install, first start
      extracts the client, the NSH window opens, requests reach the local API,
      and no browser opens. Not performed on the packaging host.
