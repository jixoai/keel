# localization delta (keel-ui-overhaul-slice3)

## ADDED Requirements

### Requirement: Teams 双语完整

Teams 索引、团队详情（使命/名单/成员/运行/记录）、创建/添加成员/更换队长/启动/确认框
的可见文案与 a11y MUST 经 `t(key)` 渲染，并在 `en`/`zh-CN` 同时存在同参数 key。
中文 MUST 保持既有字面；英文 MUST 完整、无中文硬编码标签。fixture 用户内容
（团队名、使命、Bot 名）保持原文。

#### Scenario: 英文 Teams
- **WHEN** 以 `locale: "en"` 打开 Teams 索引与一个团队详情
- **THEN** 标题、筛选、空/错/权限态、表格/卡片、详情动作与确认框均为英文
- **AND** 除 fixture 用户内容外不出现中文

#### Scenario: 中文 Teams 不回归
- **WHEN** 以 `locale: "zh-CN"` 打开同一页面
- **THEN** 既有人话与断言字面保持

### Requirement: 设置内容页、插件页与登录门双语完整

模型接入、密钥、插件 section、独立插件页与登录门（required / bootstrap / must-change /
offline / denied / success）的可见文案与 a11y MUST 经 `t(key)` 渲染，并在 `en`/`zh-CN`
同时存在同参数 key。中文保持既有字面；英文完整、无中文硬编码标签。设置首页分组/卡片
MUST NOT 因本 change 改版（Owner #381）。

#### Scenario: 英文模型接入
- **WHEN** 以 `locale: "en"` 打开设置 → 模型接入
- **THEN** 当前默认模型、Provider 卡片、加载/空/错/权限态与主要动作为英文
- **AND** 中文 locale 的既有断言字面不变

#### Scenario: 英文插件页与登录门
- **WHEN** 以 `locale: "en"` 打开插件页与登录门
- **THEN** 清单/卡片/详情、登录表单、五态说明与按钮均为英文，不出现中文硬编码
