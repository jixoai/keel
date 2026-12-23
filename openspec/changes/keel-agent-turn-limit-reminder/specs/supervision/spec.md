# supervision delta (keel-agent-turn-limit-reminder)

## MODIFIED Requirements

### Requirement: 护栏与升级阶梯

Harness MUST 内置护栏并在触发时按阶梯升级，阶梯为：**supervisor（自动重试）→ 父/主代理
（自主处置）→ owner（人工）→ super-agent（若已安装）**。护栏 MUST 至少覆盖：重复工具调用提醒、
单次调用超时、连续失败次数、额度/成本阈值、上下文/内存压力。每次护栏触发与升级 MUST 是账本
事实（谁、何时、为什么、结果）。

重复工具调用的默认护栏 MUST 是**建议式提醒**（`guardrail.tripped` system 事实，
`trigger=repeat_tool_call`、`outcome=advisory`），按模型直接工具调用的
`(tool name, canonical JSON arguments)` 连续相同次数触发：默认阈值 `[3, 5, 8]`，首个阈值给
温和提醒，后续阈值给带工具名、连续次数与截断参数（默认 500 字符）的详细提醒；提醒 MUST 作为
合成上下文/消息跟在重复调用结果之后进入下一次模型请求，MUST NOT 阻断或改写 tool 结果；
被排除/不在 include 范围内的调用对链透明，成功的 `restartCountAfter` 调用清空链而不计数
（失败/被拒绝的调用照常计数），被拒绝/失败的调用计数，不同被跟踪调用把计数重置为 1，新用户
消息重置链，超过最高阈值后不再提醒，链按 attempt 隔离（重跑从新链开始）。配置（阈值、
include/exclude、restartCountAfter、参数预览长度、开关）MUST 可经策略文档与
`KEEL_GUARDRAIL_REPEAT_*` 环境变量设置，非法配置（显式空阈值、阈值 < 2、重复阈值、预览 < 1）
MUST 启动/校验即失败，不得静默回退。硬性重复阻断（`duplicateCallLimit`）默认 MUST 关闭（0），
配置正整数时仍作为显式 opt-in 生效；`consecutiveFailureLimit` 与 `callTimeout` 默认不变。

#### Scenario: 重复调用被提醒
- **WHEN** 同一工具以 canonical 相同的参数连续调用达到配置阈值（默认第 3 次）
- **THEN** 账本追加 `guardrail.tripped` 事实（trigger=repeat_tool_call、outcome=advisory），
  模型在下一次请求中收到提醒，调用不被阻断且 tool 结果保持原样
- **AND** 第 5、8 次收到包含工具名/连续次数/截断参数的详细提醒，超过第 8 次不再提醒

#### Scenario: 默认不硬阻断，硬阻断可显式开启
- **WHEN** 未配置 `duplicateCallLimit`（默认 0）
- **THEN** 同一调用第 4 次及之后仍继续执行，仅由建议式提醒提示模型
- **AND** 显式配置正整数 `duplicateCallLimit` 时，超过该次数的调用仍按既有 `duplicate_call`
  事实被阻断

#### Scenario: 重复调用被拦
- **WHEN** 显式配置了正整数 `duplicateCallLimit`，且同一工具以同一参数连续调用超过该阈值
- **THEN** 超过阈值的调用被阻断，账本记录 `duplicate_call` 事实，模型收到可解释反馈
- **AND** 默认（未显式配置）时不发生该阻断，由建议式提醒代替

#### Scenario: 额度护栏
- **WHEN** provider 报额度耗尽
- **THEN** 立即停止重试该 provider，按 `providerFallback` 切换或升级，并把原因写入账本

#### Scenario: 升级到 owner
- **WHEN** 自动与代理内处置都无法继续
- **THEN** 会话进入「待人工」态并通过 `keel.notify` 通知 owner，附上原因、已尝试的处置与建议动作
