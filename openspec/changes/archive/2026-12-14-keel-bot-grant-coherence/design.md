# Design: keel-bot-grant-coherence

## Context

Bot 的有效权限 = Account grants ∩ Harness permissions（`internal/access`）。两个字段分别维护：
`harness.tools` 是工具白名单，`harness.context.permissions` 是权限收窄。空 permissions 不是
“继承账号”，而是把有效集收窄为空集；运行时 `harnessAllows` 在 key 缺失时直接 deny。这条语义
本身是对的（收窄必须 fail closed），问题在于创建面把“省略 permissions + 默认全部 tools”当作
合法组合，产生“看得见工具、一个也调不动”的 Bot。

## Goals / Non-Goals

**Goals**

- 任何创建/修复面都拒绝“声明的工具 ⊆ 授权覆盖不到”的 Harness。
- 省略 permissions 时从声明的 tools 推导所需键；显式空 permissions 不得静默造废。
- 模型能发现权限词表、能修复误配、能取回子会话产物。
- 三条入口（HTTP POST/PATCH、owner 工具）共用同一判定，副本有漂移守卫。

**Non-Goals**

- 不改变“权限只做加法 / 只由 Account 与 Harness 决定”的既有模型。
- 不引入新的权限键、scope 或身份类型。
- 不改 `/v1/sessions/{id}/file-preview` 行为，不新增数据表。
- 不把 owner/media/plugin 工具纳入 builtin 推导目录（见 D2 的限制）。

## Decisions

### D1. 空 permissions 是 deny-all，不是继承；省略时必须推导

`create_bot` 的三种输入语义：

- `permissions` 省略 + tools 非空：从 tools 推导键（`ToolPermissionKeys`），要求调用者
  effective 集合逐键持有，按调用者 scope（all→tenant）授予。
- `permissions` 显式 `[]` + tools 非空：`invalid_arguments`，消息说明“全部不可用”并列出键。
- `permissions` 显式非空：既有 `grant ⊆ own` + scope clamp 路径。

推导规则集中在 `internal/botteam`，owner 工具与 HTTP 保存边界共用。工具描述与 JSON schema 必须
写明“空权限=deny-all”，否则模型仍会按“省略=继承”的心智模型调用。

### D2. Coherence 方向：声明的每个 action 都必须可调用

`CheckToolPermissionCoherence(tools, permissions)` 对每个声明的工具展开它的全部 action 键；
任一键缺失，该工具即 `unusable`。这是比 issue 里 `bash→shell.exec` 更严格的语义：`bash`
的 `checkpoint` 写 layerfs，需要 `file.write`，所以只授 `shell.exec` 的 bash 仍然半可用（run
可用、checkpoint 不可用），而 coherence 选择把“工具”作为可调用单位，任一 action 不可用就
拒绝声明。这样“工具可用”不是概率判断，避免同一工具在运行中才暴露权限洞。

domain 侧保存一份 builtin tool→key 目录（避免 `botteam` 依赖 `toolsurface`）。漂移测试逐行
比对 `toolsurface.ToolPermissionManifest()`，并对 builtin 工具反向逐 action 比对，任何
新增/改键都会让副本失效。catalog 之外的工具（plugin-published、media、owner）没有可推导的
builtin 键：`create_bot` 在 permissions 省略时必须拒绝并点名该工具、要求显式列出权限；把
“推导不到”当成“不需要键”会再次造出 deny-all Bot。这些工具的运行时键仍由 toolauth 在每次
调用时读取运行时目录。把运行时的 key 复制到 domain 是后续扩展，不在本 change。

### D3. 检索原语：read {sessionId}，双 requirement，hash 来自 manifest

跨会话读取不是“放宽 read 的 scope”，而是新增一条资源关系要求：

- `file.read` 仍落在 ambient session（不允许 tenant 级 file.read 变成无关系读）；
- 目标会话额外要求 `session.read`，由 access engine 判定关系；
- `GET /v1/sessions/{id}/files/{path...}` 的 accessgate 规则是
  `session.read` + `path:id`，与 manifest 列表同门；
- 返回的 `hash` 是目标会话 `file_manifest` 的行值，不重算，调用者可据此比对
  `agent spawn` 的 `Artifacts` 引用；
- 路径先按请求形状拒绝（绝对路径/空段/穿越），再 `NormalizePath`；`limit > 2000` 是 typed
  invalid 而不是静默截断。跨租户会话由 `SessionExists` 答 404，不泄露存在性。

`read` 无 `sessionId`（或等于 ambient）时 requirement 仍只有一条，其他工具完全不受影响。

### D4. 共享 Profile/Account：授权替换要求独占且原子

`POST /v1/bots` 接受已有 `profileId`，因此两个 Bot 可以共用一个 Profile/Account，多个
Profile 也可以指向同一 Account。`update_bot` 的授权替换编辑的是 Account 的 direct grants，
盲替换会撤销共享者的授权，甚至改到人类账号。

选择“要求独占”而不是“只删本 Bot 需要的键”：后者需要枚举同 Account 的全部 Bot 及其 Harness，
在人类账号/多 Profile 场景下仍无法安全判断，且“保留键”会让账号 grant 集合与任何单个 Bot
的声明脱节。独占检查（kind=bot、唯一 Profile、无其他 Bot 使用同一 Profile）语义简单、失败
可见：拒绝时 `invalid_arguments` 点名共享的 profile/Bot，并提示用 `create_bot` 的独立账号或
走身份 API。

独占检查 MUST 在写入事务内、无 LIMIT 地计数，并按 account→profile 顺序锁住 Account 与 Profile 行（PG `FOR UPDATE`；Profile 创建/rebind 对 Account `FOR SHARE`，SQLite
tenant write tx），因为任何有界列表都不能证明独占；一个在扫描之后创建的共享者必须被锁串行化。
完整的 Harness（含 coherence）先验证，随后 grant 替换与 Bot 文档在同一个事务提交；调用者
authority 在事务前即时重读，解析与写入之间被撤销的调用必须拒绝。`create_bot` 的 grants 也用
单事务批量写入（失败归档刚创建的 Bot），避免半套授权。

### D5. 管理面与审计成对

`list_permissions` 是只读目录（`permission.read`）；`update_bot`/`archive_bot` 用
`bot.manage`，其中权限变更额外要求 `account.permission.grant`，审计行与 create 同形
（grant/revoke 都写 `source=owner_tool`）。`update_team`/`archive_team` 用
`team_bot.manage`；`update_team` 以 `expectedRevision` 做 CAS，stale 为 409。任何创建
动作都配一个 update/archive，避免“误配只能重建”。
