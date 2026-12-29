# identity-access delta (keel-session-ownership-visibility)

## MODIFIED Requirements

### Requirement: Session 属于 Bot，Bot 属于 Account

Session 属于 Bot 与 Bot 的 Account，并记录 `bot_id`、`account_id`、
`created_by_account_id`。Session 创建时 MUST 给 Bot Account 写 `owner` 关系；非 owner
创建者 MUST 在同一事务获得 `editor` 关系（owner 仍归 Bot Account），且仅限新建、同一创建者
幂等重复或新认领的会话；重复时 `created_by` 不同 MUST 冲突，认领已有他人 owner 关系 MUST
拒绝。外部提供已存在 sessionId 调用 MUST 校验该会话 `session.write`。默认私有：无关系账号
读取 MUST 403。`sharedWithMe` MUST 仅在 owner 与 creator 都不是调用者时为 true。真正共享
MUST 由显式 viewer/editor 元组表达。

#### Scenario: 默认私有
- **GIVEN** 账号 A 的 Bot 创建 Session S
- **WHEN** 同租户账号 B（无关系）读取 S
- **THEN** 返回 403

#### Scenario: 共享后撤销
- **GIVEN** A 给 B 写入 S 的 `viewer` 关系
- **WHEN** A 撤销该关系后 B 再次读取 S
- **THEN** 返回 403

#### Scenario: 人类创建者可读续写
- **GIVEN** Bot Account 为 A、创建者 human 为 B 的 Session S
- **WHEN** B 读取/续写 S
- **THEN** B 持有 `editor` 关系，可读可写；`owner` 仍仅属于 A

#### Scenario: 人类创建者不被标为他人共享
- **WHEN** B 列出 S（`GET /v1/sessions`）
- **THEN** `sharedWithMe` 为 false，`ownerAccountId` 为 A、`createdByAccountId` 为 B
- **AND** B 的 Work 「会话 N」与 Bot roster 计数包含 S

#### Scenario: 真正共享仍标记 sharedWithMe
- **GIVEN** A 给 C 写入 S 的 `viewer` 关系
- **WHEN** C 列出 S
- **THEN** `sharedWithMe` 与 `shared` 为 true，且 Bots/Projects 投影排除该行
