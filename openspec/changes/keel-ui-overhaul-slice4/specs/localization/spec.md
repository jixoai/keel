# localization delta (keel-ui-overhaul-slice4)

## ADDED Requirements

### Requirement: Records 全量双语

Records 的页面标题、描述、事实、筛选（时间范围/事件类型/结果/搜索）、事件类型词、结果词、
表头、空/错/不可用/权限/加载五态、详情事实与动作、导出提示与 CSV 表头、a11y MUST 经
`t(key)` 渲染，并同时在 `en`/`zh-CN` 提供同参数 key。中文 MUST 保持既有字面；英文 MUST
完整、无中文硬编码标签。fixture 的事件句子与账号名是数据，保持原文。

#### Scenario: 英文 Records
- **WHEN** 以 `locale: "en"` 打开 Records
- **THEN** 标题、筛选、表头、五态、详情与导出提示均为英文
- **AND** 除 fixture 数据外不出现中文

#### Scenario: 中文 Records 不回归
- **WHEN** 以 `locale: "zh-CN"` 打开同一页
- **THEN** 既有人话与断言字面保持

### Requirement: Identity 英文标题与单复数

账号页英文标题 MUST 是复数「Accounts」（单个账号名称的回退仍可为「Account」）。
权限组成员数 MUST 按数量使用单数或复数（1 member / N members）。权限组类型 MUST 使用
一致的英文词（Built-in / Custom）。

#### Scenario: 英文账号页标题
- **WHEN** 以英文打开账号索引
- **THEN** 页面标题是 Accounts，不是 Account

#### Scenario: 英文成员数
- **WHEN** 一个权限组只有一个成员
- **THEN** 显示「1 member」，不是「1 people」

### Requirement: 审批回执不重复「已记录」

审批已答回执在 wire 没有审批人/时间时 MUST 只说明「此决定不可撤销」，
MUST NOT 再重复「已记录 / Recorded」。

#### Scenario: 缺审批事实的回执
- **WHEN** 已答决策没有 `answeredAt` / `answeredBy`
- **THEN** 回执说明此决定不可撤销，且不再以「Recorded」开头
