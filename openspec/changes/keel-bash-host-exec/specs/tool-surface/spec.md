# Spec delta: tool-surface (keel-bash-host-exec)

## MODIFIED Requirements

### Requirement: 各聚合工具的 action 表（闭集）

每个聚合工具的 action MUST 是闭集（见「聚合工具 action 表」）；未列出的 action MUST 拒绝并给类型化错误。`bash` 的闭集 MUST 为 `run | jobs | checkpoint | decide`：`decide {requestId, decision: allow|deny, reason?}` 回答本会话或父会话待决的 host-exec guardian 请求，权限 MUST 映射到 `shell.exec`（与 `sandbox decide` 映射到 `sandbox.run` 的既有先例一致）；未登记 action 返回可用 action 列表。

#### Scenario: 未列出的 action
- **WHEN** 调用 `skills {action:"delete_everything"}`
- **THEN** 返回 `unknown_action` 与可用 action 列表，不产生副作用

#### Scenario: bash decide 只回答待决请求
- **GIVEN** 父会话存在一个 host-exec guardian 待决请求
- **WHEN** 模型调用 `bash {action:"decide", requestId, decision:"allow"}`
- **THEN** 请求被回答并记录 decider；没有匹配的待决请求时返回 `not_found`，不产生任何授权

### Requirement: bash 是主桥

Agent MUST 能通过 `bash` 完成系统操作；bash MUST 由 gbash 提供（可注入自定义命令、自定义
文件系统、跨平台）。gbash 的版本、协议帧、进程模型与许可证 MUST 冻结在
`docs/GBASH-CONTRACT.md`（pin `v0.0.41`；进程内 goroutine、无真实进程、`$$`=1）。
`timeout` MUST 是工具参数，MUST NOT 依赖 bash 的 `timeout` 命令，MUST NOT 使用上游
`ExecutionRequest.Timeout`（其语义是取消+杀，与 keel 冲突）。超时 MUST NOT kill 命令，
而是转入后台作业并返回超时信息与作业 id。
**宿主可执行文件**：`bash` 的会话宿主命令视图 MUST 由有效可执行策略（`shell.host_exec`，
见 `shell-host-exec` spec）控制，默认开放；策略支持全开 / 自定义黑名单 / 自定义白名单
（含别名）/ guardian 鉴权；宿主进程 MUST 由独立 host-command 包执行（`internal/bashbridge`
保持无 `os/exec`），以 keel 进程身份运行，进程组可终止、输出有界、环境构造而非继承；
策略拒绝 MUST 是结构化 `policy.denied` trace 或类型化拒绝，MUST NOT 由 stderr 文本推断。
`bash` 的 `shell.exec` 权限键 MUST 仍是执行的前置门，策略 MUST NOT 授予或撤销该键。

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

#### Scenario: 默认开放下宿主命令可执行并被策略约束
- **GIVEN** 默认安装（无策略行）与会话持有的 `shell.exec`
- **WHEN** 模型调用 `bash {action:"run", command:"node --version"}`
- **THEN** 宿主 `node` 运行并返回退出码与输出；把同一会话策略切为 deny `node` 后同一调用被结构化拒绝且不启动进程

#### Scenario: 策略拒绝不依赖文本
- **WHEN** 被允许的命令打印 `vite: command not found`
- **THEN** 该输出不构成拒绝事实；只有策略的结构化拒绝进入 denials 与审计
