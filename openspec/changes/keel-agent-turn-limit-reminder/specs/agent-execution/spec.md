# agent-execution delta (keel-agent-turn-limit-reminder)

## ADDED Requirements

### Requirement: 默认回合不受限，显式上限可选

一次 run 在不配置回合上限时 MUST 不因回合数被硬停：默认 `MaxTurns` MUST 为 `0`，`0`
MUST 表示无限回合，仅在 `MaxTurns > 0` 时才在达到该回合数后以
`stopReason=max_turns` 结束。租户文档 `agent.maxTurns` MUST 保持 `>= 0` 校验：
省略/0 表示沿用部署默认（默认 0 = 无限），正整数表示显式硬上限，并由服务装配应用到
runner。`agentloop.DefaultMaxTurns` 与同源契约 MUST 保持 0 = 无限、正数 = 上限。限制被
显式配置时，runner MUST 仍在恰好达到上限回合后停止并标记 `max_turns`；`MaxTurns=0`
MUST NOT 静默回退到早期默认 8。

#### Scenario: 默认运行超过 8 回合
- **WHEN** 一个未配置 `MaxTurns` 的 runner 执行脚本化的 12 个工具回合后给出最终答复
- **THEN** 该 run 完成且 `stopReason` 不是 `max_turns`（为 `end_turn`）

#### Scenario: 显式正整数仍是硬上限
- **WHEN** runner 的 `MaxTurns` 设为 3，脚本提供多于 3 个回合
- **THEN** run 在第 3 个回合后停止，attempt 摘要的 `stopReason` 为 `max_turns`

#### Scenario: 租户正数上限生效
- **WHEN** 租户文档显式设置 `agent.maxTurns > 0`
- **THEN** 装配后的 runner 使用该值作为回合上限；未设置/0 时为无限

#### Scenario: 零不回退到 8
- **WHEN** runner 的 `MaxTurns` 为 0 且脚本超过 8 个回合
- **THEN** run 不被第 8 回合截断，而是继续到脚本自然结束
