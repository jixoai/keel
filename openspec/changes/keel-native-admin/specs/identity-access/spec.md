# identity-access delta (keel-native-admin, issue #189)

> 本 delta 只区分 Native 壳与 Web 的登录面；不改变 #174 的 loopback / CSRF /
> local-entry 规则，也不改变 `auth=required` 的 Web 登录。

## ADDED Requirements

### Requirement: Native 壳免密进入本机管理员且没有退出登录

打包的 NSH 原生壳（launcher 授予 `KEEL_AGENT_URL`、无 web host、平台非 `web`）
MUST 以本机管理员身份自动进入：客户端在 `auth=local-only`/`off` 且服务端提供本地
入口时 MUST 通过 `POST /v1/auth/local-session` 取得真实会话，MUST NOT 渲染用户名/
密码表单；已存在的非本机管理员 bearer MUST 被本机管理员会话覆盖；旧的
`local.logout-pending` 标记 MUST NOT 阻止或延迟这次进入。原生壳 MUST NOT 渲染
"退出登录"或"退出 / 切换账号"控件，设置页身份 MUST 标注为"本机管理员"。

判定 MUST 来自启动契约（无 host、平台非 `web`、launcher 授予的 `KEEL_AGENT_URL`），
MUST NOT 接受查询参数、`host.params`、请求头等用户可控输入作为 native 信号。
服务端身份仍以会话/主体为准；原生壳 MUST NOT 因任何客户端头改变身份。

#### Scenario: Native 首次启动直接进入
- **GIVEN** 原生壳由 launcher 启动，服务端 `auth=local-only` 且本地入口可用
- **WHEN** 客户端探测 `GET /v1/auth/session` 得到未认证
- **THEN** 客户端调用 `POST /v1/auth/local-session`（带
  `X-Keel-Local-Session: 1`）并进入主界面
- **AND** 不出现 `login-gate` / 用户名 / 密码输入
- **AND** 设置页账号卡显示"本机管理员"且没有退出/切换账号控件

#### Scenario: Native 残留密码会话被覆盖
- **GIVEN** 原生壳的存储里留有其他账号的 bearer，或旧版本留下的
  `local.logout-pending` 标记
- **WHEN** 应用启动
- **THEN** 客户端先取得本机管理员会话，再进入主界面
- **AND** 不调用 `POST /v1/auth/logout`，不停在登录门

#### Scenario: Web 访问保持登录面
- **GIVEN** 同一份 bundle 由浏览器页面加载（存在 web host，`platform.os = web`）
- **WHEN** 部署为 `local-only` 或 `auth=required`
- **THEN** 浏览器保留登录门（本地模式含"以本机管理员继续"）
- **AND** 设置页账号卡保留"退出登录"或"退出 / 切换账号"

#### Scenario: Native 没有本地入口
- **GIVEN** 原生壳连接的部署不提供本地入口（`auth=required`）
- **WHEN** 应用启动
- **THEN** 不渲染用户名/密码表单
- **AND** 显示"本机管理员入口不可用"及重试，而不是 Web 登录门

#### Scenario: 伪造头不能改变 Native 身份
- **GIVEN** `auth=local-only` 的回环请求携带伪造的 `X-Account-ID`、
  `X-Tenant-ID`、`X-Bot-ID` 或 `X-Forwarded-User`
- **WHEN** 请求 `/v1/auth/whoami` 或 `POST /v1/auth/local-session`
- **THEN** 服务端返回的主体仍是内置 local-admin（租户/账号由服务端注入）
- **AND** 一个形如 `keel_sess_*` 但无法验签的 bearer 返回 401，不回落到 local-admin
- **AND** `auth=required` 下同样的伪造头与匿名请求仍返回 401，
  `POST /v1/auth/local-session` 返回 409 `local_session_unavailable`
