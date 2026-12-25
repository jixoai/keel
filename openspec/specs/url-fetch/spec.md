# url-fetch Specification

## Purpose
Server-side URL fetching for attachments: HTTPS-only ingress with SSRF guards,
bounded reads, magic-number MIME detection, blob provenance, quotas and stable
error codes.

## Requirements

### Requirement: URL 抓取只接受默认 HTTPS

服务端 URL 抓取 MUST 只接受绝对 `https` URL，端口 MUST 为空或 443；MUST 拒绝
非 https scheme、其他显式端口、userinfo、fragment、空 host、含 zone/控制字符的
URL 以及长度超过 2048 字节的 URL。解析失败 MUST 返回参数拒绝，不得发起任何网络
连接。

#### Scenario: 非 https 拒绝
- **WHEN** 调用方提交 `http://example.com/a.png`
- **THEN** 请求被拒绝且不发起任何 DNS 解析或拨号

#### Scenario: 非默认端口拒绝
- **WHEN** 调用方提交 `https://example.com:8443/a.png`
- **THEN** 请求被拒绝且不发起任何连接

#### Scenario: 显式 443 允许
- **WHEN** 调用方提交 `https://example.com:443/a.png` 且地址为公网
- **THEN** 语法校验通过

#### Scenario: userinfo/fragment 拒绝
- **WHEN** URL 含 `user:pass@` 或 `#fragment`
- **THEN** 请求被拒绝

### Requirement: 私网/保留/过渡地址拒绝表

目标地址 MUST 通过 `ValidatePublicEndpointIP` 的拒绝表：IPv4 特殊用途 15 段
（0/8、10/8、100.64/10、127/8、169.254/16、172.16/12、192.0.0/24、192.0.2/24、
192.168/16、198.18/15、198.51.100/24、203.0.113/24、224/4、240/4、
255.255.255.255/32）与 IPv6 特殊用途 13 段（::/128、::1/128、fc00::/7、
fe80::/10、fec0::/10、2001:db8::/32、ff00::/8、::/96、::ffff:0:0:0/96、
64:ff9b::/96、64:ff9b:1::/48、2002::/16、2001::/32）。IPv4-mapped 地址 MUST
先解包后按其 IPv4 判定。禁止用 `IsGlobalUnicast` 代替该表。

#### Scenario: 拒绝表全部样本
- **WHEN** 调用方提交上述 IPv4/IPv6 任一地址的 `https` URL
- **THEN** 抓取被拒绝且拨号计数为 0

#### Scenario: 公网地址通过
- **WHEN** 调用方提交公网单播地址且其余安全门满足
- **THEN** 地址校验通过

### Requirement: 解析后与拨号时双校验

抓取 MUST 在 URL 解析后（DNS 解析结果之上）与拨号时（连接建立之前）各校验一次
目标地址。解析后任一地址被拒 MUST 拒绝整个 host；拨号时只允许连接已通过校验的
地址，全部候选被拒或不可解析 MUST 一次连接都不发起。MUST NOT 回显 URL 到错误
响应。

#### Scenario: DNS 解析出私网
- **WHEN** 主机名解析到 10.x/127.x/169.254.x/::1 等拒绝地址
- **THEN** 抓取被拒绝且拨号计数为 0

#### Scenario: DNS rebinding 在拨号时被拒
- **WHEN** 解析时给出公网地址，拨号时 resolver 改返回私网地址
- **THEN** 拨号策略拒绝且不向任何连接发起拨号

### Requirement: 禁止跟随重定向

抓取 MUST NOT 跟随任何 HTTP 重定向（最多 0 跳）。3xx 响应 MUST 被拒绝，不得把
Location 作为新的抓取目标，也不得把 3xx 响应体写入 blob。

#### Scenario: 302 不跟随
- **WHEN** 上游返回 302 指向另一个 URL
- **THEN** 抓取返回重定向拒绝，且只发起一次请求、不落 blob

### Requirement: 有界读取、超时与状态分类

抓取 MUST 在 `MaxBytes`（默认 16MiB）内读取响应体：Content-Length 超过上限时
MUST 在读取正文前拒绝；流式读取超过上限（含无 Content-Length 的 chunked）MUST
拒绝。单次抓取 MUST 有超时（默认 15s），DNS 解析与拨号各有界；超时 MUST 映射为
超时错误。非 2xx 响应 MUST 拒绝且不落 blob。

#### Scenario: 声明超限
- **WHEN** 上游响应 Content-Length 大于上限
- **THEN** 抓取返回超限错误且不落 blob

#### Scenario: 流式超限
- **WHEN** 上游以 chunked 持续发送超过上限的字节
- **THEN** 读取在 max+1 字节处停止并返回超限错误

#### Scenario: 超时
- **WHEN** 上游在超时时间内不返回完整响应
- **THEN** 抓取返回超时错误且不落 blob

### Requirement: 魔数嗅探决定存储 MIME

抓取 MUST 读取响应体头部并按魔数识别 `png`、`jpeg`、`webp`、`gif`、`mp4`；
只有命中允许集合才 MUST 落 blob；未命中 MUST 返回不支持媒体错误。存储 blob 的
MIME MUST 是嗅探得到的规范 MIME；上游声明的 `Content-Type` MUST NOT 参与信任
决策，只 MAY 经规范化后作为元数据字段返回。

#### Scenario: PNG 魔数识别
- **WHEN** 响应体以 PNG 签名开始
- **THEN** MIME 记录为 `image/png` 并成功落 blob

#### Scenario: 非图片魔数拒绝
- **WHEN** 响应体是 HTML/纯文本/未知魔数（即使 Content-Type 声称 image/png）
- **THEN** 抓取返回不支持媒体错误且不落 blob

### Requirement: 产出 blob 引用与元数据

抓取成功后 MUST 通过 `internal/blob` 上传器在当前租户下落 blob，并返回
`fileId`、`url`、`size`、`mime`、`sha256`、`storage`、`chunks`、
`thumbStatus`、`thumbnailUrl`、`sourceUrl`、`contentType`、`magic`。
`fileId` MUST 可作为会话输入 `attachments[].fileId` 引用；引用写入后 blob MUST
保持 `complete=true`、`ref_count` 递增且不被 TTL GC 回收。租户去重与读取 MUST
带 tenant 谓词，跨租户不可见。

#### Scenario: 抓取落 blob 并可引用
- **WHEN** 合法 https URL 返回 PNG 字节
- **THEN** 返回 `fileId` 可查 `BlobMetaOf` 且 `complete=true`、`mime=image/png`、`sha256` 匹配
- **AND** `AddRef` 后 `ref_count=1` 且 sweep 不回收该 blob

#### Scenario: 跨租户隔离
- **WHEN** 另一个租户读取同一 `fileId`
- **THEN** 不可见（无行/404）

### Requirement: 配额与限流

抓取 MUST 在落 blob 前执行租户存储配额准入；超限 MUST 拒绝且不写 blob。抓取
MUST 受每租户并发上限与每分钟速率窗约束，超限 MUST 返回限流错误且不发起新的
上游请求。失败抓取 MUST 不占用 blob 配额。

#### Scenario: 存储配额超限
- **WHEN** 租户剩余存储配额小于本次响应大小
- **THEN** 抓取返回配额超限且不落 blob

#### Scenario: 并发/速率超限
- **WHEN** 同一租户超过并发上限或每分钟请求上限
- **THEN** 抓取返回限流错误并提示 Retry-After

### Requirement: file.fetch 权限独立可授权

系统 MUST 在 permission-key registry 中提供 `file.fetch` 键：domain `file`，
display name `Fetch files from URLs`，risk `high`，`RelationNone`，允许 scope
`tenant|all`。`POST /v1/files/fetch` MUST 以该键为路由权限声明；没有该键授予的
账号 MUST NOT 调用。该键 MUST 独立于 `file.read` / `file.write`，不因持有它们
而自动获得。

#### Scenario: 缺少 file.fetch 拒绝
- **WHEN** 账号持有 `file.write` 但不持有 `file.fetch` 调用抓取路由
- **THEN** 权限门拒绝

#### Scenario: 超级管理员/租户管理员持有
- **WHEN** 内置 super-admin 或 tenant-admin 组调用抓取路由
- **THEN** 权限门允许

### Requirement: 失败响应携带稳定 error code

`POST /v1/files/fetch` 的每个失败响应 MUST 同时带 `error`（人读文案）与 `code`
（机器判据）。同一状态码下的不同语义 MUST 用不同 code 区分；消费者 MUST 只按
`code` 选择处置，不得按 `error` 文案匹配。取值表见 `design.md` §错误码表；新增
取值是加性改动，重命名是破坏性改动。

#### Scenario: 两个 413 具不同 code
- **WHEN** 一次抓取因响应体超过单件上限被拒，另一次因租户配额不足被拒
- **THEN** 两次都是 413，但 `code` 分别是 `response_too_large` 与 `storage_quota`
  （用户处置相反：压缩 vs 删除/扩容）

#### Scenario: 400 三类具不同 code
- **WHEN** 分别以非法 URL（非 https）、私网/环回地址、会重定向的 URL 调用
- **THEN** 三次都是 400，`code` 分别为 `invalid_url`、`address_blocked`、
  `redirect_not_allowed`

### Requirement: 能力文档发布抓取预算

`GET /v1/capabilities` MUST 在有抓取服务时报告 `features["file.fetch"]=true` 并给出
`urlFetch` 块（`maxBytes`、`timeoutMillis`、`maxConcurrentPerTenant`、`ratePerMinute`、
`maxUrlLength`）；未接线时 MUST 报 `false` 且 MUST 省略该块。块内数字 MUST 来自实际
生效的抓取服务（同一对象），不得是重复的常量；运营调低或调高预算后文档 MUST 随之
变化而无需改代码。

#### Scenario: 未接线时不发布预算
- **WHEN** 部署没有挂载抓取服务
- **THEN** `features["file.fetch"]=false` 且没有 `urlFetch` 块（客户端按自己的保守
  默认，而不是把某次部署的默认当成全局事实）

#### Scenario: 预算随部署变化
- **WHEN** 部署把单件上限调成 4MiB
- **THEN** `urlFetch.maxBytes` 是 4MiB
