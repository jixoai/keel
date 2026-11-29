# 插件作者标准（Plugin authoring standard）

> 状态：**implemented**（change `keel-plugin-ecosystem`）。本文件是插件包的唯一作者指南；
> 字段级真源是 `internal/pluginpkg`，扩展面契约见 [`PLUGIN-EXTENSIBILITY.md`](PLUGIN-EXTENSIBILITY.md)，
> 官方/社区列表口径见 [`PLUGIN-CATALOG.md`](PLUGIN-CATALOG.md) 与
> [`COMMUNITY-PLUGINS.md`](COMMUNITY-PLUGINS.md)。

## 1. 最短路径

```bash
# 1. 写一个包目录：<your-plugin>/plugin.yaml + 代码/资源
keel plugin validate ./your-plugin
# 2. 需要进官方列表时，再过官方门（name + EXTENSIBILITY.md + extensibility.json）
keel plugin validate --official ./your-plugin
# 3. 改官方包后更新并校验生成目录（CI 门）
keel plugin catalog --check
keel plugin catalog --write
```

`keel plugin validate` 使用**安装路径同一个**解析器、字段校验器和 `engines.keel` 门；
它不会安装、启用或联网。安装/启用/升级仍走 `POST /v1/plugins/*` 与 durable 审批。

## 2. 包布局

一个插件就是一个目录：

```
<plugins-root>/<id>/
├─ plugin.yaml             必填；清单
├─ README.md               强烈建议：装了什么、工具参数、权限、已知边界
├─ EXTENSIBILITY.md        官方插件必填；人读扩展面
├─ extensibility.json      官方插件必填；机读扩展面，必须与 plugin.yaml 一致
├─ ui/                     webview 资源（iframe 贡献时必须有入口 HTML）
├─ backend/                可选 sidecar 后端（webview 可带）
└─ sidecar.mjs             可选 sidecar 入口（任意语言/路径，由 entry.command 指定）
```

安装时整个目录被复制进受管目录 `<plugins-root>/<id>/`，并记录**包树 SHA-256**；安装后绝不
指向原目录。`plugin.yaml` 之外没有第二份清单：`extensibility.json` 必须由 `plugin.yaml`
推导，漂移即拒绝装载。

## 3. `plugin.yaml` 字段

```yaml
id: vendor.name                  # ^[a-z][a-z0-9._-]{1,63}$；全局唯一
name: Vendor Name                # 展示名；官方列表必填，第三方可选
version: 1.2.3                   # 严格 semver；同一 id 只能有一个启用版本
kind: in-process|sidecar|webview # 承载方式，闭集
layer: kernel|harness|provider|ui|service   # 可选；缺省按 kind 推导
description: One line.           # 必填；≤1024 字符；列表和审批里展示
availability: available|deferred # 可选；仅官方包用；缺省 available
availability_note: Why deferred. # availability: deferred 时必填，否则禁止
engines:
  keel: ">=0.1.0 <1.0.0"         # 宿主兼容区间；缺省=不限
provides:
  tools: [name, ...]             # 模型可见工具；声明名或 <id>.<name>
  hooks: [event, ...]            # 闭集 hook 事件
  triggers: [id, ...]            # 触发器 id
  provider_types: [...]          # provider 能力族声明
  provider: { layer: provider, feature_ports: [...] }
  feature_ports: [port, ...]
  agents: [id, ...]
  agent_teams: [id, ...]
  cli: [{ path: [model, list], summary, description, args_schema, output_schema, permissions, danger, idempotent, callable_by, examples }]
  slots: [{ id: <id>.<name>, forms, arity, targets, schema? }]
  backends: [{ tool: skills, action: view, impl: view }]
  ui: { entry: ui/index.html, title: "..." }   # iframe 贡献时必填；纯 chunk 包可省略
contributes:
  - { slot: <slot-id>, form: chunk|package|iframe|data, entry?, payload? }
extensibility: { doc: EXTENSIBILITY.md, schema: extensibility.json }
requires: [plugin-or-service-id, ...]
permissions: { fs: [...], net: [host...], secrets: [NAME...], tools: [name...] }
entry: { command: [node, sidecar.mjs], args: [...], env: [NAME...] }
source: { type: builtin|local|git|npm, path?, url?, ref?, package? }
```

规则：

- **未知字段一律拒绝**（`KnownFields(true)`），重复键、第二个 YAML 文档同样拒绝。
- `id` 必须匹配 `^[a-z][a-z0-9._-]{1,63}$`；**精确的 `keel` 与 `keel.*`** 是官方命名
  空间，社区列表不得使用（见 §9）。
- `version` 必须是 `MAJOR.MINOR.PATCH`，可带 prerelease/build；不宽松接受 `v` 前缀或
  两段版本。
- `name` 是一行展示名，≤80 字符；官方包（`keel plugin validate --official` 与官方发布门）
  MUST 声明。模板的 `ui.title` 与 `name` 分开：标题保留 128 字符预算，`name` 单独截到 80。
- `description` 必填、单行、≤1024 字符；不要塞营销文案，写清能力与边界。
- `kind` 与 `layer` 正交：`webview→ui`、`sidecar→provider`、`in-process→harness` 是缺省；
  显式 `layer` 必须与承载方式相容（如 `ui` 只能 webview，`provider` 不能 in-process）。
- `availability`/`availability_note` **只允许官方包**（官方门 `RequireName` /
  `RequireExtensibility`）；第三方清单携带它们会被校验拒绝。`deferred` 只用于包在仓库里、
  但当前宿主还不能真正装载它；`availability_note` 必须单行说明为什么、替代路径是什么。
  目录/API 会把它列为 deferred，不得当可安装项展示。
- `source` 是来源事实（`builtin|local|git|npm`）；安装/审计记录它，`source` 不是权限。
- 本 change 新增的 `name`/`availability` 与理解它们的宿主**同批发布**（lockstep）：不要把
  含这些字段的官方包安装到更旧的宿主；旧宿主会以未知字段拒绝。第三方包不得使用
  `availability`。

### 3.1 扩展面文档

官方包 MUST 同时提供：

- `EXTENSIBILITY.md`：人读的扩展点、配置项、可替换 provider、示例、限制；
- `extensibility.json`：`keel.plugin-extensibility/1`，其 `plugin`/`version`/`slots`/
  `contributes` 必须与 `plugin.yaml` 一致。

第三方包 MAY 省略；省略后仍可安装，但会被标记「不可被创造模式利用」，且不能进官方目录。
格式细则见 [`PLUGIN-EXTENSIBILITY.md`](PLUGIN-EXTENSIBILITY.md) §5。

## 4. 工具、action 与命令命名

工具名是**接口**，不是内部实现细节。

| 场景 | 声明 | 宿主发布/模型调用 |
|---|---|---|
| in-process 工具 | `provides.tools: [echo]` | `echo`（已合规则逐字不变） |
| sidecar/webview 后端工具 | `provides.tools: [search]` | `<id>.<local>` 归一为 `[A-Za-z0-9_-]{1,64}`，如 `keel_web-search_search` |
| 已限定声明 | `provides.tools: [demo.panel.refresh]` | 去掉 `<id>.` 后按同一规则发布 |
| 插件命令 | `provides.commands[].name: suggest` | `<id>:suggest`（会话命令面） |
| 插件 CLI 能力 | `provides.cli[].path: [model, list]` | `keel model list` |

规则：

- 发布名 MUST 匹配 `^[A-Za-z0-9_-]{1,64}$`；声明名在安装期就按此门校验，不等到模型调用时
  才发现不可调用。
- 两个声明归一后同名 MUST 在安装期以字段级错误拒绝。
- `provides.backends` 只能映射**既有聚合工具的既有 action**；插件不能发明新 action 名。
  新增模型可见能力走 `provides.tools`（安装期显式扩展工具面）。
- `provides.commands[].tool` MUST 是本清单 `provides.tools` 中的工具；命令只是入口，不是
  第二套执行原语。
- `provides.cli[].path` 每段是 lower-kebab（`^[a-z][a-z0-9-]{0,63}$`）；`--help`、设置页和
  创造模式共用这一份声明，不得伪声明不存在的命令。

## 5. 权限

`permissions` 是能力预算，不是文档：

| 字段 | 语法 | 现状 |
|---|---|---|
| `fs` | `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`（如 `plugin-data`、`read:plugin-package`、`workspace-write`） | 声明并展示；运行时暂不中介文件访问（诚实边界） |
| `net` | host 或 host:port，可 `*.suffix` | 宿主中介请求时校验；当前生产没有把所有出网都代理，见下 |
| `secrets` | `^[A-Za-z_][A-Za-z0-9_]{0,63}$` | 宿主中介密钥读取时校验 |
| `tools` | 工具名，声明名与归一发布名都接受 | 在派发点强制：未声明且非自身工具 → 拒绝并写审计 |

要求：

- **最小权限**：只声明真正使用的 host/secret/tool；`fs` 不要写泛化路径。
- sidecar 的 `entry.env` 只列**变量名**，值由宿主白名单提供；清单永远不能携带值。
- 安装、启用、升级 MUST 经 durable 审批；拒绝/超时不会产生半装状态。
- 诚实边界：in-process 插件与 sidecar 都不是沙箱；`permissions.net` 不会阻止 sidecar 自己
  开 socket。作者应经宿主 broker 请求能力，而不是绕过它。
- 越权拒绝写 `plugin_audit`，可经 `GET /v1/plugins/audit` 查。

## 6. 兼容与版本

- `version` 是包自身版本；`engines.keel` 是宿主兼容区间。
- 安装与启用都执行版本门；不匹配返回字段级错误并列出区间，不安装/不启用。
- dev 构建的 prerelease（如 `0.6.2-dev`）按 release 版本 `0.6.2` 参与区间判断；显式
  prerelease 区间保留自己的优先级。
- 同一 id 同时只有一个启用版本；升级是替换，失败回滚到上一版本。
- 目录生成用当前 `keel` 版本重新执行版本门；`keel plugin catalog --check` 在 CI 中失败即
  说明包与当前宿主不兼容。
- alpha 阶段**零兼容**：不保留旧字段/旧方言的迁移垫片；破坏性改名走新 id 或 `retiredIds`
  （覆盖矩阵口径），不要加兼容层。

## 7. 校验与测试

### 7.1 包校验

```bash
keel plugin validate ./your-plugin
keel plugin validate --official ./your-plugin     # 官方门：name + 两份扩展面文档
keel plugin validate --json ./your-plugin         # 机器可读结果
```

校验覆盖：YAML 严格解析、字段级规则、`engines.keel` 区间、包内 entry 文件存在且不逃逸、
`extensibility.json` 与 `plugin.yaml` 一致、包树 SHA-256。

### 7.2 测试期望

- **清单测试**：每个字段的非法值一个用例，断言字段路径；版本门的不兼容区间一个用例。
- **包树测试**：声明的 `ui.entry`、`contributes[].entry`、`extensibility.*` 文件真实存在。
- **工具测试**：每个 `provides.tools` 至少在 `tools/list` 出现一次；sidecar 的握手和
  `tools/call` 用真实 stdio 进程跑（可复用 `plugins/tools/verifypkg`；社区根加
  `-root <dir>`，官方 `-root plugins` 默认套官方门）。
- **权限测试**：未声明工具被拒绝；声明名与归一发布名都能通过；sidecar 只拿到声明的 env
  名字。
- **无网络单测**：单测不得依赖真实上游/真实登录；网络失败路径用 fake server。
- **官方包**：`go test ./plugins/... ./internal/pluginpkg ./internal/plugincatalog` 和
  `go run ./plugins/tools/verifypkg` 必须绿。

### 7.3 目录门

改了官方包（任何文件）后，包树 hash 就变了：

```bash
keel plugin catalog --write    # 重新生成 plugins/catalog.json
keel plugin catalog --check    # CI 模式；漂移即非零
```

`--check` 会重新从 `plugins/*/plugin.yaml` 生成 official 列表并与文件逐条比较；community
数组是策展的，原样保留但会重新校验。

## 8. 打包与发布

- **包 = 目录**：安装 API 只接受本地目录；传输层可以是 git/zip/tar，但受管形态是目录树。
  不引入第二套包格式。
- **完整性**：官方目录记录包树 SHA-256（`scope: package-tree`），与安装审批绑定的 hash
  同源；社区条目记录 `artifact {url,name,size}` 与发布者自报的 SHA-256
  （`scope: release-archive`）。Keel 不下载社区产物、不独立验证校验和、不验证签名。
- **来源**：`source` 记录 git/local/npm 事实；官方目录的 `source.path` 必须等于
  `plugins/<id>`（与 `--plugins` 文件系统根无关），`source.ref` 是**生成时包树的
  commit/tag**（不是宿主版本、不是分支），`source.url` 精确指向该 ref 的包目录；
  community 条目的 `source.url` 必须精确等于其 `source.commit` 的 tree/commit URL。
- **生成顺序**：先提交包变更但不提交目录 → `keel plugin catalog --write --source-ref
  $(git rev-parse HEAD)` → 再提交 `plugins/catalog.json`。这样 ref 指向父提交，包树与
  digest 一致；`--check` 读取目录里的 ref 重建并比对，不把 ref 当宿主版本。
- **签名**：当前没有作者密钥签名基础设施；不要声称已签名。发布二进制走 GitHub Release
  的 SHA-256 校验；插件包走包树 hash + durable 审批。
- **发布清单**：官方包必须有 README（能力、参数、权限、边界）、扩展面文档、测试；目录条目
  由生成器产出，禁止手写 official 条目。

## 9. 官方 vs 社区

| | 官方（official） | 社区（community） |
|---|---|---|
| 代码位置 | 本仓库 `plugins/<id>/` | 作者自己的仓库 |
| 列表 | `plugins/catalog.json` 的 `official[]`（生成） | 同一文件的 `community[]`（策展） |
| 命名空间 | 任意合法 id；`keel.*` 保留给官方 | 不得用 `keel.*` |
| 维护/支持 | Keel 维护者，受发布门约束 | 作者维护；**不背书、不支持、不审计** |
| 完整性 | 包树 SHA-256（安装审批同源） | `artifact` + 发布者自报 SHA-256（不独立验证） |
| 用户入口 | `keel plugin list`、`GET /v1/plugins/catalog` | `keel plugin list --community`，API 的 `community[]` |

社区条目的提交、审查、下架与安全期望见 [`COMMUNITY-PLUGINS.md`](COMMUNITY-PLUGINS.md)。
社区插件即使被列出也不会自动安装；安装仍是显式本地路径 + 审批。

## 10. 提交前检查单

- [ ] `keel plugin validate ./<id>` 通过；官方包加 `--official` 也通过
- [ ] `go test ./...` 相关包通过；sidecar 包跑了 `verifypkg`
- [ ] `plugin.yaml` 的 `name`/`description`/`permissions` 与真实行为一致
- [ ] 没有未声明的工具、host、secret；sidecar env 只有名字
- [ ] `EXTENSIBILITY.md` / `extensibility.json` 与清单一致
- [ ] 官方包：`keel plugin catalog --write` 后 `--check` 通过，README 与目录条目对得上
- [ ] 社区包：id 不以 `keel`/`keel.` 开头，显式 `endorsed: false`，source 固定到 commit，
      `artifact {url,name,size}` 与 license 明确，tools/commands/slots 带条目命名空间
