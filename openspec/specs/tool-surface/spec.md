# tool-surface Specification

## Purpose
Keel 的模型可见工具面契约：内建工具恒定为 11 个，动态能力通过 action 进入而非新增工具名；各聚合工具 action 为闭集，bash 是主桥，输出有界，MCP 只经聚合工具与 CLI 暴露，read/write/edit 是薄接口，后台作业统一由 JobManager 管理。

## Requirements

### Requirement: 内建工具面恒定（11 个）

模型可见的**内建**工具集合 MUST 恒定为：`bash`、`read`、`write`、`edit`、`mcp`、`skills`、
`tasks`、`agent`、`approve`、`notify`、`creation`。**动态能力**（MCP server、技能、任务、订阅源）
MUST 通过 action 进入，MUST NOT 为其新增工具名。工具总数 MUST 与接入的 MCP server 数、技能数、
任务数无关。`creation` MUST 始终存在于内建面；`keel.creation` 停用时其 actions MUST 返回
`plugin_disabled`，工具名不消失。`creation` 工具由 Harness 内建持有，`keel.creation` 只提供 action
后端；停用不触发「插件工具注册副作用」的撤销范围。插件 MAY 在安装时通过 `provides.tools` 显式扩展工具面（安装审批、改变清单哈希、
面板可见）；MUST NOT 在运行中静默增删。

产品层 MAY 注册不属于内建面、也不属于 `provides.tools` 的产品额外工具（媒体/决策族、
super-agent worker 的 `report`/`ask`、owner administration 的 `owner`）。这些额外工具：
- MUST 有运行时工具权限目录中的 `(tool, action)` 声明；
- MUST 只有出现在 Bot 的 Harness 白名单时才进入该 Bot 的模型面；
- 条件未满足时 MUST NOT 被注册（例如未配置媒体 provider 时不注册媒体工具）；已注册但后端
  缺失时 MUST 返回类型化拒绝，不得静默放行。
内建工具计数 MUST NOT 把这些额外工具算进去；G0 断言的“精确集合”是 11 个内建工具 ∪ 已审批
`provides.tools` ∪ 当前已注册的产品额外工具。

#### Scenario: 挂 100 个 MCP server 工具面不变
- **WHEN** Harness 装配了 100 个 MCP server
- **THEN** 模型可见工具清单仍为 11 个内建工具，清单哈希不变

#### Scenario: 插件扩展是显式变更
- **WHEN** 安装一个声明了 `provides.tools` 的插件并通过审批
- **THEN** 工具清单新增该工具、清单哈希变化并可见；卸载后恢复；运行中不静默出现或消失

#### Scenario: 产品额外工具不改变内建计数
- **WHEN** 产品层注册媒体、super-agent 或 owner 额外工具
- **THEN** 内建工具清单仍精确为 11 个
- **AND** 只有 Harness 列出该额外工具的 Bot 才能调用它
- **AND** 每个动作都有权限声明并在 toolauth 入口拒绝未授权调用

#### Scenario: 终局工具集断言
- **WHEN** 运行工具面断言（G0）
- **THEN** 模型可见集合精确等于 11 个内建工具 ∪ 已审批的 `provides.tools` ∪ 当前已注册的产品额外工具，多一个少一个都失败

### Requirement: 从 v1 工具名破坏性迁移

v1 已在模型面暴露的工具 MUST 按「v1 工具名迁移表」迁移；旧名 MUST 删除（无 shim、无别名、不做双轨）。

#### Scenario: 旧名不可调用
- **WHEN** 模型调用 `spawn_subagent` 或 `mcp__fs__read`
- **THEN** 返回 `unknown_tool`，不路由到新 action，不留兼容层

#### Scenario: 迁移表可机检
- **WHEN** 运行工具注册表快照断言
- **THEN** 快照中不存在上表「删除」列的具体名字（精确名，不用子串 grep）；
  `spawn_subagent` / `creation_*` / `mcp__<server>__<tool>` 的注册点为 0

### Requirement: 各聚合工具的 action 表（闭集）

每个聚合工具的 action MUST 是闭集（见「聚合工具 action 表」）；未列出的 action MUST 拒绝并给类型化错误。

#### Scenario: 未列出的 action
- **WHEN** 调用 `skills {action:"delete_everything"}`
- **THEN** 返回 `unknown_action` 与可用 action 列表，不产生副作用

### Requirement: agent 聚合工具只用于内部子代理

`agent` MUST 提供上表动作，只用于 Keel 内部子代理（独立会话与任务卡）。外部运行时
（Codex/Claude/DSH）MUST 通过 provider 工具接入（如 `keel.oar`），MUST NOT 伪装成内部 agent、
MUST NOT 出现在 `agent list`。外部运行时的调用 MUST **归属发起它的任务卡**（作为工具调用事实），
MUST NOT 为它建子卡、MUST NOT 把其内部细节写进任务图。

#### Scenario: fork 出并行子代理
- **WHEN** 调用 `agent {action:"fork", eventSeq:42}`
- **THEN** 创建独立会话与任务卡（`parentTaskId` 指向原点卡），文件视图来自 42 之前的前缀

#### Scenario: 外部运行时不冒充内部 agent
- **WHEN** 一个 OAR 外部运行时被调用
- **THEN** 它以外部工具的形式出现并有专用渲染器，不出现在 `agent list`，不产生子卡

### Requirement: bash 是主桥

Agent MUST 能通过 `bash` 完成系统操作；bash MUST 由 gbash 提供（可注入自定义命令、自定义
文件系统、跨平台）。gbash 的版本、协议帧、进程模型与许可证 MUST 冻结在
`docs/GBASH-CONTRACT.md`（pin `v0.0.41`；进程内 goroutine、无真实进程、`$$`=1）。
`timeout` MUST 是工具参数，MUST NOT 依赖 bash 的 `timeout` 命令，MUST NOT 使用上游
`ExecutionRequest.Timeout`（其语义是取消+杀，与 keel 冲突）。超时 MUST NOT kill 命令，
而是转入后台作业并返回超时信息与作业 id。

#### Scenario: 超时转后台
- **GIVEN** 一条命令以 `timeout=30s` 启动
- **WHEN** 30 秒后仍未结束
- **THEN** 命令转入后台作业（独立 Session+goroutine，非同一 session 的 `&`）继续执行，
  返回超时说明与可查询的作业 id，不丢已产生的输出

#### Scenario: manual/checkpoint 策略的显式结算
- **GIVEN** 租户文档设置 `filesystem.capture.mode=manual`
- **WHEN** 模型调用 `bash {action:"checkpoint"}`（不执行任何命令）
- **THEN** 执行空间中待结算的变更作为一条 `fs.capture` 结算；没有待结算变更时返回
  `captured:false`，不追加第二条事件

#### Scenario: 契约 pin 后才可开工
- **WHEN** `docs/GBASH-CONTRACT.md` 未冻结
- **THEN** `bash` 的实现任务保持阻塞，不得以"先写再说"绕过

### Requirement: 输出必须有界

工具结果 MUST 只携带 head/tail 摘要与 blob 引用；完整输出 MUST 流式写入 layerfs。单次工具结果
进入模型上下文的部分 MUST 有固定上限（按字节或 token）。MUST NOT 因输出过大撑爆上下文或进程内存。

#### Scenario: 超大输出
- **WHEN** 命令产生 200MB stdout
- **THEN** 进程内存不随输出线性增长，模型看到 head/tail 与可再读的引用

### Requirement: MCP 只经聚合工具与 CLI 暴露

MCP 服务 MUST 通过 `mcp` 聚合工具（`list` / `describe` / `call`）或 gbash 的 `mcp` CLI 暴露。
MUST NOT 生成 `mcp__<server>__<tool>` 形式的硬编码工具名（这是**对 PI 命名的有意偏离**，
理由＝恒定工具面；偏离 MUST 登记在 `docs/PI-PARITY.md`）。聚合工具与 CLI MUST 共用同一个
registry，CLI 只是 shim。二进制内容 MUST 以 content block 返回，MUST NOT 经 stdout 传输。

#### Scenario: 服务增删不影响清单
- **WHEN** 一个 MCP server 被移除
- **THEN** 工具清单不变，`mcp list` 不再列出它，模型仍可用 `mcp` 调用其它 server

#### Scenario: 偏离已登记
- **WHEN** 审查 `docs/PI-PARITY.md`
- **THEN** 有「MCP 工具命名」偏离条目，写明理由、影响面与验收方式

### Requirement: read/write/edit 是薄接口

`read`/`write`/`edit` MUST 只是 file-plugin 的薄接口：解析 `file_manifest`（**会话作用域**）、
调用 layerfs、追加 `fs.write` 事件、并**写穿到执行空间**（若已物化）。它们 MUST NOT 引入第二套
写路径，MUST NOT 在工具层做版本合并或冲突策略（冲突语义属于 file-plugin 契约）。
bash 执行空间的 layerfs MUST 挂在**非根挂载点**（`MountableFileSystem`）：gbash 在 session
初始化时向根 FS 写约 263 次虚拟命令桩（`/bin/*`、`/usr/bin/*`），直接把 layerfs 作为根会让
这些桩污染内容寻址层（`docs/GBASH-CONTRACT.md` §4.2，实测）。

`read` MUST 接受可选 `sessionId`，用于按会话 id 取回另一个会话（例如子代理）的 layerfs
产物。该参数存在且不等于 ambient session 时，调用 MUST 同时满足两条权限要求：
`file.read`（ambient session）与目标会话的 `session.read` 关系；仅有粗粒度 file.read
MUST NOT 读取其他会话。返回的 `hash` MUST 是目标会话 `file_manifest` 中该 path 的 hash
（MUST NOT 重算），分页仍受默认 200 行 / 最大 2000 行边界约束，路径 MUST 先规范化并拒绝
穿越。未提供 `sessionId` 时，权限要求与会话作用域 MUST 与变更前完全一致；
`write`/`edit` MUST 继续只作用于 ambient session。

#### Scenario: write 后 bash 立即可读
- **WHEN** 先 `write a.txt`，再 `bash cat a.txt`
- **THEN** 能读到新内容（写穿生效），不需要重新物化，且 layerfs 中不出现 gbash 的命令桩

#### Scenario: read 支持分页
- **WHEN** 读取一个超大文本文件
- **THEN** 支持 offset/limit 分页，默认返回有界片段并标注总行数

#### Scenario: 按子会话 id 取回产物
- **WHEN** 父会话调用 `read {path:"artifacts/a.html", sessionId:"<子会话>"}`
- **THEN** 返回子会话 manifest 中该 path 的内容与完全相同的 hash
- **AND** 权限判定要求 ambient `file.read` 与目标会话 `session.read` 同时通过
- **AND** 缺少目标会话关系时回答 permission denied，不返回任何字节

### Requirement: 工具契约模板

每个工具 MUST 声明并实现：幂等键（有副作用的调用）、超时语义、取消传播、输出截断策略、
类型化错误码、内存档位（该工具允许的最大驻留内存）。MUST NOT 让插件自行发明错误形态。
内核侧 `AgentTool` 若无这些字段，MUST 由 Harness 包装层补齐并在 tasks 中单列接口扩展任务。

#### Scenario: 重试不重复副作用
- **WHEN** 一次有副作用的工具调用因网络/进程故障被重试
- **THEN** 相同幂等键只产生一次效果，重复调用返回首次结果

#### Scenario: 取消传播
- **WHEN** 用户在运行中取消一个 run
- **THEN** 正在执行的工具收到取消信号，可清理资源并返回 cancelled 终态，不留下孤儿进程

### Requirement: JobManager 统一管理后台作业

后台作业 MUST 由 JobManager 统一登记（`nohup/jobs/ps` 视图是 keel 自研命令，读 JobManager）。
一个作业 MUST 独占一个独立 gbash `Session` 与独立 goroutine（同 session 的 `Exec` 串行且后台任务
出 `Exec` 即 cancel，故同 session `&` 不能承载跨调用存活）。其「pid」MUST 是 keel 作业 id，
MUST NOT 暴露 gbash 的 `$$`/`$!`（前者恒为 1，后者是虚拟标签）。JobManager MUST 提供全局与
每组上限、查询、输出引用（blob）与退出状态；超限 MUST 拒绝新作业，MUST NOT kill 已有作业。
作业持久化事实（id/命令/cwd/输出引用/退出码）MUST 落库；**因作业载体是进程内 goroutine，
Harness 重启 MUST 把未收敛作业一律收敛为终态（`exited`/`interrupted`）并保留可读输出**，
MUST NOT 声称「重新挂上仍在运行的作业」。

#### Scenario: 重启后恢复事实并收敛终态
- **WHEN** Harness 进程重启而一个后台作业此前未收敛
- **THEN** JobManager 从持久化事实恢复其查询与输出引用，状态收敛为 `interrupted`
  （原因标注 harness restart），MUST NOT 出现「仍在运行」的假状态

#### Scenario: 孤儿回收
- **WHEN** 一个会话被删除而其后台作业仍存活
- **THEN** 作业的 session context 被取消并按策略终止，作业被标记终态，进程内不留孤儿 goroutine

#### Scenario: 作业结束结算执行空间变更
- **WHEN** 一个后台作业写完文件后退出（其父 run 可能已结束）
- **THEN** 它以一条 `fs.capture`（payload 携带 `jobId`，不依赖 run lease）结算变更，
  见 layerfs「capture 默认实时、按批结算」

### Requirement: 工具反馈契约（hint / next_action / state）

工具结果 MUST 同时是「事实」与「下一步」的载体。每个内置工具（含产品额外工具）的结果 MAY
携带三个 additive 字段；既有 JSON envelope 字段 MUST NOT 重命名或删除。每个类型化错误
MUST 带非空 `hint`，说明发生了什么、为什么、下一步能做什么；成功结果 MAY 带一句确认。
当存在另一个模型可调用 action 能修复本次调用时 MUST 提供 `next_action`，其 `example` MUST
是可直接复制的完整参数对象且包含 `action` 字段。成功变更 MUST 提供 `state`：`changed`
是本次实际变化的字段/创建标记，`values` MUST 包含模型的可自证有效状态；团队另含
`revision`。`effectivePermissions` MUST 是实时 Account grants ∩ Harness 的结果，MUST NOT
回显可能已被撤销的 Harness 列表；读取失败时 MUST 用 `permissionsAvailable:false` 明示，
而不是伪造。

#### Scenario: 成功结果可自证

- **WHEN** `update_bot` 成功改变 tools/permissions
- **THEN** 结果含 `state.changed`（含 `tools`/`permissions`）与 `state.values` 的
  `tools`、`permissions`、`effectivePermissions`、`permissionsAvailable`
- **AND** 既有 `bot` 文档字段名与值语义不变（`error.code`/`error.tool`/`error.message`
  等 envelope 字段也不重命名或删除）

#### Scenario: 未接线与缺作用域不诱导重试

- **WHEN** owner backend 未接线，或调用缺少 run/tenant/session scope
- **THEN** 返回 `not_wired` / `run_scope_missing` 且 `hint` 非空，明确说明这是接线故障、
  换参数重试无效

### Requirement: 可恢复错误点名可用的修复动作

`conflict`、`permission_denied`、`invalid_arguments` 可恢复错误 MUST 点名修复动作：
`create_bot` 的 `botId` 冲突时 MUST 点名 `update_bot` 与 `archive_bot`，`next_action`
MUST 指向 `update_bot`。缺 `account.permission.grant` 时 MUST 点名该键、scope 与获得
方式，并 MUST 给出省略 permissions 的替代路径，`next_action` MUST 指向可调用的自查
action。未知权限键 MUST 从权限目录给最近邻并 MUST 指向 `list_permissions`，MUST
NOT 发明目录外的键。声明工具缺少权限键时 MUST 输出 `tool -> required key` 并 MUST
建议补键或删工具。团队全员 unusable 时 MUST 逐成员列出 unusable tools 与缺失键，
诊断 MAY 加 `missingPermissions`（additive）。

#### Scenario: OwnerBot 重复创建后改走 update_bot
- **WHEN** `create_bot {botId:"researcher",...}` 对已存在的 `researcher` 再次调用
- **THEN** 返回 `conflict`，`hint` 含 `botId "researcher" already exists`、`update_bot`、
  `archive_bot` 与完整动作表
- **AND** `next_action.tool=owner`、`next_action.action=update_bot`，示例含
  `botId:"researcher"`
- **AND** 不产生第二个 Bot 行

#### Scenario: update_bot 缺授权键时点名精确键
- **WHEN** 调用者不持有 `account.permission.grant` 却调用
  `update_bot {botId, permissions:[...]}`
- **THEN** 返回 `permission_denied`，`permission` 字段为 `account.permission.grant`
- **AND** `hint` 含该键、tenant scope、省略 permissions 的替代路径与 `list_permissions`
- **AND** `next_action.action=list_permissions`，示例 `held:true`
- **AND** 不写入任何 grant，存储 Harness 不变

#### Scenario: 未知权限键给出最近邻
- **WHEN** 请求 `permissions:["file.reed"]`
- **THEN** 返回 `invalid_arguments`，`hint` 含 `Nearest valid keys` 与 `file.read`
- **AND** `next_action.action=list_permissions`

#### Scenario: 声明工具缺键
- **WHEN** `tools:["read","write"]` 但 permissions 只有 `file.read`
- **THEN** 返回 `invalid_arguments`，`hint` 含 `write -> file.write`
- **AND** 建议补 `file.write` 或删除 `write`

#### Scenario: 团队全员不可用
- **WHEN** 每个 roster 成员都有 unusable 工具
- **THEN** `create_team`/`update_team` 拒绝，`hint` 逐成员列出 unusable tools 与缺失键
- **AND** 结构化成员诊断含 `missingPermissions`

### Requirement: owner 工具的能力边界进 schema 与描述

`owner` 工具的能力边界 MUST 进 schema 与描述：schema 的 `action` 属性 MUST 使用 `enum`
精确枚举闭集动作；描述 MUST 显式声明「These are the ONLY supported operations」，MUST
给出「Not supported -> use X」映射，并 MUST 给出 `hint` / `next_action` / `state` 的示例。
闭集 MUST 包含 `list_sessions`（只读、经可见关系过滤）且 MUST NOT 新增内建工具（内建
工具计数仍为 11）。

#### Scenario: 能力边界在首次调用前可见
- **WHEN** 模型读取 `owner` 的 schema 与描述
- **THEN** schema 的 `action.enum` 精确等于 `ownerActions`，含 `configure_cu` 与 `list_sessions`
- **AND** 描述含闭集清单、`Not supported -> use` 映射与 `hint`/`next_action`/`state` 示例
- **AND** 内建工具面仍精确为 11 个工具，未新增第十二个内建工具
