# identity-access Specification

## MODIFIED Requirements

### Requirement: Bot 的头像是一个随 Bot 生命周期的跨端产品事实

Bot MUST 携带可选的 `avatar` 文档。写入 MUST 只接受 `{kind:"image", fileId}` 或
`{kind:"mascot", nonce?}`；`mascot` MAY 携带非负 `nonce`。文字/emoji 头像 MUST 由客户端
渲染成图片后以 `kind:"image"` 写入，服务端 MUST NOT 接受新的 `kind:"text"` 文档（字段级
400）。`image` 的 `fileId` MUST 指向本租户已完成上传的 raster 图片
（`image/png`/`image/jpeg`/`image/webp`/`image/gif`）；`image/svg+xml` MUST 以 400 拒绝。
不属于该 kind 的字段 MUST 被拒绝，MUST NOT 静默忽略。
`PATCH /v1/bots/{id}` MUST 接受 `avatar`（`null` 清除），`GET /v1/bots/{id}` 与列表 MUST
投影它。头像 MUST 与 Bot 行同生命周期：它由 Bot 行持久化，不依赖任何进程内覆盖层。

历史行可能是 `{kind:"text", text, preset?}`：读取 MUST 继续原样投影该文档（诚实读取），
但本仓没有任何写入路径可以再产生 text 头像。任何一次重写都必须变成图片。

#### Scenario: 图片与吉祥物头像
- **WHEN** 发送 `{"avatar":{"kind":"image","fileId":"<complete-image-uuid>"}}` 或
  `{"avatar":{"kind":"mascot","nonce":3}}`
- **THEN** 返回 200 并按写入值读回；`nonce` 的 0 值 MUST NOT 被省略

#### Scenario: 文字头像写入被拒
- **WHEN** 发送 `{"avatar":{"kind":"text","text":"K","preset":2}}`
- **THEN** 返回 400 的字段级错误（`avatar.kind`），头像不保存
- **AND** 错误信息说明应先把文字渲染成图片再以 `kind:"image"` 写入

#### Scenario: 历史文字头像仍可读
- **GIVEN** Bot 行已存 `{"kind":"text","text":"K"}`
- **WHEN** `GET /v1/bots/{id}` 或列表读取该 Bot
- **THEN** 投影返回同一个 text avatar，不把它改写成别的 kind

#### Scenario: 跨 kind 字段被拒
- **WHEN** 发送 `{"avatar":{"kind":"image","fileId":"<uuid>","text":"K"}}`
- **THEN** 返回 400 的字段级错误，头像不保存

#### Scenario: 清除头像
- **WHEN** 发送 `{"avatar":null}`
- **THEN** 返回 200，后续 `GET` 不再出现 avatar
