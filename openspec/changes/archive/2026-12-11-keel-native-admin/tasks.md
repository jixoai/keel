# Tasks: keel-native-admin (issue #189)

> 切片：① Native 判定与启动；② Native UI（gate/账号卡）；③ 服务端边界测试；
> ④ 多 Profile 评估；⑤ 门禁与证据。提交标记 `🤖jixoai/keel@quarry49⌨️`。

## 1. Native 判定与启动

- [x] 1.1 `web/src/data/native-origin.ts`：新增 `launchInputs()`、
      `nativeShellFrom(inputs)`、`isNativeShell()`；复用 `resolveApiBase` 的启动
      契约，输入只有 host/platform/env，不读取查询串、`host.params` 或请求头。
- [x] 1.2 `web/src/data/native-origin.test.ts`：原生/浏览器/TUI/无启动变量的判定，
      以及"用户可控输入不进入判定"。
- [x] 1.3 `web/src/data/store.ts`：`nativeShell` signal；`detect()` 在 native +
      本地入口时自动 `claimNativeAdmin()`；覆盖残留密码会话；清除旧
      `local.logout-pending`；claim 失败落到 native 重试面。
- [x] 1.4 `web/src/data/store.local-admin.test.ts`：native 无会话自动进入、残留
      密码会话被覆盖、旧退出标记被忽略、Web 不自动 claim。

## 2. Native UI

- [x] 2.1 `web/src/screens/auth-gate.tsx`：`AuthGate` 在 native 分支只渲染
      `NativeAdminGate`（加载/离线/不可用+重试），不渲染 `LoginScreen`。
- [x] 2.2 `web/App.tsx`：外门从 `LoginScreen` 切到 `AuthGate`。
- [x] 2.3 `web/src/screens/settings.tsx`：`AccountSessionCard` 导出；native 分支
      身份固定"本机管理员"，不渲染退出/切换控件与待确认提示。
- [x] 2.4 `web/src/screens/auth-gate.test.tsx`：native 无登录门、Web 保留登录门、
      native 无本地入口显示重试面。
- [x] 2.5 `web/src/screens/settings-account.test.tsx`：native 无 `settings-logout`；
      Web 本机/远程保留退出控件。

## 3. Native 冒烟与截图

- [x] 3.1 `web/src/screens/native-shell.test.tsx` + harness：`nsh test --target macos`
      用真实启动契约断言 native 自动进入、无退出控件；TUI 下断言 Web 登录门。
- [x] 3.2 `web/src/screens/native-settings.test.tsx` + harness：完整设置页在
      `--target macos` 下渲染，生成
      `evidence/native-settings-after.png`（真实 AppKit 窗口绘制）。

## 4. 服务端边界（不新增认证规则）

- [x] 4.1 `cmd/keel/auth_local_session_test.go`：
      `TestLocalAdminIdentityHeadersCannotChooseIdentity`——伪造
      `X-Account-ID`/`X-Tenant-ID`/`X-Bot-ID`/`X-Forwarded-User` 仍是 local-admin；
      伪造 bearer 401，不回落。
- [x] 4.2 `TestRequiredAuthRejectsForgedIdentityHeaders`——`auth=required` 下匿名/
      伪造头 401，本地入口 409；先 bootstrap 真管理员以排除 503 噪声。

## 5. 多窗口 / 多 Profile 评估（不实现）

- [x] 5.1 `docs/MULTI-PROFILE.md`：全局 vs 每窗口事实、NSH 多窗口共享 engine、
      改造清单（store 实例、按 profile 存储/bearer、transport、窗口壳、服务端
      local-entry 语义）与成本切片。
- [x] 5.2 `openspec/changes/keel-native-admin/design.md` 指向该评估。

## 6. 门禁与证据

- [x] 6.1 `cd web && nsh check`。
- [x] 6.2 `nsh test --target tui` 受影响用例：native-origin、store.local-admin、
      auth-gate、settings-account、login.harness、native-shell。
- [x] 6.3 `go test ./cmd/keel -run 'TestLocalAdmin|TestRequiredAuth'`、
      `go test ./internal/auth`；`gofmt -l` / `go vet ./cmd/keel`。
- [x] 6.4 `openspec validate keel-native-admin --strict`。
- [x] 6.5 证据：测试原始输出、native 截图、Web 登录门截图、行为矩阵说明。
