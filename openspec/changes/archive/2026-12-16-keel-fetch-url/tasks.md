# Tasks: keel-fetch-url

> Issue: jixoai/keel#391 · 基线 `main` @ `fdb99532` · 每步验证命令默认在仓库根执行。

## 1. 调查（先写结论）

- [x] 1.1 调查 blob/素材模型：`internal/blob` Uploader + `blobs`/`blob_refs` +
      `attachment.Ref`，列出「抓到后如何引用」最小可行路径（写入
      `proposal.md` §调查结论 1）。
- [x] 1.2 调查 sandbox 文件原语与 omni `/api/attachments` 真实调用点；
      记录复用接口（`GET /v1/sessions/{id}/files` / artifacts）与缺口
      （sandbox 无文件列举；Keel 无 tenant 级跨文件列表；omni 列表 501 无前端
      真实调用）（写入 `proposal.md` §调查结论 2）。

## 2. 规格

- [x] 2.1 `openspec/changes/keel-fetch-url/proposal.md`：Why / 调查结论 /
      What Changes / Capabilities / Impact。
- [x] 2.2 `design.md`：HTTP 面选型理由、复用 `notify.ValidatePublicEndpointIP`
      的取舍（不抽共享包、不动 notify）、双校验/重定向/有界读/魔数/权限/配额/
      限流设计与测试缝。
- [x] 2.3 `specs/url-fetch/spec.md`：ADDED Requirements（URL 校验、SSRF 双
      校验与拒绝表、无重定向、有界读/超时、魔数嗅探、落 blob 引用、租户配额
      限流、`file.fetch` 权限）。

## 3. 实现

- [x] 3.1 `internal/fetchurl`：`Options`/`Service`、URL 语法门、resolver 缝、
      拨号时地址策略（复用 `notify.ValidatePublicEndpointIP`）、
      无重定向 client、有界读/超时、魔数嗅探、落 blob 并组装 Result。
- [x] 3.2 `internal/fetchurl` 限流/配额：每租户并发上限、每分钟速率窗、
      `StorageQuota` 接口（`quota.Edge` 满足）、可注入时钟。
- [x] 3.3 `internal/httpapi/fetch.go` + `server.go` 路由：`POST /v1/files/fetch`
      （body `{"url":...}`）；Config `URLFetch` 缝（nil→501）；错误映射
      400/413/415/429/502/504；复用 `writeFileMeta` 同形响应。
- [x] 3.4 `cmd/keel/serve.go`：构造 `fetchurl.Service{Uploader: blobUploader,
      StorageQuota: edge}` 注入 httpapi.Config。
- [x] 3.5 `internal/access/keys.go`：新增 `file.fetch` 键与 KeySpec；
      `internal/access/builtin.go` bot-operator 加同键；`keys_test.go` 更新
      验收清单与目录规模（75→76）；`internal/accessgate/matrix.go` 仅加
      `POST /v1/files/fetch` 一行权限声明。
- [x] 3.6 显示目录同步：`web/src/data/permission-catalog.ts`、
      `web/locales/{zh-CN,en}.json`、`books.tui.test.tsx` 75→76。

## 4. 测试

- [x] 4.1 `internal/fetchurl/ssrf_test.go`：SSRF 拒绝表（复用 stage 1 的 IPv4
      15 段 + IPv6 13 段全部样本，并补 NAT64/6to4/Teredo/v4-compatible/
      v4-translated/文档段等新增样本）；合法公网样本通过；非 https/
      非 443/userinfo/fragment 拒绝。
- [x] 4.2 拨号前拒绝：recording dialer 断言被拒 URL 一次连接都没发起
      （0 dispatch）；解析后拒绝（私网 DNS 结果）与拨号时拒绝（DNS rebinding
      到私网）都覆盖。
- [x] 4.3 重定向拒绝（3xx 不跟随、dial 只发生一次）、超大小拒绝（Content-
      Length 与流式两路）、超时、非图片魔数拒绝。
- [x] 4.4 正常抓取→落 blob→引用可用：注入 dial 指向 `httptest.NewTLSServer`，
      验证 Result 元数据（mime/sha256/size/fileId）、SQLite `BlobMetaOf`
      `complete=true`、`AddRef` 后 `ref_count=1`、GC sweep 不回收；同内容
      重复抓取在多租户下隔离。
- [x] 4.5 HTTP 面测试：`POST /v1/files/fetch` 201 响应形状、错误状态映射
      （400/413/415/429/504）、nil seam 501、X-Tenant-ID 缺失 401；权限矩阵
      覆盖（`accessgate.CheckRoutes`）。

## 5. 门禁与收口

- [x] 5.1 `go test -count=1 ./internal/fetchurl ./internal/httpapi ./internal/access ./internal/accessgate`
      （无 DB 依赖的用例全过）。
- [x] 5.2 `go test -race ./internal/fetchurl`。
- [x] 5.3 `$(go env GOROOT)/bin/gofmt -l` 对改动 Go 文件为空；`go vet` 相关包。
- [x] 5.4 `openspec validate keel-fetch-url --strict`。
- [x] 5.5 `node site/scripts/check-citations.mjs` 0 STALE（必要时
      `--update` 重锚并人工核对）。
- [x] 5.6 提交、push、开 PR base main，标题含 #391；PR 正文写调查结论、安全
      设计、file:line、测试输出、citations 输出。

## 6. 复核修正（PR #393 REJECT → fix）

- [x] 6.1 `internal/blob/upload.go`：`CreateBlob` 之后任一步失败（AppendChunk /
      CompleteBlob / CAS move / 上下文取消）经 `Store.AbortIncompleteBlob`
      （PG + SQLite）在单租户事务删除同 `(tenant_id, blob_id)` 的 metadata+chunks；
      CAS 文件仅在 `CASBlobExists` 无任何租户引用时 unlink；保留已完整对象与
      并发成功者的 blob。
- [x] 6.2 去重遇到 incomplete 行不再返回半成品句柄：等待/重试直至完成或该行
      被 abort 后由本次上传重建，避免误删其他上传者的行。
- [x] 6.3 `internal/fetchurl`：`rateWindow` 按阈值/每分钟清理过期租户键，避免
      无界增长。
- [x] 6.4 回归测试：注入 AppendChunk / CompleteBlob / CAS move / cancel 失败
      后 `BlobMetaOf` 返回 `ErrNoBlob` 且无 chunks、无 CAS 孤儿；并发同 sha
      一成一败成功者保留；跨租户共享 CAS 文件保留；rateWindow 清理。

## 7. 复审 P2 修正

- [x] 7.1 去重遇 incomplete 行若 `created_at` 超过 `staleIncompleteUploadAge`（15 分钟）
      调 `AbortIncompleteBlob` 后重试成为创建者；仅限同租户同 blob id、
      `complete=false`、`ref_count=0` 的超龄行。新鲜 incomplete 行保持等待语义。
- [x] 7.2 清理失败日志改为 `Uploader.logger()`：优先 `Thumbnails.Logger`，裸
      uploader 回退 `slog.Default()`，保证任何调用方至少一条日志。
- [x] 7.3 回归测试：stale 行被回收后同内容上传成功；fresh incomplete 行保持
      等待且原行完好；裸 uploader 清理失败日志可见。

## 8. 复审修正（issue #404：稳定 error code + 能力预算）

- [x] 8.1 `internal/httpapi/fetch.go` 的每个失败分支改用 `writeErrCode` 输出
      `{error, code}`；413 拆成 `response_too_large` 与 `storage_quota`；400 拆成
      `invalid_url` / `address_blocked` / `redirect_not_allowed`；429 拆分成 `fetch_busy`
      与 `fetch_rate_limited`；请求体错误统一 `invalid_request`。
- [x] 8.2 `internal/httpapi/server.go` 新增 `writeErrCode`（保留 `ErrUnsupported`→501
      与 `logsafe.Redact`）。
- [x] 8.3 `internal/fetchurl` 新增 `Limits()`；`internal/harnessapi` 新增
      `URLFetchLimits` seam 并在 `/v1/capabilities` 输出 `features["file.fetch"]`
      与 `urlFetch` 块；`cmd/keel/serve.go` 把 live service 的预算接进去（抓取服务
      提前到 product layer 之前构造，同一对象）。
- [x] 8.4 测试：`internal/httpapi/fetch_test.go` 每个错误逐项断言状态 + code，
      并单测「两个 413 的 code 不同」；新增 `internal/harnessapi/url_fetch_capability_test.go`
      验证未接线=false+无块、接线=true+块内数字随 seam 变化。
- [x] 8.5 OpenSpec `url-fetch/spec.md` 新增两条 requirement（失败响应稳定 code、
      能力文档发布抓取预算）；`design.md` §8 给出 code 取值表。
