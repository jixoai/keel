# approval delta (keel-ui-overhaul-slice3)

## ADDED Requirements

### Requirement: 已答回执显示审批人与时间

审批卡的已答回执 MUST 在 wire 提供 `answeredAt` 与 `answer.answeredBy` 时显示审批人与
时间；字段缺失时 MUST 退回中性的「不可撤销」说明，MUST NOT 编造审批人/时间。
390 的 Pause/Resume 与 Details 命中区 MUST ≥44px；右侧状态栏打开时约 288px 宽的卡片
MUST NOT 让标题、说明或选项横向裁切。

#### Scenario: 已答回执有审批事实
- **WHEN** 决策 wire 带 `answeredAt` 与 `answeredBy`
- **THEN** 回执显示「由 … 于 … 确认」，时间跟随界面语言

#### Scenario: 已答回执缺审批事实
- **WHEN** 决策 wire 只有状态没有审批人/时间
- **THEN** 回执只显示不可撤销说明，不出现空标签或编造值
