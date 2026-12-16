# Spec delta: ci（keel-native-windows, residual #245）

## MODIFIED Requirements

### Requirement: NSH is pinned to one exact version everywhere

Every install site MUST declare one exact release version, and all sites MUST agree on it.
The workflows MUST NOT use `stable` or `nightly`. `nightly` MUST stay excluded because it
is a rolling target: the web client compiles the `nsh-extra` Rust/wasm module, so a nightly
drift changes shipped bytes, and an earlier nightly dropped the `Speech` export and broke
the web build.

#### Scenario: one pin across jobs

- **WHEN** the `with: version:` of every setup action step is read
- **THEN** every value is the same exact release (`v0.9.0` today), and that value matches
  the version `web/README.md` pins and the `0.9.x` gate in `scripts/package-web.sh`,
  `scripts/package-native.sh` and `scripts/native-client-package`

#### Scenario: no channel selector

- **WHEN** any install site is searched for a version input
- **THEN** no site passes `stable`, `nightly`, or a partial version such as `0.9`

#### Scenario: a drifted toolchain is refused

- **WHEN** a runner resolves an NSH outside the major/minor the packaging path accepts
  and proceeds to packaging
- **THEN** `scripts/package-web.sh`, `scripts/package-native.sh` or
  `scripts/native-client-package package` exits with its version error instead of
  producing a partial artifact
