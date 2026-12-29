# Harness API 参考

**Harness API** 是 `/v1` 产品面。其线协议名 `AgentAPI` 作为技术别名保留（见[术语表](/zh/glossary)）。本页是端点参考与请求/响应形状；形状取自发射它们的 handler，标注「实测」的示例取自运行中的
`keel serve`（所述修订）。

## 1. 两个 HTTP 面，一个进程壳

| 面 | 包 | 用途 | 谁提供 |
|---|---|---|---|
| **Core 壳** | `internal/httpapi` | 内核直连面：租户、会话、输入、事件、SSE、run 行、文件、运行时排水 | `cmd/runtime`（运行时）与 `cmd/keel`（产品子集） |
| **Harness API** | `internal/harnessapi` | 产品面：会话列表、取消、审批、插件、触发器、子代理、能力探测 | `cmd/keel serve` |

两者都挂在 `/v1` 下；破坏性形状变更需要 `/v2`。新能力只增不改，由客户端发现——见 §6。

认证按部署不同，且属于网络中间件、永不属于内核：

- **`keel serve`**：人类用账号 + 密码在 `POST /v1/auth/login` 换 HMAC 签名的 HttpOnly cookie，
  写请求带 `X-Keel-CSRF`；机器客户端用绑定到 Bot 的 `keel_bot_...` key（Bearer）。服务端注入租户
  并剥离客户端传来的 `X-Tenant-ID`（`docs/HARNESS.md`、`cmd/keel/auth.go`）。空库没有超管：
  `keel admin bootstrap` 生成一次性 setup token；项目配置的 `auth = "local-only"` 把回环请求映射为内置
  local-admin，`off` 还需 `[server].insecure = true`。
- **`cmd/runtime`**：每个请求用 `X-Tenant-ID` 指定租户；管理员端点额外要求
  `Authorization: Bearer <KEEL_ADMIN_KEY>`。`X-Tenant-ID` 是行 id，从不是身份凭证；未配置 admin key
  时管理员 API 整体关闭（503）。

## 2. Core 壳端点

来自 `internal/httpapi/server.go:275`：

| 方法 | 路径 | 语义 |
|---|---|---|
| `GET` | `/v1/health` | 存活；恒 200，含 goroutine/heap 计数 |
| `GET` | `/v1/live` | 供容器/LB 的存活探针：恒 200，绝不访问存储（`internal/httpapi/ready.go:300`） |
| `GET` | `/v1/ready` | 就绪：store 可达 + 运行 schema（表与内核迁移列）；未就绪或排水中返回 503 + `Retry-After`；成功结果缓存 1.5s、失败最多缓存 0.2s，并发请求共享一次在飞探针（`internal/httpapi/ready.go:44`） |
| `GET` | `/v1/metrics` · `GET` `/metrics` | JSON 快照与 Prometheus text 0.0.4；标签基数固定，禁止 tenant/session/run 标签 |
| `POST` | `/v1/tenants` | 建租户（admin key）；body `{"name":"…"}`，id 来自 `X-Tenant-ID` |
| `PUT`/`GET` | `/v1/tenants/{id}/config` | 替换/读取租户配置文档；未知字段或非法值 400，body 超限 413，租户不存在 404 |
| `GET` | `/v1/tenants/{id}/usage` | 按 session/provider/model 分组的 token 计数与总计（只有计数，无金额） |
| `POST` | `/v1/sessions` | 建会话；返回 `{"sessionId":"…"}` |
| `POST` | `/v1/sessions/{id}/input` | 提交输入；body `{"text","requestId?","delivery?:queue\|guide","selection?"}`。**201** 新提交、**200** 幂等重投、**202** 该 run 正在等组槽位（`queued{position,etaSeconds}`）；429 只留给租户配额/内存上限，绝不用来表示排队（`internal/httpapi/server.go:566`） |
| `POST` | `/v1/sessions/{id}/retry` | 重问早先的输入；账本记录 `retryOf` 与早先的 seq |
| `POST` | `/v1/sessions/{id}/run` | 不新增输入也入队一个 run（缺失/跨租户会话 404，且不为它建 runs 行） |
| `GET` | `/v1/sessions/{id}/run` | run 行：`status`/`attempts`/`cursorSeq`/`lastError`/`leaseUntil` |
| `GET` | `/v1/sessions/{id}/run/loadout` | finish 时记录的 loadout pin：`loadoutId`/`revision`/`generation`/`ownerEpoch` |
| `POST` | `/v1/sessions/{id}/events` | 追加事件——只接受 `user.message`，其他 400；跨租户/不存在 404 |
| `GET` | `/v1/sessions/{id}/events` | 已提交事件，带 `after`/`limit`（快照与续传） |
| `GET` | `/v1/sessions/{id}/events/stream` | SSE；`after`/`Last-Event-ID` 续传，`partials=1` 开启 token 帧 |
| `GET` | `/v1/sessions/{id}/events/range` | 按 turn 对齐的 SSE 分页；`before`/`after` 排他游标、`turns`（默认 100，最大 500）；末帧 `event: range` 元数据（`internal/httpapi/events_range.go:22`） |
| `GET` | `/v1/events/stream` | 租户级多会话 SSE；`sessions=` 列表、base64url `after` 映射、`flow`/`lag` 帧（jixoai/keel#523） |
| `POST` | `/v1/files` | 上传 blob（multipart 或 raw body）；返回 `fileId` + `url` |
| `GET` | `/v1/files/{id}` · `/v1/files/{id}/meta` | 流式读字节（Range/offset 续传）/ 元数据 |
| `POST` | `/v1/mcp/servers/{name}/signin` · `/v1/mcp/callback` | MCP OAuth 登录起点与回调（缺 `KEEL_SECRET_KEY` 等配置时 fail-closed） |
| `POST` | `/v1/runtime/drain` · `GET` `/v1/runtime/status` | 显式排水（`{"mode":"handoff"\|"shutdown","deadlineMs":N}`）与运行时可观测；仅 `cmd/runtime`——`keel serve` 答 503 |
| `POST` | `/v1/runtime/stop` | 桌面优雅停止：先 shutdown 排水再退出（桌面 loopback 免 admin key，其余部署仍用 operator key；无停止路径答 501） |

实测响应形状（`created` 区分 201 与幂等的 200；排队的 run 以 202 返回同一 body 外加 `queued` 块——
`internal/httpapi/server.go:636`）：

```json
// POST /v1/sessions
{"sessionId":"a681bd12-b772-462f-b4ce-122b69977818"}

// POST /v1/sessions/{id}/input   （新建 201，同一 requestId 重投 200）
{"created":true,"requestId":"9e5088a0-892c-4af3-b123-43c8a6c7fcf4","seq":1,"status":"committed","submissionId":"05c9689a-f556-45cf-8996-9b08c56144e0"}

// POST /v1/sessions/{id}/input   （202：该 run 排在已满的组槽位之后）
{"created":true,"requestId":"…","seq":2,"status":"committed","submissionId":"…",
 "queued":{"position":3,"active":2,"limit":2,"etaKnown":true,"etaSeconds":41}}

// GET /v1/sessions/{id}/run
{"attempts":1,"cursorSeq":3,"lastError":"","leaseUntil":null,"status":"done"}
```

## 3. Harness API 端点

来自 `internal/harnessapi/api.go:615`：

| 方法 | 路径 | 语义 |
|---|---|---|
| `GET` | `/v1/capabilities` | 能力文档（§6） |
| `GET` | `/v1/providers` · `POST` `/v1/providers/{id}/test` · `GET` `/v1/models` | 已配置的 provider（含在线测试）与模型（产品配置） |
| `GET` | `/v1/sessions?limit=&after=` | 会话列表，keyset 分页，带 `runStatus` overlay |
| `GET` | `/v1/sessions/search?q=&scope=&limit=` | 有界转录/会话搜索；`scope=messages\|sessions`，缺 `q` 返回 400 |
| `GET` | `/v1/sessions/{id}/export` | 有界转录导出，单页字节上限即 `exportPageBytes` |
| `GET` | `/v1/sessions/{id}/deliverables` | 由 manifest 支撑的交付投影（该会话产出的文件） |
| `GET` | `/v1/sessions/{id}/task-panel` · `/v1/sessions/{id}/file-preview` | run 面的任务树/事件流与经 manifest 校验的文件页 |
| `POST`/`PATCH` | `/v1/sessions/{id}/tasks` · `/v1/sessions/{id}/tasks/{taskId}` · `…/close` · `…/notes` | 人面任务卡写（`task.write`）：建卡/改值/关闭/注记，`Idempotency-Key` 幂等，201/200 |
| `POST` | `/v1/sessions/{id}/stop` · `/v1/runs/{id}/stop` · `/v1/tenants/{id}/stop` | 带必填 `requestId` 的 durable 停止；路由固定 scope（session 路由 `session`/`session_subtree`，run 路由 `run`/`root_run`，tenant 路由 `tenant`），同 requestId 重放同一 stop id/epoch/targets，全部终态 200，本地 attempt 仍 canceling 时 202 + `cancelWaitMs`，同 id 换 scope 409 |
| `POST` | `/v1/subagents/{id}/cancel` | 路径 child 的 `session_subtree` 停止；同样的 `requestId` 语义，未知 child 404 |
| `GET`/`POST` | `/v1/sessions/{id}/decisions` | 列出 / 打开审批或澄清 decision（`questions[]` 带 `questionId/prompt/options/allowFreeText/skipAllowed`；单题保持顶层兼容形状） |
| `GET`/`POST` | `/v1/sessions/{id}/decisions/{decisionId}` | 读取 / 作答（`optionId`/`text`/`skip`，可带 `questionId`；逐题锁定、`remaining` 递减、末题结算；重放 `duplicate`，锁定冲突 409，非法 skip/未知题 400；审批/动作类拒绝 skip 应走 deny） |
| `GET` | `/v1/plugins` | 插件清单：`revision`/`generation`/`plugins[]`/`tools[]`/`prompt[]`/`enabled[]`/`hooks`/`lifecycle`/`limits` |
| `POST` | `/v1/plugins/install` · `/v1/plugins/{id}/enable\|disable\|uninstall\|update` | 生命周期写操作；需要 durable 审批时返回 **202** 与 decision id，带 `decisionId` 重投即执行 |
| `GET` | `/v1/plugins/audit` · `/v1/plugin-approvals/{decisionId}` | 插件审计轨迹与 durable 审批记录 |
| `GET`/`POST` | `/v1/plugins/{id}/bridge/…` | `keel.plugin.*` 桥：`state`、`call`、`approve`、`subscribe` 以及每插件的审批对 |
| `GET` | `/v1/triggers` · `/v1/triggers/{id}` | 触发器清单/审计与单个触发器（`trigger.read`，需 tenant 作用域） |
| `POST`/`PATCH`/`DELETE` | `/v1/triggers` · `/v1/triggers/{id}` · `/v1/triggers/{id}/fire` | 动态触发器 CRUD（201/200/204）与手动触发，均需 `trigger.manage`；Keel 不存定义，客户端重启后重注册 |
| `GET` | `/v1/subagents` · `GET` `/v1/subagents/{id}` | 子代理列表 / 详情 |
| `POST` | `/v1/sessions/{id}/subagents` | 派生子代理（`wait:true` 同步等待；断线不取消子代理） |
| `GET` | `/v1/quota` · `GET` `/v1/auth/whoami` · `POST` `/v1/admin/tenants` | 租户配额、调用者身份与有效授权、租户开通 |

身份、权限与 Bot（change `keel-bot-identity-access`；完整表见 `docs/HARNESS.md` §2）：

| 方法 | 路径 | 语义 |
|---|---|---|
| POST/GET | `/v1/auth/login`、`/v1/auth/logout`、`/v1/auth/session`、`/v1/auth/password`、`/v1/auth/bootstrap` | 账号登录/登出、CSRF 与引导状态、改密（仅 CLI/管理员重置的临时密码会强制先改）、一次性 setup token |
| GET/POST/PATCH | `/v1/accounts`、`PATCH /v1/accounts/{id}`、`POST …/disable`、`POST …/password-reset`、`GET/POST/DELETE …/groups` | Account（登录/权限主体）；`PATCH /v1/accounts/{id}` 改显示名（`displayName` 是唯一可写字段）、禁用/重置密码/权限组写入 |
| GET/POST/PATCH/DELETE | `/v1/roles`、`/v1/profiles` | Role（只给身份，不授权）、Profile（Account + Role） |
| GET/POST/PATCH/DELETE | `/v1/permission-groups`、`/v1/permissions` | permission-key registry、scope、权限组与有效授权 |
| GET/POST/PATCH/DELETE | `/v1/bots`、`/v1/bots/{id}`、`/v1/bots/{id}/archive`、`/v1/bots/{id}/invoke` | Bot CRUD/归档/硬删除/调用；Session 属于 Bot → Account。`DELETE /v1/bots/{id}` 级联 key、project members、sandbox grants 与 relations 并释放无人引用的头像 blob；Session 保留，Profile/Role 之后可删；409 `bot_owns_sandboxes` / `bot_in_team_roster` |
| GET/POST/DELETE | `/v1/bots/{id}/keys` | 签发/列出/吊销绑定 Bot 的 key（明文只显示一次；owner 账号已禁用时签发 409 `account_disabled`，重复吊销幂等且不再追加审计） |
| GET/POST/PATCH | `/v1/team-bots`、`/v1/team-bots/{id}`、`/v1/team-bots/{id}/roster`、`/v1/team-bots/{id}/start` | TeamBot = Mission + Roster；不是权限主体 |

旧 `/v1/agents`、`/v1/teams` 返回 404，无别名。

列表与插件响应形状（有省略）：

```json
// GET /v1/sessions?limit=2
{"hasMore":false,"nextCursor":"","sessions":[
  {"sessionId":"a681bd12-…","createdAt":"2026-11-10T03:48:24Z","updatedAt":"…","lastSeq":0,"runStatus":"idle","lastMessageAt":null,"title":""},
  {"sessionId":"586897e3-…","createdAt":"…","updatedAt":"…","lastSeq":3,"runStatus":"done","lastMessageAt":"…","title":"hello keel"}]}

// GET /v1/plugins   （serve 进程默认注册内置插件）
{"revision":3,"generation":1,"lifecycle":"dynamic",
 "enabled":["keel.example"],
 "tools":["example_audit_tail","example_status"],
 "prompt":[],
 "hooks":{"subscriptions":3,"emitted":0,"delivered":0,"dropped":0,"failed":0,"queued":0,"capacity":1024},
 "plugins":[{"id":"keel.example","version":"1.0.0","kind":"in-process","state":"enabled",
             "bundled":true,"source":{"type":"builtin"},
             "provides":{"tools":["example_status","example_audit_tail"],
                         "hooks":["trigger.after","decision.answered","subagent.finished"],
                         "triggers":["keel.example.ping"]},
             "tools":["example_audit_tail","example_status"],
             "hooks":["trigger.after","decision.answered","subagent.finished"]}],
 "limits":{"auditPageMax":200}}
```

生命周期状态是闭集 `installed/enabled/disabled/failed/invalid`
（`internal/harnessext/plugin_manager.go:45`）；`uninstalled` 只出现在审计轨迹里，因为行已被删除。
需要 durable 审批的 install/enable/update 返回 202，带 `decisionId` 重投同一请求才执行
（`internal/harnessapi/plugins.go:13`）。

## 4. 外部（AgentBackend）端点

| 方法 | 路径 | 语义 |
|---|---|---|
| `POST` | `/v1/external/sessions` | 打开外部会话；body `{"backend":"dsh","reference":"manual-1"}` |
| `GET` | `/v1/external/sessions` · `/{id}` | 列表 / 查询；查询会给出兼容性标记（`stateOwner`、`externalStatus`、`metering`、`nativeRecovery:false`） |
| `POST` | `/v1/external/sessions/{id}/messages` | 向 backend 发消息；返回 `{"turnId":"…","recorded":true}` |
| `POST` | `/v1/external/sessions/{id}/cancel` · `/{id}/close` | 取消一个 turn / 关闭会话 |
| `GET` | `/v1/external/backends` | backend 清单与健康状态 |

外部会话永不进入原生 run/lease 流；它们的事件是 Keel 的兼容日志（`external.event`）。完整协议与其
诚实登记的缺口见[接外部 backend](/zh/core/extend/external-backend)。

## 5. 错误与诚实拒绝

| 状态码 | 本 API 上的含义 |
|---|---|
| 400 | 请求形状错误（含非法 skip、未知/缺失 `questionId`），或内核会拒绝的载荷 |
| 401 | 凭据缺失/无效，或 `X-Tenant-ID` 缺失/非 UUID |
| 404 | 本租户视角下不存在的会话/租户（别家租户的资源给出完全相同的回答） |
| 409 | 状态冲突：原生端点遇到外部会话、decision 已作答/锁定题被改成不同答案、向外部会话写原生 edge，或 stop 的 `requestId` 被换到另一 scope |
| 413 | 请求体超过配置上限 |
| 429 | 容量拒绝：租户 run 配额或内存预算已用尽，按 `Retry-After` 重试。**组槽位**满不是 429——而是上面的 202 排队准入（`internal/httpapi/server.go:636`） |
| 501 | 本进程没有该操作的 seam——API 拒绝，而不是假装成功 |
| 503 | 未就绪、排水中，或某产品 seam 未接线（"decisions are not wired"、"triggers are not wired"、"run stop is not wired"） |
| 502 | 子代理或 backend 失败 |

两个拒绝是刻意设计而非缺陷：**stop 的 id 换路由/scope 返回 409**（id 就是 durable 幂等键），
**未接线 seam 返回 503**（同时能力探测里对应 flag 为 `false`，客户端据此隐藏控件）。

## 6. 能力探测与降级

能力文档是客户端获知「本部署提供什么」的唯一正确途径（`internal/harnessapi/api.go:909`）。形态如下
（有省略——图中的 true 描述的是一个全接线的 `keel serve`；缺少对应 seam 的部署会在同一个键上报
`false`，而依赖部署接线的块只在其 seam 接线时出现）：

```json
{"apiVersion":"v1","serviceVersion":"keel-agent/0.1.0",
 "features":{"decisions":true,"decision.batchClarify":true,"decision.skip":true,"hooks":true,"partials":true,"file.fetch":true,"plugins":true,
             "plugins.manage":true,"plugins.audit":true,"plugins.approvals":true,"plugins.bridge":true,
             "sessions.stop":true,"sessions.list":true,
             "session.search":true,"session.export":true,"session.deliverables":true,
             "session.filePreview":true,"task.panel":true,"task.write":true,"team.tasks":true,
             "settings.models":true,"settings.secrets":false,"settings.skills":true,
             "skills.completion":true,"subagents":true,"triggers":true,
             "mcp.apps":true,"mcp.apps.sandboxOrigin":false,"mcp.apps.context":true,
             "mcp.apps.tools":true,"mcp.apps.resources":true,"mcp.apps.message":true,
             "mcp.apps.links":true,"mcp.events":false},
 "limits":{"sessionsPageDefault":50,"sessionsPageMax":200,"subagentsPageMax":200,
           "teamTasksPageDefault":50,"teamTasksPageMax":200,
           "searchPageDefault":20,"searchPageMax":100,
           "exportPageDefault":200,"exportPageMax":500,"exportPageBytes":524288,
           "deliverablesDefault":100,"deliverablesMax":500},
 "urlFetch":{"maxBytes":16777216,"timeoutMillis":15000,"maxConcurrentPerTenant":4,"ratePerMinute":60,"maxUrlLength":2048},
 "hooks":["subagent.started","subagent.finished","trigger.before","trigger.after",
          "turn.started","turn.finished","decision.opened","decision.answered","mcp.surface.changed"],
 "plugins":["keel.example"],"pluginRevision":3,
 "configFile":{"exists":true,"revision":2,"hash":"…","anchorEventSeq":0,"rotations":1}}
```

`features` 是一张扁平映射，点号前缀就是客户端应遵循的分组：`plugins.*`（清单、生命周期写、审计、
durable 审批、webview 桥）、`session.*`（搜索、导出、交付物、文件预览）、`task.panel`、`task.write`、
`settings.*`（模型、密钥、技能）、`mcp.*`（apps 与 events）、`decision.*`（`decision.batchClarify`
表示多题 `questions[]`、`decision.skip` 表示跳过原语；缺失或 false 时服务端拒绝这些请求，客户端
隐藏对应控件）与 `team.tasks`。`configFile` 是块而不是 flag：只有部署加载了 `config.toml` 文件加载
器时才出现。`file.fetch` 仅在服务端 URL 抓取栈（`POST /v1/files/fetch`）接线时为 true；其生效预算
发布在 `urlFetch` 块（`maxBytes`、`timeoutMillis`、`maxConcurrentPerTenant`、`ratePerMinute`、
`maxUrlLength`），同样只在接线时出现——缺席时客户端沿用各自的保守缺省。

客户端应遵守：

- 把 `features.*` 当开关：为 `false` 即隐藏控件，而不是「试一下看看」。
- 把 `hooks` 当闭集。hook 词汇是刻意闭合的；订阅列表之外的名称是配置错误，不是扩展点。
- 不要从 `serviceVersion` 推断特性；二进制版本与 `/v1` 独立演进。

## 7. SSE 契约（摘要）

完整语义在[事件与协议](/zh/core/events)；运维要点：

| 属性 | 保证 |
|---|---|
| 帧上的 `id:` | 已提交事件的 `seq`——可用 `Last-Event-ID`/`after` 续传 |
| token partial 帧（`partials=1`） | `event: partial`，**不带** `id:`，不落库、不重放 |
| drain | 先补发未读事件，再发 `event: drain` 带 `{"retry_after_ms":N}`；用 `Last-Event-ID` 重连 |
| 顺序 | `seq` 严格递增，无缺口、不回退 |
| 唤醒 | SQLite 内核：liustack `cdc.Watch("events")` + `queue.Follow` 合并唤醒；30 秒兜底扫描（`internal/httpapi/server.go:1301`），15 秒心跳（`internal/httpapi/server.go:1292`）；丢一次唤醒只损失一次扫描/心跳，永不丢数据 |
