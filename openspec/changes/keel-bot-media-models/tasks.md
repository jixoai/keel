# Tasks: keel-bot-media-models（PR1）

> 基线：`origin/main` @ `c58832ec`（任务起始于 `cd26376d`，推进中 rebase）。本 PR 只做 PR1（写面 + 存储 + 迁移 + 校验 +
> provider 删除保护）。PR2–PR4 的任务在本 PR 合入后追加勾选，下面只列 PR1。
> 门禁：Go 1.27.3；`gofmt -l .` 空；`go vet ./...`；`go test ./...`；改动包 `-race`；
> `openspec validate keel-bot-media-models --strict`；`node site/scripts/check-citations.mjs`。

## 1. 领域模型

- [x] 1.1 `internal/botteam`：新增 `MediaModels{Image, Video ModelRef}`（JSON 名 `image`/`video`，
      `omitzero`）与 `ModelRef.IsZero()`；`Bot.MediaModels` 字段（JSON `media,omitzero`）。
      验证：`TestBotMediaModelsShape`（零值序列化不含 `media`；设置后只含被设置的家族）。
- [x] 1.2 `Bot.Normalized()` 修剪两组文本；`validateBot` 对每个家族复用完整性规则，
      半引用 → `media.image`/`media.video` + `incomplete_model`。
      验证：`TestBotMediaModelsValidation`（合法、半引用、空白引用归一）。

## 2. 存储（PG + SQLite）

- [x] 2.1 `internal/store/schema.sql`：`ALTER TABLE bots ADD COLUMN IF NOT EXISTS
      media_models jsonb NOT NULL DEFAULT '{}'::jsonb`（幂等）。
- [x] 2.2 `internal/store/bots.go` + `bot_grants.go`：`BotRecord.MediaModels`；INSERT/RETURNING、
      SELECT/列表、UPDATE（含授权替换路径）全部带列；`validateBotRecord` 归一空值为 `{}`。
      验证：`TestBotMediaModelsRoundTrip`（真实 PG，`KEEL_TEST_DSN`）+ SQLite 版
      `TestBotMediaModelsRoundTripSQLite`（同断言）。
- [x] 2.3 SQLite 租户 schema v20（append-only `ALTER TABLE bots ADD COLUMN media_models TEXT NOT NULL DEFAULT '{}'`；
      `tenantSpec.version = 20`）；`sqlite_identity.go` 的 `botColumns`/scanner/6 条写语句与
      `sqlite_bot_grants.go` 同步。
      验证：`TestTenantSchemaUpgradesFromV19ToV20`（v19 文件升级、旧 Bot 行保留、新列 `{}`、
      外租户拒绝、ledger 记 v20）。

## 3. 目录校验（HTTP 边）

- [x] 3.1 `internal/harnessapi/bots.go`：`validateBotMediaModels`（存在、family、enabled、
      executable；`catalog == nil` 只做形状），POST 与 PATCH 都在写库前调用；
      错误为 `FieldError{media.image|media.video}`。
      验证：`TestBotMediaModelsCatalogValidation`（LLM 模型当 image、未知模型、disabled 模型
      各自 400 且 `fields` 点名；未接目录时形状合法即 201/200）。

## 4. HTTP 写/读/清除

- [x] 4.1 `botWriteRequest.Media`、`botRecordFrom` 合并（缺省/null 保持，对象整体替换）；
      `botView.Media` 与 `botViewOf` 解码；列表投影同形。
      验证：`TestBotMediaModelsHTTPWriteReadClear`（SQLite + 真实 HTTP：写 → GET 读回 →
      `""` 清除单家族 → 再清另一家族后响应不含 `media`；`media: null` 与缺省同为 no-op）。
- [x] 4.2 CLI `cmd/keel/bot.go`：视图字段与 `bot update` 的单家族合并。
      验证：`TestBotCLIMediaModels`（show 打印 + update 带过另一家族）、
      `TestBotCLIMediaModelHalfRepoint`（显式清空一半即清除该家族，绝不下发半引用）。

## 5. provider 删除保护

- [x] 5.1 `ProvidersReferencingProvider`（PG UNION + SQLite `json_extract`）扫描
      `defaultModel`/`media.image`/`media.video`，`Field` 分别为三者。
      验证：`TestProvidersReferencingMediaModels`（SQLite + PG 子测试：三字段各一条、
      同 Bot 多字段、跨租户不可见；既有 `TestProvidersReferencingProviderScansBots` 保持通过）。
- [x] 5.2 settings 写面回归：媒体引用使 provider 移除 409，`references[].field = media.image`。
      验证：`TestProviderRemovalRefusedByBotMediaReference`（harnessapi 层）。

## 6. 隔离与权限

- [x] 6.1 跨租户：外租户 Bot 的 GET/PATCH 均 404/403（`requireResource` 既有路径）。
      验证：`TestBotMediaModelsTenantBoundary`（SQLite：外租户 GET → 403；伪造 `X-Tenant-ID`
      的未知租户 → 404，无越权写入）。
- [x] 6.2 权限：未持有 `bot.manage` 的 PATCH 被拒且不写入；媒体引用不要求
      `media.invoke`（引用不是权限）。
      验证：`TestBotMediaModelsPermissionBoundary`（`fakeAccess` 决策注入）。

## 7. 真实链路（本地 SQLite + local-only）

- [x] 7.1 本地起 `keel serve`（临时 `KEEL_HOME`，`auth = "local-only"`，loopback 13758），
      `KEEL_MODELS_CONFIG` 提供 `textgw/text-1`、`imgprov/img-1`、`imgprov/img-off`(disabled)、
      `vidprov/vid-1`；curl 走 PATCH 写 → GET 读回 → 非法 family / 不存在 / disabled / 半引用 400 →
      引用内 `""` 清除家族；另验证 settings 移除被引用 provider → 409。
      验证：证据摘要写进 PR（脱敏，仅本地临时 id 与模型 id）。
- [x] 7.2 进程回收：serve 与任何辅助进程在验收后显式杀掉并核验端口释放。

## 8. 门禁

- [x] 8.1 `gofmt -l .` 空；`go vet ./...`；`go test ./...`；改动包 `-race`。
- [x] 8.2 `openspec validate keel-bot-media-models --strict`；`node site/scripts/check-citations.mjs`
      （站点未引用本 PR 新增行；若引用漂移则 `--update` 并逐条复核）。

## 验收记录（2026-12-11）

- 门禁（rebased 到 `origin/main` @ `c58832ec` 后重跑）：
  `gofmt -l .` 空；`go vet ./...` 空；`KEEL_TEST_DSN=<local PG>` `go test ./...` 109 包全绿
  （含 PG 套件；一次并发全量跑出现 40P01 死锁抖动，单测 `-count=3` 与随后两次全量均绿，非本改动引入）；
  改动包 `go test -race ./internal/botteam ./internal/store ./internal/store/sqliteadapter
  ./internal/harnessapi ./cmd/keel` 全绿；`openspec validate keel-bot-media-models --strict` 通过；
  `node site/scripts/check-citations.mjs` 1492 citations OK。
- Live HTTP（本地 SQLite + `auth=local-only`，loopback 13758，`KEEL_MODELS_CONFIG` 三个 provider）：
  建 Bot 201 且响应无 `media` → PATCH 写 image+video 200 → GET 读回同值、列表同形 →
  wrong family / 不存在 / disabled / 半引用 各 400 且字段路径正确、库内文档不变 →
  `""` 对清除单家族、再清另一家族后 GET 无 `media` → settings PUT 移除被引用的 `imgprov`
  409 `provider_in_use` + `references[0].field="media.image"`。进程已回收、端口已释放。
- 自审：PG/SQLite 列清单由 `botRowColumns`/`botColumns` 双常量维护并有往返测试；
  迁移为 append-only v20（v1–v19 未改，checksum 测试通过）；清除语义与既有 `defaultModel`
  契约一致（`null` 为 no-op，空引用才是清除）。

## Workflow follow-up

- PR2：`MediaSelection` context + `mediawiring` route map（Bot 引用优先于 family 默认）。
- PR3：`openai-videos` 异步 job provider + 引用解析（i2v）。
- PR4：session artifact 读回路由。
- 四 PR 全绿后归档本 change，并把 `identity-access` 的 delta 合入 `openspec/specs/`。
