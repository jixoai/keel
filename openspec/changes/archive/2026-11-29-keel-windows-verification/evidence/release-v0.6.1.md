# v0.6.1 release — facts

> Recorded after the release workflow. Bytes are immutable after publication; do
> not rebuild an already-published asset.

## Tag and commit

| item | value |
|---|---|
| tag | `v0.6.1` (annotated) |
| tag object | `c500771c5e7e40b67e429327f2e13d4368cbf920` |
| commit | `13242551` |
| commit title | `test(windows): harden pg_ctl stdio regression and reset cleanup` |
| main tip at release | `13242551` (CI `46176761082` green: test + image) |
| previous release | `v0.6.0` (unchanged) |

## Release workflow

| item | value |
|---|---|
| Release page | https://github.com/jixoai/keel/releases/tag/v0.6.1 |
| workflow run | `46177863860` |
| state | `success` |
| assets | five platform binaries + web zip + `SHA256SUMS.txt` |

## Windows asset

| item | value |
|---|---|
| asset | `keel-0.6.1-windows-amd64.zip` |
| bytes | 59,279,413 |
| SHA-256 | `fc86074844eeb4201e30b1ae03f81fd19015961e8e74fa0df420e1ff473f20ca` |
| `SHA256SUMS.txt` digest | `a1f23c712835896f5343c5e4575acf0c92cf2ad2715f2ab1dd7e338ac081d313` |

## Verification

- GitHub asset digest matches the local SHA-256 and `SHA256SUMS.txt`
  (`21-assets.txt`).
- Windows 11 normal-path acceptance PASS: embedded extraction under an ASCII
  `KEEL_HOME`, health 5.1s / ready 0.1s, capabilities/web/static 200, session +
  message 201, full stop/restart persistence, board task + restart. UI screenshots
  were not captured for v0.6.1; the preview screenshots remain under
  `evidence/screenshots/`.
- Windows 11 Chinese `KEEL_HOME` **FAIL**: `initdb` exited 1 with
  `invalid byte sequence for encoding "UTF8": 0xd6 0xd0` (`27-chinese-path.txt`,
  `27b-ascii-exe-cn-home.txt`). Root cause: PostgreSQL tools run from a non-ASCII
  runtime path. Fixed in v0.6.2; v0.6.1 remains immutable.
- v0.6.0 tag and assets were not moved or rebuilt.
