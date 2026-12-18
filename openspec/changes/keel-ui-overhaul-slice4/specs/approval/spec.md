# approval delta (keel-ui-overhaul-slice4)

## ADDED Requirements

### Requirement: 已答回执不重复「已记录」

审批已答回执在 wire 没有审批人/时间时 MUST 只说明「此决定不可撤销」，
MUST NOT 再以「已记录 / Recorded」开头重复同一事实。有审批人/时间时 MUST 继续显示
「由 … 于 … 确认」。

#### Scenario: 缺审批事实的回执
- **WHEN** 已答决策没有 `answeredAt` / `answeredBy`
- **THEN** 回执说明此决定不可撤销，且不再重复「已记录」

#### Scenario: 有审批事实的回执
- **WHEN** 决策 wire 带 `answeredAt` 与 `answeredBy`
- **THEN** 回执显示审批人与时间，不显示编造值
