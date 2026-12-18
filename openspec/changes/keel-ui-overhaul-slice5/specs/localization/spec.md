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

### Requirement: 筛选计数英文单复数

Board 筛选计数的英文 MUST 使用 `1 filter` / `N filters`；工具栏与 Sheet 内 MUST 一致。
中文 MUST 保持既有字面。

#### Scenario: 英文单项筛选
- **WHEN** 英文界面只应用一个筛选
- **THEN** 计数文案是单数，不出现 `1 filters`

#### Scenario: 中文单项筛选
- **WHEN** 中文界面只应用一个筛选
- **THEN** 显示既有「1 个筛选 / 筛选 · 1」字面
