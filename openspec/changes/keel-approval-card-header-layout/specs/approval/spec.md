# Spec delta: approval (keel-approval-card-header-layout, #760)

## ADDED Requirements

### Requirement: 审批卡排版层级与状态呈现

`ApprovalCard` MUST 用 kit 暴露的 sg `Card`/`CardHeader`/`CardContent` 构框（表面、
边框、圆角与 16px 内边距由 sg 承担）：头部为状态标记 + 状态标题
（`approval-state-title`）+ 右侧徽标（期限/批问）。问题正文 MUST 用 body 级 15px、
常规行高、medium 字重，MUST NOT 放大成标题；已答/已取消/超时态降为 muted。风险说明
MUST 为 muted 正文行 + warning 图标；已取消 MUST 为中性 muted，超时/过期保留 warning
图标 + muted 正文。暂停控件与说明 MUST 同一行；选项 MUST 是 kit `Button`（推荐
`default`、其余 `outline`，只传布局 style）；批问行间 MUST 有 `Separator`。全部
`approval-*` testID 与终端 Enter/箭头/暂停契约 MUST 不变。

#### Scenario: 开放审批的正文与选项层级

- **WHEN** 1280 打开带选项的开放审批卡（`demo-approval`）
- **THEN** `approval-card` 内的 `approval-question` 左边缘相对卡片内缩 ≥16px，字号 15px
  且行高 24px
- **AND** 推荐选项是 primary 表面（背景与主按钮一致），其余选项是 outline 玻璃表面，
  所有选项行高 56px 且 `approval-option-*-row` 与按钮同高
- **AND** `approval-risk` 的图标取 warning 色，正文颜色为 muted，不整段 warning

#### Scenario: 已取消与超时卡片的克制状态色

- **WHEN** 渲染已取消（`scenario=cancelled`）或超时（`scenario=timeout`）的审批卡
- **THEN** 状态标题分别为「已取消」/「已超时」，问题正文为 muted 且字号 15px
- **AND** 已取消的 `approval-cancelled` 行与图标为 muted（非 warning）；超时的
  `approval-timed-out` 行图标为 warning、正文为 muted
- **AND** 卡片内容相对卡片内缩 ≥16px，不贴边

#### Scenario: 暂停控件与说明同行、批问有分隔

- **WHEN** 开放审批带期限（`demo-approval`）或渲染多问题批问（`approval-batch.harness`）
- **THEN** 暂停按钮与提示文案在同一行（y 范围重叠、按钮右侧），不垂直堆叠
- **AND** 批问问题之间以 `Separator` 分隔且各问题行保持独立锁定语义
