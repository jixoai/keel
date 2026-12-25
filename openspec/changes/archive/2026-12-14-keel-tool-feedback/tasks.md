# Tasks: keel-tool-feedback

> 契约：成功带 state，失败带 hint + next_action，schema/描述自述能力边界。
> Fixes jixoai/keel#158.

## 1. 通用反馈形状（`internal/toolsurface`）

- [x] 1.1 `feedback.go`：`ToolFeedback{Hint, NextAction, State}`、
      `ToolNextAction{Tool, Action, Example}`、`ToolState{Changed, Values}`、
      `WithFeedback` 合并函数；`Example` 含 `action`。
- [x] 1.2 `errors.go`：`ErrorResultWithFeedback`；`ErrorResult` 保持原签名并委托零反馈；
      既有 `error.{code,tool,message,...}` 字段不变。
- [x] 1.3 `surface.go`：`schemaWithActions`（闭集 enum）；`unknown_action` 增加闭集 hint；
      非 JSON 参数增加 hint。
- [x] 1.4 `owner.go`：schema `action` 用 enum；描述补闭集、Not supported -> use、
      hint/next_action/state 示例；导出 `OwnerActions()`。

## 2. owner 错误反馈

- [x] 2.1 `owner_feedback.go`：`ownerErrorFeedback` 按 code 兜底 + 按 extra 具体化；
      每个 owner 可达 code 都有非空 hint（含未来 code 的 fallback）。
- [x] 2.2 `create_bot` 撞已有 `botId`：hint 点名 `update_bot` / `archive_bot` + 完整动作表；
      `next_action` 为 `owner.update_bot`，示例带 `botId`。
- [x] 2.3 `update_bot` 缺 `account.permission.grant`：hint 点名 key、tenant scope、
      省略 permissions 的替代路径、`list_permissions {held:true}`；`next_action` 指向
      `list_permissions`。
- [x] 2.4 未知权限键：Levenshtein 最近邻（≤3，候选只来自 `access.All()`）+ catalog 指引。
- [x] 2.5 声明工具缺权限：`unusableTools` + `missingPermissions` 进 extra；
      hint 输出 `tool -> required key` 并建议补键/删工具。
- [x] 2.6 团队全员 unusable：逐成员输出 unusableTools + missingPermissions；
      诊断结构新增 additive `missingPermissions`。
- [x] 2.7 其余路径：bot/team 找不到、归档单向、团队 revision CAS、shared profile、
      name/botId/teamBotId/roster/provider+model 缺失、后端故障、未接线、缺 run scope、
      store conflict，均有 hint；可修复者带 next_action。
- [x] 2.8 `ownerStoreResultExtra`：把 `botId` / `teamBotId` 带入错误上下文，hint 可点名 id。

## 3. owner 成功状态

- [x] 3.1 `create_bot` / `update_bot`：`state.values` 含 `tools`、`permissions`、
      `effectivePermissions`（实时 Account∩Harness 重读）、`permissionsAvailable`、
      `modelKind`；`changed` 记录 `bot.created` 或实际变化字段。
- [x] 3.2 `archive_bot` / `archive_team`：`changed: ["archived"]`，`values` 含 id 与
      `archived:true`。
- [x] 3.3 `create_team` / `update_team`：`state.values` 含 roster、`revision`、`members`
      （成员诊断）；`update_team.changed` 含实际变化字段 + `revision`。
- [x] 3.4 `list_bots` / `list_teams` / `list_permissions`：`state {changed: [], values: count...}`。
- [x] 3.5 成功文档既有字段（`bot` / `teamBot` / `bots` / `teamBots` / `permissions` 等）
      全部保留，测试断言未改名。

## 4. 回归用例

- [x] 4.1 OwnerBot 序列 fixture：创建成功 → 重复 create_bot 的 conflict hint 含
      `update_bot` → 缺 grant 的 update_bot hint 含 `account.permission.grant` →
      补权成功 state 含 `effectivePermissions`。
- [x] 4.2 错误路径表：unknown_action、invalid_arguments（缺 name / 未知权限键）、
      missing resource（authorizer 先拒绝）、conflict、permission_denied、
      backend_error、not_wired、run_scope_missing；逐项断言 hint 非空且 envelope
      `code/tool/message` 未丢。
- [x] 4.3 直接 code 表：`ownerErrorFeedback` 对每个 typed code 都产出非空 hint；
      `next_action.example.action == next_action.action`。
- [x] 4.4 未知权限键 hint 含最近邻 `file.read` 与 `list_permissions`。
- [x] 4.5 团队全员 unusable hint 含两个成员 id、`write`、`file.write`；
      结构化诊断的 `missingPermissions` 正确。
- [x] 4.6 成功 state：create/update/team 的 `changed`、`values`、`revision`，
      且既有字段名未变。
- [x] 4.7 toolsurface：schema enum 等于 `ownerActions`；描述含闭集/Not supported ->
      use/反馈示例；`ErrorResultWithFeedback` 保留 envelope 且 text 与 structured 一致；
      `WithFeedback` 只增不改。

## 5. 门禁

- [x] 5.1 `gofmt -l` 为空。
- [x] 5.2 `go vet ./...` 通过。
- [x] 5.3 `go test -race -p 1 ./cmd/keel ./internal/toolsurface ./internal/botteam -count=1`
      通过（`KEEL_TEST_DSN` 指向本地 PostgreSQL）。
- [x] 5.4 `openspec validate keel-tool-feedback --strict` 通过。
- [x] 5.5 提交信息带 `🤖jixoai/keel@quarry49⌨️`；PR 引用 #158，含 before/after 与测试原文。
