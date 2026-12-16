# identity-access Specification

## ADDED Requirements

### Requirement: 身份图片引用维护 blob 生命周期

`POST/PATCH /v1/bots/{id}`、`DELETE /v1/bots/{id}` 与 Project create/update/delete 对 image
`fileId` MUST 在同一事务维护 `resource_blobs` 引用并释放旧 blob；wire 仍只传 `{fileId,...}`，
MUST NOT 暴露新字段。写入时新 blob 已被 retention sweep 删除时 MUST 回滚并返回 409
`blob_not_found`。

#### Scenario: PATCH 头像刷新引用
- **WHEN** `PATCH /v1/bots/{id}` 写入 image avatar
- **THEN** Bot 行、`resource_blobs` 行与 blob 保留状态同事务提交

#### Scenario: 头像/图标已被 sweep
- **WHEN** 写事务发现新 blob 已被并发 sweep 删除
- **THEN** 返回 409 `blob_not_found`，Bot/Project 行与引用不变
