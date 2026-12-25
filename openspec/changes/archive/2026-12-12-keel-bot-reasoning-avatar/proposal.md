# Proposal: keel-bot-reasoning-avatar

> 立项：2026-12-10。基线：`origin/main` @ `c5b536cc`。来源：jixoai/keel#66（omni-v2 身份面缺口，
> fde2e#70 / fde2e#64 第 9 项）。

## Why

omni-v2 的身份面在 Keel 上只能诚实降级：

- **Bot 级思考档没有写面**：`PATCH /v1/bots` 有真实的 `defaultModel`，但 Bot 没有
  `defaultReasoning`。BFF 的 `POST /api/profiles/:id/chat/reasoning {scope:'global'}` 只能回
  501 `E_REASONING_GLOBAL_UNSUPPORTED`，用户无法把思考档固化成 Bot 默认，每个新会话都要重选。
- **Bot 没有头像事实**：`botView` / `botteam.Bot` 都没有头像字段。头像的归属与修剪只能由 BFF
  覆盖层（`profile-avatars.json`）维护，换一个 BFF 实例/客户端就读不到同一张头像。

两条都是「产品事实必须随 Bot 同生命周期」的缺口，不是 UI 问题。

## What Changes

- `botteam.Bot` 增加两个可选事实，均为纯领域值 + 校验：
  - `defaultReasoning`：统一思考档词汇（`off|minimal|low|medium|high|xhigh|max`）；
  - `avatar`：`{kind:"text"|"image"|"mascot", fileId?, text?, preset?, nonce?}`，`image`
    通过 `fileId` 引用本租户一个已完成上传的图片 blob。
- 存储：`bots` 增加 `default_reasoning`（text）与 `avatar`（jsonb，NULL＝未设置）两列；
  PostgreSQL（`schema.sql`）与 SQLite（租户 schema v20，append-only migration）同时落地，
  PG/SQLite 两条 Bot CRUD 路径与扫描器同步。
- 写面/读面：`botWriteRequest` 接受 `defaultReasoning` 与 `avatar`（`avatar:null` 清除）；
  `botView`（列表与详情）投影两者。写入时：
  - 词汇外的档位 400；Bot 默认模型可解析时，档位还必须在该模型声明的
    `options.reasoningLevel.values` 内；
  - `image` 头像的 `fileId` 必须是本租户、`complete=true`、`image/*` 的 blob，否则 400。
- 解析：`agent.SurfaceModelBinding` 携带 Bot 的默认档位；`MergeSelectionDefaults`
  （原 `MergeSelectionDefaultModel`）在输入事实未携带档位、且使用该 Bot 默认模型（或未指定
  模型）时补上 Bot 默认档。submit-time 门禁与 run path 共用同一个 merge。输入档位永远优先；
  输入指定另一个模型时不强加 Bot 档位（避免把不受支持的档位塞给别的模型）。
- 可审计性：`run.finished` 的 run summary 增加解析后的 `reasoningLevel`，让「这一次到底用了
  哪个档」成为事件账本事实（也是本 change 的 HTTP 证据入口）。
- 明确不做：Profile/Role 头像（issue 的期望只点名 Bot；BFF 的 Profile 映射到 Keel Bot，
  Bot 头像已覆盖该产品面；若 Owner 要求 Keel Profile/Role 也有独立头像，需另立 change 并
  先对表 product-universe）。Bot 删除（issue §3 是关联缺口，BFF 已用归档应对）。
- 已知残余：Bot 头像 blob 不进入 `blob_refs/ref_count`（那套计数由事件日志派生，Bot 行不是
  事件）。当前上传默认 `expires_at=NULL` 所以不会被回收；跟踪 issue jixoai/keel#139。

## Capabilities

### Modified Capabilities

- `identity-access`：Bot 的默认执行身份由默认模型 + 默认思考档共同构成；解析优先级
  `input fact > Bot 默认 > tenant 默认 > 模型默认`，解析结果进入 run summary；Bot 头像成为
  随 Bot 行持久化的跨端事实，`image` 必须引用同租户已完成上传的图片 blob。

## Impact

- `internal/botteam/`（Bot 字段、头像类型、词汇与校验、测试）
- `internal/store/`（`schema.sql`、`bots.go`、`sqlite_identity.go`、SQLite schema v20、测试）
- `internal/harnessapi/bots.go`（写面/读面、模型目录与 blob 校验、测试）
- `internal/agent/binding.go` + `internal/agent/runner.go`（默认档 merge 与 run summary）
- `internal/servicehost/binding.go` + `internal/servicehost/models.go`（submit-time 与 run path
  的默认档传递、测试）
- `docs/SQLITE.md`（租户 schema v20 与 Bot 身份事实的矩阵行）
- 不改权限键、不改现有 `defaultModel` 契约、不改 BFF 仓库。
