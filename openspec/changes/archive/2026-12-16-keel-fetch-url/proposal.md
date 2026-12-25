# Proposal: keel-fetch-url

> 立项：2026-12-16 · Issue: [jixoai/keel#391](https://github.com/jixoai/keel/issues/391)
> 基线：`main` @ `fdb99532`（分支 `task/keel-391-fetch`）
> 消费方：`jixoai/fde2e-omni-v2` `apps/bff/routes/assets.mjs` from-url（当前 501）

## Why

omni 的「贴链接抓图」能力在 v2 仍停在 501（`apps/bff/routes/assets.mjs:845`）：
v1 的 SSRF 逐跳私网拦截、魔数嗅探、有界流控栈在 Keel 没有等价能力。Owner
2026-12-16 裁决：**粘贴图片＝直传，粘贴链接＝服务端下载**；抓取安全栈必须下沉
Keel，且必须带完整 SSRF 拒绝表和测试向量，不能用 `IsGlobalUnicast` 代替。

## 调查结论（先写结论，再写代码）

### 1. Blob / 素材模型能否承接抓取产物

能，完全承接，无需新增存储模型：

- 字节在 `internal/blob`：`Uploader` (`internal/blob/upload.go:36`) 的
  `Put`/`PutDetailed` (`internal/blob/upload.go:74`) 有界落临时文件、计算
  sha256、按 `(tenant_id, sha256)` 内容去重（`internal/store/blob.go:72`），
  小对象写 PG/SQLite 64KiB chunks，大对象进本地 CAS；完成后 `CompleteBlob`
  置 `complete=true` 并排队缩略图。
- 元数据在 `blobs` 表 (`internal/store/schema.sql:343`)：`tenant_id,
  blob_id, sha256, size, mime, storage_kind, lane_class, ref_count, complete,
  expires_at, thumb_status`；`store.BlobMeta` 即返回给上传面的元数据。
- 引用在 `blob_refs` 表 (`internal/store/schema.sql:393`)：一行一
  `(tenant_id, blob_id, session_id, event_seq)`，`AddRefTx`
  (`internal/store/blob_refs.go:114`) 在每个事件提交的同一事务里插入并把
  `blobs.ref_count` 加一；租户/完整性谓词由 `addRefSQL` (`internal/store/blob_refs.go:41`)
  的 `SELECT ... FROM blobs` 保证。GC (`internal/blob/gc.go`) 只回收
  `ref_count=0` 且过期的 blob，因此「先被事件引用，再过期」安全。
- 会话附件模型是 `attachment.Ref` (`internal/attachment/attachment.go:31`)：
  `{fileId, name, mime, size, width?, height?}`；`fileId` 就是 blob id，
  `/v1/files/{id}` 是读面 (`internal/httpapi/server.go:303`)，附件投影
  `GET /v1/sessions/{id}/attachments/{fileId}/part` 在
  `internal/httpapi/server.go:304`。

**抓到后如何引用的最小可行路径**：

1. `POST /v1/files/fetch` 落 blob 后返回 `fileId`（= blob id）与元数据，
   形状对齐 `POST /v1/files` 的 `writeFileMeta`（同一条 `blob.Uploader.Put`，
   同一套 `thumbStatus`/`thumbnailUrl`/`storage`/`chunks` 字段）。
2. 客户端把 `attachments: [{fileId, name, mime, size}]` 放进
   `POST /v1/sessions/{id}/input`；事件提交事务经 `AddRefTx` 写
   `blob_refs` 并 `ref_count++`，这样字节不会被 GC 回收，且会话事件里只存
   `fileId`，不复制字节。
3. 读面继续走 `GET /v1/files/{id}` / `GET /v1/sessions/{id}/attachments/{fileId}/part`，
   无需新增引用模型。抓取服务不需新增表、不需新增 blob 类型。

### 2. Sandbox 是否已有文件列举/引用原语（`/api/attachments` 缺口）

- `internal/sandbox` **没有**文件列举/引用原语：它只有定义、规则与命令执行
  （`Service.List/Create/Update/Delete/Run/Get`，`internal/sandbox/service.go:96-353`；
  `Run` 只返回 stdout/stderr/denials，`internal/sandbox/service.go`），文档明确
  它「不是 workspace」。因此「sandbox 文件列表」是缺口，需另行登记，不在本
  change 伪造成已有能力。
- **已有可复用的会话文件原语**（不是 sandbox 面）：`fileplugin` 的
  `Manifest` 列表与 `Service.List` (`internal/fileplugin/service.go:896`) 已
  经 `SessionFileLister` (`internal/harnessapi/completion.go:31`) 暴露为
  `GET /v1/sessions/{id}/files` (`internal/harnessapi/completion.go:67`)，内容
  读取是 `GET /v1/sessions/{id}/files/{path...}` (`internal/harnessapi/completion.go:72`)；
  媒体产物按 sha256 引用读面是 `GET /v1/sessions/{id}/artifacts/{blobRef}`
  (`internal/harnessapi/session_artifacts.go:54`)。这些是**会话/工作区**级，
  不是 tenant 级跨文件列表。
- omni 侧 `/api/attachments` 调查（`jixoai/fde2e-omni-v2`）：
  - `GET /api/attachments`（清单）与 `GET /api/attachments/:id`（详情）在
    BFF 是显式 501（`apps/bff/routes/assets.mjs:854-862`）；**前端真实调用点
    不存在**（只有 501 路由与测试 `apps/bff/test/assets.test.mjs`）；真实调用
    的是 `GET /api/attachments/search`、`GET /api/attachments/:id/content`、
    `POST /api/attachments/write`、`POST /api/attachments/move`
    （`apps/web/src/api/assets.ts:172,180,202,235`）。
  - from-url 前端封装 `importAssetFromUrl` (`apps/web/src/api/assets.ts:86`)
    存在但无 UI 调用点（仅经 `dataSources.ts:669` 导出保留通道）；BFF
    `POST /api/profiles/:id/assets/from-url` 与 `POST /api/uploads/from-url` 均
    501（`apps/bff/routes/assets.mjs:845,958,973`）。
  - 结论：**「跨文件列表」缺口不阻塞 from-url**；omni 素材清单已走 BFF 注册表
    `GET /api/assets`，Keel 侧本轮只需提供「URL → blob 句柄」。Keel 没有 tenant
    级跨文件/附件列表端点，这一点作为已知缺口记录；若未来要 `/api/attachments`
    真正数据源，需在 Keel 设计 tenant 级 blob/file 列表（或由 BFF 继续用注册表），
    不在本 change 伪造。

## What Changes

1. **新包 `internal/fetchurl`**：HTTP 面抓取核心（SSRF 栈）。
   - 只接受 `https`、默认 443（显式 `:443` 允许）、无 userinfo、无 fragment、
     URL ≤2048 字节；解析后与拨号时各做一次地址校验；拒绝私网/保留/过渡段
     （复用 `notify.ValidatePublicEndpointIP`：`internal/notify/devices.go:440`，
     IPv4 15 段 + IPv6 13 段 + v4-mapped 解包；含 NAT64/6to4/Teredo/v4-compatible）。
   - 不跟随重定向（0 跳）：`CheckRedirect` 返回 `http.ErrUseLastResponse`，
     3xx 直接拒绝。
   - 有界读：默认 `MaxBytes=16MiB`，先按 Content-Length 预检，再流式
     `LimitReader(max+1)` 落临时文件；超限 `ErrTooLarge`。
   - 默认超时 `15s`，dial/解析各自有界；超时 `ErrTimeout`。
   - 魔数嗅探：png/jpeg/webp/gif/mp4；只按嗅探结果存 blob 的 MIME（声明的
     `Content-Type` 只作为元数据规范化回传，不信任）；非允许魔数拒绝。
   - 落 blob 复用 `blob.Uploader.Put`，返回与 `POST /v1/files` 对齐的 `fileId`
     /`url`/`size`/`mime`/`sha256`/`storage`/`chunks`/`thumbStatus`/`thumbnailUrl`，
     并附 `sourceUrl`、`contentType`（声明值）、`magic`（嗅探判定）。
2. **HTTP 面**：`POST /v1/files/fetch`，body `{"url":"https://..."}`，
   与 `POST /v1/files` 同属 files 表面（`internal/httpapi`），共用 uploader、
   quota 与鉴权门。选择 HTTP 而非模型工具：BFF 是 HTTP 消费方且需要直接拿
   `fileId`；文件面已有权限/配额/上传器，工具包装后续可复用同一 service，
   design 详见 §1。
3. **权限键（最小新键）**：`file.fetch`（RiskHigh，无 relation，tenant/all
   scope）；`POST /v1/files/fetch` 路由矩阵声明 `ModeKey / file.fetch`；
   `super-admin`/`tenant-admin` 自动持有，`bot-operator` 与 `file.write` 同列
   授予；确有显式授予才可调用。
4. **配额与限流**：复用 `quota.Edge.AdmitStorage`（落盘前按 size 占额；
   `ErrStorageQuota`→413）；`fetchurl.Service` 内建每租户并发上限（默认 4，
   `ErrBusy`→429）与每分钟速率窗（默认 60，`ErrRateLimited`→429 +
   `Retry-After: 1`）；租户隔离由 `tenantID` 全程传入 store 谓词保证。

## Capabilities

### New Capabilities

- `url-fetch`: 服务端 URL 抓取安全栈（https/443、DNS+拨号双校验、禁重定向、
  有界读/超时、魔数嗅探、落 blob、租户配额与限流、`file.fetch` 权限）。

### Modified Capabilities

- `identity-access` / permission-key registry：新增 `file.fetch` 租户级键
  （High risk，无 relation），并保持现有键不蕴含关系不变。

## Impact

- 新增 `internal/fetchurl/`（service + ssrf + magic + tests）
- `internal/httpapi/fetch.go` + `internal/httpapi/server.go`（`POST /v1/files/fetch` handler、路由挂载 + Config 缝）
- `cmd/keel/serve.go`（构造并注入 `fetchurl.Service`）
- `internal/access/keys.go`、`internal/access/keys_test.go`、
  `internal/access/builtin.go`
- `web/src/data/permission-catalog.ts`、`web/locales/{zh-CN,en}.json`、
  `web/src/screens/books/books.tui.test.tsx`（目录显示同步）
- `internal/accessgate/matrix.go`（仅新增一行路由权限声明）
- 不引入第三方依赖；不改 `internal/notify`（复用其导出谓词与 resolver 类型），
  不改 blob 存储模型、不改会话/附件事件契约。
