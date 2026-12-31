# HARNESS — `keel serve` 产品层

`keel` 是内核（`docs/KERNEL.md`）之上的**第一个验证者**：一个 Harness 服务 + 一套产品 API +
扩展面（插件/触发器/subagent/hooks/审批），供 AI UI（`web/` 的 NSH 客户端、TUI）对接。
内核不知道它存在；依赖方向只有 `cmd/keel → harnessapi/harnessext → kernel`。

> 命名：产品面统一 **Bot / TeamBot / Account / Role / Profile**；`Harness` 是 Bot 的运行环境
> （工具白名单 + 上下文）。产品 API 包为 `internal/harnessapi`，扩展面包为
> `internal/harnessext`。旧称 `Agent`/`TeamAgent`（已删除），只有 PI 技术包
> （`agentcore`/`agentloop`/`agenttool`/`internal/agent`）与线协议名
> `AgentAPI`/`AgentBackend` 作为技术名词保留。术语与别名说明见官网术语表
> （`site/docs/glossary.md`）。

## 1. 启动

```bash
# 本地（账号认证 + 同源托管 web/dist）
export KEEL_SERVE_TENANT=<tenant-uuid>          # 仅 keel admin 默认值
export KEEL_SECRET_KEY='<32-byte base64/hex>'   # 会话 token/租户密钥签名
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
keel admin bootstrap --project . --tenant "$KEEL_SERVE_TENANT"   # 空库首次：一次性 setup token
keel serve --project . \
  [--model … --base-url … --api-key …]

keel tui                 # NSH TUI（同一份 App.tsx，见 docs/WEBUI.md）
keel doctor --project .  # 只读诊断：配置/mount/schema/identity/web 构建/TUI 产物
keel version
```

- 拓扑只来自分层配置（全局 `~/.keel/config.toml` < `keel.toml` < `keel.local.toml`）；
  `keel serve`/`keel daemon` 不再接受 `--dsn/--tenant/--auth/--addr` 或 `KEEL_DSN`/
  `KEEL_SERVE_TENANT`/`KEEL_CONFIG_FILE` 等旧拓扑输入。`keel admin` 默认仍读
  `KEEL_SERVE_TENANT`，存储来自 `--project <dir>`（+`--config <path>`）的 mount 配置；
  不再读 `KEEL_DSN`。PostgreSQL 已删除（#749）：`engine = "postgres"` 与旧
  `[storage] backend/dsn_env` 都在配置加载阶段被拒绝，SQLite 是唯一引擎。
- 认证是**网络中间件**（`cmd/keel/auth.go`）：人类用账号 + 密码换
  `keel_sess_...` bearer，每个 `/v1` 请求带 `Authorization: Bearer`；写请求不需要 CSRF。
  机器客户端用绑定到 Bot 的 `keel_bot_...` key（`KEEL_AGENT_TOKEN`）。服务端注入租户、剥离客户端
  `X-Tenant-ID`。`keel_plugin_session` cookie 只用于 `/plugins/` WebView 静态资源。
- 空库没有超管：`keel admin bootstrap` 生成一次性 setup token（或用 `KEEL_BOOTSTRAP_TOKEN`
  传入容器），浏览器完成首次设置即完成（直接进入应用，不再强制改密）。旧 `KEEL_SERVE_PASSWORD`、旧
  cookie 会话、旧 API key 全部失效；旧 schema 启动即拒绝（alpha 零兼容）。
- `[server].auth required|local-only|off`：`local-only` 仅回环，本机客户端经
  `POST /v1/auth/local-session` 以内置 local-admin 进入（CLI/curl 必须带 `X-Keel-Local-Session: 1`，跨站请求 403 `local_session_preflight_required`）；显式退出/密码登录后匿名回环返回
  401，刷新停在登录门（带"以本机管理员继续"），不静默恢复；`off` 需显式
  `[server].insecure = true` 且公网拒绝启动。
- **Native 壳与 Web 分离（#189）**：打包的 NSH 原生壳（`KEEL_AGENT_URL` 启动契约、
  无 web host）没有登录门，也没有"退出登录/切换账号"：启动自动 claim 本机管理员，
  设置页身份固定为"本机管理员"；浏览器页面保留登录门与退出/切换。判定只读启动
  事实，不接受查询参数/请求头。多窗口/多 Profile 评估见 `docs/MULTI-PROFILE.md`。
- 静态 UI 同源托管 `web/dist`（`nsh package --target web` 的产物；未构建时 JSON 404 带构建指引）。
- `keel serve` 是**单租户**产品进程（`[server].tenant`）：插件安装/状态/审计按该 tenant 存储与过滤
  （`plugins(tenant_id,id)`、`plugin_audit.tenant_id` NOT NULL；manager 绑定这一个 tenant，不存在部署级
  写入路径）；跨租户请求一律 404。装配面仍是进程级（一个 plugins root、一套工具面），多租户复用需另立
  change（按租户装配隔离）。triggers 读接口仍返回该进程的装配状态。
- 装配面是 `cmd/runtime` 的子集（kernel/worker/LLM/MCP/插件/触发器）；外部 AgentBackend、telemetry adapter、
  MCP OAuth、技能/压缩等仍只在 `cmd/runtime` 装配。
- 端口一律 13610–13799（`[server].addr` 默认 `127.0.0.1:13750`）。

## 2. API 面

### 核心 shell（`internal/httpapi`，内核直连）

| 方法 | 路径 | 语义 |
| --- | --- | --- |
| POST | `/v1/tenants` | 建租户（admin key） |
| GET | `/v1/health`、`GET /v1/ready` | 存活/就绪；health 含 `pid`、`bootId`，桌面实例另含 `homeId`/`version`（就地升级探测运行实例的唯一事实源） |
| POST | `/v1/sessions` | 建会话 |
| POST | `/v1/sessions/{id}/input` | 提交输入；`{text, requestId?, delivery?: queue\|guide}` |
| GET | `/v1/sessions/{id}/events?after=&limit=` | 已提交事件（快照/续传） |
| GET | `/v1/sessions/{id}/events/stream?after=&partials=1` | SSE；`id:` = 事件 seq，partial 无 id（`tool.progress` 额外瞬态帧） |
| GET | `/v1/events/stream?sessions=&after=&partials=1` | 租户级多会话 SSE：`event: flow` + `id: <base64url({sessionId,seq})>`；`after` 为 base64url JSON `{sessionId:seq}`（省略=live-only）；慢消费者发 `event: lag {sessionId,fromSeq,toSeq}`，客户端用 per-session `/events?after=` 补洞 |
| GET | `/v1/sessions/{id}/run` | run 行（status/attempts/cursorSeq/lastError） |
| POST | `/v1/runtime/drain`、`GET /v1/runtime/status` | 排空/交接 |
| POST | `/v1/runtime/stop` | 优雅停止（shutdown 排水后退出；桌面 loopback 免 key，其余部署走 operator key；无停止路径答 501） |

### 产品 API（`internal/harnessapi`）

| 方法 | 路径 | 语义 |
| --- | --- | --- |
| GET | `/v1/capabilities` | 能力集 + 闭集 hooks + 分页上限（前端能力门的数据源） |
| GET | `/v1/sessions?limit=&after=` | 会话列表（keyset 分页，`runStatus` overlay） |
| GET | `/v1/sessions/{id}/team-tasks?limit=&after=` | captain 会话的成员任务卡只读投影（`parentTaskId`，租户/会话边界，keyset 分页） |
| POST | `/v1/sessions/{id}/stop` · `/v1/runs/{id}/stop` · `/v1/tenants/{id}/stop` | durable stop（必填 `requestId`；route-fixed scope；200 全终态，202 仍有 canceling；同 id 换 scope 409） |
| GET/POST | `/v1/sessions/{id}/decisions` | 审批/澄清开/列；`POST .../{decisionId}` 作答（选项/自由文本/`skip`；多题用 `questions[]` + `questionId` 逐题锁定，末题结算全量；响应带 `remaining`；幂等，409 锁定冲突，400 非法 skip/未知题） |
| GET | `/v1/sessions/{id}/decisions/stream` | decision SSE（`session.read`）：先 `decisions.snapshot`（无 `id:`、无 `seq`、无 `events[]`），后 `decision.opened\|question_answered\|answered\|timed_out\|cancelled\|paused\|resumed\|extended`；`Last-Event-ID: <session+instance-bound epoch>:<seq>` 续传，epoch 不符/ring 淘汰回落 snapshot；每会话 ≤8 订阅者，最后一个离开即回收 stream/ring |
| POST | `/v1/sessions/{id}/decisions/{decisionId}/deadline` | 倒计时 pause/resume/extend（`session.write`；frozen/archived 拒绝；`plugin.*` 复用作答的 lifecycle 门，机器 key 拒绝）：`{"mode":"pause\|resume\|extend","seconds":N,"requestId?":"..."}`；pause 期间不 timeout，重启后仍冻结；adjustment journal 上限 64 |
| — | 决策批次/跳过（keel-decision-batch-skip） | 开题 `questions[]`（`questionId/prompt/options/allowFreeText/skipAllowed`）；作答 `{questionId, optionId\|text\|skip}`；`Decision` 暴露 `questions`/`answers`/`remaining`/`skipAllowed`；审批/动作门（`approval`、`approval.*`、`sandbox.guardian`、`plugin.*`、`command.*`、`mcp-app.*`）拒绝 skip（400 `ErrDecisionSkipNotAllowed`，应使用 deny 选项）；能力门 `decision.batchClarify` / `decision.skip` 与 handler 同源 fail-closed |
| GET | `/v1/plugins` | 插件/generation/hooks/工具 |
| GET | `/v1/triggers`、POST `/v1/triggers/{id}/fire` | 触发器审计与手动/签名触发（幂等键；签名头见 §3.3）；fire 以 trigger 的 `botId` 创建 Bot-owned Session，`created_by` = 调用者 |
| GET/POST/PATCH/DELETE | `/v1/triggers`、`/v1/triggers/{id}` | 动态触发器 CRUD（keel-trigger-crud，§3.1.1）：创建 201、更新 200、删除 204；读 `trigger.read`、写 `trigger.manage`（矩阵 tenant-key）；`tenantId`/`owner` 由服务端决定，owner 恒为 `api` |
| GET | `/v1/subagents`、`/v1/subagents/{id}` | 子代理列表/详情 |
| POST | `/v1/sessions/{id}/subagents` | 派生子代理（`wait:true` 同步等待；断线不再取消子代理） |
| POST | `/v1/superagent/tickets/{id}/report`、`…/ask` | worker report/ask（需 sessionId；report 可带幂等 `requestId`；需 `task.write`）；worker 模型侧另有 `report`/`ask` 工具（§3.5）。旧看板的 `GET /tickets`、`GET /attention` 与 operator answer/resume/stop/pending 路由已删除（404）；board 队列/线程是唯一任务面 |

### 通知与推送设备（`internal/notify` + `internal/webpush`，#349）

通知是**持久事实**：一条通知行，加 `notification.ack`（任一 consumer 消费）与
`notification.push_sent`（回退推送恰好一次）两个事件。`keel.notify` 工具面提供
push/list/ack；HTTP 面读列表、作答、消费能力 URL，并管理 Web Push 订阅。

| 方法 | 路径 | 权限 | 语义 |
| --- | --- | --- | --- |
| GET | `/v1/notifications?sessionId=&limit=` | `notification.read` | 租户通知列表（按可见 session 过滤；`sessionId` 另需该 session 的 `session.read`） |
| POST | `/v1/notifications/{id}/ack` | `notification.write`，且对该行所属 session 有读关系；无 session 行仅超管 | 作答一个 consumer；幂等（重复返回 `duplicate=true`） |
| GET | `/v1/notifications/{id}/open?token=`、`…/pixel?token=` | 匿名（token 即授权） | 单次消费链接 / 送达像素；不设 `X-Tenant-ID` 也成立，带了则校验 |
| GET | `/v1/notifications/devices?limit=&cursor=&includeDisabled=&activeOnly=&accountId=&all=` | `notification.read`（跨账号另需 `account.read`） | 设备列表；`online` 是 hub 的实时读数，`endpoint`/密钥永不回显（只有 `endpointHost`） |
| POST | `/v1/notifications/devices` | `notification.write` | 订阅/更新（body `deviceId`/`platform`/`label`/`endpoint`/`keys{p256dh,auth}`）；账号恒为调用者 |
| POST | `/v1/notifications/devices/{deviceId}/disable` | `notification.write`（跨账号另需 `account.manage`） | 停用（幂等，`disabledReason=user`）；没有硬删除 |
| GET | `/v1/notifications/vapid` | `notification.read` | 返回 `publicKey`/`subject`；未配置 503 `push_unconfigured` |

**投递语义（design §4.1/§4.2）。** 真值表不变：在线可作答 consumer 在窗口内 ack →
消费、不推送；不 ack 或没有在线可作答 consumer → 窗口后恰好一次回退推送。`webpush` 通道
只细化**谁**收到这次推送：只有声明了 `serviceWorker:true` 的 `client` consumer 才让
`pushPlan` 选 `web`，否则维持既有 in-page 降级。收件账号取 session 的发起人
（`CreatedByAccountID` 优先，回退 Bot owner）；session 缺失/归属无法解析记
`webpush_account_unresolved` 且不扇出。

- **在线免推**：逐设备问 `DeviceOnlineForSession`——该设备对此**同一 session** 有活流 →
  `skipped_online`（不发 HTTP，设备仍应走 ack 路由）；离线设备各收一条加密推送。
- **一次尝试的边界（at-most-once）**：`ClaimPush` 是唯一的认领，先落库再调发送器；进程
  在认领后、记录前被杀，后继进程写 `push_result_unknown` 且**不重推**。部分设备可能已经
  收到，没有任何设备被重试。设备 410 停用与推送记录是两次独立写入，中断只会让后者变成
  `unknown`（如实）。
- **状态派生**（`mergePushResult`）：任一 target `sent` → 记录 `sent`；全部
  `skipped_online` → `skipped`（不降级）；其余非空 target 集 → `degraded` 并带发送器命名
  的 gap（无则 `webpush_failed`）。发送器不报 target（native 通道）时沿用 stage 3 之前的
  状态逻辑，扩展不改变旧通道语义。
- **每设备结果**：`sent`/`skipped_online`/`gone`(404/410)/`unauthorized`(401/403)/
  `rate_limited`(429)/`too_large`(413)/`failed`/`not_attempted`/`vapid_sign_failed`。只有
  404/410 会停用设备；401/403 不停用（避免配错 key 时批量停用），只出现在 `targets` 里。
- **列表的 `delivery` 摘要**（stage 4）：`GET /v1/notifications` 每条除了原始 `push` 记录，
  还带派生摘要——`status`（`pending`|`sent`|`skipped`|`degraded`|`consumed`）、`channel`、
  `gap`、`attemptedAt`、`counts{sent,skippedOnline,gone,failed}` 与 `targets[]`
  （`deviceId`/`status`/`statusCode`）。窗口前是 `pending`；窗口前被 ack 消费是
  `consumed`；摘要永远存在，且不出现 `endpoint`/`p256dh`/`auth`。

**发送器（`internal/webpush`）只用标准库**：RFC 8291 `aes128gcm`（ECDH + HKDF + AES-128-GCM，
载荷 JSON 超 3072 字节按 UTF-8 rune 边界截断），RFC 8292 ES256 VAPID JWT（`aud` 绑定 endpoint
origin，`exp` ≤1h）。endpoint 在订阅、投递、拨号三处都校验（HTTPS、仅 443、无 userinfo/
fragment、公网地址，拒重定向），所以订阅后 DNS rebind 也到不了内网。发送器不重试：唯一的重试
单位是下一条通知。

**关闭序列**：读取路径只触发后台 sweep、不等待（客户端断开不能吞掉已认领的推送）；`keel
serve` 在 HTTP shutdown 之后、closer 关 store 之前等这些 sweep 收尾（上限 5s，计入整体
teardown budget 的独立相位，不挤占 store 预留）。drain 开始时先置 `draining` 标志：之后的
读触发和 `keel.notify` ticker 都不再起新 sweep（避免 Add-after-Wait 竞态）；已经在途的
ticker/异步 pass 都会被等到。预算内没等到就打一条警告并继续关闭：认领已是持久的，后继
进程会写 `push_result_unknown` 而不是重推。后台 sweep 中的 panic 只记日志并只杀这一趟，
不带走进程（认领状态同上）。

### 命令面（`internal/harnessapi/commands.go`，keel-plugin-commands）

命令是**用户意图面**的命名动作，不是 prompt 模板、不是工具、不是 `keel <verb>` CLI。

| 方法 | 路径 | 语义 |
| --- | --- | --- |
| GET | `/v1/sessions/{id}/commands?target=web\|native\|tui` | 会话命令目录：`session.read` + 会话归属；固定顺序 builtin → plugin（pluginId 字典序、声明序）→ `skill:<name>`；上限 256（skills ≤128），`truncated`；`available/reason/missingPermissions` 由会话关系 + `Authorize` 实时判定 |
| POST | `/v1/sessions/{id}/commands/{name}` | 执行命令：`session.write` + 命令自身 key；body `{args, requestId}`；参数按 `args_schema` 字段级校验；session 忙 409 `session_busy`；同 requestId 幂等（含失败），并发按 key 串行化 |
| POST | `/v1/sessions/{id}/compact` | 保留端点；与 `/compact` 命令共用 seam 与 `session.write + model.invoke` 权限 |

- **插件声明**：`plugin.yaml` 的 `provides.commands[]`（name/summary/tool/danger，可选 description/args_schema/idempotent/targets）。`tool` MUST 属于同一 `provides.tools`；发布名 `<plugin-id>:<name>`；`skill` 与 `keel.plugin-context`（可信回调审计 subject）插件 id、`compact`/`learn`/`skill:*` 裸名保留；安装/更新审批展示发布名、danger、targets。
- **执行原语**：builtin `/compact` 走 `CompactSession` seam；`/skill:<name>` 走 skill library 并写 `skill.loaded`（name/hash/location + 限长 body），下一轮 system prompt 按引用加载；插件命令只走 `Manager.InvokePluginTool`（`plugin.invoke` + 工具 registry key + `permissions.tools`），不新增执行原语。`/learn` 仍是客户端模板，不在目录。
- **destructive**：先开 durable decision（返回 202 + `decisionId`，prompt 含 bounded 参数预览）；审批通过后同 requestId 重放，`pending_decision → running` 用条件 CAS 保证只执行一次；拒绝 403、超时 408、取消 409；未批准不调用工具。
- **durability 口径**：`command_invocations`（`tenant/session/requestId` 主键、running lease、条件终态）是幂等与审计真值；`command.invoked` 是会话投影行（UI 渲染），两者身份字段一致，均不含参数正文（只存 `argsHash/argsBytes`）。`command.invoked`/`skill.loaded` 不进模型上下文；`/compact` 只产生既有 `compaction` 事件。
- **失败映射**：未知命令/技能缺失 404；参数 400；权限 403；忙 409；插件未装配 503；插件 PENDING/FAILED 503；工具/插件 `isError` 502；结果 >64 KiB 截断并标 `truncated`。

### 身份与 Bot API（`internal/harnessapi`，A2–A4）

| 方法 | 路径 | 语义 |
| --- | --- | --- |
| POST | `/v1/auth/login`、`/v1/auth/logout`、`/v1/auth/password`、`/v1/auth/bootstrap` | 账号密码登录（返回 `token`）/ 登出 / 改密（仅 CLI/管理员重置的临时密码会强制先改） / 一次性 setup token；GET `/v1/auth/session` 发引导状态 |
| GET/POST/PATCH | `/v1/accounts`、`/v1/accounts/{id}`、`POST …/disable`、`POST …/password-reset`、`GET/POST/DELETE …/groups` | 账号列表/创建/改显示名/禁用/重置密码/权限组（Bot 账号无密码，用 Bot key）；`PATCH /v1/accounts/{id}` 只写 `displayName`（`account.manage`，幂等，事务内写 `account.updated`），`username`/`kind`/`isSuperAdmin` 不可经此路由修改 |
| GET/POST/PATCH/DELETE | `/v1/roles`、`/v1/profiles` | Role（只给身份/Instruction，不授权）与 Profile（Account + Role） |
| GET/POST/PATCH/DELETE | `/v1/permission-groups`、`POST …/{id}/members`、`POST …/{id}/grants` | 权限组与成员/授权；有效权限是并集，同 key 取最大 scope |
| GET | `/v1/permissions` | permission registry + 当前账号有效权限 |
| GET/POST/PATCH/DELETE | `/v1/bots`、`/v1/bots/{id}`、`POST …/archive`、`POST …/invoke` | Bot CRUD/归档/硬删除/调用；Session 属于 Bot → Account；删除保留历史 Session，Profile/Role 之后可删 |
| GET/POST/DELETE | `/v1/bots/{id}/keys`、`/v1/bots/{id}/keys/{keyId}` | 签发/列出/吊销绑定到具体 Bot 的 key（明文只出现一次）；owner 账号被禁用时签发 409 `account_disabled`（不落 key 行、不写 `bot_key.issued`）；重复吊销幂等返回 200 且不再追加 `bot_key.revoked` 审计 |
| GET/POST/DELETE | `/v1/accounts/{id}/keys`、`/v1/accounts/{id}/keys/{keyId}` | 服务账号（`kind=service`）的账号级 key：签发/列出/吊销；只能在账号主体上认证，不带 Bot（明文只出现一次） |
| GET/POST/PATCH | `/v1/team-bots`、`/v1/team-bots/{id}`、`POST …/roster`、`POST …/start`、`POST …/archive` | TeamBot = Mission + Roster；不是权限主体，不拥有 Session |
| GET | `/v1/audit/events?from=&to=&since=&kind=&result=&accountId=&q=&after=&limit=` | 记录页的审计账本只读投影（需 `audit.read`）；`from/to` 收 RFC3339 或 unix（`since` 是 `from` 的 Web 别名），时间窗 ≤90 天，`limit` 1–200，keyset 分页（`nextCursor`/`hasMore`；`cursor` 同 `after`）；`detail` 过 redaction：凭据类 password/token/api key/hash 只回占位，能力 key 保留用于缺权提示。超管可用 `tenantId=` 跨租户 |
| GET | `/v1/audit/events/{id}` | 单条审计事件（需 `audit.read`；跨租户 id 404；无权限 403） |

- **内联 Bot 创建**：`POST /v1/bots` 省略 `harness` 时服务端默认 `{}`（空工具/空 Harness 权限），
  不是 400；创建事务同时给创建者写 `bot` `owner` relation，因此非超管创建者可以立即读取、
  管理并签发该 Bot 的第一把 key。普通创建（`profileId`）与内联创建共用这一默认。
- **Bot 硬删除（change `keel-bot-delete`, issue #66）**：`DELETE /v1/bots/{id}`（`bot.manage` +
  owner relation）返回 200 `{botId, deleted:true}`；同事务删除 `resource_relations` 并级联
  API key、project members、bot sandbox grants，释放无人引用的图片头像 blob。历史 Session
  保留，Profile/Role 不再被外键阻塞、可由原路由删除。Bot 仍拥有 Sandbox 时回 409
  `bot_owns_sandboxes`，TeamBot roster 仍点名该 Bot 时回 409 `bot_in_team_roster`，两者
  均不落库。无权限、未知或跨租户 id 统一回 403 `missing_relation`（不泄露存在性）；只有
  已授权后行被并发删除时才可能 404。Sandbox/roster 写者与删除共享 Bot 行锁，删除先提交时
  写者失败，不会留下悬空引用。
- **Bot 媒体模型（change `keel-bot-media-models`，PR1）**：`POST /v1/bots` 与
  `PATCH /v1/bots/{id}` 接受可选 `media: {image?: {providerId, modelId}, video?: {...}}`，
  与 `defaultModel` 并列为执行事实（不是权限，不影响 Harness 收窄）。缺省/`null` 保持不变；
  `media` 对象整体替换整个文档：未出现的家族被清除，`{}` 清空整字段，家族内 `""` 成对
  出现清除该家族，半引用 400（`incomplete_model`）。要清一个家族而保留另一个，请求需在
  同一对象中给出另一个家族的完整引用。接了模型目录时，请求写入的引用必须 provider
  可见、`executable` 且 `selectable`、模型存在、family 匹配（`image`/`video`）、`enabled`
  且 `executable`，否则 400（`missing_model` / `invalid_model_family` /
  `model_not_executable`，字段路径 `media.image`/`media.video`）；未接目录只做形状校验。
  校验只覆盖请求实际写入的家族：settings 变更后的存量引用不阻塞改名/harness/
  defaultModel/归档（运行期 fail-closed 属 PR2）。未设置时响应与 `keel bot show/list
  --json` 都不出现 `media`；CLI 无法从空家族补全的半引用在本地报 `incomplete_model`
  （exit 2），不会静默清除。provider 删除保护同时扫描
  `media.image`/`media.video`。运行时路由（`mediawiring`）与视频 wire、artifact 读回
  分别属于后续 PR，本次不改。
- **board actor**：board 协议只有 `person`/`agent` 两种 actor；service key 目前映射为
  `person` actor（账号 ID，无 Bot profile），不是 Bot。若未来 board 需要独立机器 actor 种类，
  应另立协议变更，不在本 change 内伪装成 Bot。

旧 `/v1/agents`、`/v1/teams` 已删除（404，不重定向/不设别名）。

#### 账号级服务密钥（change `keel-account-api-keys`）

- **形状与绑定**：`keel_svc_<32 字节 base64url>`。key 绑定 `(tenant_id, account_id)`，
  **不绑定 Bot**；认证后的 principal 没有 `BotID`，有效权限只来自该账号的直接授权与权限组并集，
  不做 Bot Harness 收窄，且 `IsSuperAdmin=false`（即使账号行被标记也不继承部署权力）。
  与 `keel_bot_` 完全分离：Bot key 仍绑定 `(account, bot)` 并受 Harness 收窄。
- **谁能用**：只有**人类浏览器会话**可以签发/列出/吊销账号级 key；Bot key 与账号级
  service key 即使持有 `account.manage` 也一律 403（`human_session_required`），否则机器凭据
  可以铸造/管理自己 Harness/账号范围之外的凭据。只有 `kind=service` 账号是目标；
  `kind=bot` 走 `/v1/bots/{id}/keys`，`kind=human` 用密码。管理接口需要
  `account.manage`，并受租户与目标账号边界约束。
- **一次性明文**：签发响应返回 metadata + `plaintext` + notice；列表只返回 `keyId/prefix/label/
  createdAt/lastUsedAt/revokedAt`，不返回明文或 hash。`POST /v1/accounts` 对 `kind=service`
  支持 `issueKey: true`：账号、首个 key、`account.created` 与 `account_key.issued` 在同一事务提交；
  失败全部回滚，可用同一用户名重试。`issueKey` 对 human/bot 拒绝。
- **生命周期**：轮换＝签发新 key 再吊销旧 key；吊销幂等且下一次请求立即 401。禁用账号使该账号
  所有 key 401（无需逐把吊销），重新启用后未单独吊销的 key 恢复；删除账号级联删除 key 行。
  `last_used_at` 单调更新，写入失败不阻断认证。service 账号是 key-only：密码登录与密码重置
  （HTTP 与 `keel admin reset`）都拒绝；`POST /v1/accounts` 也不会给它设置密码。
- **SQLite 跨文件索引**：SQLite 每个租户一个文件，`key_hash` 的唯一约束在文件内；单独的 key
  签发（`CreateAccountAPIKey` / `CreateAccountAPIKeyAudited`）在写入前显式预检已初始化租户文件；
  账号+首 key 的原子创建（`CreateAccountWithAPIKeyAudited`）只依赖目标租户文件内的唯一约束；
  认证时扫描同一目录。单进程是支持形态；多进程共享同一文件集不在保证内。
- **审计**：`auth_events` 的 `account_key.issued` / `account_key.revoked` 记录 actor、目标
  account、key id、display prefix 与 label；不落 plaintext/hash。记录页把
  `account_key.*` 归入「账号」事件并显示「签发/吊销账号密钥」，凭据形状的 detail 仍走 redaction。
  超管在 `issueKey` 创建中的 `superadmin.action` 与账号、key 同事务写入；审计失败则一起回滚。
- **UI**：新建账号的「服务」成功面只显示一次 `keel_svc_...`，关闭后不可回读，只能在账号安全页
  重新签发；「精灵」改用 `POST /v1/bots` inline account+persona 创建真实 Bot，再用
  `/v1/bots/{id}/keys` 签发 Bot key；key 步骤失败时明确说明 Bot 已建但无 key 并可重试，不伪造成功。
  账号安全页的「服务密钥」面板提供签发/列表/吊销与加载、空、错、权限不足、成功五态；切换账号
  清空上一账号的 key 元数据与明文。
- **Alpha 零兼容**：本 change 只新增 `account_api_keys` 表（PG 与 SQLite tenant v14）和
  `keel_svc_` 形状，不保留旧凭据迁移垫片；已有 `keel_bot_` 行、路由和 Harness 语义不变。

错误映射：401 未认证 / 404 不存在 / 409 冲突 / 429 限流 / 501 seam 未接线 / 502 子代理或后端失败 / 503 排空中。

取消的语义：kernel 的 run 行按失败终态结算（attempt 不自动重跑），产品的 `runStatus` overlay 记 `cancelled`；重复 cancel 在同一进程生命周期内幂等（重启后按 durable 终态回答）。

#### Lens 域权限键（change `keel-lens-domain-keys`）

Keel 不存数据源、标书或报告；它只为消费方产品（首个调用方是 Lens）提供五个可分别授予的
permission-key，让「读 Lens 域数据」与「改 Lens 域数据」能分开表达。Owner 2026-12-08 已定
D1=1a（source 拆 read/manage）、D2=2a（bid 拆 read/manage）、D3=3a（handoff 独立成键）。

| key | display name | risk | relation | scopes |
| --- | --- | --- | --- | --- |
| `source.read` | Read data sources | normal | 无（`RelationNone`） | tenant / all |
| `source.manage` | Manage data sources | high | 无（`RelationNone`） | tenant / all |
| `bid.read` | Read bid projects | normal | 无（`RelationNone`） | tenant / all |
| `bid.manage` | Manage bid projects | normal | 无（`RelationNone`） | tenant / all |
| `report.handoff` | Hand off reports | high | 无（`RelationNone`） | tenant / all |

- **语义**：`source.read` 覆盖数据源列表、探测策略与探测历史的读；`source.manage` 覆盖创建与
  probe/verify/revoke/collect/use/health 这些改动作。`bid.read` 覆盖标书项目、分析、评审、响应
  与导出的**读**；`bid.manage` 覆盖创建、分析、评审与响应草稿这些写动作。`report.handoff`
  是把报告交接给外部/其它系统的动作，与读取、签核、发布并列。
- **`bid.read` 的导出必须是纯读（Lens 侧义务）**：`export` / analysis 的 GET 不得触发分析计算
  落库或任何持久化副作用。Lens 现行 `GET /api/lens/bid/projects/:id/export` 在分析缺失时会
  `analyzeBid` 并 `putAnalysis`，这是写行为，与本键的只读语义冲突；消费方 MUST 改为纯读，
  未分析项目的导出返回 404/409（不可用），分析写入只能经 `bid.manage` 的 `POST /analyze`。
  Keel 只提供键与契约，不在本仓实现该路由。
- **风险理由**：`source.manage` 与 `report.handoff` 为 high——前者能撤销或更换消费方数据源的
  凭据路由，后者把结论交给组织外系统；`bid.manage` 为 normal——它是产品内的项目写动作，与
  既有 `board.write` 同级；两个 read 与既有 `report.read` / `account.read` 同级的 normal。
- **五键互不蕴含**：`source.read` 不授予 `source.manage`，`bid.read` 不授予 `bid.manage`，
  五个键之间以及它们与 `session.read` / `report.read` / `report.signoff` / `report.publish`
  之间都不推导。测试逐键授予并断言其余键仍为 `missing_grant`。
- **授权模型不变**：部署超级管理员由 `Authorize` 短路持有全部 key（含这五个）；普通账号默认
  没有，必须由持有 `account.permission.grant` 且满足 `grant ⊆ own` 的管理员逐项授予；内置
  `tenant-admin` 预设经 `allKeysAt(ScopeTenant)` 自动覆盖，种子与 Owner Bot Harness 枚举
  `access.Keys()/All()` 同样自动跟随。
- **无资源关系**：数据源、标书与报告都属于消费方产品，Keel 没有它们的 relation tuple，所以五键
  都是租户级动作（`RelationNone`，scope 闭集 `tenant | all`）。单对象粒度由该产品自己的 ACL
  判定，Keel 只回答「这个账号是否被授予这类动作」。
- **覆盖率门**：Keel 路由目录没有这五个 key 的真实入口，因此它们以 unused-key **警告**出现
  （警告不使 gate 失败）；不得伪造 Keel 路由或删除该门。`report.handoff` 与三个报告键一样，
  Lens 的 handoff 路由自己判定该键。

#### 报告读取/签核/发布权限键（change `keel-report-read-key` + `keel-report-signoff-publish-permissions`）

Keel 不存报告，也不定义报告状态机；它只为消费方产品（首个调用方是 Lens）提供三个可授权的
permission-key，让「查看」「内部签核」「对外发布」能分别授予。第四个报告键 `report.handoff`
（交接给外部/其它系统）见上一节 `keel-lens-domain-keys`，它与这三个键同样互不蕴含。

| key | display name | risk | relation | scopes |
| --- | --- | --- | --- | --- |
| `report.read` | Read reports | normal | 无（`RelationNone`） | tenant / all |
| `report.signoff` | Sign off reports | high | 无（`RelationNone`） | tenant / all |
| `report.publish` | Publish reports | critical | 无（`RelationNone`） | tenant / all |

- **为什么拆三个键**：读是可见性；签核是内部审批（`awaiting_signoff → signed`）；发布把结论
  送出组织（`signed → published`）。三个动作互相独立：拿到读权限不得因此能审或能发；
  只授予签核的 reviewer 也不得因此获得发布。拆键让「能看不能审」「能审不能发」都成为
  可表达的状态。
- **授权模型不变**：部署超级管理员由 `Authorize` 短路持有全部 key（含这三个），不需要任何
  grant；普通账号（含 reviewer）默认没有，必须由持有 `account.permission.grant` 且自身满足
  `grant ⊆ own` 的管理员逐项授予；没有新的身份类型，也没有预设的 reviewer 默认权限。
- **无资源关系**：报告属于消费方产品，Keel 没有它的 relation tuple，所以三键都是租户级动作
  （`RelationNone`，scope 闭集 `tenant | all`）。它们不能表达「只看/只签某个人的报告」；
  单报告粒度（如有）由该产品自己的 ACL 判定，Keel 只回答「这个账号是否被授予这类动作」。
- **审计与覆盖率门**：授予/撤销走既有 `permission.grant` 审计。Keel 路由目录没有这三个 key
  的真实入口，因此权限覆盖率门把它们列为 unused-key **警告**（设计如此，警告不失败），
  不得为过关伪造 Keel 路由或删除该门。
- **Alpha 零兼容**：这是纯增量；既有 key、内置组、grant 表与审计语义均不改。

## 3. 扩展面（`internal/harnessext`）

| 能力 | 契约 |
| --- | --- |
| 插件 | **进程内声明式契约**（`harnessext.Plugin`，`internal/harnessext/plugin.go:89`）：`ID/Version/Provides/Requires/Tools/Hooks/Triggers/Effects/Start/Stop`；依赖拓扑激活（缺依赖 `PENDING` 可见）、反序卸载（hook 订阅/触发器/effects 精确撤销，无残留）、`generation+1`、工具重名 fail-closed（第二个插件 `FAILED`）；装配结果经唯一 sink 发布给模型工具集（`cmd/keel/serve.go` 用 `rt.RefreshProductTools`）。web 设置 › 插件（`web/src/screens/settings.tsx:1148`）渲染该装配面。**已实现**：`plugin.yaml` 包格式与加载（`internal/pluginpkg/manifest.go:142-170`、`internal/pluginpkg/package.go:74`）；生命周期 `Install/Enable/Disable/Uninstall/Update`（`internal/harnessext/plugin_manager_ops.go:504`、`:656`、`:778`、`:817`、`:987`；卸载需先 disable）；API `GET /v1/plugins`、`POST /v1/plugins/install`、`GET /v1/plugins/audit`、`POST /v1/plugins/{id}/{enable,disable,uninstall,update}`（`internal/harnessapi/plugins.go:56-62`；审批 202 → 带 decisionId 重试 201）；sidecar 装载（`internal/harnessext/plugin_sidecar.go:22-53`）；权限边界（`permissions.tools` 经 `Manager.InvokePluginTool` 强制、sidecar env 白名单强制、审计写 `plugin_audit`；**net/secrets 的 gate 已就绪但生产未接线**——`NewPermissionedBroker` 仅测试调用，勿当作已强制）与 webview UI 托管 `/plugins/<id>/*`（`cmd/keel/plugins_ui.go:17-40`，仅 enabled；`/plugins/` 走真实 cookie 会话鉴权，tenant 来自 principal 而非请求头，未登录 401；纯 chunk 包按 `contributes[].entry` 托管声明的入口）+ `keel.plugin.*` 桥（`internal/harnessapi/plugin_bridge.go:1-13`）；创造模式 `keel.creation` 默认启用（`internal/pluginpkg/builtin/keel.creation.yaml:1-17`）。**租户与创造闭环（keel-creation）**：install/state/audit 全部按 tenant 过滤（manager 绑定一个 tenant，跨租户 404）；`plugins(tenant_id,id)` 与 `plugin_audit.tenant_id NOT NULL` 无部署级写入路径；catalog → scaffold（含 extensibility.json/EXTENSIBILITY.md/Native chunk）→ validate（字段级 fail closed）→ 审批（绑定 id/来源/hash/version/permissions/slots，bot 不能自答，install/remove 需 lifecycle key）→ install（同包幂等，ExpectedHash 校验）→ list/render metadata → remove（零残留）已闭环；旧部署级插件行/审计在 serve 启动时 adopt 到 `KEEL_SERVE_TENANT`。**部分**：`permissions.fs` 只声明、不中介（`internal/harnessext/plugin_permissions.go:19-56`）；sidecar 只接受 `tool_provider` 连接、`health` 不在 tool surface；web 客户端安装/更新卡未接线（`web/src/screens/plugins.tsx:3-12`），插件页只落了五态/无权限/TUI 显式降级。**Deferred**：`agent_backend`（OAR）sidecar（`plugins/keel.oar/plugin.yaml:1-10`）；创造模式真实浏览器 E2E 与逐步截图（G8 视觉验收）。 |
| GET | `/v1/triggers`、POST `/v1/triggers/{id}/fire` | 触发器审计与手动/签名触发（幂等键；签名头见 §3.3）；fire 以 trigger 的 `botId` 创建 Bot-owned Session，`created_by` = 调用者 |
| GET/POST/PATCH/DELETE | `/v1/triggers`、`/v1/triggers/{id}` | 动态触发器 CRUD（keel-trigger-crud，§3.1.1）：创建 201、更新 200、删除 204；读 `trigger.read`、写 `trigger.manage`（矩阵 tenant-key）；`tenantId`/`owner` 由服务端决定，owner 恒为 `api` |
| Sub-agent | `agent` 聚合工具的 `spawn` action：独立子会话 + 结构化结果 `{status,summary,artifacts,usage}` + 预算（turns/tokens/timeout）；父会话经 `parentSessionId` 可查 |
| Hooks | 闭集：`subagent.started\|finished`、`trigger.before\|after`、`turn.started\|finished`、`decision.opened\|answered`；有界异步队列，不阻塞账本，失败可见 |
| 审批 | decision 原语：open/wait/timeout/cancel + 答案 journal；durable 在 tasks 行 |
| Partials | token 级旁路：进程内 hub → SSE `event: partial`（无 `id:`，不进事件表，不重放） |

### 3.1 触发器交付语义（W10）

- **HMAC（webhook）**。`TriggerSpec.WebhookSecret` 是每个触发器的 HMAC-SHA256 密钥
  （至少 16 字节），`json:"-"`，绝不进入 `GET /v1/triggers`、插件快照或日志；生产用
  `WebhookSecretEnv` 指向环境变量（内置示例：`KEEL_EXAMPLE_WEBHOOK_SECRET`），注册时解析一次。
  签名覆盖**原始 body 字节**，canonical 为：

  ```
  v1\n<tenantId>\n<triggerId>\n<timestamp>\n<idempotencyKey>\n<rawBody>
  ```

  请求头：`X-Keel-Timestamp: <unix 秒>`、`X-Keel-Signature: sha256=<hex>`；
  另有 `X-Keel-Webhook: 1`（可省略，出现签名头即按 webhook 处理）。
  时间戳必须在 `webhookToleranceSec`（默认 300s，上限 86400s）内，签名用
  `hmac.Equal` 常量时间比较。
- **fail-closed**。未配置 secret 的 webhook 触发拒绝一切签名投递（403）；缺失/错误/过期签名
  返回 401。两者都写审计 `status:"rejected"`，错误只带类别（`missing_timestamp` /
  `stale_timestamp` / `bad_signature` 等），不带 secret 或收到的签名。手动 fire 是已认证的
  运维动作，不需要签名。
- **去重**。幂等键仍是唯一身份：同键并发按 key 串行化，进程内重复投递返回
  `deduped:true` 并审计 `status:"deduped"`；跨重启由 kernel 的 requestId 去重，返回
  `fired + deduped:true`。重复投递不会产生第二条 `user.message`。
- **漏跑补偿**。`trigger_state(tenant_id, trigger_id, last_scheduled_at, ...)` 持久化
  “已处理的最新计划窗口”。重启/注册时按该游标计算 `(last, now]` 内错过的窗口：
  只补 `catchUpLimit`（默认 3）个**最近的**窗口，且不早于 `catchUpWindow`（默认 24h）；
  更老的窗口合并跳过，审计 `status:"skipped"` 并记录 coalesced 数量。补跑使用与正常计划相同
  的稳定幂等键 `sched:<id>:<unix>`，所以即使补偿重复也不会二次提交。停机会话恢复不会
  产生风暴；上限内仍失败的窗口由审计可见。
- **关闭排水**。`Close` / `CloseContext` 先停止接收新 fire 并关闭调度器，再在调用者的
  teardown budget 内（无 deadline 时上限 5s）等待在飞 fire 及其 `saveCursor` 完成，之后才取消
  引擎上下文（`saveCursor` 的 context 派生自它，先取消会丢掉已提交 fire 的游标窗口）。
  预算内完成的 fire 其游标窗口落库，重启不重放；预算耗尽仍在运行的 fire/游标写被抛弃并
  记录（`AbandonedJoins` 计数 + `trigger fires abandoned after the teardown budget` 告警），
  不再无界等待。`saveCursor` 本身失败仍是 warn-only（fire 已提交，kernel requestId 保证幂等）。
- **并发上限**。`maxConcurrent`（默认 1）限制同一触发器同时在飞的 fire。超限返回
  `ErrTriggerBusy` → HTTP 429 + `Retry-After: 1`，审计 `status:"throttled"`；不排队，
  因为无界队列会把过载隐藏成延迟。同幂等键的重试先等待该键的首次 fire，再走去重分支，
  不会被当作超限。
- **初始任务卡**。一次成功 fire 在提交 `user.message` 后立即调用
  `tasklog.EnsureCard`，返回 `taskCardId` 并写审计；失败不回滚已提交的回合，而是返回
  `taskCardError`/审计字段（首次工具调用仍会懒创建）。满足 task-log「会话起步即有卡」。
- **观测**。`GET /v1/triggers` 的每个条目带 `fires/failures/dedupes/throttled/rejected/skipped`、
  `inFlight`、`webhookConfigured`、`lastScheduledAt` 与最近 20 条审计（fired/failed/deduped/
  throttled/rejected/skipped）。

### 3.1.1 动态触发器 CRUD（keel-trigger-crud）

产品（如 omni-v2 BFF）持有自己的 schedule 文档，通过本面把文档投影成 `TriggerSpec`。

| 方法 | 路径 | 成功 | 失败 |
| --- | --- | --- | --- |
| GET | `/v1/triggers` | 200 `{"triggers":[…]}`（调用者租户切片） | 503 未接线 |
| GET | `/v1/triggers/{id}` | 200 `{"trigger":…}` | 404 缺失/跨租户 |
| POST | `/v1/triggers` | 201 `{"trigger":…}` | 400 形状/校验，409 重复 id |
| PATCH | `/v1/triggers/{id}` | 200 `{"trigger":…}` | 400 未知字段/非法值，403 非 `api` owner，404 缺失/跨租户 |
| DELETE | `/v1/triggers/{id}` | 204 | 403 非 `api` owner，404 缺失/跨租户 |
| POST | `/v1/triggers/{id}/fire` | 200 `{"result":…}` | 见 §3.1（404/409/403/400/401/429/502） |

- **权限**：读 `trigger.read`，写（create/patch/delete/fire）`trigger.manage`；触发器是租户全局资源
  （无 relation tuple），矩阵模式为 tenant-key，授权必须到 tenant/all 作用域。
- **创建体**：`TriggerSpec`，未知字段 400；`id`/`kind`/`prompt`/`botId` 必填；`id` ≤128 字节且只含
  字母数字与 `._-:`（路径段与幂等键都安全）；`schedule` 由 kind 决定（interval = Go duration ≥1s，
  cron = 5 段，webhook 可空且 PATCH 不许写）。`tenantId` 被覆盖为 `X-Tenant-ID`，`owner` 固定 `api`。
  校验只走引擎 `RegisterContext`，与启动/插件路径同一实现。
- **更新**：闭集 `enabled/schedule/prompt/catchUpLimit/maxAttempts/maxConcurrent`，空体 400，
  非正上限 400。先按当前 spec 副本应用字段、**提交前**完整校验（含 Bot 解析）；失败则旧注册原地
  不动（无需先删后建），成功则一个临界区内换 runtime、停旧调度器、起新调度器。`id`/tenant/`botId`/
  `kind`/`owner` 不可改；观测历史（fires/failures/审计/cursor/lastStatus）随定义迁移，在飞 fire 的
  审计落回存活定义（`successor` 链）。
- **owner**：只有 `owner=api` 可 PATCH/DELETE；插件/builtin 注册可读不可写（403 `trigger_read_only`）。
- **无持久化**：Keel 不存定义。BFF 拥有文档并在重启后重注册；`trigger_state` 仍只是 catch-up 游标，
  不会复活已删除的定义。
- **密钥**：`WebhookSecret` 保持 `json:"-"`；创建体给不出值（服务端清空），只认 `webhookSecretEnv`；
  所有 CRUD 响应只报告 `webhookConfigured` 布尔。

### 3.2 工具面授权（A4.2b1）

模型能看到的每一个工具调用都在执行前经过同一套 access 授权，HTTP 面的授权不是工具面的替代品：

- **主体**：从 Session 归属读取——Bot 所属 Account、Bot handle 与 Bot Harness 的
  `context.permissions`；有效权限 = Account grants ∩ Harness permissions。Role/Instruction
  不产生授权。没有可解析主体（无主 Session、禁用账号、归档 Bot）一律拒绝。
- **key**：每个工具/action 在代码内唯一 registry 声明 required key（`internal/toolsurface`）。
  read/write/edit → `file.*`；bash → `shell.exec`；tasks → `task.read|write`；
  mcp → `mcp.use`；skills 读 → `skill.read`、库写 → `skill.manage`；agent → 目标 Bot 的
  `bot.invoke`；approve → `approval.read|write`；notify → `notification.read|write`；
  creation 的 catalog/scaffold/validate/list → `plugin.invoke`，install/remove → `plugin.lifecycle.*`；媒体 → `media.invoke`；decision → `decision.ask`；视觉 grounding → `vision.ground`。
  插件发布的工具按 `plugin.invoke` 授权。未知工具/未声明 action/未登记 key 是装配错误。
- **资源**：Session 级工具以当前 Session 为资源；`agent` 的 spawn/fork/resume 以目标
  Bot（顶层 `botId`、`selection.botId`、子 Session 所属 Bot 的并集；未命名时为本
  Session 的 Bot）为资源，每个目标都要 `bot.invoke` 并各自写 `bot.invoked`；带
  `sessionId` 的参数以该 Session 为资源（跨 Session 通知读取另需 `session.read`）。
  文件目前没有 per-file 关系元组（见 tasks A4.2b 登记），以所属 Session 为资源边界。
- **captain → member**：父级必须对目标持有 `bot.invoke`；撤销后下一次调用即 403。HTTP 的
  `botId`/`selection` 子代理路由走同一检查，旧路径不是旁路。子 Session 继承父 Bot 归属，
  但每次调用按**自己**的 Account ∩ Harness 判定，不做调用链交集。
- **失败语义**：无 access seam、无 principal、授权源读取失败、invoke 审计写失败均 fail
  closed；工具错误只告诉模型缺哪个 key/reason，不透露资源是否存在。
- **审计**：拒绝写 `permission.denied`（含 key、reason、资源类型）；接受的 `bot.invoke`
  写 `bot.invoked`（调用者、被调用 Bot、Session、结果）。

### 3.2.1 sidecar 可信调用上下文（`plugin-trusted-context`）

插件工具的工具面授权（3.2）在宿主内完成后，sidecar 调用还要把「是谁在调用」以不可伪造的
形式交到进程外。契约见 `internal/plugincontext` 与 PLUGIN-EXTENSIBILITY §4.1：

- 宿主在 `toolauth` 判定通过后（工具 Execute 阶段）重新从 Session 归属解析主体，用
  `KEEL_SECRET_KEY` 经 HKDF 派生的 HMAC 密钥签发 `keel.invocation`，放进 `tools/call` 的
  `_meta`。sidecar 的 `capabilities.trusted_context` 是激活期协商项；声明了
  `trusted_context.tools` 的插件在没有该能力时激活失败（`ErrPluginTrustedContext`），不会退化
  成只传参数。
- 模型参数里的 `_meta`（大小写变体）与 `keel.invocation`（分隔符变体，任意深度）被类型化
  拒绝；裸 `meta` 是普通字段。身份键在任意对象深度剥离。审计行
  `plugin_audit action=invoke` 记录 tenant/Bot/account/session/toolCallId/plugin/tool/trusted/
  reason，不记录信封或签名。
- trusted 工具目前只在模型 run 路径可用（runner 盖 `ToolRunScope`）；插件 UI 桥 / 聊天命令
  经 `Manager.InvokePluginTool` 调用时没有 scope，会以 `no_principal` 拒绝。legacy 工具不受限。
- sidecar 结果返回前会清除其中的 `keel.invocation`/`_meta`、完整信封对象与已知 sig/nonce；
  图片/音频 data 的常见 base64 编码也会解码后清洗。模型看不到宿主信封。
- 权限 key 仍是 3.2 的封闭 registry：清单只能收窄信封里的有效 grant，运行时不能新增 key；
  Lens SourceAccount / BU profile 等资源 ACL 留在插件内，用可信 principal 判定。
- 校验回调 `POST /v1/plugin-context/verify`（loopback + service secret，token 一次性）由
  `plugincontext.VerificationService` 提供。`keel serve` 在插件 Boot 前绑定独立的
  `127.0.0.1:0` 监听器，把 URL/service secret 以宿主值注入声明了
  `KEEL_PLUGIN_CONTEXT_URL` / `KEEL_PLUGIN_CONTEXT_SECRET` 的 sidecar 环境，并在产品层关闭时
  最后关闭该监听器；审计写真实 `plugin_audit`（`action=verify`），不挂产品 mux（产品面要求
  edge 用户主体）。

### 3.3 Session 执行绑定（A4.2b3a）

- **归属**：`sessions.bot_id` / `team_bot_id` 是归属事实；`account_id` 由 Bot 的 Profile
  派生，`created_by_account_id` 记录发起人。Session 创建后归属不可被输入改变；旧 `bound_*`
  投影列已删除。无 Bot 归属的旧 Session 不进入运行（fail closed）。
- **选择事实**：输入的 `selection` 只接受 `botId` / `teamBotId`；旧 `agentId`/`teamId`
  是未知 key（400），不静默回退。未带选择时按 Session 归属的 Bot 解析；带其他 Bot 的选择
  只改变该尝试的 prompt/tools（委派子 Session 保留父 Bot 归属）。
- **Prompt**：`Role.Instruction` + `Harness.Context.Instruction`（去重、Role 在前）。
- **工具**：`Harness.Tools` 是白名单；实际工具面 = 部署 registry ∩ 白名单，空列表不授予
  任何工具（不是“继承全部”）。
- **模型**：`Bot.DefaultModel` 只在输入未指定模型时生效；Run 快照记录实际模型。
- **TeamBot**：Mission + Roster；roster 的 `captain` 是有效 Bot，成员列表注入 captain
  prompt；TeamBot 不拥有 Session、不授予权限。
### 3.4 触发器归属（A4.2b3a 补片）

- **归属**：每个 `TriggerSpec` MUST 带 `botId`；注册（插件装配）时校验 Bot 存在、未归档且
  属于 trigger 的 tenant。没有 `botId` 的 trigger 不注册；部署没有 Bot 归属 seam 时 fire
  fail closed（503），绝不创建无主 Session。
- **fire**：`TriggerEngine.Fire` 先解析 Bot → 用 `store.CreateOwnedSession` 在同一事务写
  Session、`bot_id/account_id/created_by_account_id` 与 owner 关系 → 再提交 `user.message`。
  输入的 `selection` 事实写 `{"botId": ...}`，与 Session 归属一致；attempt 因此按该 Bot 的
  Account ∩ Harness 解析 prompt/tools/model。`team_bot_id` 为空（Bot 触发器不是 TeamBot 启动）。
- **created_by**：手动 fire 记调用者 Account；`schedule` / `webhook` 记 Bot 自己的 Account
  （无人值守的 service actor）。审计条目同时记录 `botId` 与 `createdByAccountId`。
- **tenantless trigger**：manual/webhook 注册可以不带 tenant；它的 `botId` 在 fire 时按调用者
  tenant 解析，不存在跨租户或部署级全局 Bot。`interval`/`cron` 必须有 tenant，注册时即校验。
- **拒绝语义**：Bot 缺失/跨租户 → 403；Bot 已归档或 pinned Session 归属冲突 → 409；不落
  Session、不写 turn，审计记 `refused`。修复 Bot 后同一幂等键可重试。
- **示例插件**：`keel.example` 只在配置了 `--example-bot-id`（或 `KEEL_EXAMPLE_BOT_ID`）时声明
  trigger；先创建 Bot，再以该 Bot 启动 `keel serve`，`POST /v1/triggers/keel.example.ping/fire`
  才会以该 Bot 身份起 turn。未配置时示例插件只加载工具/hook，不注册 trigger。

### 3.5 super-agent 工单/调度（keel-collab-superagent）

super-agent 是一种协作 mode（orchestrator/worker 角色），不是 Bot kind。默认关闭；配置后
`keel serve` 装配 Source → Ticket → Assignment → Worker Session 主链路并启用 `superagent`
mode：

部署拓扑只来自项目 `keel.toml`（不读 `KEEL_SUPERAGENT_*`，设置会被 CLI 拒绝）：

```toml
[modules.superagent]
enabled = true                 # 默认关闭
source = "github"              # github | fixture
repo = "owner/name"            # github 必填
token_env = "SUPERAGENT_TOKEN" # github 必填；环境变量名，不写明文（无 GITHUB_TOKEN 回退）
# initial_cursor = ""          # 空=首次轮询只建立基线，不回放仓库历史
orchestrator_bot = "orchestrator"
worker_bot = "worker"
# allowed_actors = ["alice"]   # Source actor id/login 允许列表
interval = "30s"
slots = 2
human_slots = 1
# orchestrator_session = "<uuid>" # 空=按 tenant+Bot 派生稳定 session id
```

super-agent 使用 core mount 的 `superagent` 命名空间：SQLite 默认
`<control>.superagent.db`（PostgreSQL 的 `keel_superagent` schema 已随 #749 删除）。接管旧文件
时在 mount 上写 `[storage.mounts.namespaces] superagent = "..."`；需要独立 mount 时用
`keel storage bind superagent <mount>` 改绑（写 core store 的 `storage_bindings`，
重启后生效）。`[modules.superagent] sqlite_path/schema` 是已删除的旧键，启动会报错并指向
`keel storage bind superagent`；`namespaces.superagent` 只用于接管旧文件。

旧 super-agent 看板已删除：`GET /v1/superagent/tickets`、`GET /v1/superagent/attention`、
`POST …/resume|stop`、`POST /attention/{id}/answer` 及 pending retry/dismiss 均为 404；
super-agent 的 Ticket/Assignment/Attention 仍经 board 适配器镜像，board 命令桥在进程内调用
`AnswerAttention`/`ResumeTicket`/`StopTicket`，不依赖这些 HTTP 路由。仅保留 worker 的
report/ask 两个 HTTP 写入口。

Worker Bot 的 Harness 是工具白名单：要使用模型侧 `report`/`ask`，需在 `harness.tools` 中授予
这两个工具，并在 `harness.context.permissions` 中授予 `task.write`（与 HTTP worker 路由同一
边界）；启动时缺项会打印 warning，不会静默假定已授权。

工单、派工、订阅、Source 游标、Outbox 与 Host 的 session index 落在 `collab_*` 表（全部带
`tenant_id` 并启用 RLS）；`owner_session_id` 是 WorkItem 的持久列，重启后仍可派工。启动时
会把上一进程遗留的 active worker 标记中断，`Recover` 依据 collab index + runner/run 实际状态
失败旧 Assignment 并重派。Worker 仍通过 subagent Host 创建自己的 Session；Ticket/Assignment
层级不消耗 sub-agent depth。

首版生产写入口是 HTTP：worker report/ask 与 operator answer/resume/stop。Source 评论在
policy 允许且恰好一个 open Attention 时按选项/自由文本作答；不可信评论只能作为 thread context，
不能 resume blocked Ticket 或启动 worker。看板按 `updated_at DESC` + `work_item_id` 稳定
tie-break 返回，`limit` 截取最新头部；Ticket/Attention 的成功写（accept/attach、report、ask、
answer、resume、stop、recover/reconcile/expire）发布 `superagent` SSE invalidation，
失败/拒绝路径不发布。worker 同时有模型侧工具（4.5）：

- **工具入口**：启用模式时 `report`/`ask` 作为 product extra tool 追加到工具面（不属于恒定
  11 个 builtin，所以默认部署的清单哈希不变）；`report` 的状态是
  `progress|waiting|ready|blocked|failed|dropped`，`waiting` 必须带一个仍为 open、且
  assignment/session 都属于调用者的 `attentionId`（已答/超时/他人的 Attention 拒绝）；`ask`
  的问题回到 Ticket 的 Source thread，答复以新 turn 投递。
- **上下文解析**：工具只读 `RunScope` 的 tenant/session，再经 durable `collab_session_index`
  找到 `mode_id=superagent` 与 `work_item_id`，并要求 `collab_assignments` 有一行
  `session_id` 恰为该会话；**schema 没有 ticketId/assignmentId 入参**，模型多传的同名字段被忽略。
  非 worker 会话（orchestrator root、普通会话、worker 的 bare sub-agent）返回
  `superagent_not_worker`；缺 run scope 返回 `superagent_scope_required`。
- **权限与审计**：沿用 `task.write`（ToolAccess 以 ambient session 为资源），operator
  answer/resume/stop 仍走独立 `OperatorAuthorizer`。`auth_events` 的 worker 行记录
  session/bot（actor）、tenant、ticket、assignment 与 action/state；不写报告 summary、
  Attention prompt 或任何正文。
- **幂等与失败**：`report` 的 `requestId`（缺省由工具调用 id 派生）与 `ask` 的 request id
  都按 assignment+session 定作用域。`report` 先落 `collab_worker_reports` 的幂等 claim
  （`audited_at`/`applied_at` 两阶段标记），重试只补未完成阶段，不重复审计或状态迁移；
  工具结果返回 claim 里已存的 `state` 与 `created`，不回显本次输入。`ask` 复用同一
  assignment/session 的 Attention；被替换 worker 复用旧 id 得到冲突，不会拿到前任的问题。
  blocked/closed Ticket 拒绝报告/新问题（`superagent_ticket_blocked` /
  `superagent_ticket_closed`），工具结果只返回本 Ticket/Assignment 的状态，不泄露其他工单。
  模型输入有硬上限：report `result` 64KiB / summary 8KiB，ask prompt 8KiB、options 20 条
  （单 option id/label/description 200/500/2KiB，总 16KiB）。已答/超时/他人的 Attention
  返回 `superagent_attention_invalid`，不改变 Ticket 状态。

CI 状态、Feishu、自动 merge、市场与完整 web 看板不在本切片。

### 3.6 协作模式内核边界（keel-collab-core）

Bot 只定义角色（身份 + 模型 + Harness）；「main-agent / sub-agent / super-agent」是协作模式
（可插拔拓扑），不是 Bot 的一种。`internal/collab` 只放模式契约与纯词汇（仅标准库 + uuid），
不知道内核、store 或 HTTP；真正的 Host 适配在 `internal/harnessext`，由 `cmd/keel` 装配。

- **单一 Host 门**：任何模式创建 Session 都经 `collab.Host`。Host 在锁内做租户/父会话/
  `bot.invoke`/槽位检查，再调用模式注册的 launcher；模式不直接持有 SessionStore 或 kernel。
- **深度是策略，不是模式**：sub-agent 的 `DepthPolicy` 支持 `LimitedDepth(n)`（部署默认 3）、
  `UnlimitedDepth()`（-1）与 `ForbiddenDepth()`（0）；父链、请求、部署三者取最小，子代理不能
  扩宽；fork 不产生委派、不消耗深度。
- **模式可组合**：super-agent 是另一种模式（工单/调度），Worker 仍通过 subagent Host 建会话；
  Ticket/Assignment 层级不消耗 sub-agent depth。未来模式只需实现 launcher + descriptor，
  不改 Host 的守卫。
- **取消/审计**：取消走 `CancelSubtree`（会话、子代理、agent cancel、预算/超时统一语义）；
  Host 的审计 sink fail-closed，拒绝也留痕且不含正文。

## 4. 与内核的接缝

- `RunControl`（`harnessext`）→ `agent.RunController` → worker：取消注册在**执行 attempt 的进程**；
  跨进程只能返回 501，不伪造成功。
- `TurnStarter`（`harnessext`）→ kernel edge commit：触发器/subagent/手动触发共用一条写路径。
- `WrapStream`/`WrapTelemetry`（`servicehost`）：partial 生产者与 turn 遥测，不碰内核。
- 摘要/取消语义见 `docs/KERNEL.md` §2「运行摘要」。

### 4.1 遥测插件（`keel.telemetry`，change keel-plugin-telemetry）

PI telemetry 契约（`internal/telemetry`，见 `docs/PI-PARITY.md` §3）形状不变；OTLP 导出是
**默认关闭**的官方插件，而不是第二个指标系统：

- **Hub seam**：`servicehost` 为每个 tenant 建一个进程级 `telemetry.Hub`，包装
  Memory/Noop 并向外注册的 exporter 有界扇出。插件在 `Start` 通过 `PluginEnv.Telemetry`
  注册、`Stop` 注销；注册可晚于服务图，`Context()`/指标按记录时读取当前 exporter 集。
- **默认不出网**：插件未启用（或 adapter 缺失/none）时，`telemetry` 配置只是惰性输入；
  不创建 exporter、不发 collector 请求，`GET /v1/telemetry/status` 显示
  `plugin_disabled` 或 `inactive`。
- **启用需审批**：`POST /v1/plugins/keel.telemetry/enable` 走既有 durable 审批；问题文本展示
  exporter、signals、endpoint host、采样和 header 名，不展示 header 值或 secret 引用。
  bundled 插件只可停用、不可卸载（`ErrPluginBundled`）。
- **有界导出**：每 tenant 独立队列（8192 spans / 4096 metrics / 2048 logs / 8 MiB），
  512 spans 或 1 MiB 或 5s 批；单 POST ≤4 MiB 自动拆分；满时丢最旧并计数。5xx/429/网络
  指数退避（429 优先 `Retry-After`，上限 60s），最多 5 次；连续 5 次失败熔断 30s，半开
  单探针；其它 3xx/4xx 丢弃该批并计数（不跟随 redirect）。已 2xx 的批次在同一 exporter
  生命周期内不重复导出。**没有持久队列**：kill -9 丢失未 flush 批次且重启不重放；唯一重复
  窗口是存活 exporter 的“已发送但响应丢失”重试（collector 需按 trace/span id 幂等）。
- **采样/脱敏/基数**：span 头采样按 trace id 确定性（子 span 继承，0 只停 traces）；metric
  不采样；log 按级别 + 独立比例（error 不受比例影响）。首版无尾采样，错误 span 不保证被
  采样。所有信号经 allowlist（见 `internal/telemetry/signals.go`），metric 标签只允许有界
  枚举，每族 1,000 / 全局 5,000 series 上限，未注册指标名丢弃。
- **故障隔离**：导出失败、队列溢出、熔断只进入计数与 `DEGRADED` 状态，绝不改变
  run/tool 结果、SSE 或 HTTP 响应；插件初始化失败是插件 `FAILED`，harness 继续可用。
- **与 `/metrics` 的边界**：`internal/metrics` 仍是固定基数 Prometheus 运维面；遥测插件
  MUST NOT 写它、不新增第二个 Prometheus endpoint、不做 remote-write。每个指标族只有一个
  owner：

| 指标族 | Owner | 命名空间/标签 | 用途 |
|---|---|---|---|
| `keel_agent_*` | `internal/metrics` | Prometheus；固定枚举标签 | `/metrics` 运维抓取 |
| `keel.agent.runs` / `keel.agent.run.duration` / `pi.ai.*` | `internal/agent`（经 `internal/telemetry` 插件导出） | OTLP；model/provider/outcome 等有界标签 | 租户内 tracing/metric |
| `keel.agent.run` / `turn` / `tool` / `compaction` span | `internal/agent` + `internal/harnessext` | OTLP traces；可带 tenant/session/run | 追踪与诊断 |
| `run.finished` / `compaction` 事件 | kernel 事件日志 | 业务事实 | 回放/汇总，不是遥测替代 |

## 5. 验收

`internal/harnessapi`、`internal/harnessext`、`cmd/keel` 均有 PG 集成测试；扩展面 E2E 覆盖
插件注册→触发→hook→subagent→取消在线 attempt。全量门禁见 `scripts/acceptance-all.sh`。
对外文档的术语纪律由 `scripts/naming-scan.sh` 扫描。
