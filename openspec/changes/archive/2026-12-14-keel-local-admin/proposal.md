# Proposal: keel-local-admin

> 立项：issue #148（Owner 的 T0）。
> 现状证据（file:line）、模式矩阵与传输规则见 [design.md](design.md)。

## Why

Owner 要求：**本机直接运行的 Keel 客户端默认以本机管理员身份进入**，不出现账号密码门；
**只有 Web（访客）模式才需要区分访问者身份并登录**。仓库已有 `auth=local-only` 与内置
`Local Admin` 账号，但现状与要求的差距是可验证的：

- `local-only`/`off` 把**匿名回环请求**映射为内置 local-admin（`cmd/keel/auth.go:352-353`），
  所以本机首屏今天确实能直接进入（浏览器实测：工作区首屏、无登录表单）。但这不是
  "会话"：local-admin 没有 `auth_sessions` 行、没有 `sessionId`，`POST /v1/auth/logout`
  是空操作，下一请求又变回 local-admin（`cmd/keel/auth.go:810-820`，测试
  `cmd/keel/auth_e2e_test.go:856-869` 把"退出后又是 local-admin"写成了预期）。
- 因此**显式退出/切换账号在本地模式不成立**：退出后刷新会静默恢复本机管理员；
  切换到密码账号后一旦 bearer 丢失（过期/清存储），刷新又会静默回到本机管理员。
- 本地管理员身份**没有审计事实**：`ensureLocalIdentity` 只写一条启动日志
  （`cmd/keel/auth.go:1279`），登录/退出没有 `auth_events` 行，"审计能区分本机管理员
  与远程账号"只能靠 account_id 间接推断。
- Web 已解析 `localAdmin`（`web/src/data/identity.ts:717`）但**从未消费**：UI 无法
  说明"当前是本机管理员"，也没有"以本机管理员继续 / 切换账号"的显式入口。

安全边界本身已经成立且必须保持：`local-only`/`off` 绑定非回环地址直接拒绝启动
（`cmd/keel/auth.go:81-109`），任何非回环请求在主体解析前 403 `loopback_only`
（`cmd/keel/auth.go:227-230`）。本 change 不削弱它，只把"本机管理员"从隐式映射升级为
可审计、可撤销、可显式切换的会话，并把该边界用负向测试钉住。

## What Changes

- **本机管理员会话（新）**：`POST /v1/auth/local-session` 在 `local-only`（以及
  `off`）模式下、仅回环传输，为内置 local-admin 铸造真实 `auth_sessions` 行，返回标准
  session 文档（`token`/`sessionId`/`expiresAt`/`localAdmin:true`）。`required` 模式
  409 `local_session_unavailable`；非回环 403 `loopback_only`。铸造写审计
  `local.session.claimed`。
- **会话可认证**：`auth.Service` 增加 `LocalAdminAccountID`；`AuthenticateSession`
  只对该账号放行非 human 会话并返回 `PrincipalLocal`。`required` 部署该字段为零，
  行为完全不变（本地会话 token 在 required 模式仍是 401 并被撤销）。
- **显式退出/切换**：本地模式 `POST /v1/auth/logout` 撤销会话并写 `local.session.opted_out`
  （reason=logout）；`POST /v1/auth/login` 成功写 `local.session.opted_out`
  （reason=password_login）并撤销本机管理员会话。此后匿名回环请求不再映射为
  local-admin（401），刷新也不会静默恢复；恢复本机身份只有显式 `POST
  /v1/auth/local-session`。
- **可持久判定**：本地入口开关由 append-only `auth_events` 的最新
  `local.session.claimed|opted_out` 推导（与 bootstrap token / must-change 同一模式），
  启动时读取、进程内原子更新；重启不丢"已切换"。`off` 保持既有显式不安全语义
  （始终允许匿名回环），因为它是 dev 模式。
- **审计可区分**：本机管理员会话/切换写 `local.session.claimed|opted_out`
  （account=local-admin），密码账号登录/退出仍写 `login.succeeded`/`logout`；
  `GET /v1/audit/events` 把两者都归入 `login` 显示桶。
- **Web 消费身份**：store 增加 `localMode`/`localAdmin`/`localEntryAvailable`；
  本地模式启动时先取 `local-session` 再进入（无凭证表单）。退出后登录门提供
  "以本机管理员继续"（显式），设置页账号卡把本机管理员标成"本机管理员"并说明
  退出语义。所有入口按 `localEntryAvailable`（服务端声明的部署能力）渲染，
  不引入 `accountType` 式身份枚举。
- **负向测试**：远程 peer + 本地会话 token/cookie → 403/401；required 模式持有
  本地会话 token → 401；本地 logout 后匿名请求 → 401；密码登录后刷新不回到
  local-admin；bot key 在本地模式仍是 bot 身份。

## Impact

- 新增：`POST /v1/auth/local-session`（public 路由 + accessgate 矩阵）、
  `auth_events` 两个 kind、`auth.Service.LocalAdminAccountID`。
- 修改：`cmd/keel/auth.go`（中间件、session/login/logout、本地入口状态、claim/opt-out
  串行与 CSRF 门）、`internal/auth/service.go`（`LocalAdminAccountID`、`LocalSessionTTL`）、
  `internal/accessgate/matrix.go`、`internal/harnessapi/audit.go`（kind 归桶）、
  `web/src/data/{identity,store,http}.ts`、`web/src/screens/{login,settings}.tsx`。
- 不改：`auth=required`（Web/访客）的登录、bootstrap、机器人 key、operator key 语义；
  Provider/模型/Bot 写面。
- 破坏性（alpha 零兼容）：`local-only` 下 logout 不再"立即恢复本机管理员"，而是回到
  显式入口；channel 上不保留旧语义垫片。
