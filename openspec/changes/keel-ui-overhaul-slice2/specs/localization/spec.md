# localization delta (keel-ui-overhaul-slice2)

## ADDED Requirements

### Requirement: 对话正文、审批卡与模型选择器双语一致

对话正文（消息头、回合状态、时间、工作段、推理块、工具组/工具行、运行摘要、复制/重试、
失败/离线/压缩/队列/引导/外部运行/命令调用行）、审批决策板（标题、问题、倒计时、选项、
备注、跳过、回执、五态说明）与模型选择器（chip、a11y、空态、错误态、租户默认、恢复默认、
跨 surface 确认）的可见文案与 a11y MUST 经 `t(key)` 渲染，并在 `en`/`zh-CN` 同时存在
同参数 key。中文 MUST 保持既有字面（既有 TUI/web 断言不变），英文 MUST 完整、无中文硬编码
标签。fixture 用户内容（会话标题、消息正文、审批问题/选项、模型/提供方名）可保持原文。

#### Scenario: 英文环境对话
- **WHEN** 以 `locale: "en"` 打开 `/?fixture=1` 的「并行工具检查」与「发布审批」
- **THEN** 回合状态、时间、工作段、推理、工具组、运行摘要、复制/重试、审批板标题/倒计时/
  提交/跳过/回执均为英文
- **AND** 除 fixture 用户内容外，不出现「正在思考」「工作中」「复制回答」「需要你的确认」
  等硬编码中文标签

#### Scenario: 英文环境模型选择器
- **WHEN** 以 `locale: "en"` 打开会话模型选择器
- **THEN** chip 的 a11y、空态（未选择模型）、恢复默认、租户默认、只读说明、错误态
  与可选模型列表均为英文

#### Scenario: 中文环境不回归
- **WHEN** 以 `locale: "zh-CN"` 打开同一会话与选择器
- **THEN** 既有中文字面保持（完成/运行中/已停止/正在思考/思考 · 持续了 N 秒/工作中/
  已工作/复制回答/需要你的确认/已确认/已暂停 · 剩余/已超时 等）

### Requirement: 时间、工具家族与模型事实跟随界面语言

`formatTime` 的相对/绝对时间、工具家族名与家族明细、工具数量总结、模型事实（上下文/
输入模态/工具调用/思考档/基线）、价格与窗口摘要、surface label/fact MUST 跟随界面语言；
未知 level/参数 MUST 保留原文，不编造翻译。

#### Scenario: 英文时间与工具
- **WHEN** 英文环境打开含工具调用的会话
- **THEN** 消息时间、工具组总结、家族明细均为英文（如 "3 tools · 1 failed"）

#### Scenario: 中文时间
- **WHEN** 中文环境打开同一会话
- **THEN** 时间保持「刚刚 / N 分钟前 / 11月20日 11:00 / 2025年12月31日 23:30」既有字面

### Requirement: 英文单数

以 `%{count}` 计数的英文文案 MUST 在 count=1 时使用单数：
`status.tools.value`（1 call）、`deliverable.count`（1 file）、
`work.bots.groupCount`（1 item）、`composer.queueCount`（1 item）及其 a11y。

#### Scenario: 一个工具调用
- **WHEN** 英文环境状态栏显示 1 个工具调用
- **THEN** 文案是 "1 call"，不是 "1 calls"

#### Scenario: 队列一项
- **WHEN** 英文环境队列只有 1 条消息
- **THEN** 队列徽标是 "1 item"，a11y 是 "Queued: 1 item"
