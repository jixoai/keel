# Proposal: keel-native-admin

> 立项：issue #189（由 #178 使用反馈第 6 条拆出）。
> 行为矩阵、Native 判定依据与服务端负向测试见 [design.md](design.md)。
> 多窗口 / 多 Profile 只在 [docs/MULTI-PROFILE.md](../../../docs/MULTI-PROFILE.md)
> 评估，**不在本 change 实现**。

## Why

Owner 的要求：**原生应用模式没有"退出登录"**，锁死使用本机管理员账号免密进入；
原生应用已经是当前操作系统使用者，权限高于该 OS 用户的应用，不需要再登录。
**只有 Web（访客/远程）才需要鉴权登录。**

#174（已合并）给本机模式补了真实的 local-admin 会话
（`POST /v1/auth/local-session`，仅回环、CSRF 头、opt-out 持久化），但 UI 仍沿用
Web 的会话卡：原生壳里会出现"退出 / 切换账号"，登录门也仍可能以凭证表单出现
（例如旧版本留下的密码会话、旧的退出待确认标记、服务端入口被 opt-out）。
同一条使用反馈还要求评估未来"多窗口 / 多 Profile"（一窗本机管理员、一窗其它
身份或远程 Keel 服务器）是否可行。

## What Changes

- **Native 判定**：复用已有启动契约 `native-origin.ts`（无 host、非 web 平台、launcher
  授予 `KEEL_AGENT_URL`）作为 `nativeShell`；不新增查询参数、`host.params` 或请求头
  等用户可控信号。
- **Native 启动**：store 在 native 且服务端提供本地入口时，自动 claim
  `POST /v1/auth/local-session` 并以本机管理员进入；残留的密码账号 bearer 被本机
  管理员会话覆盖；旧的 `keel.local.logout-pending.v1` 忽略并清除（Native 没有退出
  登录可重试）。
- **Native 界面**：`AuthGate` 在 native 分支只渲染"正在以本机管理员进入 / 重试"
  的本机面，不渲染 `LoginScreen`；设置页账号卡不渲染退出/切换账号，身份固定标注
  为"本机管理员"。
- **Web 保持现状**：浏览器页面继续有登录门、退出登录、退出 / 切换账号；本地模式
  的"以本机管理员继续"显式入口不变；`auth=required` 远程部署的登录/bearer 语义
  不变。
- **服务端不改认证规则**：loopback、CSRF、`auth=required` 边界与 #174 一致；只补
  负向测试，证明伪造 `X-Account-ID`/`X-Tenant-ID`/`X-Bot-ID`/`X-Forwarded-User`
  不能改变身份、伪造 bearer 不会回落到本机管理员、`auth=required` 仍拒绝匿名与
  伪造头。
- **架构评估**：新增 `docs/MULTI-PROFILE.md`，说明当前单 store / 单 bearer / 单
  SSE / 单 API base 的全局事实、多窗口共享 NSH engine 的限制、改造切片与成本；
  不实现多 Profile。

## Impact

- 修改：`web/src/data/native-origin.ts`（`nativeShellFrom`/`isNativeShell`）、
  `web/src/data/store.ts`（`nativeShell`、native 自动 claim、旧待确认标记）、
  `web/src/screens/auth-gate.tsx`（新）、`web/App.tsx`（gate 切换）、
  `web/src/screens/settings.tsx`（账号卡 native 分支）。
- 新增测试：`web/src/data/native-origin.test.ts`、`web/src/data/store.local-admin.test.ts`、
  `web/src/screens/auth-gate.test.tsx`、`web/src/screens/settings-account.test.tsx`、
  `web/src/screens/native-shell.test.tsx`、`cmd/keel/auth_local_session_test.go`。
- 文档：`docs/MULTI-PROFILE.md`；本 change 的 `design.md`/`tasks.md`/证据。
- 不改：服务端 `cmd/keel/auth.go` 的认证中间件与 local-entry 语义、`internal/auth`
  会话模型、`auth=required` 的 Web 登录流程、Provider/模型/Bot 写面。
