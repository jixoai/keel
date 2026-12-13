# ui-craft Specification

## Purpose
Keel 的界面打磨线：只改呈现层（样式、文案、可访问性属性、焦点顺序），不改变接口、数据流、组件契约或既有验收；每条改动按「问题 → 证据 → 改动 → 回归」记录，可访问性是硬门。

## Requirements

### Requirement: 界面细节改进不改变行为

改进线 MUST 只修改呈现层（样式、文案、可访问性属性、焦点顺序），MUST NOT 改变接口、
数据流、组件契约或既有验收。任何一条改动 MUST 能用「问题 → 证据 → 改动 → 回归」四段
说明。

#### Scenario: 提交一条 UI 改进
- **WHEN** 一条改动被标记为完成
- **THEN** 记录含问题、证据（截图或测试）、改动文件与回归结果
- **AND** 主线既有测试全部保持通过

### Requirement: 可访问性是硬门

交互元素 MUST 可通过键盘到达并有可见焦点；控件 MUST 有可读名称；文本对比度 MUST 满足
WCAG 2.2 AA；错误与空态 MUST 说明下一步。

#### Scenario: 键盘走查
- **WHEN** 用户只用 Tab/Shift+Tab/Enter/Space 操作任一页面
- **THEN** 每个可交互元素都能到达、激活，且焦点始终可见

### Requirement: 会话详情不向表头回渗

会话详情在任意滚动位置 MUST 让消息正文止于表头下沿；表头矩形 MUST NOT 与
未被裁剪的消息文本相交。长会话 MAY 在视口顶部提供最多 12px 的不拦截命中测试的
渐隐；短会话 MUST NOT 显示该渐隐，且内容 MUST 贴底（无滚动条、无「回到底部」）。
只读会话 MUST 保留同一滚动与裁剪行为，并显示只读徽标。

#### Scenario: 长会话两种视口
- **GIVEN** 长会话，390×844 或 1280×900
- **WHEN** 分别滚动到 `scrollTop=236` 与最大位置
- **THEN** 表头矩形内没有消息文字，标题/模型 chip 不叠字
- **AND** 390 无横向滚动，附件名与消息文本可换行

#### Scenario: 短会话
- **GIVEN** 内容不足一屏的会话
- **WHEN** 打开会话
- **THEN** 内容贴底、无滚动条、无「回到底部」，表头仍为实底

#### Scenario: 只读会话
- **GIVEN** 只读会话
- **WHEN** 滚动并返回
- **THEN** 表头显示只读徽标，composer 禁用并说明原因，滚动位置保持

### Requirement: 焦点环不被会话视口裁切

键盘焦点进入会话视口内的消息操作时，焦点环 MUST 完整可见；滚动 MUST 自动把
该控件调整到视口内（不得停在会被 `overflow: hidden` 裁掉的位置）。
返回会话时 MUST 恢复离开前的滚动位置（±1px）与焦点。

#### Scenario: Tab 到视口顶部的消息操作
- **GIVEN** 键盘用户在某条消息的操作按钮上
- **WHEN** 该按钮与视口顶边齐平
- **THEN** 焦点环以 `outline-offset: -2px` 内缩绘制，顶部 2px band 有环像素
- **AND** 不出现只剩左右两笔、顶部被裁的形态

#### Scenario: 切换会话再返回
- **GIVEN** 记录一个偏移位置
- **WHEN** 离开会话再返回
- **THEN** 恢复后 `scrollTop` 与记录值差 ≤1px，焦点回到同一按钮

### Requirement: 顶边不保留可读字形墨

会话详情在任意滚动位置 MUST NOT 让被切断的**文字行**在视口顶部留下**可读的字形墨**。
从 clip 顶边起整个 34px 强段内，任意消息/元信息文字叶子的可见像素 MUST NOT 出现
luma ≥ 96（背景 22）的行；同一窗口内，34px 强段内每行残影 luma MUST ≤ 背景 + 8
（即 ≤ 30）。MUST NOT 通过 `clipped`、宽窄、叶子类型排除被测对象；跨顶边的叶子列表
MUST 非空。

#### Scenario: 旧实现判红
- **GIVEN** 合并前 head `7d1eeb13` 的构建，`stress-max` 390
- **WHEN** 运行像素断言
- **THEN** 强段内存在 luma ≥ 96 的字形墨，两个判据都失败

#### Scenario: 修复后判绿
- **GIVEN** 本分支构建，同样的 1280/390 状态
- **WHEN** 运行像素断言
- **THEN** 无 luma ≥ 96 的墨，且 34px 强段内逐行残影 ≤ 30（实测记入 `geometry.json`）

#### Scenario: 测试必须真的测到叶子
- **GIVEN** `expectNoSlicedGlyphs` 在 web 目标运行
- **WHEN** 滚动使某行与 clip 顶边相交
- **THEN** 跨顶边叶子列表非空，且至少一个叶子的矩形确实与顶边相交

### Requirement: 像素证据门禁自检与媒体豁免

像素判据 MUST 由 `scripts/conversation-top-veil-evidence.mjs` 在提交的构建上执行，退出码
非 0 即失败；`--after-only` 模式 MUST 在标题状态缺失或残影超预算、强段任意一行超残影
预算、焦点环顶部笔画低于基线（120 luma）或焦点状态缺失时失败。若测得残余非 0，证据 MUST
记录逐行实测峰值，并给出残余对背景的对比度（WCAG）作为「不可见」的理由。

内联图片（含显式 `height`）是块级内容，不适用「半字形」判据；它 MUST 被视口裁切、MUST NOT
绘制进表头。媒体状态 MUST 存在并通过裁切断言。

#### Scenario: 焦点环不被薄纱压暗
- **GIVEN** 键盘焦点落在与顶边齐平的 transcript 控件
- **WHEN** 证据脚本运行焦点状态
- **THEN** 环顶笔画 ≥ 120 luma（实测基线 146），否则门禁失败

#### Scenario: 媒体状态存在并通过裁切
- **WHEN** 证据脚本运行 `media-at-edge` 状态
- **THEN** 跨顶边媒体被视口裁切，顶边上方命中测试不落在媒体上
