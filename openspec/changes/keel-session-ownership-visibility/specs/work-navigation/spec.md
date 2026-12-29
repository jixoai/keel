# work-navigation delta (keel-session-ownership-visibility)

## ADDED Requirements

### Requirement: Work 计数与 roster 包含创建者自有 Bot 会话

服务端 `GET /v1/sessions` 投影 `sharedWithMe=false` 的人类创建 Bot 会话 MUST 计入 Work
「会话 N」并进入对应 Bot 的 roster；Sessions 模式 MUST NOT 重复计数；真正 shared 的行
MUST 留在 Sessions 模式且被 Bots/Projects 投影排除。

#### Scenario: 创建者侧栏计数为 1
- **GIVEN** 创建者 human B 创建了 Bot Account A 的会话 S，服务端返回 `sharedWithMe=false`
- **WHEN** B 打开 Work 侧栏
- **THEN** 「会话 N」计数为 1，Owner Bot roster 显示 S

#### Scenario: 真正共享不进入 Work
- **GIVEN** 行 R 的 `sharedWithMe=true`
- **WHEN** B 打开 Work 侧栏
- **THEN** R 不出现在「会话 N」计数与 Bot roster 中，仅在 Sessions 模式可见
