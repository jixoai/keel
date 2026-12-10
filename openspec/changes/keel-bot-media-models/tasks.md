# Tasks: keel-bot-media-models（PR1）

> 基线：`origin/main` @ `2985f440`（任务起始于 `cd26376d`；第二轮复核后 merge 上游，未 rebase）。
> 本 PR 只做 PR1（写面 + 存储 + 迁移 + 校验 + provider 删除保护）。PR2–PR4 的任务在本 PR
> 合入后追加勾选，下面只列 PR1。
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

- [x] 3.1 `internal/harnessapi/bots.go`：`validateBotMediaModels`（provider 可见且
      executable、模型存在、family、enabled、executable；`nil` = 请求未触碰 media 不校验；
      `catalog == nil` 只做形状），POST 与 PATCH 都在写库前调用；
      错误为 `FieldError{media.image|media.video}`。
      验证：`TestBotMediaModelsCatalogValidation`（LLM 模型当 image、未知模型、disabled 模型、
      provider 不可执行各 400 且 `fields` 点名；未接目录时形状合法即 201/200）。
- [x] 3.2 校验范围只覆盖请求实际写入的家族：PATCH 缺省 media 时不重校验存量引用。
      验证：`TestBotMediaModelsStoredReferencesDoNotLockUnrelatedUpdates`（settings 禁用已存
      模型 → 改名/defaultModel/harness/archived 均 200、存量引用逐字节不变；触碰失效家族
      → 400；`{}` 清除后用原目录重写成功）。

## 4. HTTP 写/读/清除

- [x] 4.1 `botWriteRequest.Media`、`botRecordFrom` 合并（缺省/null 保持；对象 = 整体替换，
      未出现的家族被清除；`{}` = 清空整字段；显式空引用清家族；半引用 400）；
      `botView.Media` 与 `botViewOf` 解码；列表投影同形。
      验证：`TestBotMediaModelsHTTPWriteReadClear`（SQLite + 真实 HTTP：写 → GET 读回 →
      只带 image 的替换清除 video → 空 image + 完整 video 清除单家族 → `{}` 清空 →
      `media: null` 与缺省同为 no-op）。
- [x] 4.2 CLI `cmd/keel/bot.go`：视图 `media,omitzero`；`mergeMediaBody` 供 create/update
      共用（update 从当前文档携带未命名家族/缺失半；create 以零文档调用，无法补全的
      半引用本地 usage error，绝不下发）。
      验证：`TestBotCLIMediaModels`（show 打印 + update 带过另一家族 + `--json` 未设置时
      不出现 `media`）、`TestBotCLIMediaModelHalfRepoint`、`TestBotCLICreateRejectsHalfMediaReference`。

## 5. provider 删除保护

- [x] 5.1 `ProvidersReferencingProvider`（PG UNION + SQLite `json_extract`）扫描
      `defaultModel`/`media.image`/`media.video`，`Field` 分别为三者。
      验证：`TestProvidersReferencingMediaModels`（SQLite + PG 子测试：三字段各一条、
      同 Bot 多字段、跨租户不可见；既有 `TestProvidersReferencingProviderScansBots` 保持通过）。
- [x] 5.2 settings 写面回归：媒体引用使 provider 移除 409，`references[].field = media.image`。
      验证：`TestProviderRemovalRefusedByBotMediaReference`（harnessapi 层）。
- [x] 5.3 授权替换路径不丢媒体文档：PG `TestPGUpdateBotWithGrantReplacementRevokes` 与
      SQLite `TestSQLiteUpdateBotWithGrantReplacementIsAtomic` 的写入记录带 `MediaModels`，
      断言 RETURNING 与落库读回都保留。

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
      只带 image 的对象清除 video、空 image + 完整 video 清除单家族、`{}` 清空、
      settings 移除被引用 provider → 409。
      验证：脱敏证据落 `openspec/changes/keel-bot-media-models/evidence/live-http.json`
      （仅本地临时 id 与模型 id），PR 摘要引用该文件。
- [x] 7.2 进程回收：serve 与任何辅助进程在验收后显式杀掉并核验端口释放。

## 8. 门禁

- [x] 8.1 `gofmt -l .` 空；`go vet ./...`；`go test ./...`；改动包 `-race`。
- [x] 8.2 `openspec validate keel-bot-media-models --strict`；`node site/scripts/check-citations.mjs`
      （站点未引用本 PR 新增行；若引用漂移则 `--update` 并逐条复核）。

## 验收记录（2026-12-11）

- 门禁（本轮修复后、merge 上游 `2985f440` 后重跑、PG 18）：`gofmt -l .` 空；`go vet ./...` 空；
  改动包 `go test -race -p 1 ./internal/botteam ./internal/store ./internal/store/sqliteadapter
  ./internal/harnessapi ./cmd/keel` 全绿（botteam 1.8s / store 318.3s / sqliteadapter 92.1s /
  harnessapi 88.7s / cmd-keel 188.9s）；全量串行 `go test -p 1 ./...` 109 包全绿（含 PG 套件）；
  `openspec validate keel-bot-media-models --strict` valid；
  `node site/scripts/check-citations.mjs` 1492 citations OK（merge 后未漂移，lock 未手工改动）。
- Live HTTP（本地 SQLite + `auth=local-only`，loopback 13758，`KEEL_MODELS_CONFIG` 三个 provider）：
  建 Bot 201 且响应无 `media` → PATCH 写 image+video 200 → GET/列表读回同形 →
  只带 image 的替换清除 video → 空 image + 完整 video 清除单家族 → `{}` 清空 → `null` no-op →
  wrong family / 不存在 / disabled / 半引用 各 400 且字段路径正确、库内文档不变 →
  settings PUT 移除被引用的 `imgprov` 409 `provider_in_use` +
  `references[0].field="media.image"`。完整脱敏 transcript：
  `openspec/changes/keel-bot-media-models/evidence/live-http.json`。进程已回收、端口已释放。
- 自审：写面语义在 spec/design/实现/CLI/证据五处一致（对象整体替换、缺省/null no-op、
  `{}` 清空、半引用 400）；PG/SQLite 列清单由 `botRowColumns`/`botColumns` 双常量维护并有
  往返测试；迁移为 append-only v20（v1–v19 未改，checksum 测试通过）；`validateBotRecord`
  拒绝 JSON `null`/非对象媒体文档。

## 评审修复（2026-12-11，第二轮）

- P1-1 写面语义统一为「对象整体替换」：spec/design 与实现同文；新增只带一个家族、
  `{}`、显式空家族、`null` no-op 四种 HTTP 用例。
- P1-2 目录校验只覆盖请求实际写入的家族；settings 变更后改名/harness/defaultModel/
  归档不再被存量引用锁死，触碰失效家族仍 400，`{}` 为修复路径。
- P1-3 与 #136 的 v20 冲突：#136 先合；本 PR 的 schema 测试已改为 media 专属文件名与
  函数名（避免同包 duplicate declaration）。#136 合并后的顺延步骤（当前 #136 仍 OPEN，
  本 head 保持 v20）：
  1. `git merge origin/main`（拿到 #136 的 v20：`bots.default_reasoning`/`bots.avatar`）；
  2. `internal/store/sqliteadapter/schema.go`：`tenantSpec.version` 改 21，追加
     `{version: 21, statements: tenantSchemaV21}`，把原 `tenantSchemaV20` 的
     `ALTER TABLE bots ADD COLUMN media_models ...` 原样改名为 `tenantSchemaV21`
     （DDL 文本一字不改；#136 的 v20 文本也不动，checksum 才不冲突）；
  3. `schema_bot_media_models_test.go`：文件名与函数改成
     `schema_v21_test.go` / `TestTenantSchemaAddsBotMediaModelsV21`，种子改为
     `tenantSpec.migrations[:20]`、`PRAGMA user_version = 20`、checksum 取
     `migrations[20]`；旧行断言改为「v20 文件（含 #136 两列）升级到 v21 后保留」；
  4. `docs/SQLITE.md` 版本表加 v21；`node site/scripts/check-citations.mjs --update`
     重算（#136 与本 PR 都重指过 `schema.sql`，合并后行号会再变，禁止手改 lock）；
  5. 重跑全部门禁与 live HTTP，更新 PR body。
- P2-1 provider `executable` 门槛与注释修正；P2-2 CLI create 半引用本地拒绝；
  P2-3 CLI `--json` 使用 `omitzero`；P2-4 证据 JSON 落盘；P2-5 授权替换断言媒体不丢；
  P2-6 `DELETE /v1/settings/models` 不跑保护写进 design；P2-7 `validateBotRecord`
  拒绝 JSON `null`/非对象文档。

## 残余风险

- `DELETE /v1/settings/models`（重置为部署文档）不跑引用保护，见 design §4；运行期
  由 PR2 的引用解析 fail-closed。
- 本 PR 的 `media` 引用尚不参与运行时选择（PR2）。
- SQLite v20/v21 顺序依赖 #136 先合；后合者必须 merge 上游并按约定顺延（见上条清单）。
- 本地并发全量 PG 套件偶发 40P01（clean origin/main 对照同样复现）；CI 以
  `go test -race -p 1` 串行运行，不受影响。

## Workflow follow-up

- PR2：`MediaSelection` context + `mediawiring` route map（Bot 引用优先于 family 默认）。
- PR3：`openai-videos` 异步 job provider + 引用解析（i2v）。
- PR4：session artifact 读回路由。
- 四 PR 全绿后归档本 change，并把 `identity-access` 的 delta 合入 `openspec/specs/`。
