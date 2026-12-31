# bot-media-models delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: 存储双实现一致

媒体引用 MUST 以文档列持久化：SQLite 租户 schema MUST 以 append-only 新版本（v21，v20 为 #136 的身份列）增加 `media_models` 同名列（TEXT，默认 `{}`）。PostgreSQL `bots.media_models jsonb` 列已随 PostgreSQL 一起删除（issue #749）。Bot 的 create/update/returning/scanner MUST 在 SQLite 上逐字段一致：写入后读回 MUST 得到同一组引用；v20 及更早的 SQLite 文件升级 MUST 保留全部既有行（包括 v20 的 `default_reasoning`/`avatar`）并使新列读为空文档（未设置）。旧行不得因升级获得任何媒体引用或丢失身份事实。

#### Scenario: PG 与 SQLite 往返一致
- **WHEN** 同一组引用写入并读回
- **THEN** 返回同一组 `providerId`/`modelId`

#### Scenario: 旧租户文件升级
- **WHEN** 一个 v20 SQLite 租户文件（含 #136 的 reasoning/avatar 行）被本二进制打开
- **THEN** 迁移追加到 v21，既有 Bot 行与身份事实全部保留，`media_models` 读为 `{}`
