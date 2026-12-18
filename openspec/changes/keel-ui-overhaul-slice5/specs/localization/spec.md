# localization delta (keel-ui-overhaul-slice5)

## ADDED Requirements

### Requirement: 英文错误态不回显后端中文

当界面语言为 `en` 时，错误面 MUST NOT 拼接后端返回的中文句子；MUST 使用本地化的
状态标题与说明（必要时保留 request id / code）。`zh-CN` 下既有中文细节保持。
本规则覆盖 `errorMessageOf`、Board failure 明细、Records/Identity 错误面与设置错误提示。

#### Scenario: 英文 500
- **WHEN** `locale: "en"` 下后端返回 `500 服务暂时没有响应`
- **THEN** 页面显示英文错误说明，不出现中文句子
- **AND** request id 仍可见

#### Scenario: 中文 500
- **WHEN** `locale: "zh-CN"` 下同一响应
- **THEN** 既有中文说明保持

### Requirement: 筛选计数只出现一处

Board 的筛选摘要 MUST 只在工具栏显示一次（`Filters · 1` / `筛选 · 1`），不得再显示第二个计数，
也不得出现 `1 filters`。本批通过删除重复徽标修正，不新增单复数 key。

#### Scenario: 英文单项筛选
- **WHEN** 英文界面只应用一个筛选
- **THEN** 只出现 `Filters · 1`，不出现 `1 filters`，也不出现第二个计数

#### Scenario: 中文单项筛选
- **WHEN** 中文界面只应用一个筛选
- **THEN** 只出现「筛选 · 1」，不出现重复计数
