# Client-shell delta (keel-composer-model-context-access)

## MODIFIED Requirements

### Requirement: Composer 壳与附件接入 sg 组件并保持输入契约

Composer MUST 保留 `ComposerSurface` 与 web `RichEditor`（纯文本宿主保持
`Input`）、队列/引导、命令表单/菜单、`$` 补全、草稿恢复与全部
`composer-*` testID；工具栏行 MAY 使用 sg `ComposerFooter`/`ComposerFooterEnd`，
附件 chip MUST 使用 sg `Tag`。The composer dock MUST also carry the session's
model entry, context capacity readout and access-mode control in place of the
removed header model chip (`composer-model-*`, `composer-context*`,
`composer-access-mode*`), and those controls MUST fit the existing single-row
narrow composer geometry at 390 and 768.

#### Scenario: Composer 既有契约

- **WHEN** 队列/引导切换、停止、发送或 Enter/Shift+Enter
- **THEN** 原行为与 `composer-*` 断言保持，RichEditor 路径不变

#### Scenario: dock carries model, capacity and access mode

- **WHEN** a session is open at 1280 and 390
- **THEN** the header carries no model chip and the composer dock shows the
  model control, the context capacity readout and the access-mode control
  inside `composer-surface`

### Requirement: 审批卡与模型选择器保留 Keel 协议能力并记录上游缺口

`ApprovalCard` 与 `SessionModelPicker` MUST 保持现有协议状态机：审批期限倒计时、
暂停/继续与 typing-pause 自愈、敏感屏蔽/显示、批问独立锁定、skip、推荐、只读、
冲突/超时/取消/已答回执；模型选择器会话/租户对比、重置、能力事实、surface 切换
确认与空/错态。MUST NOT 在 sg 缺少对应能力时强换为 `Confirmation`/`AskCard`/
`Questionnaire`/`ModelSelector`；缺口 MUST 记录为上游请求。The model picker is
now opened from the composer dock's model control; the dialog itself is
unchanged and the command palette entry MAY remain.

#### Scenario: 审批全状态

- **WHEN** 审批处于开放/暂停/敏感/批问/超时/只读/冲突/已答
- **THEN** 既有 `approval-*` 断言全部通过，行为不变

#### Scenario: model picker from the composer

- **WHEN** the user presses the composer model control
- **THEN** the same `session-model-picker` dialog opens with its existing
  session/tenant comparison, reset and surface-switch confirmation states
