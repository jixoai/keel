# Delta: identity-access（keel-bot-media-models）

## ADDED Requirements

### Requirement: Bot 的媒体模型引用是可选执行事实

Bot 的组成事实 MUST 在 Profile、ModelKind、默认模型与 Harness 之外，允许两个可选的
媒体模型引用：图片（`image`）与视频（`video`），各自 `providerId + modelId`。
它们是**执行事实**而非权限事实：MUST NOT 授予任何权限，MUST NOT 影响 Bot 的有效权限集
（Account grants ∩ Harness permissions）。引用为空时 MUST 等价于今天的行为（媒体家族回落
到租户默认解析，规则属运行时规格）。

媒体引用 MUST 只可指向 family 与引用一致的模型（`image` 家族只接受
`providerType: image`，`video` 家族只接受 `providerType: video`），且目标 provider MUST
executable、目标模型 MUST 存在、enabled 且 executable；否则写入 MUST 失败（校验只覆盖
请求实际写入的家族，存量引用见 `bot-media-models`）。

#### Scenario: 媒体引用不改变权限
- **GIVEN** 一个 Bot 的 Harness permissions 不含 `media.invoke`
- **WHEN** 管理员为它设置 `media.image`
- **THEN** 写入可以成功（引用不是权限），该 Bot 有效权限集不变，运行时仍按 Harness 收窄

#### Scenario: 引用为空等价旧行为
- **GIVEN** 一个 `media` 未设置的 Bot
- **WHEN** 它发起一次要求图片生成的会话
- **THEN** 媒体家族的解析与今天一致，不因本规格新增的字段而产生新行为

#### Scenario: 媒体引用与文本默认模型独立
- **WHEN** `PATCH` 只修改 `media.video`
- **THEN** `defaultModel`、`modelKind` 与 Session/Run 快照的文本模型记录不受影响
