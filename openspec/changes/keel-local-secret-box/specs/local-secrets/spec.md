# local-secrets Specification

## Purpose

Defines how the zero-config local desktop obtains a durable deployment secret
without ever storing tenant credentials in plaintext.

## ADDED Requirements

### Requirement: The local desktop provisions its own secret key

`keel start` MUST generate a 32-byte key on first run when
`KEEL_SECRET_KEY` is unset, persist it at `$KEEL_HOME/secret.key` with mode
0600, and use it for auth cookies, CSRF tokens and the tenant secret box. It
MUST reuse the same key on later starts.

#### Scenario: first launch

- **WHEN** `keel start` runs with no `KEEL_SECRET_KEY` and no `secret.key`
- **THEN** `$KEEL_HOME/secret.key` contains a valid 32-byte base64 key
- **AND** the file mode is 0600
- **AND** `settings.secrets.available` is true

#### Scenario: restart

- **WHEN** `keel start` runs again with the same `KEEL_HOME`
- **THEN** it reuses the existing key
- **AND** previously encrypted tenant secrets remain readable

### Requirement: Explicit configuration wins and invalid state fails closed

An explicit `KEEL_SECRET_KEY` MUST take precedence and MUST NOT be overwritten.
An existing file that is unreadable or not a valid 32-byte key MUST abort the
start with an actionable error; the file MUST NOT be replaced automatically.

#### Scenario: explicit key

- **WHEN** `KEEL_SECRET_KEY` is set
- **THEN** no file is created or modified

#### Scenario: damaged key file

- **WHEN** `$KEEL_HOME/secret.key` exists but is invalid
- **THEN** `keel start` exits non-zero and names the file
- **AND** does not generate a replacement

### Requirement: Production `keel serve` stays explicit

`keel serve` MUST keep requiring `KEEL_SECRET_KEY` for the tenant secret box;
auto-provisioning applies only to the local `keel start` desktop path.
