# Spec delta: ui-craft（keel-conversation-top-veil）

## ADDED Requirements

### Requirement: 顶边不保留可读字形墨

会话详情在任意滚动位置 MUST NOT 让被切断的**文字行**在视口顶部留下**可读的字形墨**。
像素判据（由 `scripts/conversation-top-veil-evidence.mjs` 在提交的构建上执行，
退出码非 0 即失败）：

1. **高对比判据（判旧实现的分界）**：从 clip 顶边起整个 34px 强段（34 行）内，
   任意消息/元信息文字叶子的可见像素 MUST NOT 出现 luma ≥ 96（背景 22）的行。
2. **不可分辨判据（验收线）**：同一窗口内，34px 强段内每行残影 luma MUST ≤
   背景 + 8（即 ≤ 30）。若测得残余非 0，证据 MUST 记录逐行实测峰值，并给出
   残余对背景的对比度（WCAG）作为「不可见」的理由。

MUST NOT 通过 `clipped`、宽窄、叶子类型（footer、发送者、时间戳）排除被测对象；
跨顶边的叶子列表 MUST 非空（断言必须真的测到叶子）。

**证据门禁的自检**：`--after-only` 模式 MUST 以下列任一情形失败（exit ≠ 0）：
(a) 标题状态缺失或残影超预算；(b) 强段任意一行超残影预算；(c) 焦点环顶部笔画
低于基线（120 luma）或焦点状态缺失。媒体状态 MUST 存在并通过裁切断言。

**媒体豁免**：内联图片（含显式 `height`）是块级内容，不适用「半字形」判据；
它 MUST 被视口裁切、MUST NOT 绘制进表头（由 `media-at-edge` 状态按命中测试证明）。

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

#### Scenario: 焦点环不被薄纱压暗
- **GIVEN** 键盘焦点落在与顶边齐平的 transcript 控件
- **WHEN** 证据脚本运行焦点状态
- **THEN** 环顶笔画 ≥ 120 luma（实测基线 146），否则门禁失败
