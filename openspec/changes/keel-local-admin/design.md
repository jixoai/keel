# Design: keel-local-admin

> 本文件先记录**现状行为**（file:line，全部来自 origin/main `b737cf93` 的代码与实测），
> 再给出目标状态机、模式矩阵与"什么算本机传输"的精确定义。

## 1. 现状行为（current behavior）

### 1.1 谁在什么传输上得到什么身份

| 传输 / 模式 | 现状 | 证据 |
|---|---|---|
| `keel start`（`auth=local-only`，绑定 `127.0.0.1:13750`） | 匿名回环请求被当作 local-admin；`GET /v1/auth/session` 返回 `authenticated:true, localAdmin:true, mode:"local-only"`，**没有 token / sessionId** | `cmd/keel/start.go:189`；`cmd/keel/auth.go:225-230`（回环门）、`352-353`（映射）、`837-847`（session 文档） |
| `keel serve`（默认 `auth=required`） | 用户名+密码登录，`keel_sess_` bearer；无会话 401 / 未 bootstrap 503 | `cmd/keel/serve.go:632-633`；`cmd/keel/auth.go:324-350`、`758-788` |
| `keel serve --project` + `auth=local-only`（回环） | 同 `keel start`（匿名回环 = local-admin） | `cmd/keel/auth.go:352-353` |
| 远程请求打到 `local-only`/`off` | 主体解析前 403 `loopback_only`（Host 与 peer 都必须回环） | `cmd/keel/auth.go:227-230`、`1137-1147` |
| bot / service key | `machinePrincipal` 先于匿名回环映射；本地模式只接受回环来源 | `cmd/keel/auth.go:294-299`、`399-468` |

实测（本机二进制 + 仓库 `web/dist`）：

```
GET /v1/auth/session →
{"account":{"displayName":"Local Admin","id":"00000000-0000-0000-0000-00000000a002",
 "isSuperAdmin":true,"username":"local-admin"},"authenticated":true,
 "localAdmin":true,"mode":"local-only","mustChangePassword":false,"tenantId":"a16df7bc-…"}

GET /v1/auth/whoami → isSuperAdmin:true，permissions 全为 "all"（can() 为管理员）
浏览器首屏 → 工作区（会话列表 / composer），无登录表单
```

### 1.2 为什么 UI 今天没有登录门，却仍然不满足要求

- 首屏确实直接进入：`store.detect()` 读到 `session.authenticated` 就 `finishSignIn`
  （`web/src/data/store.ts:1008-1038`），App 的门只在 `auth() !== "ok"` 时渲染
  `LoginScreen`（`web/App.tsx:701-707`）。所以"local client 默认管理员进入"在
  **纯回环、无遗留 bearer** 的情况下已经成立。
- 但 local-admin 不是会话：`ensureLocalIdentity` 只创建账号（`cmd/keel/auth.go:1256-1284`），
  不发 `auth_sessions` 行；`POST /v1/auth/logout` 没有 session 可撤销，直接 200
  （`cmd/keel/auth.go:810-820`），下一个请求仍是 local-admin——测试把这一点写成了
  预期（`cmd/keel/auth_e2e_test.go:856-869`："Logout is idempotent in local-only mode"）。
- 切到密码账号后"不静默回弹"没有保证：密码会话的 bearer 会赢（`auth.go:301-308`），
  但 bearer 不在了（退出、过期、清存储）时，匿名回环兜底会静默变回 local-admin；
  本地模式里没有"已显式切换"的持久事实。
- `web/src/data/identity.ts:717` 解析了 `localAdmin`，但全仓没有任何消费点
  （`grep -rn localAdmin web/src` 只有类型与 parser），所以 UI 无法标注本机身份，
  也没有"以本机管理员继续 / 切换账号"的显式入口。

### 1.3 天然本机/远程的判定规则（保持不变）

"本机传输"的唯一定义 = 三件事同时成立：

1. 监听地址本身是回环：`validateAuthBinding` 拒绝非回环 `addr`（`cmd/keel/auth.go:81-96`），
   `validateListener` 在 `net.Listen` 之后复核真实 listener（`auth.go:100-109`）；
2. 请求的 `Host` 是 `localhost` 或回环 IP（`loopbackHost`，`auth.go:1183-1197`）；
3. TCP peer 是回环 IP（`loopbackRequest`，`auth.go:1137-1147`）。

转发头（`X-Forwarded-*`/`Forwarded`）从不被信任，也不是本机证据
（`cmd/keel/auth.go:943-953` 的注释与 `auth_test` 均如此）。native（NSH）与同机浏览器
都走 `http://127.0.0.1:13750`，因此都属于"本机"；远程 Web 永远不满足 1/2/3。

## 2. 目标状态机（local-only / off）

```
                     POST /v1/auth/local-session
        ┌───────────────────────────────────────────────┐
        ▼                                               │
   ┌─────────┐   POST /v1/auth/logout (reason=logout)   │
   │ enabled │ ──────────────────────────────────────► │
   │ (默认)  │   POST /v1/auth/login  成功               │
   └─────────┘   (reason=password_login)                │
        │                                               │
        │ 匿名回环 = local-admin（兼容 CLI / 现有客户端） │
        ▼                                               │
   ┌──────────┐  匿名回环请求 → 401；GET /v1/auth/session │
   │ disabled │  authenticated:false, localEntryAvailable │
   └──────────┘  →true；只有显式 local-session 能恢复 ───┘
```

- 状态是**持久事实**：append-only `auth_events` 中最新一条
  `local.session.claimed` / `local.session.opted_out` 决定（默认 enabled）。
  启动时读取（`newAuthController`），进程内用原子布尔更新；重启不丢。
  这与 `must-change`、`bootstrap token` 的派生事实模式一致
  （`internal/store/auth_events.go:1-28`）。
- `enabled` 时保留匿名回环映射：这是 CLI（`cmd/keel/cli_client.go:38-40, 234`）、
  TUI、现有脚本与本机首屏的兼容面，且它本来就只对回环成立，不构成远程旁路。
- `disabled` 时匿名请求 401，但认证入口本身仍匿名可达：
  `/v1/auth/login`、`/v1/auth/logout`、`/v1/auth/session`、`/v1/auth/local-session`
  （与 required 模式的 `anonymousAuthRoute` 同形，`cmd/keel/auth.go:1387-1400`）。
- `off` 模式语义保持：它本来就要求显式 `[server] insecure = true`（`auth.go:82-84`），
  是开发模式，保留"匿名回环始终是 local-admin"，不参与 opt-out。

## 3. 会话与认证

- 新路由 `POST /v1/auth/local-session`：
  - 仅 `local-only`/`off`；`required` → 409 `local_session_unavailable`。
  - 仅回环（中间件已 403，handler 再查一次，防御纵深）。
  - MUST 携带 `X-Keel-Local-Session: 1`（强制 CORS preflight），并拒绝跨站
    `Origin` / `Sec-Fetch-Site`；否则 403 `local_session_preflight_required`。
  - 为内置 local-admin 铸造 `auth_sessions` 行（`LocalSessionTTL`，30 天），返回
    `writeSessionResult` 的标准文档：`token`、`sessionId`、`expiresAt`、
    `localAdmin:true`、`mode`；同时设置 `/plugins/` 的插件 cookie
    （`cmd/keel/auth.go:962-1030`）。
  - claim 与 opt-out 共用 `localEntryMu` 串行，并以 generation 判定：请求在铸造后、
    claim 前遇到 logout/密码登录时，claim 失败（409 `local_session_superseded`），
    **只撤销该请求刚铸造的会话**（不撤销并发合法重入的会话），入口保持 opted-out。
  - opt-out 无法持久化时 handler 返回 500 `local_opt_out_failed`，不回答成功；
    账号级撤销失败时同样返回 500（客户端重试），绝不在仍有本地 token 可用时回答成功。
  - 审计 `local.session.claimed`：`account_id = local-admin`，detail
    `{mode, transport:"loopback", session_id}`。不写密码、token、原始 UA/IP。
- **非目标（信任边界）**：插件 UI 与 Keel 同源，因此同源插件可以设置
  `X-Keel-Local-Session: 1`。本机模式把"能访问回环地址的本机进程"视为同一信任域，
  这不属于跨站请求；插件来源隔离（插件独立 origin / 每插件 nonce）不在本 change
  范围内，另立 change 跟进。
- `auth.Service.LocalAdminAccountID`：仅 local 模式由 `newAuthController` 注入。
  `AuthenticateSession` 对该账号放行（跳过 `account.Kind != "human"` 的撤销规则），
  返回 `Kind: PrincipalLocal`（`sessionBody` 因此输出 `localAdmin:true`）。
  required 部署该字段为零，行为不变；把本地会话 token 拿到 required 部署会得到
  401 并撤销该行（`internal/auth/service.go:277-291` 的既有规则）。
- web ticket：本地管理员现在有 `SessionID`，`POST /v1/auth/webticket` 不再 401；
  附件/插件 iframe 可以拿到受众绑定的票据（此前 store 只能退回无凭证 URL，
  `web/src/data/store.ts:3862-3876`）。这是附加收益，不是必需路径。
- `changePassword` 仍拒绝 `PrincipalLocal`（代理没有密码，`cmd/keel/auth.go:855-891`）。

## 4. 模式矩阵（交付验收口径）

| 模式 / 传输 | 身份 | 凭证 | 首屏 | 退出/切换 |
|---|---|---|---|---|
| 本机 native（NSH，`KEEL_AGENT_URL=http://127.0.0.1:…`） | local-admin（super admin） | `POST /v1/auth/local-session` 的 `keel_sess_`（自动获取，无表单） | 主界面 | 设置页退出 → 显式入口；密码登录可覆盖 |
| 本机回环浏览器（`keel start` 打开的 `127.0.0.1` / `localhost`） | 同上 | 同上 | 主界面 | 同上 |
| 远程 Web（`keel serve`，`auth=required`，非回环） | 用户名密码账号（访客身份区分不变） | 登录 bearer | 登录门 | 原语义 |
| bot / service key | bot / service principal（永不变成 local-admin） | key | 不适用（机器面） | 不适用 |
| 非回环请求打到 `local-only` | 无（403 `loopback_only`，主体解析前拒绝） | — | — | — |
| 本地 opt-out 后的匿名回环 | 无（401） | 只有 `local-session` 或密码登录 | 显式入口门 | `local-session` 恢复 |

## 5. 拒绝的替代方案

1. **纯客户端标记（Storage 里记"已切换"）**：服务端仍把匿名回环当 local-admin，
   UI 的"已退出"只是假象（API 仍以管理员身份可用）；刷新/换浏览器立刻失效。
   与项目"界面与真值一致"的红线冲突。
2. **为 local-admin 固定 session id 常驻**：token 永不过期、无法真正 logout；
   一旦泄露就是永久超管凭证。
3. **改 local-admin 账号 kind 为 human**：会让它具备密码会话资格（现在靠 kind=service
   被 `Login` 拒绝，`internal/auth/service.go:166`），扩大攻击面；且旧本地库需要
   kind 迁移。改用 `LocalAdminAccountID` 单点放行更窄。
4. **把 `local-only` 的匿名兜底整个删掉**：本机 CLI/TUI/现有脚本会立刻 401，
   超出本 issue 的范围；保留"enabled 时才兜底"，并用 opt-out 把"显式切换"做实。

## 6. 失败模式

| 输入 | 结果 |
|---|---|
| `POST /v1/auth/local-session`，`auth=required` | 409 `local_session_unavailable`，不铸造 |
| 同路由，非回环 peer / 非回环 Host | 403 `loopback_only`（Host 伪造、DNS rebinding 同样拒绝） |
| 本地会话 token 从非回环 peer 重放 | 403 `loopback_only`（模式门先于主体解析） |
| 本地会话 token 拿到 required 部署（共享密钥的极端场景） | 401 `invalid_session`，该行被撤销 |
| opt-out 后匿名 `GET /v1/sessions` | 401 `authentication_required` |
| opt-out 后刷新首屏 | `GET /v1/auth/session` → `authenticated:false, localEntryAvailable:true`，登录门 + 显式入口 |
| local-admin 会话过期 | 同 opt-out：显式入口；不发凭证表单（本机模式不需要密码） |
| `POST /v1/auth/local-session` 时已有密码会话 | 铸造本地会话并 opt-in（显式切换）；旧 bearer 由客户端丢弃 |
| bot key 在 `local-only` 回环 | bot principal（`machinePrincipal` 先于本地映射），不是 local-admin |

## 7. 审计事实

| 事件 | kind | account | detail |
|---|---|---|---|
| 本机管理员进入 | `local.session.claimed` | `local-admin` | `{mode, transport:"loopback", session_id}` |
| 本机管理员退出 | `local.session.opted_out` | `local-admin` | `{reason:"logout"}` |
| 切到密码账号 | `local.session.opted_out` | `local-admin` | `{reason:"password_login"}`（actor=该账号） |
| 密码账号登录/退出 | `login.succeeded` / `logout` | 该账号 | 既有不变 |

`GET /v1/audit/events` 把 `local.session.*` 归入 `login` 显示桶
（`internal/harnessapi/audit.go` 的 `auditKindRawKinds`），记录页无需新词表即可
把本机管理员与远程账号分开。
