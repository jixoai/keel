# Spec delta: ui-craft（keel-conversation-top-veil）

## ADDED Requirements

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
