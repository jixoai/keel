# distribution

## ADDED Requirements

### Requirement: Windows non-ASCII KEEL_HOME uses an ASCII runtime cache

On Windows, when `$KEEL_HOME/runtime/<version>` contains non-ASCII characters, the embedded
runtime MUST be extracted to an ASCII cache path (for example
`%LOCALAPPDATA%\Keel\runtime\<version>`). The local database and tenant MAY remain under
`KEEL_HOME`. `keel start` and `keel db` MUST work with a `KEEL_HOME` containing spaces and
Chinese characters.

#### Scenario: Chinese home first start
- **WHEN** a self-contained Windows `keel.exe` starts with a `KEEL_HOME` containing Chinese
  characters and no local database
- **THEN** the runtime is extracted to an ASCII cache, PostgreSQL is initialized under the
  Chinese `KEEL_HOME`, and `/v1/ready` returns 200

#### Scenario: ASCII home unchanged
- **WHEN** `KEEL_HOME` is ASCII
- **THEN** the runtime remains under `$KEEL_HOME/runtime/<version>`

#### Scenario: data survives restart
- **WHEN** the process and PostgreSQL are stopped and started again
- **THEN** the database still lives under `$KEEL_HOME/dev-pg`, sessions are readable, and the
  runtime cache is reused without re-extraction
