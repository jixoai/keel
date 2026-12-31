# 运维

本页是 Harness 部署的运行手册：如何启动、如何观察、产物在哪里、如何在不丢会话的前提下升级。
本页点名的每个面都已在本仓库交付；凡比契约更窄的部分（TUI 没有可分发产物、`permissions.fs`
尚未中介），页面会写明。

## 1. `keel serve`——Harness 宿主

```bash
export KEEL_SERVE_TENANT=<tenant-uuid>          # 仅下面的 keel admin 默认值
export KEEL_SECRET_KEY='<32-byte base64/hex>'   # 给 session/CSRF cookie 签名

cat > keel.toml <<'TOML'
version = 1

[server]
addr = "127.0.0.1:13750"
auth = "required"
tenant = "<tenant-uuid>"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"
TOML

keel admin bootstrap --project . --tenant "$KEEL_SERVE_TENANT"   # 空库首次
keel serve --project .
```

生效文档为全局 `<project>/keel.toml` < `<project>/keel.local.toml`。监听、认证、租户、
存储 mount、assembly、MCP 与模块拓扑只来自这份文档；`keel serve`/`keel daemon` 拒绝旧拓扑
flag 和环境变量（`--dsn`、`--tenant`、`--auth`、`--addr`、`KEEL_DSN`、`KEEL_SERVE_TENANT`、
`KEEL_CONFIG_FILE`、`KEEL_BOARD_*` 等）。

PostgreSQL 已删除（issue #749）：`engine = "postgres"` 与 `dsn_env`/`schema`/`profile` 在配置
加载阶段被拒绝。第二个 `engine = "sqlite"` mount 可以承载非 core 命名空间，用
`keel storage bind board <mount>` 改绑。见
[存储 mount](https://github.com/jixoai/keel/blob/main/docs/STORAGE-MOUNTS.md)。

| 变量 / flag | 含义 | 默认 |
| --- | --- | --- |
| `--project <dir>` | 含 `keel.toml` 的项目目录 | `.` |
| `--config <path>` | 全局部署配置（最低优先级层） | `$KEEL_HOME/config.toml` 或 `~/.keel/config.toml` |
| `[server].addr` | 监听地址 | `127.0.0.1:13750` |
| `[server].auth` | `required`、`local-only` 或 `off` | `required` |
| `[server].tenant` | 本进程代表的单一租户（开启认证时必需） | — |
| `[server].insecure` | `auth = "off"` 的显式确认 | `false` |
| `[storage].core_mount` | 承载 core 的 `[[storage.mounts]]` 名 | — |
| `[[storage.mounts]]` | `name`、`engine = "sqlite"`、`path`、`tenants`、`busy_timeout`、`wal_limit`、`synchronous`、`fail_closed_on_sync_error` | — |
| `[assembly].file` | 租户 assembly `config.toml`（原 `--config-file` 角色） | — |
| `KEEL_SECRET_KEY` | 32 字节 base64/hex，签 cookie + CSRF；同时启用 AES-256-GCM 租户密钥存储 | `auth=required` 时必需 |
| `KEEL_BOOTSTRAP_TOKEN` | 容器式首次启动的一次性 setup token | — |
| `KEEL_SERVE_WEB_DIR` / `--web-dir` | 静态 web 构建目录 | `web/dist` |
| `KEEL_MODEL` / `KEEL_PROVIDER` / `KEEL_BASE_URL` / `KEEL_PROTOCOL` / `KEEL_API_KEY` | 模型选择（未设 = fake provider） | — |
| `KEEL_MODELS_CONFIG` / `--models-config` | 租户模型文档（providers/rules/selection） | — |
| `--plugins-root` / `KEEL_PLUGINS_ROOT` | 受管插件包根目录（每个插件 id 一个目录；首次安装时创建） | `$KEEL_HOME/plugins` |
| `KEEL_HOME` | 上述默认值的家目录 | `~/.keel` |
| `KEEL_SKILLS_ROOTS` | 技能根目录的 OS 路径列表（PI 兼容） | — |
| `KEEL_RUNTIME_ID` | 写入 claim/审计的运行时身份（handoff） | hostname-pid |

（运维 flag/环境变量见 `cmd/keel/main.go`；分层文档由 `internal/deploymentconfig` 加载并校验。
`keel admin` 默认读 `KEEL_SERVE_TENANT`，存储来自 `--project <dir>`（或全局配置），不再读
`KEEL_DSN`。）

暴露端口前值得知道的运维事实：

- **认证是网络中间件，不是 API 的事**：人类用账号 + 密码换 HMAC 签名 HttpOnly cookie，
  写请求带 `X-Keel-CSRF`；机器客户端用绑定到 Bot 的 `keel_bot_...` key。中间件注入租户并
  剥离客户端提供的 `X-Tenant-ID`（`internal/harnessapi/api.go`、`cmd/keel/auth.go`）。
- **空库没有超管。** `keel admin bootstrap` 生成一次性 setup token；浏览器完成设置即完成并直接进入。CLI/管理员重置出的临时密码仍需先改密。
  不存在“第一个访问者自动成为超管”。
- `local-only` 只应答回环。本机客户端通过 `POST /v1/auth/local-session` 以内置
  local-admin 进入（仅回环；真实、可审计、可撤销的会话；`auth = "required"` 返回 409
  `local_session_unavailable`）。显式退出或密码登录会结束本机入口：此后匿名回环请求
  返回 401，刷新停留在登录门（带"以本机管理员继续"入口），不再静默恢复本机管理员；
  远程 peer 携带本地会话 token/cookie/转发头一律 403 `loopback_only`。`off` 保留
  始终生效的回环映射（开发档），并仍需显式 `[server].insecure = true`、公网绑定拒绝启动
  （`cmd/keel/auth.go`）。
- `keel serve` 是**单租户**（项目配置的 `[server].tenant`）；多租户复用需要多租户前置层
  （那是产品决策，不是 flag）。
- 进程无状态：一切事实在 core mount（SQLite 文件，唯一存储引擎；PostgreSQL 已删除；大 blob 另加 CAS），因此 `kill -9` 是被支持的失败模式，而不是事故（`docs/ARCHITECTURE.md` §3）。
  SQLite 部署是单进程：新二进制启动前先停掉旧进程。
- 仓库约定：开发端口位于 **13610–13799**；`keel serve` 默认 13750，TUI 默认连同一 origin
  （`cmd/keel/serve.go:71`）。

### 静态 UI

`keel serve` 从配置目录托管 NSH web 构建；NSH 打成嵌套根
（`…/web/<app>/<App>/index.html`），handler 在启动时解析一次而不是逐请求猜测
（`cmd/keel/static.go:16`）。构建缺失时，非 API 路径返回 JSON 404，指明缺失产物与构建命令——
绝不返回空白页（`cmd/keel/static.go:13`）。

## 2. `keel tui`

```bash
# 机器客户端：绑定到 Bot 的 key；人类走账号会话
keel tui --url http://127.0.0.1:13750 --token "$KEEL_AGENT_TOKEN"
# 只看解析出的命令而不执行：
keel tui --print
```

TUI 是同一个客户端（同一份 TSX、同一个 Harness API）在终端宿主中的渲染；它不是第二套实现
（`docs/WEBUI.md`）。本次构建**没有可分发的 TUI 产物**：NSH 0.9 起有
`nsh package --target tui`（`web/README.md:298`），但发布仍不带 TUI 产物，因此 TUI 只能走
开发宿主（`nsh run --target tui`）或嵌入 `nsh-platform-tui`。`KEEL_TUI_BIN` 指向用户自备的 TUI
二进制，`KEEL_AGENT_URL` 指向运行中
的宿主（`cmd/keel/tui.go:25`）。它刻意不渲染插件 UI——插件行改为打开 web URL
（[插件 UI](/zh/harness/plugins/ui)）。

## 3. 插件目录与生命周期 API

插件根是**受管目录** `<plugins-root>/<id>/`：安装时把包拷入、做内容哈希、绝不就地引用
（[清单](/zh/harness/plugins/manifest)）。像备份其他状态目录一样备份它；账本里没有插件二进制。

| 方面 | 交付了什么 |
| --- | --- |
| 插件从哪来 | 二进制内嵌的内置清单（`internal/pluginpkg/builtin/`，共十二个）**加上**启动时在插件根下发现的包 |
| 安装 / 升级 | `POST /v1/plugins/install` `{path}`；`POST /v1/plugins/{id}/update` `{path?}`——两阶段：`202` 打开 durable 审批（由 `POST /v1/plugin-approvals/{decisionId}` 作答），带 `decisionId` 重试回答 `201`；拒绝为 `409` |
| 启用 / 停用 / 卸载 | `POST /v1/plugins/{id}/enable`（同理 `disable`、`uninstall`）；卸载要求先 `disabled` 且无启用依赖方；内置插件只能停用，不能卸载 |
| 状态 | 持久化在 `plugins` 表（`internal/store/sqliteadapter/schema.go:438`）：`installed`/`enabled`/`disabled`/`failed`/`invalid`；包消失时行保留状态，让原因可见 |
| 审计 | `GET /v1/plugins/audit`（`internal/store/sqliteadapter/schema.go:457`）：每次生命周期动作、每次被拒审批或权限拒绝，按 `after` 做 keyset 分页 |
| 在哪可见 | `GET /v1/plugins`（`internal/harnessapi/plugins.go:56`）+ web 插件页；已启用插件的 UI 在 `/plugins/<id>/` |
| 持久化规则 | 持久化的停用状态跨重启保留；只有首次启动才应用内置插件的默认启用值 |

根目录为空会禁用安装（无处可拷），但内置插件照常工作——该部署仍能以装配结果回答
`GET /v1/plugins`。

## 4. 诊断

| 面 | 回答什么 |
| --- | --- |
| `keel doctor` | 构建身份、配置配对（secret/tenant/auth mode）、web 产物、TUI 产物；加 `--db` 则测数据库可达与 schema 存在。只读——不迁移、不写入、不启动 worker（`cmd/keel/doctor.go`） |
| `keel version` | 模块版本、VCS revision（含 dirty）、Go 工具链（`cmd/keel/main.go:189`） |
| `GET /v1/health` · `GET /v1/live` | 进程存活（后者绝不访问存储） |
| `GET /v1/ready` | store 就绪（迁移已应用）；含 `ready_state` 与各段 `durations_ms`，成功缓存 1.5s、失败 ≤0.2s |
| `GET /v1/metrics`（JSON）与 `GET /metrics`（Prometheus） | 流/调度/准入计数、run 指标 |
| `GET /v1/plugins` | 清单：root、revision、generation、逐插件 state/source/path/content hash、工具、prompt 分节、hooks 摘要、诊断 |
| `GET /v1/plugins/audit` | 生命周期轨迹，外加被拒审批与权限拒绝 |
| `GET /plugins/<id>/…` | 已启用插件的托管 UI（未安装 404，未启用 403） |
| `GET /v1/triggers` · `GET/POST/PATCH/DELETE /v1/triggers/{id}` | 触发器清单 + 审计窗口，以及 BFF 映射 schedule 文档用的动态触发器 CRUD（`internal/harnessapi/ext.go:63`）；Keel 不持久化定义 |
| `GET /v1/sessions/{id}/run` 与 `/run/loadout` | run 行（status/attempts/cursor/lastError）与钉住的 loadout（`docs/LOADOUT.md` §5） |
| `POST /v1/runtime/drain`、`GET /v1/runtime/status` | 排水控制与可观测性（`docs/HANDOFF.md`） |
| `POST /v1/runtime/stop` | 桌面优雅停止：先 shutdown 排水再退出（桌面 loopback 免 admin key；无停止路径答 501） |
| `GET /v1/sessions/{id}/decisions` | 未决/已答/超时审批 |

日志是结构化的（`log/slog`）；内核拒绝被投影为结构化审计字段并限频，「这次提交为什么失败」
因此是一次日志查询，而不是一场排障（`internal/servicehost/audit.go`、`docs/LOADOUT.md` §6）。

## 5. 升级与回滚

**handoff** 换班是 `cmd/runtime` 的能力：两个 `cmd/runtime` 进程共享同一个 **SQLite** 控制库
（`internal/handoff/runtime_process_test.go:1`；`cmd/runtime/main.go:231` 从 `st.ControlDB()` 构建 handoff 注册表），协调器作为 HTTP `Control`
面接线（`cmd/runtime/main.go:720`；完整协议见 `docs/HANDOFF.md` 与
[恢复与压缩](/zh/harness/recovery-and-compaction) §3）。`keel serve` 从不设置
`httpapi.Config.Control`（`cmd/keel/serve.go:1985`），因此那里 `POST /v1/runtime/drain` 与
`GET /v1/runtime/status` 答 503（`internal/httpapi/runtime.go:211`、`:225`）。

```bash
# 1) 用同一个 SQLite 控制库启动新 cmd/runtime（不同的 KEEL_RUNTIME_ID）
# 2) 让旧 runtime 排水（cmd/runtime 管理员 key）
curl -sS -X POST "$OLD/v1/runtime/drain" \
  -H "Authorization: Bearer $KEEL_ADMIN_KEY" \
  -d '{"mode":"handoff","deadlineMs":30000}'
# 3) 观察它停止领取、在途 run 排空
curl -sS "$OLD/v1/runtime/status" -H "Authorization: Bearer $KEEL_ADMIN_KEY"
# 4) SSE 客户端收到 `event: drain` 后重连，并从 Last-Event-ID 续传
```

默认 **SQLite** 部署（`keel serve` / 桌面产品）没有 runtime 控制面，实践中也没有跨进程租约：
停掉旧进程，替换二进制后再启动。绝不要让两个写者指向同一组 SQLite 文件。

强制纪律：

- **绝不两个写者并存**——旧二进制不过围栏；无论升级*还是*回滚，都必须先排空旧进程再让新进程
  接班（`docs/HANDOFF.md`、`internal/kernel/cutover_test.go`）；
- `handoff` 让在途 run 跑到提交边界结算并清除租约；`shutdown`（SIGTERM）放弃它们，新进程需等
  一个有界租约 TTL；
- 回滚 = 排水 → 停新 → 起旧；**不要回滚数据**——账本只追加，旧二进制读事件时跳过未知 kind
  （`docs/HANDOFF.md`「回滚手册」）。

## 6. 容量备注

Harness 继承 Core 的预算（2GB、~1000 并发会话），流路径通常是第一个要查看的地方：新流经受
token bucket 准入（429 + `Retry-After`），调度器把控制帧与批量 blob 分离，慢客户端被写/进度
截止切断（[流式与 partial](/zh/harness/streaming-and-partial) §3）。容量证据与 1000 会话实测
见 `README.md` 与 `docs/ARCHITECTURE.md` §8。
