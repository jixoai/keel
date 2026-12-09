# Spec delta: ui-craft（keel-conversation-clipping）

## ADDED Requirements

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
