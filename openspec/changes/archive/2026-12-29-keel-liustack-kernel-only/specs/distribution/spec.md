# distribution delta (keel-liustack-kernel-only)

## MODIFIED Requirements

### Requirement: 单体二进制分发

每个平台 SHALL 提供一个单体 `keel` 二进制，内嵌 web 客户端、平台原生客户端（如支持）、
图标/README 和 SQLite 存储引擎；它 MUST NOT 内嵌 PostgreSQL 18 运行树，MUST NOT 要求用户
另行安装数据库、设置 `KEEL_DSN` 或运行 Docker 才能启动。`keel start` MUST 用本地 SQLite
mount 自动初始化数据目录（仅回环）、以 `auth=local-only` 启动 `keel serve` 并打开浏览器；
`--no-open` MUST 只跳过浏览器。需要 PostgreSQL 的部署 MUST 通过 `[[storage.mounts]]` 配置
外部 `postgres` mount，且只能绑给 board/superagent/plugins 等非 core 命名空间。

`keel install` MUST 把单体二进制注册为平台应用：macOS 生成 `.app`（含 `keel` scheme 与
ad-hoc 签名，不公证）、Linux 生成 `.desktop`/`x-scheme-handler=keel`、Windows 生成开始菜单
快捷方式与 HKCU `keel` scheme。`keel uninstall` MUST 可移除注册；用户数据默认保留，
只有 `--purge` 才删除。

内嵌资产缺失（开发构建）时 MUST 回退到 `web/dist` 和本地 SQLite mount，并给出可读提示；
Docker 变体是自包含的 SQLite `cmd/runtime`（`/data/runtime.db` 卷），MUST NOT 依赖外部
PostgreSQL 服务，也不是 `keel` 的 mount 图。

#### Scenario: 下载后一键启动
- **WHEN** 用户下载平台单体二进制并运行 `./keel start`
- **THEN** 自动解压 web 运行时、初始化本地 SQLite mount、启动服务并打开浏览器；无需任何环境变量

#### Scenario: 生成 macOS 应用
- **WHEN** 用户运行 `./keel install`
- **THEN** `~/Applications/Keel.app` 生成并注册 `keel` scheme，可双击启动；不触发公证
