# native-shell delta (keel-native-admin, issue #189)

> 本 delta 补充原生壳的认证面：launcher 启动的原生窗口不出现 Web 登录/退出，
> 由本机管理员免密进入。启动契约（`--api-base` / `KEEL_AGENT_URL` / 回环默认）不变。

## ADDED Requirements

### Requirement: 原生窗口以本机管理员进入且不显示 Web 认证控件

原生壳 MUST 从启动契约判定自己（无 host、平台非 `web`、launcher 授予
`KEEL_AGENT_URL`），并 MUST 在本地入口可用时自动取得本机管理员会话进入；它 MUST NOT
渲染 Web 登录门、用户名/密码表单、"退出登录"或"退出 / 切换账号"。该判定 MUST NOT
依赖查询参数、`host.params` 或请求头。原生壳连接的部署没有本地入口时 MUST 显示
本机入口不可用的重试面，而不是凭证表单。

#### Scenario: 原生启动首屏
- **WHEN** 原生窗口打开且本机服务 `auth=local-only`
- **THEN** 窗口直接进入主界面，设置页身份为"本机管理员"
- **AND** 页面上没有"退出登录"或"退出 / 切换账号"

#### Scenario: 同一 bundle 的 Web 页面
- **WHEN** 同一构建由浏览器页面的 host 加载
- **THEN** 登录门与退出控件按 Web 规则保留
- **AND** 原生分支不生效
