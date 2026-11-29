# plugin-authoring

## ADDED Requirements

### Requirement: 清单标准字段

`plugin.yaml` MUST 继续严格解析（未知字段、重复键、第二个文档拒绝）。新增的可选字段
`name`（一行展示名，≤80 字符）与 `availability`（`available|deferred`，缺省
available）及 `availability_note`（deferred 时必填、否则禁止）MUST 由
`Manifest.Validate` 校验。`availability`/`availability_note` MUST 只允许官方包
（官方门）；第三方清单携带它们 MUST 被拒绝。`name`/`description`/`availability_note`
MUST 是单行。`ui.title` 的 128 字符预算与 `name` 的 80 字符上限 MUST 分开保留。
官方包门（`RequireName` + `RequireExtensibility`）MUST 要求 `name`、
`EXTENSIBILITY.md` 与 `extensibility.json`；第三方安装路径 MUST NOT 要求这些字段。
使用 `name`/`availability` 的官方包 MUST 与理解这些字段的宿主同批发布（lockstep），
文档 MUST 说明不能把这类包回移到更旧宿主。

#### Scenario: 官方包缺展示名
- **WHEN** 一个官方包没有 `name` 而运行 `keel plugin validate --official`
- **THEN** 返回 `name` 字段级错误，包不被采纳

#### Scenario: 第三方包可省略展示名与扩展面文档
- **WHEN** 一个第三方包只有合法 id/version/kind/description
- **THEN** `keel plugin validate` 通过，安装路径也不要求 `name`/扩展面文档

#### Scenario: deferred 必须说明原因
- **WHEN** 清单声明 `availability: deferred` 但没有 `availability_note`
- **THEN** 返回 `availability_note` 字段级错误

### Requirement: 工具、action 与命令命名

`provides.tools` MUST 接受裸本地名或 `<id>.<name>` 声明；宿主发布名 MUST 是
`<id>.<local>` 归一后的 `^[A-Za-z0-9_-]{1,64}$`，已合规名 MUST 逐字不变。两个声明
归一后同名 MUST 在安装期拒绝。`provides.backends` MUST 只能映射既有聚合工具的既有
action，MUST NOT 新增 action 名。`provides.commands[].name` MUST 发布为
`<plugin-id>:<name>`，其 `tool` MUST 属于同一清单的 `provides.tools`。
`provides.cli[].path` MUST 每段匹配 `^[a-z][a-z0-9-]{0,63}$`。

#### Scenario: sidecar 工具发布名
- **WHEN** sidecar 插件 `demo.sidecar` 在清单与 `tools/list` 中都提供本地工具 `greet`
- **THEN** 模型可见名是 `demo_sidecar_greet`，以该名调用解析回本地 `greet`

#### Scenario: 发明 action 被拒
- **WHEN** `provides.backends` 指向不存在的 action
- **THEN** 安装期以字段级错误拒绝，并说明既有 action 闭集

#### Scenario: 命令绑定外部工具被拒
- **WHEN** `provides.commands[].tool` 不在同一清单的 `provides.tools`
- **THEN** 返回 `provides.commands[i].tool` 字段级错误

### Requirement: 权限是最小能力预算

插件 MUST 在 `permissions` 中声明实际使用的 `fs`/`net`/`secrets`/`tools`；
`permissions.tools` MUST 在派发点强制（声明名与归一发布名都接受），未声明且非自身
工具 MUST 以类型化错误拒绝并写审计。sidecar 的 `entry.env` MUST 只携带变量名，
值 MUST 由宿主白名单提供。安装、启用、升级 MUST 经 durable 审批；拒绝或超时 MUST
不产生半装状态。文档 MUST 说明 `fs` 当前只声明不中介、`net`/`secrets` 只在宿主中介
路径强制、sidecar 不是沙箱。

#### Scenario: 越权工具被拒
- **WHEN** 插件调用未在 `permissions.tools` 声明、也不是自身提供的工具
- **THEN** 调用以 `permission denied` 失败，并在 `GET /v1/plugins/audit` 留下拒绝记录

#### Scenario: 未审批不生效
- **WHEN** 安装请求返回 202 审批问题但从未被 allow
- **THEN** 包不进入受管目录、插件不被启用，重复同一请求保持幂等

### Requirement: 兼容与版本规则

插件 `version` MUST 是严格 semver；`engines.keel` MUST 是合法区间。安装与启用
MUST 都执行版本门，不匹配 MUST 拒绝并列出区间与运行版本。同一 id MUST 同一时刻只有
一个启用版本；升级失败 MUST 回滚到上一版本。alpha 阶段 MUST NOT 为旧字段/旧方言增加
迁移垫片。目录生成 MUST 用当前宿主版本重新执行同一版本门。

#### Scenario: 版本门同时拦安装与启用
- **WHEN** 包的 `engines.keel` 不包含当前宿主版本
- **THEN** 安装（若直接走 manager）与启用都拒绝，错误文本包含不匹配区间

#### Scenario: 目录不收录不兼容包
- **WHEN** 用不满足某包 `engines.keel` 的版本运行 `keel plugin catalog --check`
- **THEN** 校验失败，不生成/接受该条目

### Requirement: 可执行校验命令

仓库 MUST 提供 `keel plugin validate <dir>...`，使用与安装相同的解析器、字段规则、
树校验和 `engines.keel` 门；`--official` MUST 追加展示名与扩展面文档门；
`--json` MUST 输出机器可读结果；任一包失败 MUST 以非零退出。命令 MUST NOT 安装、
启用或联网。

#### Scenario: 非法清单给出字段路径
- **WHEN** 校验一个 `id` 非法、`version` 非 semver 的包
- **THEN** 输出 `id`、`version` 等字段级错误，退出码为 1

#### Scenario: 机器可读结果
- **WHEN** 使用 `keel plugin validate --json`
- **THEN** 输出包含每个包的 path/id/version/hash/ok/fields/error 的 JSON

### Requirement: 打包与完整性

插件包 MUST 是一个目录；安装 MUST 复制为受管目录并记录包树 SHA-256，MUST NOT
保留指向源目录的路径。官方目录条目 MUST 记录该包树 hash 并把 source URL 固定到
release tag/commit；社区条目 MUST 记录 `artifact {url,name,size}` 与发布者自报的
发布产物 SHA-256。文档 MUST 明确 Keel 不下载/独立验证社区产物、当前没有作者密钥
签名基础设施，不得把 checksum 冒充签名。官方包 MUST 在改包后运行
`keel plugin catalog --write` 并让 `--check` 通过。

#### Scenario: 包树 hash 是安装与目录的共同身份
- **WHEN** 安装一个包并在目录中查看条目
- **THEN** 安装审批绑定的 hash 与目录 `integrity.digest` 相同（同一包树）

#### Scenario: 社区校验和不是签名
- **WHEN** 一个社区条目只提供发布产物 SHA-256
- **THEN** 目录/文档只称其为校验和，不声称 Keel 已验证作者签名

### Requirement: 测试期望

官方包与作者工具 MUST 提供可重复、无网络、无真实登录的测试：清单字段用例、包树
entry 存在性、工具声明与 `tools/list` 一致性、sidecar 真实 stdio 握手（至少由
`plugins/tools/verifypkg` 覆盖）、权限拒绝/允许路径，以及目录生成/校验与文档链接。
CI MUST 在 `go build` 后运行 `keel plugin catalog --check`。

#### Scenario: 无网络的包校验
- **WHEN** 在无网络环境运行 `keel plugin validate` 与官方包测试
- **THEN** 全部通过，不发起真实上游请求

#### Scenario: 文档链接可执行
- **WHEN** 文档引用 `keel plugin validate`/`keel plugin catalog --check`
- **THEN** 测试验证对应文件存在且命令字面量仍在文档中，避免指南与 CLI 漂移
