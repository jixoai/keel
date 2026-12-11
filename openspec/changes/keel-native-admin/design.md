# Design: keel-native-admin (issue #189)

## 1. 行为矩阵

| 场景 | 启动判定 | 登录门 | 退出/切换 | 身份标签 | 服务端身份 |
|---|---|---|---|---|---|
| Native local（`keel start` / `nsh package --target macos`） | `nativeShell=true`（`web/src/data/native-origin.ts:110-116`） | 不渲染；只渲染本机进入/重试面（`web/src/screens/auth-gate.tsx:20-88`） | 不渲染（`web/src/screens/settings.tsx:1069`） | 本机管理员（`web/src/screens/settings.tsx:1013`） | `POST /v1/auth/local-session` 的 local-admin 会话，loopback + CSRF 头 |
| Web local（浏览器打开 `http://127.0.0.1:<port>`） | `nativeShell=false` | 保留（本地入口 enabled 时直接进入；退出后停在门） | 保留"退出 / 切换账号" | 本机管理员（服务端 `localAdmin:true` 时） | 同 #174：匿名回环映射或显式本地会话 |
| Web remote（`auth=required`） | `nativeShell=false` | 保留用户名/密码登录 | 保留"退出登录" | 账号 whoami | bearer 会话，每请求重查 |
| Native 指向 `auth=required`（今天产品不产生） | `nativeShell=true` | 不渲染凭证表单；显示"本机管理员入口不可用"重试面 | 不渲染 | 不进入 | 无本地入口（409），不冒充身份 |

`nativeShell` 的输入只有启动事实：`host.available()`、`platform.os`、`process.env`
（`KEEL_AGENT_URL` 由 `nsh.json` 的 `capabilities.process.env` 授予）。查询串、
`host.params`、请求头从不进入判定；浏览器 wasm 运行时 `platform.os === "web"` 且
没有 process 环境，伪造不了。`--api-base` 是同一 launcher 契约的另一半，当前
`native-origin.ts` 只消费环境变量；两者由 `cmd/keel/start.go:416-427` 同时写入。

## 2. Store 启动状态机

`detect()`（`web/src/data/store.ts:972-1210`）在真实探测前：

- `nativeShell` 为真时清除 `localLogoutPending`（native 没有退出登录，旧标记是
  Web 语义残留）。
- 会话已认证但**不是** local-admin 会话：native + `localEntryAvailable` 时调用
  `claimNativeAdmin()` 覆盖为本地管理员（服务端在 claim 时撤销旧 human 会话）。
- 会话未认证：native + `localEntryAvailable` 时直接
  `POST /v1/auth/local-session` 并 `finishSignIn()`；不再落到 `auth=required` 的
  登录门。
- claim 失败：保持 `auth=required`，记录 `authError`；`NativeAdminGate` 显示重试
  面，不显示用户名/密码。
- Web / TUI / 测试宿主：以上 native 分支全部不执行，行为与 #174 一致。

## 3. 服务端边界（不新增认证规则）

- Native 没有新的服务端开关。身份仍由服务端决定：`auth=local-only` 的匿名回环
  请求映射为 `LocalAdmin`，显式入口铸造真实 `auth_sessions` 行
  （`cmd/keel/auth.go:423-449`、`:962-1057`）。
- 服务端在 `servePrincipal` 中删除并重写 `X-Tenant-ID`/`X-Account-ID`/`X-Bot-ID`
  （`cmd/keel/auth.go:1397-1410`），所以原生壳（或任何客户端）伪造这些头都不会
  变成别的身份。
- 伪造的 `keel_sess_*` bearer 在 `sessionPrincipal` 处 401，不会回落到本地管理员
  （`cmd/keel/auth.go:600-625`）。
- `auth=required` 仍无本地入口（409 `local_session_unavailable`），匿名/伪造头
  一律 401；测试见 `cmd/keel/auth_local_session_test.go:824-915`。
- loopback + `X-Keel-Local-Session` CSRF 规则不变；本 change 不触碰
  `localSessionRequest()`/`optOutLocalEntry()`。

## 4. 证据与门禁

- Web 单测/TUI：`native-origin.test.ts`、`store.local-admin.test.ts`、
  `auth-gate.test.tsx`、`settings-account.test.tsx`。
- Native 冒烟：`KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos
  src/screens/native-shell.test.tsx`；同一测试在 TUI 下验证 Web 仍显示登录门。
- Go：`go test ./cmd/keel -run 'TestLocalAdmin|TestRequiredAuth'`。
- 视觉：`openspec/changes/keel-native-admin/evidence/native-settings-after.png`
  （真实 AppKit 窗口绘制）与 Web 登录门截图（浏览器证据）。

## 5. 多窗口 / 多 Profile

不在本 change 实现。评估见 `docs/MULTI-PROFILE.md`：当前 store / bearer /
SSE / API base 均为进程级单例，且 NSH 多窗口共享一个 engine；要支持"每窗不同
身份"需要 per-window store 实例、按 profile 分区的 bearer/存储、按 profile 注入
transport，以及（若要求同部署 local-admin + 密码账号并存）调整 local-only 的全局
入口语义。
