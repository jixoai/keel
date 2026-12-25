# v0.6.2 release — facts

> Recorded after the release workflow. Bytes are immutable after publication; do
> not rebuild an already-published asset.

## Tag and commit

| item | value |
|---|---|
| tag | `v0.6.2` (annotated) |
| tag object | `172649ab94109c21a047cbce2caa3beb32616613` (created through the GitHub API; git-over-HTTPS was reset on this network) |
| commit | `009b38f8` |
| commit title | `fix(windows): use an ASCII runtime cache for a non-ASCII KEEL_HOME` |
| main CI at release | `46180864895` (success: gofmt/vet/test -race/build/size gate/image) |
| previous release | `v0.6.1` (unchanged) |

## Release workflow

| item | value |
|---|---|
| Release page | https://github.com/jixoai/keel/releases/tag/v0.6.2 |
| workflow run | `46182224175` |
| state | `success` |
| assets | five platform binaries + web zip + `SHA256SUMS.txt` |

## Windows asset

| item | value |
|---|---|
| asset | `keel-0.6.2-windows-amd64.zip` |
| bytes | 59,279,594 |
| SHA-256 | `67ef92a6a9d2042355613675669d2cecd775a336040d4b0484aad8ae828a6ceb` |
| `SHA256SUMS.txt` digest | `fe8e49d0a71045a256ca77db706292bb9574f01c12f068df80ae316ef2972679` |

## Verification

- GitHub asset digest, local SHA-256 and `SHA256SUMS.txt` agree; `sha256sum -c` says OK
  (`21-assets.txt`).
- Chinese exe path + Chinese `KEEL_HOME`, fresh runtime cache: runtime extracted to
  `C:/Users/gaube/AppData/Local/Keel/runtime/0.6.2`, data initialized under the Chinese
  home, health 5.1s / ready 0.1s (`20-cn-start.txt`, `23-cn-runtime-layout.txt`).
- Session/message 201/201; full stop/restart kept the session and one user message
  (`23-session-message.txt`, `24-restart-persistence.txt`).
- Board task created; full stop/restart kept the task text and id
  (`25-board-create.txt`, `26-board-persistence.txt`).
- Normal ASCII home and default no-env home (installed target) both reached ready; embedded
  runtime path is unchanged for ASCII homes (`20b-normal-start.txt`,
  `20d-default-home-start.txt`).
- `keel db stop/start` on the released asset: start returned in 0.5s and PG listened on 13741
  (`20c-db-start.txt`).
- `keel update --check`: `keel 0.6.2 is up to date (latest 0.6.2)` (`27-update-check.txt`).
- `keel install --no-open --force`: installed target reports 0.6.2, scheme and Start Menu
  shortcut exist (`28-install.txt`); installed target + Chinese `KEEL_HOME` reached ready
  (`29-installed-cn-start.txt`).
- System integration: unsigned; no Mark-of-the-Web in the gh-downloaded copy; no keel firewall
  rule (loopback only); console `CloseMainWindow` did not terminate the process and was
  force-stopped (`29-system-integration.txt`).
- v0.6.0 and v0.6.1 tags and assets were not moved or rebuilt.
