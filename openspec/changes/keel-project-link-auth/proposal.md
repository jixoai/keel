# Proposal: keel-project-link-auth

> 立项：2026-12-14。基线：`origin/main` @ `cfe7d758`（#300 已合）。
> 来源：#305 A 轴复核（project-side session link 越权）。

## Why

Project ↔ Session 的三个写入口没有把 Session 当成受关系约束的资源：

- `POST /v1/projects` 带 `sessionId` 时，store 只校验来源 Session 在同租户存在
  （`internal/store/projects.go` 的 `CreateProjectBundle`），handler
  （`internal/harnessapi/projects.go` 的 `createProject`）没有 `session.read` 判定。
- `POST /v1/projects/{id}/sessions` 与
  `DELETE /v1/projects/{id}/sessions/{sessionId}` 只要求 `project.manage`，既没有
  `authorizeSessionResource` 也没有 `Access.Visible`。
- 同一写入从 Session 侧走（`linkSessionProject` / `unlinkSessionProject`）却要求
  `session.read`，形成“换个方向就绕过关系”的不对称。

结果是持有 `project.manage` 但没有目标 Session 关系的账号可以把不可读 Session 关联进项目、
解除别人的关联，或从不可读 Session 新建项目。这违反 `identity-access` 已规定的
“资源级 key 必须同时满足 key 与关系元组，tenant scope 不替代 relation”。
`internal/accessgate/matrix.go` 的 Work IA 注释声称“session-link handlers 也校验可见性”，
与当时的 project 侧实现不符。

## What Changes

- `POST /v1/projects`：解析 source Session 后、写事务前，要求调用方对 source Session 持有
  `session.read`；拒绝时不创建 Project、不写 `project_sessions`。
- `POST /v1/projects/{id}/sessions`：解析 `sessionId` 后、store 写入前要求 `session.read`；
  拒绝时不写 `project_sessions`，也不因 `addMember` 写 `project_members`。
- `DELETE /v1/projects/{id}/sessions/{sessionId}`：删除关联前要求 `session.read`；
  拒绝时原关联保留。
- 三处复用 Session 侧路由已有的 `authorizeSessionResource(..., KeySessionRead)`：
  key 级缺权与关系不满足都在写前 fail-closed（403 `forbidden`），不存在与不可读走同一拒绝，
  不新增区分存在性的响应。
- 不新增路由、不改成功响应形状、不改表结构、不改路由矩阵的权限键（仍为
  `project.manage` / `project.read`）；对可读 Session 的既有调用不受影响。
- 修正 `internal/accessgate/matrix.go` 的 Work IA 注释，准确描述所有 project↔session
  写入口（含 create 的 source Session）都额外校验 `session.read`。

## Capabilities

### New Capabilities

（无。本次只收紧既有 Project 关联写路径的授权。）

### Modified Capabilities

- `work-navigation`: Project 关联/解除 Session（两个方向）以及“从 Session 新建 Project”
  在 `project.manage` 之外 MUST 要求 `session.read` 可见性；不存在/不可读 MUST 统一
  fail-closed 且 MUST NOT 写或删除 `project_sessions`；可读路径与公开 API 形状不变。

## Impact

- `internal/harnessapi/projects.go`：三个写入口增加可见性校验。
- `internal/accessgate/matrix.go`：注释校正（无路由行为变化）。
- `internal/harnessapi/projects_sqlite_test.go`：真实 SQLite store 上的越权与无副作用用例。
- `internal/harnessapi/identity_fake_test.go`：fake access 增加按 Session 拒绝的测试缝
  （与既有 `deniedBotIDs` 同构）。
- 不改：store schema、路由表权限键、成功响应形状、前端与 CLI。
