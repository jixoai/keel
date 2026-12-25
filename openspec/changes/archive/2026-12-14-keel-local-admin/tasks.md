# Tasks: keel-local-admin (issue #148)

> 切片：① 服务端本机管理员会话与显式切换；② Web 消费身份与显式入口；③ 门禁与证据。
> 每个切片独立可构建、可测试；提交标记 `🤖jixoai/keel@quarry49⌨️`。

## 1. 服务端：本地入口状态（持久事实）

- [x] 1.1 `internal/store/auth_events.go` 新增 `local.session.claimed` /
      `local.session.opted_out` 两个 kind 常量。
- [x] 1.2 `cmd/keel/auth.go` 新增本地入口状态的启动读取：取该租户最新一条
      `local.session.*`（`ListAuthEvents`，limit 1），claimed/无 → enabled，
      opted_out → disabled；进程内 `atomic.Bool` 更新。默认 enabled。
      Evidence: `cmd/keel/auth.go`、`cmd/keel/auth_local_session_test.go`。
- [x] 1.3 状态转换写审计：claim → `local.session.claimed`（account=local-admin，
      detail `{mode,transport:"loopback",session_id}`）；opt-out →
      `local.session.opted_out`（reason=logout|password_login，actor=触发账号）。

## 2. 服务端：本机管理员会话

- [x] 2.1 `internal/auth.Service` 增加 `LocalAdminAccountID uuid.UUID`；
      `AuthenticateSession` 仅对该账号放行非 human 会话并返回 `PrincipalLocal`；
      未配置时行为完全不变。`internal/auth` 单测覆盖两种配置。
- [x] 2.2 `Service.IssueLocalSession(ctx, admin, userAgent, ip)`：只对配置的
      local-admin 生效，铸造 `auth_sessions` 行并返回 `SessionResult`。
- [x] 2.3 `POST /v1/auth/local-session`：`required` → 409
      `local_session_unavailable`；非回环 → 403 `loopback_only`；成功 →
      `writeSessionResult`（token/sessionId/expiresAt/localAdmin/mode + 插件 cookie）。
      注册进 accessgate 矩阵（ModePublic）与本地/required 匿名允许列表。
- [x] 2.4 `GET /v1/auth/session`：本地入口 enabled 的匿名请求仍报 local-admin
      （无 token，兼容 CLI）；disabled 时报 `authenticated:false` +
      `localEntryAvailable:true`；本地会话 bearer 报 `sessionId`/`localAdmin:true`。
- [x] 2.5 `POST /v1/auth/logout`：撤销会话 + opt-out（本地模式）；
      `POST /v1/auth/login` 成功：撤销本机管理员会话 + opt-out（本地模式）。
- [x] 2.6 本地入口 disabled 时中间件匿名回环 → 401；认证入口
      （login/logout/session/local-session）仍匿名可达。`off` 保持匿名回环语义。
- [x] 2.7 `internal/harnessapi/audit.go` 把 `local.session.*` 归入 `login` 桶。

## 3. 服务端测试

- [x] 3.1 `cmd/keel/auth_local_session_test.go`（SQLite，不依赖 KEEL_TEST_DSN）：
      claim → token；session/whoami 身份；logout → 401 且重启后仍 401；
      再次 claim 恢复；密码登录覆盖 + 刷新不回落；required 模式 409；
      remote peer/Host 伪造（含本地 token、插件 cookie）→ 403；
      required 模式持有本地 token → 401；bot key 不变成 local-admin。
- [x] 3.2 真实装配 e2e（`runServe` + SQLite，`auth=local-only`）：
      `GET /v1/auth/session` → local-admin；`POST /v1/auth/local-session` → token；
      `GET /v1/auth/whoami` → `isSuperAdmin:true` 且 `app.read` 等为 `all`
      （can() 管理员的服务器侧依据）。
- [x] 3.3 更新 `TestAuthLocalOnlyE2E`（PostgreSQL 门控）到新语义。

## 4. Web：消费身份与显式入口

- [x] 4.1 `web/src/data/identity.ts`：`AuthSessionView` 增加
      `localEntryAvailable`，`parseAuthSession` 解析。
- [x] 4.2 `web/src/data/http.ts`：`POST /v1/auth/local-session` 客户端方法。
- [x] 4.3 `web/src/data/store.ts`：`localMode`/`localAdmin`/`localEntryAvailable`
      signals；detect 在本机模式且 `localAdmin && !sessionId` 时先 claim；
      `enterLocalAdmin()`；logout 后停留在显式入口。
- [x] 4.4 `web/src/screens/login.tsx`：`localEntryAvailable` 时渲染
      "以本机管理员继续"（testID `login-local-admin`），与密码表单并列。
- [x] 4.5 `web/src/screens/settings.tsx` 账号卡：本机管理员标注 + 退出/切换说明；
      能力门使用 `localEntryAvailable`（部署能力），不引入 accountType 枚举。
- [x] 4.6 测试：`store.local-admin.test.ts`（claim/退出/刷新不回落/密码切换/
      can() 管理员）与 `login.harness` 的 `local` / `local-switched` 场景。

## 5. 文档（alpha 零兼容，破坏性行为显式记录）

- [x] 5.1 `site/docs/harness/operations.md` + `site/docs/zh/harness/operations.md`：
      auth 模式表补本机会话/退出语义与 409/403 错误码。
- [x] 5.2 `docs/HARNESS.md`、`docs/RUNBOOK.md`：local-only 退出后需显式恢复；
      本地 CLI 在 opt-out 后需要会话或密码。

## 6. 门禁与证据

- [x] 6.1 `gofmt -l`、`go vet ./...`。
- [x] 6.2 `go test -race -p 1 ./cmd/keel ./internal/auth ./internal/harnessapi ./internal/accessgate -count=1`。
- [x] 6.3 `cd web && nsh check`；`nsh test --target tui` 受影响用例。
- [x] 6.4 `openspec validate keel-local-admin --strict`。
- [x] 6.5 `evidence/`：测试原始输出、实测 curl（session/whoami/local-session/
      logout/remote 403）、浏览器首屏截图与说明。
