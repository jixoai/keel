# identity-access delta (keel-local-admin)

> Change keel-local-admin (issue #148)。本 delta 修改"认证可选但不得成为公网后门"，
> 新增"本机管理员默认进入 / 显式切换"两条要求。现状与模式矩阵见 design.md。

## MODIFIED Requirements

### Requirement: 认证可选但不得成为公网后门

系统 MUST 支持 `required`、`local-only`、`off` 三种认证模式。`local-only` 与 `off` MUST 只
接受 loopback 访问；绑定非 loopback 地址且认证关闭时，进程 MUST 拒绝启动。`local-only`
下**本地入口处于 enabled 状态**（默认）时，未登录的回环请求 MUST 映射为内置
`local-admin` 超管；显式退出或切换到密码账号后本地入口 MUST 变为 disabled，此后匿名
回环请求 MUST 返回 401（登录/退出/session/本地会话入口除外），直到显式
`POST /v1/auth/local-session` 重新进入。`off` MUST 需要显式不安全开关，并保留
"匿名回环始终是 local-admin"的开发语义。任何非 loopback 请求在主体解析前 MUST 被拒绝，
MUST NOT 因伪造 `Host`、`X-Forwarded-*`、cookie 或 bearer 而获得本机管理员身份。
旧的 `KEEL_SERVE_PASSWORD` 单口令登录 MUST 删除，旧 cookie MUST 失效。

#### Scenario: 公网绑定拒绝无认证启动
- **WHEN** `keel serve` 绑定 `0.0.0.0` 且认证模式为 `local-only` 或 `off`
- **THEN** 进程启动失败并输出明确错误

#### Scenario: 旧口令不再可用
- **WHEN** 客户端用 `Authorization: Bearer <旧 KEEL_SERVE_PASSWORD>` 请求 `/v1`
- **THEN** 返回 401，不建立会话

#### Scenario: 显式退出后匿名回环不再自动成为本机管理员
- **GIVEN** `local-only` 部署已通过 `POST /v1/auth/local-session` 进入本机管理员
- **WHEN** 客户端调用 `POST /v1/auth/logout`（reason=logout）后再次匿名请求 `/v1/sessions`
- **THEN** 返回 401 `authentication_required`
- **AND** 进程重启后该状态仍然成立（不静默恢复）

## ADDED Requirements

### Requirement: 本机模式默认以本机管理员进入且无需凭证表单

`local-only` 模式下，本机传输（loopback 监听 + loopback `Host` + loopback TCP peer）
MUST 能通过 `POST /v1/auth/local-session` 获得内置本机管理员的真实会话：响应 MUST 携带
`token`、`sessionId`、`expiresAt`、`localAdmin:true` 与 `mode`，身份 MUST 是 super admin
（`GET /v1/auth/whoami` 的 `isSuperAdmin` 为 true、权限键为 `all`）。Web/TUI 客户端在本机
模式下启动 MUST 直接进入主界面，无需先填写用户名/密码；显式退出后的登录门 MAY 同时
提供密码表单用于切换到密码账号。本机管理员的每次进入/退出
MUST 写入审计事实（`local.session.claimed` / `local.session.opted_out`），且能被
`GET /v1/audit/events` 与密码账号的 `login.succeeded`/`logout` 区分。

本机模式的信任边界是回环传输所在的本机进程：同源插件页面可以设置
`X-Keel-Local-Session: 1`，MUST 视为已在本机信任域内。插件来源隔离
（插件独立 origin / 每插件 nonce）是非目标，由后续 change 处理。

#### Scenario: 本机启动直接进入
- **WHEN** 全新安装以 `keel start` 启动，浏览器/native 访问 `http://127.0.0.1:<port>`
- **THEN** 首屏是主界面，没有用户名/密码表单
- **AND** `GET /v1/auth/session` 报告本机管理员；客户端取得会话 token 后
  `can("app.read")` 等为管理员

#### Scenario: 本机管理员会话只在本机传输上可得
- **WHEN** 非回环 peer 或非回环 `Host` 请求 `POST /v1/auth/local-session`
- **THEN** 返回 403 `loopback_only`，不铸造会话、不返回 token

#### Scenario: 跨站请求不能重新开启本机入口
- **WHEN** 回环传输上的 `POST /v1/auth/local-session` 缺少 `X-Keel-Local-Session: 1`，
  或携带跨站 `Origin` / `Sec-Fetch-Site`
- **THEN** 返回 403 `local_session_preflight_required`，不铸造会话、不改变入口状态

#### Scenario: 审计区分本机管理员与远程账号
- **WHEN** 本机管理员进入后再用密码账号登录
- **THEN** 审计出现 `local.session.claimed`（account=local-admin）与
  `login.succeeded`（account=密码账号）
- **AND** 两个事实的 account/username 不同，记录页可区分

### Requirement: 显式切换与退出（本地模式）

本地模式 MUST 提供显式的退出/切换：`POST /v1/auth/logout` MUST 撤销当前会话并记录
`local.session.opted_out`（reason=logout）；`POST /v1/auth/login` 成功 MUST 记录
`local.session.opted_out`（reason=password_login）并撤销本机管理员会话。此后刷新页面
MUST 停留在登录门（`GET /v1/auth/session` 返回 `authenticated:false`、
`localEntryAvailable:true`），MUST NOT 静默恢复本机管理员。恢复本机管理员 MUST 只能
通过显式 `POST /v1/auth/local-session`（登录门的"以本机管理员继续"入口）。`auth=required`
（Web/访客）部署 MUST NOT 暴露该入口（409 `local_session_unavailable`），其登录/访客身份
区分 MUST 保持不变。退出/密码登录时若 opt-out 无法持久化，MUST 返回 500
`local_opt_out_failed`，MUST NOT 回答成功。

#### Scenario: 切换到密码账号后刷新不回落
- **GIVEN** 本机模式，已在本机管理员会话中
- **WHEN** 用户以密码账号登录并刷新页面
- **THEN** 仍以该密码账号进入；若 bearer 失效则停在登录门
- **AND** 不会静默变成 local-admin

#### Scenario: 显式恢复本机管理员
- **GIVEN** 本地模式已退出（本地入口 disabled）
- **WHEN** 用户在登录门选择"以本机管理员继续"
- **THEN** `POST /v1/auth/local-session` 返回新会话与本机管理员身份
- **AND** 主界面恢复，审计新增 `local.session.claimed`

#### Scenario: 退出与显式进入并发
- **GIVEN** 一个 `POST /v1/auth/local-session` 已铸造会话但尚未 claim
- **WHEN** logout 或密码登录先完成
- **THEN** 该 claim 不生效，响应 409 `local_session_superseded`
- **AND** 刚铸造的会话被撤销，入口保持 opted-out（重启后仍为 opted-out）

#### Scenario: opt-out 无法持久化
- **WHEN** logout 或密码登录时 `auth_events` 写入失败
- **THEN** 返回 500 `local_opt_out_failed`，客户端不得显示"已退出"

#### Scenario: Web 模式不受影响
- **WHEN** `auth=required` 部署收到 `POST /v1/auth/local-session`
- **THEN** 返回 409 `local_session_unavailable`
- **AND** 用户名/密码登录与访客身份区分保持不变
