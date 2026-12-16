# Proposal: keel-project-auth-tests

> 立项：2026-12-16。基线：`origin/main` @ `9ee112df`（#311 审计引用的
> `48ee5a5b` 之后 main 前进，但两条剩余项在同处代码仍未变化）。
> 来源：#311（#310 复核 P2 的收尾），Remaining items verified on origin/main:
>
> - 恢复可读后的 link hidden → 201 用例缺失（此前只恢复了 unlink）。
> - `memberBotIds` / `addProjectMember` 只要求 `project.manage`，store 只检查
>   Bot 同租户存在（`SELECT 1 FROM bots`），调用方没有 `bot.read` 也能把不可读
>   Bot 加入项目成员。

## Why

#310/#333 已补齐 project-side session link 的 `session.read` 门与 403
`requiredKey=session.read` 断言；#311 审计确认仍有两处缺口：

1. `TestWorkIAProjectLinkRequiresReadableSession` 在恢复可见性后只解除 hidden
   Session 的关联，从未验证同一 Session 的**关联**在恢复后返回 201——原 P2
   “恢复可读后成功是死代码”的一半仍未被覆盖。
2. 显式成员写入是 project-side 的另一个写入口：
   `POST /v1/projects` 的 `memberBotIds` 与 `POST /v1/projects/{id}/members`
   只做 `project.manage` 检查，随后 store 只查 `bots` 行存在；持有
   `project.manage` 但没有目标 Bot `bot.read`（key + viewer 关系）的调用方可以
   把不可读 Bot 加为项目成员，并在项目 projection/Board 推导中暴露它。

## What Changes

- `internal/harnessapi/projects.go`：
  - 新增 `authorizeProjectMemberBots`：对每个非空、去空白去重后的 Bot id 调用
    `Access.Authorize(principal, bot.read, {tenant, "bot", botID})`，与
    `GET /v1/bots/{id}` / bot 列表同一 key+relation 规则；访问层错误
    fail-closed（500），拒绝直接返回 structured 403。
  - `createProject` 在 source Session 校验之后、logo 校验/store 事务之前校验
    `memberBotIds`；`addProjectMember` 在 store 写入之前校验 `botId`；空 id
    沿用 store 的 400 校验。
  - 语义选择：不是“仅持有 bot.read key 即可”，而是完整 `Authorize`（key 与
    viewer 关系，scope 决定关系可达范围）。理由：`bot.read` 是 resource-scoped
    key；`identity-access` 规定 tenant scope 不得替代 relation，项目成员也不应
    成为绕过 Bot 可见性关系的侧门。allowed 路径仍保持既有 201 响应形状。
  - 不改 `accessgate` 的路由主键（`project.manage` 仍是 edge key），只在 handler
    追加 `bot.read` 门；同步更新 `matrix.go` 与 endpoint catalog 注释。
- SESSION LINK 的 `addMember=true` 仍按既有 `session.read` 门（`work-navigation`
  现行 requirement）；#311 只点名 `memberBotIds` / `addProjectMember`，此处不
  擅自引入第二条门（见 Non-goals）。
- `internal/harnessapi/projects_sqlite_test.go`：
  - 在 `TestWorkIAProjectLinkRequiresReadableSession` 的恢复分支补 link hidden
    → 201（响应形状 + `project_sessions` 行）。
  - 新增 `TestWorkIAProjectMemberRequiresReadableBot`：真实 `accesswire.Bridge`
    + real `access.Authorizer` over SQLite，覆盖不可读/不存在 Bot 的同一 403
    （`requiredKey=bot.read`、`reason=missing_relation`）、`memberBotIds` 混合
    列表原子拒绝、可读 Bot 的 create/add 201、以及删除 `bot.read` grant 后的
    `missing_grant` 拒绝。
- `openspec/changes/keel-project-auth-tests/specs/work-navigation/spec.md`：增加
  “Project membership writes require a readable Bot” delta。

## Non-goals

- 不关闭 #311 之外的 #305/#310 项，不改 store schema、按钮/前端、CLI。
- 不放宽既有 `session.read` 门；不改变 success response shapes。
- 不给 `linkProjectSession` / `linkSessionProject` 的 `addMember=true` 追加
  `bot.read`：该路径已由现行 `work-navigation` spec 的 `session.read` 门约束，
  且 #311 审计指向的是 `memberBotIds` / `addProjectMember`；如产品要收紧该
  路径的 Bot 可见性，应另立 change/issue 明确语义（避免静默发明两套策略）。

## Capabilities

### Modified Capabilities

- `work-navigation`: 显式项目成员写入（create `memberBotIds`、POST
  `/v1/projects/{id}/members`）在 `project.manage` 之外 MUST 要求每个目标 Bot
  的 `bot.read` 可见性；写前 fail-closed、不可读与不存在统一 403、无副作用；
  可读 Bot 的既有成功路径与响应形状不变。

## Impact

- `internal/harnessapi/projects.go`：`authorizeProjectMemberBots`、两个成员写入口的
  写前校验。
- `internal/harnessapi/projects_sqlite_test.go`：恢复 link hidden→201 用例 +
  memberBotIds/addProjectMember 的真实 authorizer 正反用例。
- `internal/accessgate/matrix.go`、`internal/harnessapi/identity.go`：Work IA 注释。
- `openspec/changes/keel-project-auth-tests/`：本 change。
- 不改 schema、路由表主键、前端与 CLI。
