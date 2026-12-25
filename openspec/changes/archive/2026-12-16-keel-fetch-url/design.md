# Design: keel-fetch-url

> Issue #391 · 基线 `main` @ `fdb99532` · 实现落点：`internal/fetchurl` + 最小接线

## 1. 能力形态：HTTP 面（`POST /v1/files/fetch`），不是模型工具

选 HTTP 面，理由：

- **消费方是 HTTP BFF**：omni `apps/bff/routes/assets.mjs` 的 from-url 是服务端
  下载并落库（`apps/bff/routes/assets.mjs:845`），它需要直接拿 `fileId` 再进
  素材注册表/聊天附件；HTTP 返回 `fileId` 正好对齐 `POST /v1/files`。
- **文件面已有契约**：`POST /v1/files` 的 tenant 上传器、quota 准入、路由权限
  矩阵、`writeFileMeta` 响应形状都在 `internal/httpapi`；把抓取放在同族
  `POST /v1/files/fetch` 可复用这些边界，不新建第二套写路径。
- **工具面是模型封装层**：Keel 的工具是 session-scoped 且带 toolauth
  (`internal/toolauth/authorizer.go`)，直接让学生工具做 HTTP 抓取会复制一套
  权限/配额/SSRF 逻辑；后续若要给模型用 `fetch_url` 工具，应薄封装调用同一个
  `fetchurl.Service`，不重复实现安全栈。本 change 不新增模型工具。

响应形状（HTTP 201）：
`{fileId, url, size, mime, sha256, storage, chunks, thumbStatus,
thumbnailUrl, sourceUrl, contentType, magic}`。其中 `mime` 是嗅探后的权威类型，
`contentType` 是上游声明头的规范化值（仅元数据），`magic` ∈
`png|jpeg|webp|gif|mp4`。`fileId` 即 `attachment.Ref.fileId`，可被
`POST /v1/sessions/{id}/input` 的 `attachments` 引用。

## 2. SSRF 栈：复用 `notify.ValidatePublicEndpointIP` + 本地 resolver 缝

### 2.1 共享谓词选择：复用而非抽新包

- 复用 `notify.ValidatePublicEndpointIP`（`internal/notify/devices.go:440`）
  及 `notify.EndpointResolver` / `notify.DefaultEndpointResolver`
  (`internal/notify/devices.go:247,255`)。该谓词已覆盖：IPv4 15 段（0/8,
  10/8, 100.64/10, 127/8, 169.254/16, 172.16/12, 192.0.0/24, 192.0.2/24,
  192.168/16, 198.18/15, 198.51.100/24, 203.0.113/24, 224/4, 240/4,
  255.255.255.255/32）与 IPv6 13 段（::/128, ::1/128, fc00::/7, fe80::/10,
  fec0::/10, 2001:db8::/32, ff00::/8, ::/96, ::ffff:0:0:0/96, 64:ff9b::/96,
  64:ff9b:1::/48, 2002::/16, 2001::/32），并先 `To4()` 解包
  `::ffff:a.b.c.d`；拒绝 NAT64 / 6to4 / Teredo / v4-compatible / v4-translated。
- **不抽共享包、不动 `internal/notify`**：`internal/webpush` 已把该导出函数当
  共享谓词使用（`internal/webpush/pusher.go:523,536`），复用有先例；而
  `task/keel-349-stage4` 正在收尾 `internal/notify`，本分支避免碰它可把冲突面
  降到最低。依赖方向为单向 `internal/fetchurl -> internal/notify`，无环。
  若未来其他包也需要，再统一抽 `internal/netguard`，不在本次偷跑。
- **resolver 注入缝**：`fetchurl.Options.Resolver` 为
  `notify.EndpointResolver`；nil 用 `notify.DefaultEndpointResolver`。测试用
  假 resolver 注入公网/私网 IP，不触碰真实 DNS。

### 2.2 两次校验（解析后 + 拨号时）

1. **解析后校验**（`validateURL`）：解析 URL 前先做语法门（https、443、无
   userinfo、无 fragment、host 非空、无 zone/控制字符、≤2048 字节）；IP 字面量
   直接 `ValidatePublicEndpointIP`；域名用带 5s 超时 resolver 查全部地址，任一
   被拒即拒绝整个 host（不能证明公网即拒绝，与 stage 1 一致）。
2. **拨号时校验**（`dialPolicy.DialContext`，镜像
   `internal/webpush/pusher.go:508-552` 的 `addressPolicy`）：Transport 把
   主机名交给 DialContext；这里再次解析（5s 超时）+ 对每个 candidate
   `ValidatePublicEndpointIP`；只拨校验通过的 IP（`net.JoinHostPort(ip, port)`），
   堵 DNS rebinding TOCTOU；全部被拒/不可解析时一次连接都不发。
   `Options.Dial` 为录音缝（默认 `net.Dialer`），测试可断言拒绝路径 0 次拨号。
- 请求层再设 `CheckRedirect: (_, _) error { return http.ErrUseLastResponse }`
  且把 3xx 显式判为 `ErrRedirect`（0 跳，绝不跟随到未校验 origin）。

### 2.3 其他硬门

- 有界读：`MaxBytes` 默认 `16MiB`；`Content-Length > MaxBytes` 直接拒绝；正文
  用 `io.LimitReader(body, MaxBytes+1)` 流式落临时文件，`n > MaxBytes` 拒绝；
  不整图进内存（遵循 AGENTS 内存纪律）。
- 超时：`Timeout` 默认 `15s`（context.WithTimeout + http.Client.Timeout），
  dial/解析 5s；超时归类 `ErrTimeout`。
- 魔数嗅探：读临时文件头部 512B，按签名的严格顺序识别 PNG (89 50 4E 47...),
  JPEG (FF D8 FF), GIF (GIF87a/GIF89a), WebP (RIFF....WEBP), MP4
  (offset 4 `ftyp` + 合理 box size)；其余返回 `ErrUnsupportedMedia`。存储 MIME
  用嗅探值，声明 `Content-Type` 只做规范化（`mime.ParseMediaType`，剥参数，
  ≤128 字节），不参与信任决策。
- 租户隔离：`Uploader.Put(ctx, tenantID, ...)` 全程带租户；`blob` 去重按
  `(tenant_id, sha256)`（`internal/store/blob.go:70`），跨租户不共享行；
  `BlobMetaOf` 读面带租户谓词。错误不回显 URL（避免把能力材料/内网 URL 写进
  响应或日志）。
- HTTP 状态映射：`ErrInvalidURL`/`ErrBlockedAddress`/`ErrRedirect`→400，
  `ErrTooLarge`/`quota.ErrStorageQuota`→413，`ErrUnsupportedMedia`→415，
  `ErrTimeout`→504，`ErrUpstream`→502，`ErrBusy`/`ErrRateLimited`→
  429 + `Retry-After: 1`，未知错误→500（`internal/httpapi/fetch.go`）。

## 3. 配额 / 限流 / 权限

- 存储配额：`Options.StorageQuota` 接口 `AdmitStorage(ctx, tenantID, size)`，
  生产注入 `quota.Edge`（`internal/quota/edge.go:295`）；在嗅探通过、落 blob 前
  调用，超限直接拒绝且不写 blob；错误经 `quota.WriteError`/handler 映射 413。
- 并发限流：`fetchurl.Service` 维护每租户 in-flight 计数（默认 4），超过返回
  `ErrBusy`（429）；结束 defer 释放。
- 速率限流：每租户每分钟计数窗（默认 60 次），超过返回 `ErrRateLimited`
  （429 + `Retry-After: 1`）；`Options.Now` 可注入时钟测试。
- 权限键：`file.fetch`（`internal/access/keys.go`）：domain `file`，display
  `Fetch files from URLs`，RiskHigh（出站网络+落盘），`RelationNone`，
  `tenant|all` scope。路由矩阵：`POST /v1/files/fetch` ->
  `ModeKey, access.KeyFileFetch`（`internal/accessgate/matrix.go`）。超级管理
  员/tenant-admin 由 `allKeysAt` 自动持有；`bot-operator` 显式加 `file.fetch`
  at tenant（与 file.read/file.write 同列）。`viewer` 只读不加。

## 4. 为什么无需新表 / 不改事件契约

抓取产物就是普通 blob（`storage_kind`/`chunks` 由 uploader 决定，默认
`PGThreshold=1MiB` 与线上传一致）；引用沿用事件提交时的 `AddRefTx`。没有新增
tenant schema 版本、PG migration 或 `blob_refs` 新列。附件面调查结论见
`proposal.md` §调查结论：omni `/api/attachments` 列表无真实前端调用点，缺口记录
在 PR；`/api/attachments` 不是本 change 的阻塞项。

## 5. 测试缝

- `Options.Resolver`：假 resolver（把 `example.com` 映射到公网
  `93.184.216.34` 或私网样本）。
- `Options.Dial`：录音 dialer；SSRF 拒绝路径断言 dispatch 次数 = 0；正常抓取
  测试把 dial 指向 `httptest.NewTLSServer` 的 listener 地址。
- `Options.TLSConfig`：仅测试注入 `httptest` 自签 RootCAs，生产为 nil。
  （这是测试专用缝，默认路径不关闭证书校验。）
- 正常抓取测试：「`https://example.com/image.png`」由假 resolver 放行到公网
  记录，dial 指向本地 TLS httptest；响应 PNG 字节 → 落 SQLite store 的 blob →
  `BlobMetaOf` 可读、`AddRef` 写 `blob_refs` 后 `ref_count=1` 且再 sweep 不回收，
  证明「抓到→落 blob→引用可用」。

## 6. 失败路径清理（PR #393 复核修正）

- `Uploader.PutDetailed` 在 `CreateBlob` 拿到新行后任一步失败（写入 chunks、
  CAS move、`CompleteBlob`、请求上下文取消）都调用 `Store.AbortIncompleteBlob`
  （PG 与 SQLite 同语义、同租户单事务）：仅当该 `(tenant_id, blob_id)` 仍
  `complete=false AND ref_count=0` 时删除 `blob_refs`/`blob_chunks`/`blobs`
  并返回其 sha256/storage；清理使用 `context.WithoutCancel` + 5s 超时，取消的
  请求不会留下不完整行。删除 metadata 后，仅当 `CASBlobExists` 对所有租户都为
  false 才 unlink 本地 CAS 文件（共享 CAS 摘要由其他租户/上传者持有时保留）。
- 去重边界：`CreateBlob` 返回 existing 时只信任 `complete=true` 的行；若已存在
  行仍 incomplete（并发上传中），本次上传短暂等待后重试，待其完成后复用，或在
  对方 abort 删行后重新 `CreateBlob` 成为新行创建者。abort 只针对本次创建的
  `(tenant_id, blob_id)`，删除条件 `complete=false AND ref_count=0` 保证永不
  删除已完整/被引用的对象；CAS 删除前再次检查跨租户引用。
- `fetchurl.Service` 的每租户速率窗在 `len(rateWindow) > 1024` 或距上次清理
  ≥1 分钟时清理超过 1 分钟的旧窗口，避免租户键无限增长。

## 7. 复审 P2 修正

- `staleIncompleteUploadAge = 15 * time.Minute`（`internal/blob/upload.go`）：
  去重循环读取 existing 行后，若 `complete=false` 且 `created_at` 超过阈值，视为
  崩溃/清理失败的遗留行，调用 `abortIncompleteUpload`（仍走 store 的
  `complete=false AND ref_count=0` + 同租户同 blob id 谓词）后重试
  `CreateBlob` 成为创建者；新鲜 incomplete 行保持等待/2s 超时语义。
- 清理失败日志统一走 `Uploader.logger()`：优先 `Thumbnails.Logger`，裸 uploader
  （无 Thumbnails）回退 `slog.Default()`；不再静默吞掉。

## 8. 错误码表（issue #404）

失败响应统一 `{error, code}`（`writeErrCode`）：`error` 是给人看的脱敏文案，
`code` 是给机器判别的稳定取值。状态码保持既有语义，**不在状态码上加信息**
（413 仍两义：`response_too_large` 与 `storage_quota`；400 仍三义）。
消费者只按 `code` 选处置——413 配额满的正确处置是删除素材/扩容，而不是
压文件；`response_too_large` 才是压缩/换源。

| HTTP | code | 触发（`internal/fetchurl` → `writeFetchURLError`） |
|---|---|---|
| 400 | `invalid_request` | 请求体非法 / `url` 缺失或空 / 请求体超限 |
| 400 | `invalid_url` | `ErrInvalidURL`（非 https、端口/形状非法、userinfo/fragment/非 443） |
| 400 | `address_blocked` | `ErrBlockedAddress`（解析或拨号命中私网/环回/链路本地/保留段） |
| 400 | `redirect_not_allowed` | `ErrRedirect`（上游 3xx；零跳策略） |
| 413 | `response_too_large` | `ErrTooLarge`（响应体超单件上限） |
| 413 | `storage_quota` | `quota.ErrStorageQuota`（租户存储配额准入被拒） |
| 415 | `unsupported_media` | `ErrUnsupportedMedia`（魔数不进允许集合） |
| 429 | `fetch_busy` | `ErrBusy`（每租户并发上限），带 `Retry-After: 1` |
| 429 | `fetch_rate_limited` | `ErrRateLimited`（每分钟速率窗），带 `Retry-After: 1` |
| 504 | `fetch_timeout` | `ErrTimeout`（15s 总预算） |
| 502 | `upstream_fetch_failed` | `ErrUpstream`（源站非 2xx 或网络层） |
| 500 | `fetch_failed` | 其它内部失败（默认分支） |

`/v1/capabilities` 同时发布抓取预算：`features["file.fetch"]`（= 抓取服务已接线）与
`urlFetch` 块（`maxBytes`/`timeoutMillis`/`maxConcurrentPerTenant`/`ratePerMinute`/
`maxUrlLength`）。数字取自 live `fetchurl.Service.Limits()`，不复制默认值：运营调
预算后文档自动跟随；未接线时两块一起缺席，客户端按自己的保守默认。
