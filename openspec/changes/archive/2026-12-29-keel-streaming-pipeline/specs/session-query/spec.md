# session-query delta (keel-streaming-pipeline)

## ADDED Requirements

### Requirement: 事件列表与导出按页流式响应

`GET /v1/sessions/{id}/events` 及其他大 JSON 响应 MUST 以流式编码器逐页写出，
MUST NOT 先构造整份事件切片/整包 JSON 再写响应；分页大小与 keyset 语义保持不变。
SSE 事件流 MUST 继续按 keyset 分页读取并逐帧写出。

#### Scenario: 事件列表流式写出
- **GIVEN** 一个会话有大量已提交事件
- **WHEN** 客户端请求 `GET /v1/sessions/{id}/events?after=..&limit=..`
- **THEN** 响应按页查询并逐条编码写出，进程内存不随返回事件总字节线性增长，响应
  字节与既有 `{"events":[...]}` 形状兼容

#### Scenario: SSE 分页不受影响
- **WHEN** 客户端以 `Last-Event-ID`/`after` 连接 `/events/stream`
- **THEN** 按 keyset 200 分页读取并逐帧写出，续传行为不变
