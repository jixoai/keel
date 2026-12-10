# Tasks: keel-bot-grant-coherence

> 三个根因共用一条原则：声明的能力必须被授权覆盖；闭集词表必须有 `list_*`；创建与修复成对；
> 跨层产物必须有受控搬运原语。Fixes jixoai/keel#132.

## 1. 域层自洽（T6）

- [x] 1.1 `internal/botteam/coherence.go`：11 个 builtin 工具的 (tool, action)→permission
      目录；`RequiredKey`、`ToolRequiredKeys`（aggregate 展开全部 action 键）、
      `ToolPermissionKeys`、`CheckToolPermissionCoherence`、`CoherenceError`。
- [x] 1.2 `Bot.ValidateHarnessCoherence()` + `CodeIncoherentHarness`；`Validate()` 保持
      仅形状校验，已存 Bot 可读。
- [x] 1.3 漂移守卫：domain 目录每一行对 `toolsurface.ToolPermissionManifest()` 比对，
      builtin 工具反向逐 action 比对；domain 副本不得出现非 builtin 行。
- [x] 1.4 单测：aggregate 展开、任一 action 键缺失即不可用、空 permissions 全不可用、
      catalog 外工具不误报、完整 Harness 通过。

## 2. HTTP 保存边界

- [x] 2.1 `POST /v1/bots` 与 `PATCH /v1/bots/{id}` 共用
      `botteam.CheckToolPermissionCoherence`（`incoherent_harness` 字段错误），拒绝时不写行。
- [x] 2.2 PATCH 校验的是合并后的存储文档；拒绝后存储 Harness 不变（SQLite 回归）。
- [x] 2.3 SQLite E2E：incoherent POST/PATCH 400 且未落库；coherent 201。

## 3. owner 工具管理面（T1/T2/T3/T5）

- [x] 3.1 `list_permissions {held?}`（`permission.read`）：catalog + 调用者 held 子集；
      held 与 `bridge.Effective` 一致。
- [x] 3.2 `list_bots` 返回 `tools` + 有效 `permissions`（Account grants ∩ Harness）。
- [x] 3.3 `update_bot`（`bot.manage`；改 permissions 另需 `account.permission.grant`）；
      `archive_bot`（`bot.manage`）；`update_team`/`archive_team`（`team_bot.manage`）。
- [x] 3.4 `update_team` 用存储的 revision+hash 重建后 `Seal()`，revision 前进；stale
      `expectedRevision` 为 409。
- [x] 3.5 `resolveHarnessGrants`：省略 permissions 从 tools 推导并与调用者 own 交集；
      显式空 permissions + tools 拒绝并点名键；显式 permissions 走 grant ⊆ own + scope clamp。
- [x] 3.6 共享 profile/account 守卫：非独占时 `invalid_arguments` 点名 profile/Bot，grant
      不变；回归测试证明共享 Bot 的 grant 存活。
- [x] 3.7 `createTeam`/`updateTeam` 成员预检：`{effectiveTools, unusableTools}`，全员不可用
      拒绝。
- [x] 3.8 测试：推导授键、缺键拒绝并点名、显式空拒绝、update 后 write 可用、越权仍拒、
      archive 单向、team CAS、团队体检、默认 tools 的最简调用可成功、缺默认键时错误可行动。

## 4. 子会话产物取回（T4）

- [x] 4.1 `read` schema/description 接受可选 `sessionId`。
- [x] 4.2 `toolauth`：`read {sessionId≠ambient}` 产生 `file.read`（ambient）+
      `session.read`（目标）两条 requirement；缺目标关系 403；其他工具不受影响。
- [x] 4.3 `fileplugin.Read`：`sessionId` 解析为 UUID 并替换 scope；路径长度上界；显式
      `limit > 2000` 为 typed invalid；仍返回该会话 manifest 的 hash。
- [x] 4.4 `GET /v1/sessions/{id}/files/{path...}`：同一 `session.read` 资源门，返回
      content/hash/size/seq/分页字段；缺文件 404；穿越/绝对路径/空段/超限 400；跨租户 404。
- [x] 4.5 accessgate 尾部 `{path...}`：≥1 段、合并剩余段、字面路由优先、`Validate()` 通过、
      矩阵覆盖测试逐路由匹配。
- [x] 4.6 SQLite E2E：父会话经 fileplugin 写子会话产物 → HTTP 取回内容与 manifest hash
      完全一致；无 `session.read` 403；跨租户 404；坏形状 400。

## 5. 门禁与文档

- [x] 5.1 `gofmt -l` 为空；`go vet ./...` 通过。
- [x] 5.2 `go test ./cmd/keel -run TestOwnerTool`（PG，`KEEL_TEST_DSN`）。
- [x] 5.3 `go test ./internal/botteam ./internal/harnessapi ./internal/toolauth ./internal/fileplugin ./internal/accessgate ./internal/toolsurface ./internal/httpapi`。
- [x] 5.4 全量 `go test -race -p 1 -timeout 30m ./...`（记录已知无关 flake 与跳过项）。
- [x] 5.5 OpenSpec delta + `openspec validate keel-bot-grant-coherence --strict`。

## 6. Review follow-ups（PR #134 P1/P2）

- [x] 6.1 P1 共享 profile：store 事务内无 LIMIT 计数 Bot/Profile 并锁 Profile 行；SQLite >500
      Bot 测试证明独占判定不依赖分页；共享 Bot 的 grant 不变。
- [x] 6.2 P1 授权写入原子：`CreateAccountGrants` / `UpdateBotWithGrantReplacement` 单事务；
      写前即时重读调用者 authority；撤销窗口测试与半套 grant 回滚测试。
- [x] 6.3 P1 先验证后写：`update_bot` 完整 Harness（含 coherence）先通过，再同事务写
      grants + 文档；被拒绝调用后 grants 与 Harness byte-identical 测试。
- [x] 6.4 P2 内容路由在任何 manifest 查询前执行 `MaxReadPathBytes` 上界并 400。
- [x] 6.5 P2 extras（media/plugin）无可推导键时 `invalid_arguments` 点名工具并要求显式
      permissions；`image_generate` 正反例测试；描述同步。
- [x] 6.6 P2 零工具成员视为不可用；全员不可用拒绝。
- [x] 6.7 P2 effective authority 读取失败不再回退 Harness 列表：`list_bots`
      `permissionsAvailable:false`，preflight fail closed；注入错误测试。
- [x] 6.8 P2 toolauth：`update_bot` 携带 `permissions` 时要求 `bot.manage` +
      `account.permission.grant`；toolauth requirement 测试。
- [x] 6.9 回归：affected package tests、`go test -race -p 1 ./...`、`gofmt`/`go vet`、
      `openspec validate --strict`、`check-citations`。

## 7. Closing-review follow-ups（PR #134 P1/P2/P3）

- [x] 7.1 P1 PG revoke：`replaceAccountGrantsPG` 先耗尽并关闭 SELECT 结果集，再执行
      DELETE/INSERT（pgx `conn busy` 修复）；SQLite 同步同一形状。
- [x] 7.2 P1 回归：SQLite 与 PG 各有 2 grants→1 的 revoke 测试；owner 工具 PG revoke 测试
      证明被撤销键消失、保留键与 scope 不变（修复前 PG 测试复现 `conn busy`）。
- [x] 7.3 P2 `CreateBot` 文档明确 test/legacy-only，生产创建走带锁的 two 个方法。
- [x] 7.4 P2 账号行锁：替换事务按 account→profile 顺序 `FOR UPDATE`；CreateProfile/
      UpdateProfile(WithOwner) 对 account `FOR SHARE`（SQLite tenant write tx 已串行）。
- [x] 7.5 P2 `create_bot` 在 `CreateAccountGrants` 前再次 recheck authority，拒绝时归档刚建 Bot。
- [x] 7.6 P2 `update_bot` 工具描述修正“省略 permissions 被拒”的矛盾表述。
- [x] 7.7 P2 PG Bot UPDATE 增加 `profile_id = $old` CAS，避免回滚并发 rebind。
- [x] 7.8 P3 toolauth 第二键 denial 负对照；spec 限定目录外工具的拒绝仅在 owner 工具。
