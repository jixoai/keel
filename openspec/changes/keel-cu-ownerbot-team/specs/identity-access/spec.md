# identity-access

## ADDED Requirements

### Requirement: Owner Bot 的 configure_cu 配置动作与权限

在既有 `owner` 工具闭合动作集与权限规则保持不变的前提下，Action 集 MUST 扩展 `configure_cu`（加入 schema enum/描述与 permission registry，权限 key 如 `cu.configure`）。该动作 MUST 从会话 ownership tuple 解析调用者，所有参数/权限校验 MUST 先于写入；MUST 仅允许持有相应权限的调用者，且 MUST NOT 授予 Owner Bot 执行 CU 工具的能力。

`configure_cu` MUST 幂等配置 CU 工作区：Keel 模型 Provider/工具、TeamBot/Roster/Captain、本地 ASR/TTS，以及通过 Desk API 初始化/更新 Desk App Profile 默认项。凭据 MUST NOT 出现在响应、日志或事件中。

#### Scenario: 权限不足拒绝

- **WHEN** 调用者缺少 `cu.configure` 或相关 `bot.manage`/`team_bot.manage` 权限调用 `configure_cu`
- **THEN** 返回权限错误且不写入任何 Keel 或 Desk 配置
- **AND** 错误不回显凭据

#### Scenario: 重复执行幂等

- **WHEN** 对相同配置重复执行 `configure_cu`
- **THEN** 不产生重复 Team/模型/Profile 条目
- **AND** 返回无变化或相同版本

### Requirement: configure_cu 的跨服务补偿回滚

`configure_cu` 每一步 MUST 带幂等键与期望版本（乐观并发）。跨服务失败时 MUST 按补偿顺序回滚：先将 Desk Profile 恢复到 previous version，再回滚 Keel 配置；审计 MUST 记录每步 before/after/actor，失败 MUST 返回可读状态。

#### Scenario: 跨服务部分失败回滚

- **GIVEN** Keel 模型/Team 配置已写入，Desk API 在更新 Profile 时失败或版本冲突
- **WHEN** `configure_cu` 中止
- **THEN** 按补偿顺序将 Desk Profile 恢复到 previous version 并回滚 Keel 已写入配置
- **AND** 返回可读失败状态与审计记录
