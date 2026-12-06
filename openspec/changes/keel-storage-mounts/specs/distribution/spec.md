# Spec delta: distribution（keel-storage-mounts）

## MODIFIED Requirements

### Requirement: 单体二进制分发

每个平台 SHALL 提供一个单体 `keel` 二进制，内嵌 web 客户端、平台原生客户端（如支持）、
图标/README 和 SQLite 存储引擎；它 MUST NOT 内嵌 PostgreSQL 18 运行树，MUST NOT 要求用户
另行安装数据库、设置 `KEEL_DSN` 或运行 Docker 才能启动。`keel start` MUST 用本地 SQLite
mount 自动初始化数据目录（仅回环）、以 `auth=local-only` 启动 `keel serve` 并打开浏览器；
`--no-open` MUST 只跳过浏览器。需要 PostgreSQL 的部署 MUST 通过 `[[storage.mounts]]` 配置
外部 `postgres` mount。

`keel install` MUST 把单体二进制注册为平台应用：macOS 生成 `.app`（含 `keel` scheme 与
ad-hoc 签名，不公证）、Linux 生成 `.desktop`/`x-scheme-handler=keel`、Windows 生成开始菜单
快捷方式与 HKCU `keel` scheme。`keel uninstall` MUST 可移除注册；用户数据默认保留，
只有 `--purge` 才删除。

内嵌资产缺失（开发构建）时 MUST 回退到 `web/dist` 和本地 SQLite mount，并给出可读提示；
Docker 变体 MAY 使用外部 PG 容器，但那是 `cmd/runtime` 的 PostgreSQL-only 边界，不是
`keel` 的 mount 图。

#### Scenario: 下载后一键启动
- **WHEN** 用户下载平台单体二进制并运行 `./keel start`
- **THEN** 自动解压 web 运行时、初始化本地 SQLite mount、启动服务并打开浏览器；无需任何环境变量

#### Scenario: 生成 macOS 应用
- **WHEN** 用户运行 `./keel install`
- **THEN** `~/Applications/Keel.app` 生成并注册 `keel` scheme，可双击启动；不触发公证

### Requirement: Windows non-ASCII KEEL_HOME uses an ASCII runtime cache

On Windows, when `$KEEL_HOME/runtime/<version>` contains non-ASCII characters, the embedded
web/native runtime MUST be extracted to an ASCII cache path (for example
`%LOCALAPPDATA%\Keel\runtime\<version>`). The SQLite database and tenant files MAY remain
under `KEEL_HOME`; the mount path MUST be passed as a UTF-8 path and MUST NOT be converted
through an ANSI code page. `keel start` MUST work with a `KEEL_HOME` containing spaces and
Chinese characters.

#### Scenario: Chinese home first start
- **WHEN** a Windows `keel.exe` starts with a `KEEL_HOME` containing Chinese characters and no
  local SQLite mount
- **THEN** the runtime is extracted to an ASCII cache, the SQLite control file and tenant
  directory are created under the Chinese `KEEL_HOME`, and `/v1/ready` returns 200

#### Scenario: ASCII home unchanged
- **WHEN** `KEEL_HOME` is ASCII
- **THEN** the runtime remains under `$KEEL_HOME/runtime/<version>`

#### Scenario: data survives restart
- **WHEN** the process is stopped and started again
- **THEN** the SQLite control file and tenant files still live under the configured mount
  path, sessions are readable, and the runtime cache is reused without re-extraction

### Requirement: Windows release runtime verification

A published Windows amd64 release SHALL NOT be described as Windows-verified until the
published asset has been launched on a real Windows machine. CI build success alone MUST
NOT count as runtime verification. A release whose first start leaves `/v1/ready` non-200
MUST be reported as not verified. A published asset MUST NOT be rebuilt or replaced to make
acceptance pass.

#### Scenario: clean Windows launch
- **WHEN** the published Windows zip is extracted on a Windows machine with no Keel data
- **AND** its SHA-256 matches the release `SHA256SUMS.txt`
- **AND** `keel version` reports the release version
- **THEN** launching `keel.exe` with no arguments, without `KEEL_DSN`, Docker, or a manual
  database install, extracts the web runtime, creates the local SQLite mount, starts the web
  client, and answers `/v1/ready` with 200

#### Scenario: first start never reaches ready
- **WHEN** no-argument start creates the SQLite mount but `/v1/ready` never returns 200
- **THEN** the release is reported as not Windows-verified and the failure is recorded

#### Scenario: restart persistence
- **WHEN** a session is created, the process is stopped and started again with no
  external database or environment variable
- **THEN** the session is still readable and remains in the same `KEEL_HOME`

#### Scenario: non-ASCII path
- **WHEN** the zip is extracted under a directory containing spaces and Chinese characters
- **THEN** runtime extraction, SQLite mount creation, and startup succeed

## REMOVED Requirements

### Requirement: Local PostgreSQL start does not wait on daemon stdio

**Reason**: The product no longer starts a local PostgreSQL daemon; `keel start` creates a local SQLite mount and has no postmaster stdio handshake.

**Migration**: Delete the `keel db` start path, `pg_ctl` wait logic and its Windows tests. Use the SQLite mount for local startup; an external PostgreSQL mount is a separate deployment choice.
