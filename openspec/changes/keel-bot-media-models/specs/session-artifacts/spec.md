# session-artifacts Specification

## Purpose

生成媒体产物的 HTTP 读回：媒体工具把字节写入 layerfs 并在 `tool.result` 里返回
`sha256:` 引用；本规格定义会话作用域的读回路由，让调用方按引用取回同一份字节，
而不是要求工具结果或事件日志内联字节。范围只覆盖读回、Range 与访问边界；生成、
模型选择与视频 job 属于相邻规格。

## ADDED Requirements

### Requirement: 会话作用域的 artifact 读回路由

系统 MUST 提供 `GET /v1/sessions/{id}/artifacts/{blobRef}`（`HEAD` 与 `GET` 同语义）。
`blobRef` MUST 是严格显示形式 `sha256:<64 hex>`：前缀与 hex 大小写不敏感，hex MUST
规范化为小写。裸 hex、其它算法前缀、非 hex、长度不符与路径穿越形态 MUST 回答 400，
MUST NOT 被解释为文件路径或其它资源。路由 MUST 是 session 资源上的 `session.read` 读；
租户级 `media.read` 或其它粗粒度权限 MUST NOT 授权。

#### Scenario: 读回本会话产物
- **GIVEN** 一个 session 的媒体工具调用把 PNG 字节写入 layerfs 并返回
  `blobId = "sha256:<64hex>"`
- **WHEN** 调用方以该 session 与同一 `blobRef` 发起 `GET`
- **THEN** 响应 200，字节与写入对象逐字节一致，响应体 sha256 MUST 等于 `blobRef`

### Requirement: 只服务本会话产生或引用的对象

路由 MUST 只服务该 (tenant, session) 产生的 artifact。写入时 MUST 持久化
tenant+session 产生标记（生产为 canonical UUID 对）与 layerfs 保留引用；读回 MUST 同时校验
标记与引用。session id 是 tenant 作用域的行，且创建 API 允许客户端提供 id，所以只
校验仅含 session 字符串的 layerfs 引用 MUST NOT 被视为足够的租户边界。文件写入路径
只有层引用、没有产生标记，MUST NOT 因此成为可读 artifact。同一 ref 由另一个 session
请求 MUST 404；用错误租户请求同一 session/ref MUST 404。目标 session 不存在、跨租户
或调用方无关系时 MUST 按既有语义回答 404/403，且 MUST NOT 泄露该 blob 是否在其它
session 中存在。

#### Scenario: 错误 session 读同一 ref
- **GIVEN** artifact 只被 session A 的 layerfs 引用保留
- **WHEN** 调用方以同租户的 session B 请求同一个 `blobRef`
- **THEN** 响应 404，响应体 MUST NOT 包含该对象的内容或存在性信息

#### Scenario: 跨租户同 session UUID
- **GIVEN** 另一个租户也有一行相同 UUID 的 session
- **WHEN** 该租户请求 session A 产生的 artifact
- **THEN** 响应 404（tenant+session 产生标记不匹配），而不是靠「session 行存在」放行

### Requirement: artifact 元数据按 (tenant, session) 归属

元数据 MUST 按 (tenant, session) 归属持久化，与 tenant+session 产生标记位于同一
owner 目录；同一字节在不同租户或不同 session 的元数据 MUST NOT 相互覆盖。读回
MUST 使用请求 tenant/session 自己的 owner 记录；旧全局记录 MUST NOT 作为回退。

#### Scenario: 跨租户同字节元数据隔离
- **GIVEN** tenant A 以 `image/png` 写入字节 X，tenant B 以 `image/jpeg` 写入完全相同
  的字节 X
- **WHEN** 两个租户分别读回该 ref
- **THEN** A 的 `Content-Type` 仍为 `image/png`，B 为 `image/jpeg`；B 的写入 MUST NOT
  覆盖 A 的元数据

#### Scenario: 同租户不同 session 同字节元数据隔离
- **GIVEN** 同一租户的 session A 与 session B 写入相同字节，分别声明 `image/png`
  与 `image/jpeg`
- **WHEN** 两个 session 分别读回
- **THEN** 各自得到自己声明的 `Content-Type`，元数据互不覆盖

### Requirement: Content-Type 来自 artifact 元数据，不嗅探

读回路由的 `Content-Type` MUST 来自请求 owner 的元数据记录，MUST NOT 由读回端嗅探
字节猜测。元数据缺失、MIME 为空/非法或属于其它顶层类型（例如 provider 提供的
`text/html`）时，路由 MUST 按不可读拒绝（404），MUST NOT 发明 `Content-Type`。

`Content-Length` MUST 是对象字节数；`X-Content-Type-Options: nosniff` MUST 被设置，
防止浏览器把 provider 影响的字节重新解释为主动内容。响应 MUST 标记为私有缓存
（`Cache-Control: private, no-cache`：允许私有缓存存储，但每次复用 MUST 重新验证），
不得作为共享缓存对象。

#### Scenario: 元数据驱动类型
- **GIVEN** 产物元数据为 `image/png`，字节不以常见图片签名开头
- **WHEN** 读回该对象
- **THEN** `Content-Type` 仍为 `image/png`（不嗅探），且字节逐字节一致

#### Scenario: 无元数据
- **GIVEN** 一个被 session 引用保留、但没有 artifact 元数据的 layerfs 对象
- **WHEN** 调用方读回该 ref
- **THEN** 响应 404，而不是根据字节猜测类型

### Requirement: 写入时 MIME 必须可服务且与 kind 匹配

写入时声明的 MIME MUST 可解析且属于 `image/`、`video/`、`audio/` 或
`application/octet-stream`，且媒体家族 MUST 与 kind 匹配（`application/octet-stream`
可用于任意媒体 kind）；通配 subtype（`image/*` 等）与 `*/*` MUST NOT 视为可服务类型。
不可服务或与 kind 不匹配的 MIME MUST 使写入失败，而不是落一条读回时 404 的记录。
declared 为空时才按 kind 使用 family 默认值。读取端对既有记录 MUST 重新执行同一
可服务性/kind 校验，不一致按不可读 404。

#### Scenario: 不可服务 MIME 写入失败
- **GIVEN** image kind 的产物声明 `text/html`、`video/mp4`（与 kind 不匹配）或非法
  MIME 字符串
- **WHEN** 写入 artifact
- **THEN** 写入 MUST 失败，且 MUST NOT 产生保留引用或可读回的 artifact 引用

### Requirement: 表示级 ETag 与私有重验证

响应 MUST 设置强 ETag，至少覆盖 blobId、canonical MIME 与 size（可含 owner）；
同一字节在不同 owner 或不同 MIME 下 MUST NOT 共享 ETag。`Cache-Control` MUST 为
`private, no-cache`。仅当 `If-None-Match` 命中当前 ETag 时才可返回 304；元数据变化后
旧 ETag MUST 返回 200 与新表示，而不是 304。

#### Scenario: 同一表示条件请求 304
- **GIVEN** 一次读回返回的 ETag
- **WHEN** 以同一 ETag 发起 `If-None-Match` 条件请求且表示未变化
- **THEN** 响应 304，不返回响应体

#### Scenario: 元数据变化后旧 ETag 不 304
- **GIVEN** 同一 owner、同一字节的元数据从 `image/png` 改为 `image/jpeg`
- **WHEN** 使用旧 ETag 发起条件请求
- **THEN** 响应 200，`Content-Type` 为新的 `image/jpeg`，ETag 为新表示的值

#### Scenario: 跨租户同 blob 不同 MIME 的 ETag 隔离
- **GIVEN** 两个租户持有相同 session UUID 与相同字节，分别声明 `image/png` 与
  `image/jpeg`
- **WHEN** tenant B 使用 tenant A 的 ETag 发起条件请求
- **THEN** 响应 200 与 B 自己的 `image/jpeg`，而不是 304

### Requirement: HTTP Range

路由 MUST 支持单段 `Range` 的三种形态：`bytes=start-end`、`bytes=start-`、
`bytes=-suffix`。命中时 MUST 返回 206、正确的 `Content-Range: bytes start-end/size`
与范围长度；`end` 超出对象大小时 MUST 截断到最后一个字节。范围起点不小于对象大小、
范围反向或语法非法时 MUST 返回 416；越界范围的响应 MUST 携带
`Content-Range: bytes */size`。`HEAD` MUST 返回与 `GET` 相同的状态与响应头，但不返回
响应体；`HEAD` 带 `Range` 时同样 MUST 是 206/416 语义。

#### Scenario: 三种 Range
- **GIVEN** 1024 字节对象
- **WHEN** 请求 `bytes=0-15`、`bytes=1000-`、`bytes=-16`
- **THEN** 分别返回 206，体为对应切片，`Content-Range` 为
  `bytes 0-15/1024`、`bytes 1000-1023/1024`、`bytes 1008-1023/1024`

#### Scenario: 越界
- **WHEN** 请求 `bytes=4096-`（对象只有 1024 字节）
- **THEN** 返回 416 与 `Content-Range: bytes */1024`

### Requirement: 流式读回，不整文件入内存

读回 MUST 从 layerfs 以流式方式写响应（有界缓冲区），MUST NOT 把整个对象读入内存
（禁止 `io.ReadAll` 等整文件路径），也不得为大对象分配随对象大小增长的缓冲。范围的
`206` 响应 MUST 只读取并写出发送的区间。

#### Scenario: 32 MiB 产物
- **GIVEN** 一个 32 MiB 的 artifact
- **WHEN** 完整读回
- **THEN** 响应字节数正确，服务端读回路径的累计分配 MUST 明显小于对象大小
  （以有界缓冲流式写出）
