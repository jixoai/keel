# 多窗口 / 多 Profile 架构评估

> 范围：issue #189（由 #178 第 6 条拆出）。本文只做评估，**不实现**多窗口 /
> 多 Profile；当前交付只处理 Native 免密本机管理员与 Web 登录分离。
>
> 结论先行：**当前架构不能直接支持"每个窗口一个身份"**，但改造路径清晰，不需要
> 推翻现有认证模型。核心障碍不是服务端会话，而是客户端把「一个 store + 一个
> bearer + 一个 API base + 一条 SSE」做成了进程级单例，而 NSH 的多窗口共享同一个
> JS engine。下面按「今天是什么 / 哪些是全局的 / 要改什么 / 成本」展开。

## 1. 今天的窗口与进程模型

- 原生壳是 **单实例应用**：`web/nsh.json:57` `"singleInstance": true`；重复启动
  只会聚焦已有窗口（`web/src/desktop/shell.ts` 的 `secondInstance`）。
- 窗口只有一个主窗口：托盘 / 快捷键都取 `windows()[0]`
  （`web/src/desktop/shell.ts:22`、`:70`）。`nsh.json` 也没有授予 `windows`
  能力，`Window.open` 会因 `permission: "windows"` 被拒绝
  （`.nsh/types/nsh/desktop.d.ts:44-47`）。
- 即使未来打开多个 NSH 窗口，它们也**共享同一个 engine**：NSH 文档明确
  `Window` 的内容 "shares the app's signals, context and theme"
  （`web/.nsh/types/nsh/desktop.d.ts:600-603`）。因此模块级的
  `export const store = new KeelStore()`（`web/src/data/store.ts:4424`）
  仍是同一份：两个窗口的 `activeId`、`conversation`、`route`、`auth()` 会互相
  覆盖，而不是各持一份。
- Go 宿主只起一个本机服务：`keel start` 固定
  `opts.AuthMode = authModeLocalOnly`（`cmd/keel/start.go:189`），一个
  `KEEL_HOME`、一个 SQLite、一个租户、一个内置 local-admin；监听地址在启动时
  确定，并只允许 loopback（`cmd/keel/auth.go:81-109`）。

## 2. 全局 vs 每窗口（今天）

| 事实 | 今天的位置 | 粒度 | 多 Profile 的影响 |
|---|---|---|---|
| Store / 所有 UI signal | `web/src/data/store.ts:4424` 单例；`activeId`/`conversation`/`route` 都在类字段（`:496-515`） | 进程（engine） | 两个窗口看到同一会话、同一页面、同一身份；不能一窗管理员、一窗访客 |
| Transport（`KeelHttp`） | `private http` / `private client`（`store.ts:708`、`:743`） | 进程 | `installChatTransport()`（`store.ts:3255`）替换的是全局 client；一窗切 origin，所有窗口跟走 |
| `sessionEpoch` / `transportGeneration` | `store.ts:785`、`:789` | 进程 | 用于"一个身份内的请求围栏"；它假定同一时刻只有一个 session，不能给每窗不同 epoch |
| Bearer | 模块变量 `activeSessionToken` + `Storage` 键 `keel.session.bearer.v1`（`web/src/data/http.ts:792-820`） | 进程 + 应用级存储 | 第二个身份会覆盖第一个；重启后所有窗口读同一个 bearer |
| 本地退出待确认 | `keel.local.logout-pending.v1`（`http.ts:829-851`） | 应用级 | 一个窗口的 Web 退出会影响 Native 的自动进入（本 change 已在 Native 分支忽略它） |
| SSE / 长连接 | `store.openSession` 用 `this.client.source(sessionId)` 订阅（`store.ts:3781`）；`closeStream()` 是单例（`store.ts:4015`） | 进程 | 两个窗口切换会话会互相关闭对方的事件流；identity stream 同样只有一个 closer/starter（`store.ts:774-790`） |
| 身份失效流 | `GET /v1/identity/events` 的 transport 取自全局 `identityStreamTransport()`（`store.ts:3387`） | 进程 | 一个 401/权限变化只按一个 epoch 处理 |
| API base | `KEEL_AGENT_URL` 由 launcher 写入子进程环境（`cmd/keel/start.go:426-427`；`web/src/data/native-origin.ts`） | 进程 | 同一进程的所有窗口只能连同一个 origin；不能一窗本地、一窗远程 |
| 本机管理员入口开关 | 服务端 `localEntry` + `auth_events` 最新 `local.session.*`（`cmd/keel/auth.go:152-173`、`:1039-1088`） | 部署（服务端） | 密码登录会 opt-out 并撤销所有 local-admin 会话（`auth.go:884-899`）；一个窗口切密码账号会让另一个 local-admin 窗口 401 |
| 会话 | `auth_sessions` 行 + `keel_sess_` bearer，每请求重查（`internal/auth/service.go:233-270`） | 每会话 | 这一层天然支持多身份；问题在客户端和 local-only 的全局入口语义 |

补充：其余偏好存储（外观 `keel:appearance`、语言 `keel:locale`、设置分区、
侧栏宽度、右侧栏、声音）也都是应用级键；它们不影响安全，但 Profile 化后需要决定
"全局偏好"还是"每 Profile 偏好"。

## 3. 今天能做到什么 / 做不到什么

| 场景 | 今天 | 说明 |
|---|---|---|
| 两个窗口都是本机管理员 | 理论上可以，但没有窗口 API/入口 | 共享 store 会导致两个窗口显示同一会话；且 `windows` 能力未授予 |
| 一窗本机管理员 + 一窗本地密码账号 | **不行** | 密码登录会 opt-out 本地入口并撤销全部 local-admin 会话（`auth.go:884-899`） |
| 一窗本地 + 一窗远程 Keel 服务器 | **不行** | 一个进程只有一个 `KEEL_AGENT_URL`/`apiBase()`；store 和 bearer 也是单例 |
| 两窗都连同一个远程 `auth=required` 服务器、不同账号 | 服务端可以，客户端不行 | 服务端按 bearer 区分会话；客户端仍是一个 store + 一个 bearer 键 |
| 两窗同一账号、不同会话 | 不需要多 Profile | 单 store 的会话切换已经覆盖；多窗口只是视图问题 |

## 4. 改造需要什么（按层）

### 4.1 客户端 Store：从单例到"每 Profile 实例"

- 把 `KeelStore` 的模块级单例拆成工厂（`createKeelStore(profile)`）或
  context/Provider；每个窗口创建自己的实例。`App.tsx`、所有 `import { store }`
  的屏幕改为从当前窗口的 profile context 读取。
- 所有"进程级"字段随实例走：`client`/`http`、`sessionEpoch`、
  `transportGeneration`、`activeId`/`conversation`/`connection`、identity stream
  的 closer/starter、`clearSessionState()` 的 teardown 集合。
- 不能在两个窗口之间共享 `store` 的响应式 signal；NSH 的多窗口共享 engine，
  这一点必须由应用层显式隔离，不能指望宿主给每窗一个新 engine。
- **S2 的硬性要求：native/local-admin 必须按 profile 判定，而不是按进程判定。**
  `nativeShell` 是进程级启动事实，`detect()` 在 native + 本地入口可用时自动
  claim 本机管理员（`web/src/data/store.ts:1128-1135`、`:1166-1171`），`AuthGate`
  又按它整支切换（`web/src/screens/auth-gate.tsx:93`）。S2 MUST 把这三处都下沉
  到 profile：同一 native 进程里，只有 `kind: "local"` 的 profile 可以自动 claim
  本机管理员；`kind: "remote"` 的 profile MUST NOT 自动 claim，MUST 渲染登录/
  退出（`LoginScreen` 与账号卡退出控件），即使进程仍是 native。`AuthGate` MUST
  按当前 profile 的 `kind`/`auth` 分支，而不是按 `nativeShell()` 分支；验收必须
  包含「native 进程 + 远程 profile」用例，不能把这条留作脚注。

### 4.2 每 Profile 的持久化命名空间

- bearer 键改为 `keel.profile.<id>.session.bearer.v1`（或存 profile 文档，bearer
  只放内存 + 可选 OS keychain）。`local.logout-pending` 同理按 profile 分区。
- 应用级偏好显式分层：外观/语言可以全局；会话选择、侧栏、设置分区可按 profile
  或按窗口（窗口级状态建议只放内存，`Window.id` 做键）。
- 远程 profile 的 bearer 不能写进本机 profile 的键；敏感信息沿用现有
  `.env`/secret 规则，不落普通 `Storage`。
- `commands.pending` 已经是 `sessionStorage`（`store.ts:189`、
  `COMMANDS_PENDING_STORAGE_KEY`），多窗口下需要确认 NSH 的 `sessionStorage`
  是否按窗口/engine 隔离；不隔离就改为 profile + window 键。

### 4.3 Transport / 流

- `KeelHttp` 的 base 从 `apiBase()` 的进程级事实改为 profile 的
  `serverUrl`。`media.ts`、`attachments.ts`、`attachment-link.ts`、
  `settings.tsx` 里默认 `apiBase()` 的 helper 需要接收当前 profile 的 transport，
  或统一从 profile context 取。
- 每窗口独立订阅 SSE：`openSession`/`closeStream` 只影响本窗口的 store；服务端
  已按 session + bearer 支持多连接，不需要新的服务端协议。
- identity stream / storage stream / board stream 都要按 store 实例持有，不能继续
  从模块级单例取 transport。

### 4.4 UI / Profile 切换器

- 新增 profile 模型：`{ id, label, kind: "local" | "remote", serverUrl, auth:
  "local-admin" | "account" }`；本地 profile 固定 loopback + 本机管理员，远程
  profile 走 `auth=required` 登录。
- 新建窗口时选择 profile；设置页可管理 profile（新增/删除/重命名/测试连接）。
- Native 的"当前账号"卡在本地 profile 上继续显示本机管理员/无退出；远程 profile
  才显示登录/退出。Web 页面保持现状，不需要 Profile（除非未来也要多身份）。

### 4.5 原生壳 / 启动契约

- `nsh.json` 需要 `windows` 能力并去掉/放宽 `singleInstance`（或保留单实例但
  用 `Window.open` 开新窗口）；`installDesktopShell` 的 `focusMain`/托盘/退出要
  从"一个主窗口"改为"窗口集合 + 每窗 profile"。
- 一个进程只有一个 `KEEL_AGENT_URL`。多 profile 不能继续靠环境变量区分：
  需要 `--profile=<id>` / `--server=<url>` 启动参数或 profile 文档，由应用
  按窗口解析；本机 profile 仍用 loopback 契约，远程 profile 用用户配置的 URL。
- 托盘退出是产品级退出（`POST /v1/runtime/shutdown`，`web/src/desktop/exit.ts`），
  多窗口下需要明确"关窗 vs 退出全部"。

### 4.6 服务端（只在需要"同部署多身份"时）

- 今天 `auth=required` 已支持多账号、多会话：每个 bearer 一行
  `auth_sessions`，不需要改。
- 今天 `auth=local-only` 的本地入口是**部署级开关**：密码登录 opt-out 会撤销
  local-admin 的全部会话。若要求"同一本机服务里一窗管理员 + 一窗密码账号"，
  需要把入口从"全局 opt-out"改为"每身份/每窗口显式入口"语义，或允许多个
  管理员/密码会话并存（不再在密码登录时撤销 local-admin 会话）。这是安全
  语义变更，需要单独 change，不建议顺手改。
- 远程 profile 的跨域：Native 的 NSURLSession 没有浏览器 CORS 限制；如果未来
  Web 也要连远程，服务端需要 CORS/Origin 策略。当前不涉及。

## 5. 成本切片（按工程日估算，非承诺）

| 切片 | 内容 | 估算 |
|---|---|---|
| S1 Profile 模型与存储 | profile 文档、按 profile 分区的 bearer/偏好键、迁移旧单键、测试 | 1–2 天 |
| S2 Store 实例化与认证面 | `createKeelStore`/context，替换所有 `import { store }`，每窗独立 epoch/transport/stream；native/local-admin claim 与 `AuthGate` 分支下沉到 profile（远程 profile 不自动 claim、保留登录/退出） | 2–4 天（屏幕多，机械但面广） |
| S3 Transport 去全局化 | `apiBase()` 默认值改为 profile 注入；media/attachment/settings 等 helper 收口；流生命周期测试 | 2–3 天 |
| S4 Profile 切换 UI | 新建/管理 profile、新建窗口选择、远程登录、身份标签、失败态 | 2–3 天 |
| S5 Native 多窗口壳 | `windows` 能力、`singleInstance`、托盘/焦点/退出、启动参数或 profile 文档 | 1–2 天 |
| S6 服务端本地多身份语义 | 仅在需要"同部署 local-admin + 密码账号并存"时：入口模型/审计/撤销语义 + 测试 | 2–4 天 |
| S7 验收 | 多窗口 E2E、每步截图、断链/401/切换测试、回归 | 1–2 天 |

**合计约 11–20 工程日**；如果只做"多窗口同为本机管理员"（不做远程/多身份），可只做
S1+S2+S5，约 4–8 天。真正的高风险项是 S2（所有屏幕从单例改 context）和 S6
（改变 local-only 的全局入口语义）。

## 6. 建议顺序

1. 先做 S1+S2：即使暂时不做 Profile UI，也让 store 可实例化；这是所有后续
   能力的基础，且可以先用"单 profile"跑通全部现有测试。
2. S3：把 transport 从 `apiBase()` 默认值改为构造注入，消除"窗口 A 改 origin
   影响窗口 B"的隐患。
3. S4+S5：再有 Profile 选择与多窗口入口。
4. S6 单独评估：如果 Owner 接受"本地多身份需要不同端口/不同服务实例"，则可以
   完全不改 local-only 的全局入口，成本更低。

## 7. 明确不做

- 本次 change（#189）只做 Native 免密本机管理员、无退出登录、无登录门，以及
  Web 现状保持；不引入 profile 字段、不做窗口 API、不改服务端 local-entry 语义。
- 本文的估算不含设计稿/视觉验收（`OpenDesign`）与发布成本。
