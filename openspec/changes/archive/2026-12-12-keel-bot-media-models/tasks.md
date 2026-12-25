# Tasks: keel-bot-media-models（PR1）

> **归档残余（2026-12-12）**：PR1–4 已全部合入 `main`：PR1 #155（`10e1f692`）、
> PR2 #211（`b571ea66`）、PR3 #225（`1604e4e3`）、PR4 #226（squash `f7d69ef3`，
> 即本归档基线）。真实 provider 图片/视频 E2E 仍 **BLOCKED**，继续由
> [jixoai/keel#133](https://github.com/jixoai/keel/issues/133) 跟踪（Magpie 无 video
> 模型、A6API 反爬/TLS、S2API `/v1/videos` 404）。本归档只证明代码与本地/fixture
> 证据已交付，**不得**据此声称真实生成已通过。
>
> 基线：`origin/main` @ `5fb3991a`（#136 v20 已合入；任务起始于 `cd26376d`；同步上游一律用 merge，不 rebase、不 force）。
> PR #155 已于 2026-12-10T23:49:52Z 以 head `380b9ff9` squash 合入（`10e1f692`）；
> 本文件所在的 follow-up PR 基于 `origin/main` @ `06a07486`，只承接第三轮补丁
> （PATCH 形状豁免 + 回归测试 + spec `selectable` 措辞），不重复 PR1 主体。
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
- [x] 2.3 SQLite 租户 schema v21（append-only `ALTER TABLE bots ADD COLUMN media_models TEXT NOT NULL DEFAULT '{}'`；
      `tenantSpec.version = 21`；v20 为 #136 的 `default_reasoning`/`avatar`，DDL 与 checksum
      不改）；`sqlite_identity.go` 的 `botColumns`/scanner/6 条写语句与
      `sqlite_bot_grants.go` 同步。
      验证：`TestTenantSchemaUpgradesFromV20ToV21`（v20 文件升级、v20 Bot 行的
      reasoning/avatar 保留、新列 `{}`、外租户拒绝、ledger 记 v21/checksum `migrations[20]`）。

## 3. 目录校验（HTTP 边）

- [x] 3.1 `internal/harnessapi/bots.go`：`validateBotMediaModels`（provider 可见、
      executable 且 selectable、模型存在、family、enabled、executable；`nil` = 请求未触碰
      media 不校验；`catalog == nil` 只做形状），POST 与 PATCH 都在写库前调用；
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
      半引用本地 `incomplete_model` usage error（点名两个 flag、exit 2），绝不下发或静默清除）。
      验证：`TestBotCLIMediaModels`（show 打印 + update 带过另一家族 + `show/list --json`
      未设置时不出现 `media`）、`TestBotCLIMediaModelHalfRepoint`、
      `TestBotCLICreateRejectsHalfMediaReference`、
      `TestBotCLIUpdateHalfMediaOnEmptyFamilyFails`。

## 5. provider 删除保护

- [x] 5.1 `ProvidersReferencingProvider`（PG UNION + SQLite `json_extract`）扫描
      `defaultModel`/`media.image`/`media.video`，`Field` 分别为三者。
      验证：`TestProvidersReferencingMediaModels`（SQLite + PG 子测试：三字段各一条、
      同 Bot 多字段、跨租户不可见；既有 `TestProvidersReferencingProviderScansBots` 保持通过）。
- [x] 5.2 settings 写面回归：媒体引用使 provider 移除 409，`references[].field = media.image`。
      验证：`TestProviderRemovalRefusedByBotMediaReference`（harnessapi 层）。
- [x] 5.3 授权替换与 reconcile 不丢媒体文档：PG `TestPGUpdateBotWithGrantReplacementRevokes` 与
      SQLite `TestSQLiteUpdateBotWithGrantReplacementIsAtomic` 的写入记录带 `MediaModels`，
      断言 RETURNING 与落库读回都保留；`TestEnsureOwnerBotReconcilesSeededHarness`（PG）与
      `TestEnsureOwnerBotReconcilePreservesMediaSQLite` 断言 owner-bot reconcile 保留媒体；
      `TestOwnerToolUpdateBotRepairsPermissions` 断言 update_bot 修复权限时保留媒体。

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

## 验收记录（2026-12-11，merge `origin/main` @ `5fb3991a` 后重跑）

- 门禁（PG 18；`KEEL_TEST_DSN` 指向本地空库）：`gofmt -l .` 空；`go vet ./...` 空；
  `go test -race -p 1 ./internal/botteam ./internal/harnessapi ./internal/store ./cmd/keel`
  全绿（botteam 1.5s cached / harnessapi 66.1s cached / store 200.2s / cmd-keel 219.6s）；
  `go test -race -p 1 ./internal/store/sqliteadapter` 全绿（79.0s）；
  `openspec validate keel-bot-media-models --strict` valid；
  `node site/scripts/check-citations.mjs` 1492 citations OK（#136 + 本 PR 追加使
  `schema.sql` 行号漂移，lock 用 `--update` 重建，未手改）。
- Live HTTP（本地 SQLite + `auth=local-only`，loopback 13758，`KEEL_MODELS_CONFIG` 三个 provider）：
  建 Bot 201 且响应无 `media` → PATCH 写 image+video 200 → GET/列表读回同形 →
  只带 image 的替换清除 video → 空 image + 完整 video 清除单家族 → `{}` 清空 → `null` no-op →
  wrong family / 不存在 / disabled / 半引用 各 400 且字段路径正确、库内文档不变 →
  settings PUT 移除被引用的 `imgprov` 409 `provider_in_use` +
  `references[0].field="media.image"`。完整脱敏 transcript：
  `openspec/changes/keel-bot-media-models/evidence/live-http.json`。进程已回收、端口已释放。
- 自审：写面语义在 spec/design/实现/CLI/证据五处一致（对象整体替换、缺省/null no-op、
  `{}` 清空、半引用 400）；PG/SQLite 列清单由 `botRowColumns`/`botColumns` 双常量维护并有
  往返测试；迁移为 append-only v21（v20 为 #136 身份列，v1–v20 未改，checksum 测试通过）；
  `validateBotRecord` 拒绝 JSON `null`/非对象媒体文档。

## 评审修复（2026-12-11，第二轮）

- P1-1 写面语义统一为「对象整体替换」：spec/design 与实现同文；新增只带一个家族、
  `{}`、显式空家族、`null` no-op 四种 HTTP 用例。
- P1-2 目录校验只覆盖请求实际写入的家族；settings 变更后改名/harness/defaultModel/
  归档不再被存量引用锁死，触碰失效家族仍 400，`{}` 为修复路径。
- P1-3 与 #136 的 v20 冲突（已落地）：#136 已合入 main（main `5fb3991a`），本 PR merge
  该 main 并把媒体列顺延为 v21：
  1. `tenantSchemaV20` 保持 #136 的 `default_reasoning`/`avatar` 原样不动；
  2. 追加 `tenantSchemaV21`（`ALTER TABLE bots ADD COLUMN media_models ...`）与
     `{version: 21, statements: tenantSchemaV21}`，`tenantSpec.version = 21`；
  3. `schema_v21_test.go` / `TestTenantSchemaUpgradesFromV20ToV21`：种子
     `tenantSpec.migrations[:20]`、`PRAGMA user_version = 20`、checksum 取
     `migrations[20]`；断言 v20 行的 reasoning/avatar 保留、`media_models` 读 `{}`；
  4. `schema_v20_test.go` 保持 #136 的 v19→v20 测试不变；`docs/SQLITE.md` 记录 v21；
     citations lock 用 `--update` 重算。
- P2-1 provider `executable` 门槛与注释修正；P2-2 CLI create 半引用本地拒绝；
  P2-3 CLI `--json` 使用 `omitzero`；P2-4 证据 JSON 落盘；P2-5 授权替换断言媒体不丢；
  P2-6 `DELETE /v1/settings/models` 不跑保护写进 design；P2-7 `validateBotRecord`
  拒绝 JSON `null`/非对象文档。

## 评审修复（2026-12-11，第三轮）

- P2 CLI 半家族：update 在存量家族为空时不再静默清除；`incomplete_model` usage error
  点名两个 flag 并 exit 2。测试 `TestBotCLIUpdateHalfMediaOnEmptyFamilyFails`；
  `show/list --json` 的 `media` 均为 `omitzero`。
- P2 存量媒体不锁无关写：PATCH 只校验请求写入的家族（`validateBotMediaModels(body.Media)`），
  改名-only 在引用模型被禁用后仍 200。测试
  `TestBotMediaModelsRenameSucceedsAfterModelDisabled`（另有
  `TestBotMediaModelsStoredReferencesDoNotLockUnrelatedUpdates` 覆盖 harness/defaultModel/
  archive）。运行期 fail-closed 归 PR2。
- P2 provider 可执行性：目录校验要求 provider `Executable && Selectable`，
  `deadprov`（缺 baseUrl/credential）→ 400 `model_not_executable`。
- 测试补齐：`TestBotMediaModelsCreateWithMedia`（create 带 media 201 且读回）、
  archived Bot 仍计入 `ProvidersReferencingProvider`（store 双后端子测试）、
  grant replacement PG/SQLite 与 owner-bot/owner-tool reconcile 的媒体保留断言。

## 评审修复（2026-12-11，第三轮补丁）

- 形状校验与目录校验同范围：`updateBot` 在 `body.Media == nil` 时把合并值的媒体文档
  掩成零值再跑 `validateBot`，所以存量半引用（历史行/非 HTTP 写入）不会让每次改名都
  400；请求点名该家族时仍按 `incomplete_model` 拒绝。新增回归
  `TestBotMediaModelsStoredHalfReferenceDoesNotLockUnrelatedUpdates`。
- spec 的目录门槛补上 provider `selectable`，与实现和 scenario 一致（此前 requirement
  正文只写 `executable`，第三轮实现已要求 `Executable && Selectable`）。
- 上游同步措辞统一为 merge（不 rebase、不 force）。

## CI 记录（2026-12-11，push run 48671685396）

- pull_request run `48671695602`：test / test-windows / citations / image 全绿。
- push run `48671685396` 的 `binary-size gate` 失败：`base revision 'ff841921...' is not
  in this clone`。原因不是尺寸超标，而是该分支历史被上游重写后旧 head 不可达，而 gate
  以 push event 的 `before`（`ff841921`）为 base；re-run 无法修复（对象不存在）。补一个
  轻量提交使新的 push event `before` 变成可达的 `380b9ff9` 即可恢复比较。
- 脚本加固建议已单独起 issue jixoai/keel#175（不在本 PR 扩散）：`scripts/binary-size.sh`
  在 `before` 不可达时回退 `git merge-base origin/main HEAD`，并把差异原因写进错误信息，
  而不是硬失败。
- PR #155 于 2026-12-10T23:49:52Z 以 head `380b9ff9` squash 合入（`10e1f692`）；第三轮补丁
  `1bf3c15d` / `9f638c5f` 在合并后推送，push run `48677227192`（`1bf3c15d`）与 `48678608104`
  （`9f638c5f`）的 test / test-windows / citations / image 全绿，`test` 内的
  `binary size gate` 在 before 变为可达的 `380b9ff9` / `1bf3c15d` 后通过。
- 因 #155 已合并，两个补丁改由 follow-up PR 承接（基线 `origin/main` @ `06a07486`）：
  只含 PATCH 形状豁免、回归测试与 spec `selectable` 措辞，不重复 PR1 主体。
- 上游同步规则：本 change 之后一律 `git merge origin/main`，不 rebase、不 force push。

## 残余风险

- `DELETE /v1/settings/models`（重置为部署文档）不跑引用保护，见 design §4；运行期
  由 PR2 的引用解析 fail-closed。
- 本 PR 的 `media` 引用尚不参与运行时选择（PR2）；存量引用在模型被禁用后于运行期
  fail-closed（PR2），本 PR 只保证写面不因存量引用锁死无关编辑。
- 本地并发全量 PG 套件偶发 40P01（clean origin/main 对照同样复现）；CI 以
  `go test -race -p 1` 串行运行，不受影响。

## Workflow follow-up

- PR2：`MediaSelection` context + `mediawiring` route map（Bot 引用优先于 family 默认）。
- PR3：`openai-videos` 异步 job provider + 引用解析（i2v）。
- PR4：session artifact 读回路由（已交付，见下方 PR4 小节）。
- 四 PR 全绿后归档本 change，并把 `identity-access` 的 delta 合入 `openspec/specs/`。

## PR2：运行时 MediaSelection + route map（2026-12-11）

> 范围：Bot 的 `media` 字段进入运行时选择；`mediawiring` 从「tenant family 默认」扩展为
> route map（Bot 默认 > tenant family 默认）；运行期不可执行的 Bot 引用 fail-closed。
> 不在本 PR：per-input override、视频异步 wire（PR3）、artifact 读回（PR4）。

- [x] 2.1 `internal/agentcore`：`MediaSelection{Image, Video MediaModelRef}`（plain
      `providerId + modelId`，由 servicehost 从 `botteam.ModelRef` 投影；kernel 不可依赖
      `botteam`）+ `WithMediaSelection`/`MediaSelectionFromContext`；每次 attempt 都写入
      （含零值），零值 = family 默认并清除父 context 继承。
- [x] 2.2 运行时注入链：`servicehost.loadBot` 解码 `BotRecord.MediaModels`（半引用/失效引用
      原样携带，不重新校验）；`bindingResolver.ResolveBinding` 投影到
      `agent.RunSurface.Media`；runner 把 selection 写到 attempt 的 tool context。
      验证：`TestBindingCarriesBotMediaSelection`、`TestBindingCarriesStoredHalfMediaReference`、
      `TestRunnerStampsMediaSelection`。
- [x] 2.3 `mediawiring` route map：每个 image/video 模型一个 target（含 disabled /
      provider 不可执行 / demo 的静态原因）；target 只存元信息，凭据与 wire 在命中时
      解析/构造；Bot 引用命中精确 target；family 默认路径保持既有 `chooseModel` 行为。
      **host Build 保持 pre-PR2 存在性**：没有可执行默认模型时不接线；Bot selection
      非零但 host 未接线时，runner 通过 `mediawiring.FailClosedMediaTools` 追加
      fail-closed 工具（Harness 授予时）。
      验证：`TestMediaSelectionFallsBackToTenantFamilyDefault`、
      `TestMediaSelectionOverridesTheFamilyDefault`、`TestMediaSelectionIsPerFamily`、
      `TestBuildOmitsFamilyWithoutExecutableDefault`、
      `TestToolsForRunAddsFailClosedMediaToolForUnwiredSelection`、
      `TestFailClosedMediaToolsCoverUnwiredFamilies`、
      `TestMediaCredentialsResolveOnlyWhenARouteIsUsed`。
- [x] 2.4 fail-closed：Bot 引用不存在/被禁用/wrong family/provider 不可执行/凭据缺失/
      半引用 → `mediaadapter.Error{Kind: config}`；不静默回退 family 默认，不发 provider
      请求。默认路径的凭据缺失保持既有 `missing_credentials`。工具存在性由 host 默认
      或 attempt selection 决定（见 2.3）。
      验证：`TestMediaSelectionFailsClosedWithoutFallback`（表驱动 8 例，wire 计数器断言 0 请求）；
      `TestFailClosedMediaToolsShapes`；`TestToolsForRunKeepsPrePR2AbsentFamilyWithoutSelection`。
- [x] 2.5 文档：design 追加 PR2 小节；新增 `specs/media-runtime-selection/spec.md`；
      proposal 补充 PR2 范围与能力清单。spec/design 统一工具存在性规则，明确运行期
      不重复写面 `selectable`/模型 `executable`，以及坏媒体文档的 attempt/team 边界。
- [x] 2.6 门禁：`gofmt -l .` 空；`go vet ./...`；`go test ./...`；改动包 `-race`；
      `openspec validate keel-bot-media-models --strict`；`node site/scripts/check-citations.mjs`。

### PR2 验收记录（2026-12-11）

- 门禁：`gofmt -l .` 空；`go vet ./...` 空；`go test ./...` 全绿（含
  `internal/architecture` 的 kernel purity）；改动包
  `go test -race -p 1 ./internal/agent ./internal/agentcore ./internal/mediawiring ./internal/servicehost`
  全绿；`openspec validate keel-bot-media-models --strict` valid；
  `node site/scripts/check-citations.mjs` 1500 citations OK（未改 lock）。
- 负向测试：`TestMediaSelectionFailsClosedWithoutFallback` 覆盖 disabled / deleted
  provider / wrong family / non-executable provider / credential missing / 半引用
  （provider-only、model-only）/ video deleted provider；每个子测试断言
  `error_type=config` 且 fake server 请求数为 0（无 family-default fallback）。
- 运行时注入：`TestBindingCarriesBotMediaSelection`、
  `TestBindingCarriesStoredHalfMediaReference`、
  `TestBindingRefusesStoredNonObjectMediaDocument`、`TestRunnerStampsMediaSelection`
  证明 Bot 记录 → `RunSurface.Media` → tool context 的链路；半引用不被坏行拦截，
  非对象媒体文档不被静默当作未设置。
- 默认路径：`TestMediaSelectionFallsBackToTenantFamilyDefault` 断言无选择时
  image/video 仍解析到既有 family 默认；`TestMediaSelectionIsPerFamily` 断言只覆盖
  image 时 video 仍走默认。
- 设计注记：`internal/architecture` 禁止 kernel（含 `internal/agent`）依赖
  `internal/botteam`，所以运行时承载类型是 `agentcore.MediaSelection` 的 plain
  `MediaModelRef`；`botteam.ModelRef` 在 servicehost 边界投影。领域事实的语义不变。
- repo 未引入新常驻进程；本地测试使用 `httptest.Server`，由 `t.Cleanup` 关闭。

### PR2 复核修复（2026-12-12）

- P1：统一工具存在性规则。host Build 回到 pre-PR2（只有可执行默认模型才接线）；
  attempt 的 Bot media selection 非零但 host 未接线时，runner 从
  `mediawiring.FailClosedMediaTools` 追加同名 fail-closed 工具（Harness 授予时），
  唯一模型被删、整 family absent、disabled-only、demo-only、半引用都得到
  `error_type=config`、0 请求。无 selection + disabled-only 回到工具不存在。
  验证：`TestBuildOmitsFamilyWithoutExecutableDefault`、
  `TestFailClosedMediaToolsCoverUnwiredFamilies`、
  `TestFailClosedMediaToolsShapes`、
  `TestToolsForRunAddsFailClosedMediaToolForUnwiredSelection`、
  `TestToolsForRunKeepsPrePR2AbsentFamilyWithoutSelection`。
- P2-1：route target 只存 provider/model 元信息；凭据与 wire 在命中时解析/构造。
  `TestMediaCredentialsResolveOnlyWhenARouteIsUsed` 断言 Build 0 次、一次调用 1 次。
- P2-2：无 selection + 只有 disabled 模型时工具不存在（host 保持 pre-PR2 存在性）。
- P2-3：effective Bot 的非对象/`null` 媒体文档是 attempt 级 binding 错误；roster
  member 用 `loadBotIgnoringMedia`，坏行不拖垮 team。
  验证：`TestResolveBindingFailsOnEffectiveBotMediaDocument`、
  `TestTeamBindingIgnoresMemberMediaDocument`。
- P2-4：spec/design 明确运行期不重复写面 `selectable`/模型 `executable`；
  `TestMediaSelectionExecutesStoredModelOutsideWriteSurfaceFlags` 锁定存量引用可执行。
- P2-5：`WithMediaSelection` 每次 attempt 都写（含零值），清除父 context 继承；
  验证：`TestWithMediaSelectionClearsInheritedSelection`、
  `TestSurfaceMediaSelectionClearsParentContext`。
- P3：`tool.result.model` 断言加入默认/override 路由测试；provider 存活但模型被删、
  absent-family、no-selection 均有测试。

### PR2 delta 复核（2026-12-12）

- P2-1：生产接缝有测试。新增 servicehost 集成测试
  `TestRuntimeWiresMediaFallbacksForABoundBotSelection`：带 Bindings reader 启动
  runtime，取 pi-loop 的 runner，断言 `MediaFallbacks != nil`，并调用 fallback
  得到 typed config、provider 请求 0。已做 mutation（把
  `runner.MediaFallbacks = mediawiring.FailClosedMediaTools` 替换为
  `_ = mediawiring.FailClosedMediaTools`）确认测试变红后恢复。
- P2-2：wrong-family 文案/spec 对齐。spec 的 wrong-family 场景限定为「host 已接线
  该 family」；host 完全未接线时 fallback 只承诺 not available + config + 0 请求，
  不承诺指出原 family。`fallback.go` 的 “a image route” 改为 “no image route”。
- P3：`internal/agent/binding.go` 的 zero-selection 注释、`tasks.md` 2.1 的
  “零值不写入 context”统一改为「每次 attempt 写入（含零值）」；`host.go` /
  `routes.go` 的 Build 不访问 secret store 限定为 image/video
  （TTS/STT/decision 保持既有 Build 期 preflight）。
- P3：disabled-only / demo-only 走 runner 的用例落库：
  `TestFailClosedMediaToolFillsAHostBuildWithoutExecutableFamily`；
  可选 invariant `TestToolsForRunWithoutBindingKeepsTheHostRegistry` 一并加入。

## PR3：openai-videos 异步 job + 引用解析（2026-12-12）

> 范围：视频 wire 改为 OpenAI videos job（create → poll → content）；创建/超时/重试
> 策略；媒体输入引用 `sha256:` → BlobReference + 流式 data URL（i2i/i2v）、`https:`/`data:` 透传、本地路径
> 与 `http:` 拒绝、32 MiB 与图片类型校验。不在本 PR：artifact HTTP 读回（PR4）、
> per-input 模型覆盖、TTS/STT/decision、UI/BFF。

- [x] 3.1 `internal/mediaadapter/video_job.go`：`OpenAIVideoProvider`
      （`VideoProvider`）。创建 JSON `POST {base}/videos`：`model`、`prompt`、
      `seconds`（字符串）、`resolution`，**不发送 `size`**；i2v 用
      `input_reference.image_url`，最多一个输入引用（更多 → `invalid_request`）。
      轮询 `GET /videos/{id}`；下载 `GET /videos/{id}/content`（二进制 / JSON
      `url`|`b64_json`|`data`；3xx 走无凭据 `AssetFetcher`）。job 的
      `seconds`/`size`/duration/dimension 回填 artifact 元数据。
      验证：`TestOpenAIVideoJobCreatesPollsAndDownloadsContent`、
      `TestOpenAIVideoJobContentRedirectUsesUncredentialedFetch`、
      `TestOpenAIVideoJobContentJSONURL`、`TestOpenAIVideoJobRejectsMultipleInputReferences`。
- [x] 3.2 超时/重试/错误分类：总超时 10m（可配）、轮询 2s（可配）；创建恰好一次，
      超时/网络/5xx 不重试、不回退，`retryable:false`；轮询与内容下载为幂等 GET，
      瞬时失败在总超时内重试（内容最多 3 次）；终态 failed 为 `upstream_error`、cancelled 为 `cancelled`；
      总超时 `KindTimeout`、调用方取消新增 `KindCancelled`，都不可重试。
      验证：`TestOpenAIVideoJobTimeoutDoesNotRetry`、
      `TestOpenAIVideoJobCreateFailureIsNotRetriedOrFellBack`、
      `TestOpenAIVideoJobFailedStatusIsStableAndNotRetried`、
      `TestOpenAIVideoJobCancelledStatusIsStable`。
- [x] 3.3 同步回退：仅当 `POST /videos` 返回 404/405（job 端点不存在）且在创建前，
      回退 `POST /videos/generations`；400/429/5xx/超时都不回退。
      验证：`TestOpenAIVideoJobCreateNotFoundFallsBackToSyncWire`。
      既有 mediawiring/servicehost fixture（没有 `/videos`）因此继续通过。
- [x] 3.4 引用解析：`internal/mediaadapter/references.go` 的
      `ReferenceResolver`/`ResolveImageInputs`。`sha256:` → layerfs 读取（≤
      `DefaultAssetBytes`/部署上限）→ 内容嗅探 png/jpeg/gif/webp → data URL；
      `https:` 校验绝对 URL/host/无内嵌凭据后透传；`data:` 校验图片 MIME 与解码后
      大小后透传；本地路径/`http:`/`file:`/`ftp:` 等 → `invalid_request`，字段路径
      精确到 `image_url` 或 `reference_image_urls[i]`。image（i2i）与 video（i2v）
      adapter 在 provider 调用前统一解析；失败不调用 provider。
      验证：`TestReferenceResolverSha256BecomesImageDataURL`、
      `TestReferenceResolverPassesHTTPSAndDataThrough`、
      `TestReferenceResolverRejectsLocalPathsAndUnsupportedSchemes`、
      `TestReferenceResolverRejectsMissingNonImageAndOversizedObjects`、
      `TestReferenceResolverRejectsOversizedDataURL`、
      `TestReferenceResolverSha256WithoutStoreFailsClosed`、
      `TestResolveImageInputsReportsTheIndexedField`、
      `TestImageAdapterResolvesLayerFSReferencesBeforeProvider`、
      `TestAdaptersRejectBadReferencesWithoutCallingTheProvider`、
      `TestImageAndVideoAdaptersPassHTTPSReferencesThrough`。
- [x] 3.5 生产接线：`internal/mediawiring` 的 video route 由 `NewHTTPVideoProvider`
      改为 `NewOpenAIVideoProvider`（带 `Fetcher`/`MaxAssetBytes`）；image/video
      adapter 注入 `ReferenceResolver`（同一个 layerfs store）。工具 schema 的
      `image_url`/`reference_image_urls` 描述允许 `sha256:` 引用。
      验证：`TestBuildWiresOpenAIVideoJobsAndResolvesLayerFSInputs`（真实 Build +
      job fake provider + layerfs sha256 i2v + 产物落库）。
- [x] 3.6 真实 provider 调查（不打印密钥；凭据来源为仓库既有 `.env`/`.env.personal`
      的 `A6API_*`/`S2API_*`/`MAGPIE_*` 变量，只在 shell 内引用）：
      - Magpie `GET https://magpie.aiweb.xin/v1/models` → 200，仅
        `group/free`（input text/image，output text），**无 video 模型**。
      - A6API `GET https://api.a6api.com/v1/models` → 本机 TLS 被重置；放宽验证后
        返回反爬 HTML（非 JSON），无法确认 video 模型。
      - S2API `GET https://s2api.top/v1/models` → 200，目录含 kling/veo/seedance/
        wan 等 video 模型，但 `POST /v1/videos` → 404
        `Videos API is not supported for this platform`。
      结论：当前凭据/部署没有可用的 OpenAI videos 通道，**不伪造真实生成证据**；
      真实视频 E2E（含真实计费一次与下载哈希）列为 PR4/部署配置前置。脱敏探测记录：
      `openspec/changes/keel-bot-media-models/evidence/provider-video-probe.json`。
- [x] 3.7 `openspec/changes/keel-bot-media-models/specs/media-video-jobs/spec.md`
      新增能力规格；design §8 记录 PR3 取舍；本小节勾选。
- [x] 3.8 门禁：`gofmt -l .` 空；`go vet ./...`；`go build ./...`；
      `go test ./...`；改动包 `-race`；
      `openspec validate keel-bot-media-models --strict`；
      `node site/scripts/check-citations.mjs`。
- [x] 3.9 常驻进程：测试只用 `httptest.Server`（`t.Cleanup` 关闭），无 daemon/serve
      进程；真实 provider 探测只发只读 GET/零成本 4xx，无后台进程需要回收。

### PR3 验收记录（2026-12-12）

- 门禁（2026-12-12）：`gofmt -l .` 空；`go vet ./...` 0；`go build ./...` 0；
  `go test ./...` 111 个包全绿（exit 0）；改动包
  `go test -race -p 1 ./internal/mediaadapter ./internal/mediawiring ./internal/servicehost`
  全绿；`openspec validate keel-bot-media-models --strict` valid；
  `node site/scripts/check-citations.mjs` 1500 citations OK（未改 lock）。
- 工作树：`/Users/kzf/Development/GitHub/jixoai/fde2e/.worktrees/keel-media-video-jobs`，
  分支 `task/keel-media-video-jobs`，基线 `origin/main` @ `7715c72c`。
- fake provider：`TestOpenAIVideoJobCreatesPollsAndDownloadsContent` 锁定
  create 1 次、poll queued→in_progress→completed 2 次、content 1 次；body 含
  `"seconds":"5"`、`"resolution":"768p"`、无 `size`、`input_reference.image_url` 为
  data URL；artifact 元数据 1280x720/5000ms。
- 超时/重试：`TestOpenAIVideoJobTimeoutDoesNotRetry`（1s 总超时、创建 1 次、poll>1、
  content 0、`timeout` + `retryable:false`）；
  `TestOpenAIVideoJobCreateFailureIsNotRetriedOrFellBack`（500 → 0 次同步回退）。
- 终态：failed（`content_policy` + message）为 `upstream_error`、cancelled 为
  `cancelled`，两者都 `retryable:false`，只创建 1 次、不下载。
- 引用：sha256 i2v 在 adapter 层与 `mediawiring.Build` 层都转成
  `data:image/png;base64,...`；本地路径/`http:`/`file:`/非图片/超限/缺失对象均
  `invalid_request` 且 provider 0 请求。
- 真实 provider：Magpie 无 video 模型；A6API 被反爬/TLS 阻断；S2API 明确 404
  “Videos API is not supported”。本 PR 无真实视频生成证据，已记录为 PR4/配置前置。

### PR3 复核修复（2026-12-12，0 P0 / 3 P1 / 2 P2 全修）

- [x] P1-1 崩溃重放不重复创建计费 job：
      `VideoTool.Execute` 把 durable callID 写进 context；job provider 以
      `session + "\x00" + callID` 为 key 查/写 `LayerFSVideoJobJournal`
      （`<layerfs root>/video-jobs/<sha256(key)>.json`）。create 前查、create 后先写
      jobId 再轮询；命中 journal 只恢复 poll。记录带 provider/model fingerprint；
      journal/callID/session 缺失、journal 读坏/写失败都 fail closed；create 额外带
      `Idempotency-Key: keel-video-<sha256(key)>` 作第二道防线。
      验证：`TestOpenAIVideoJobReplayResumesJournaledJobWithoutCreatingAgain`
      （首次 create 后轮询超时 → 同 key 重放 → create 计数仍 1、继续 poll 到完成）、
      `TestOpenAIVideoJobMissingJournalOrToolCallIDFailsClosed`、
      `TestVideoToolPassesCallIDToProvider`。
- [x] P1-2 整图内存红线：
      `ReferenceResolver` 对 `sha256:` 只 open + stat + 512B 前缀嗅探，返回
      `BlobReference{Hash,Mime,Size}`；data URL 用 bounded `base64.NewDecoder` +
      `io.Copy(io.Discard)` 验大小。image/video/sync/job 四条 wire 改为手写流式 JSON
      （`io.Pipe` + `base64.NewEncoder`），不再 `json.Marshal` 整个 data URL，也不再
      `base64.EncodeToString`。`postJSON` 注释明确 media wire 必须用 `postStream`。
      验证：`TestOpenAIVideoJobStreamsLargeLayerFSInput`（8MiB layerfs PNG，服务端解码
      后逐字节一致）、`TestReferenceResolverSha256ReturnsBlobReference`、
      `TestImageAdapterResolvesLayerFSReferencesBeforeProvider`；`references.go` 顶部
      写明禁止 `io.ReadAll`/`EncodeToString` 的代码审查约束。
- [x] P1-3 job 错误 code 脱敏：`error.code` 与 `error.message` 都走
      `sanitize(..., apiKey)`（含 512 字节上限）。
      验证：`TestOpenAIVideoJobFailureCodeIsSanitized`（code=API key，结果只出现
      `[redacted]`）。
- [x] P2-1 create 失败测试补计数：`TestOpenAIVideoJobCreateFailureIsNotRetriedOrFellBack`
      断言 500 后 create 计数恰为 1。
- [x] P2-2 内容 JSON 下载补形状：`TestOpenAIVideoJobContentJSONBase64Forms` 覆盖
      `b64_json`、`data` 字符串、`data.b64_json`，断言字节与 `video/mp4`。
- [x] 门禁（复核轮）：`gofmt -l .` 空；`go vet ./...` 0；`go build ./...` 0；
      `go test ./...` 111 包全绿；受改动包 `-race` 全绿；
      `openspec validate keel-bot-media-models --strict` valid；
      `node site/scripts/check-citations.mjs` 1500 OK。
- [x] mutation 证据（本地，修复后还原）：
      - 把 journal 查询改成恒 miss → `TestOpenAIVideoJobReplay...` 变红（create 计数
        2），还原后绿。
      - 把 `writeMediaInputJSON` 的 blob 流改成写空 payload → 大图流式用例变红，
        还原后绿。
      - 把 `jobFailure` 的 code 脱敏去掉 → code 泄露用例变红，还原后绿。

- 残余风险：create 前原子 reserve 已消除并发/重放双 POST；create 成功后、jobId Put
  完成前的崩溃会留下 creating 记录，重放按“结果未知”fail closed（不重复 POST，需人工
  确认/清理）；reserve 的数据与目录已 fsync（best effort），`Idempotency-Key` 仅第二道
  防线。同步回退没有 job id 可恢复，reservation 保持 creating，重放 fail closed（不会
  重复同步生成）。journal 记录当前不清理（每次 tool call 一个小 JSON）。chunked/无
  Content-Length 尚未用真实网关验证；若被拒绝，后续退化为有界临时文件 + 已知
  `Content-Length`。

### PR3 delta 复核修复（2026-12-12，0 P0 / 2 P1 / 3 P2）

- [x] P1-1 流式 JSON 转义：`writeJSONString` 的 `"`/`\` 改为单反斜线 + 原字符；
      控制字符继续 `\u00xx`/`\n`/`\r`/`\t`。
      验证：`TestWriteJSONStringRoundTrip`（引号/反斜线/换行/控制字符/Unicode 的
      `json.Unmarshal` round-trip）、`TestImageWireJSONEscapingRoundTrip`（真实
      HTTPImageProvider → fake server，断言收到的 prompt 逐字节一致）。
- [x] P1-2 journal 原子 claim：`VideoJobJournal.Reserve` 用
      `O_CREATE|O_EXCL` 写 `creating` 记录，只有 winner 可 POST；loser 在
      `ReserveWait` 内等待 jobId 后 resume。只有 creating 无 jobId、journal 读坏、
      reserve 写失败、jobId Put 失败、fingerprint mismatch 都 fail closed；
      reserve 失败 create=0，jobId Put 失败 create=1/poll=0。
      验证：`TestOpenAIVideoJobConcurrentReplayClaimsOnce`（barrier 双并发 create=1）、
      `TestOpenAIVideoJobCreatingReservationFailsClosed`（create=0）、
      `TestOpenAIVideoJobCorruptJournalFailsClosed`（create/poll=0）、
      `TestOpenAIVideoJobReserveFailureDoesNotCreate`、
      `TestOpenAIVideoJobPostCreateJournalFailureDoesNotPoll`、
      `TestOpenAIVideoJobFingerprintMismatchDoesNotCreateOrPoll`。
- [x] P2-1 404/405 同步回退改用 `jobCtx`；回退超 job deadline 时
      `contextFailure` 返回 `timeout`/`retryable:false`。
      验证：`TestOpenAIVideoJobFallbackHonorsJobDeadline`（create=1、fallback=1、
      timeout）。
- [x] P2-2 journal 腐坏/reserve 失败/Put 失败/fingerprint mismatch 回归覆盖（同上）。
- [x] P2-3 chunked/无 Content-Length 未用真实网关验证；design 记录后续方案：若网关
      拒绝 chunked，退化为有界临时文件 + 已知 `Content-Length`，本轮不实现。
- [x] 门禁（delta 轮）：`gofmt -l .` 空；`go vet ./...` 0；`go build ./...` 0；
      `go test ./...` 0（135 个包，含无测试包）；受影响包
      `go test -race -p 1 ./internal/mediaadapter ./internal/mediawiring ./internal/servicehost`
      全绿（回退 deadline 用例的计数器已改 atomic，race 0）；
      `openspec validate keel-bot-media-models --strict` valid；
      `node site/scripts/check-citations.mjs` 1500 OK；
      `scripts/binary-size.sh --base origin/main --budget-kb 8192` OK
      （keel linux/amd64 +108 KiB、arm64 +128 KiB；runtime amd64 +48 KiB、arm64 +0）。
- [x] mutation 证据（本轮，修复后还原）：
      - 把转义符号改回 raw 双反斜线 → `TestWriteJSONStringRoundTrip` 变红（invalid JSON）。
      - 去掉 `O_EXCL`（改 `O_CREATE|O_WRONLY`）→ barrier 并发用例 create=2，变红。
      - 回退改回原始 `ctx` → 回退 deadline 用例不再 timeout，变红。

### PR3 最终复核修复（2026-12-12，0 P0 / 1 P1）

- [x] P1 引用 scheme 判定不再 `strings.ToLower(reference)`：只对固定前缀做
      `hasPrefixFold`（`strings.EqualFold` 有界切片）；`sha256:` 在 `ParseHash`
      前先按 `len("sha256:")+64` 拒绝超长引用，避免其内部 ToLower 复制整串。
      验证：`TestReferenceResolverSchemePrefixesAreCaseInsensitive`（`DATA:`/
      `HTTPS:`/`SHA256:` 前缀大小写无关、URL 原样透传、hash 解析到同一 blob）、
      `TestReferenceResolverRejectsHugeDataURLWithoutWholeStringCopy`（64MiB data URL
      快速 over-limit；`TotalAlloc` 增量 < 16MiB）。
- [x] mutation 证据：把 scheme 判定改回 `strings.ToLower(reference)` → 64MiB 用例
      变红（`resolve allocated 67135688 bytes ... want < 16MiB`）；还原后绿。
- [x] 门禁（最终轮）：`gofmt -l .` 空；`go vet ./...` 0；`go build ./...` 0；
      `go test ./...` 0；受影响包
      `go test -race -p 1 ./internal/mediaadapter ./internal/mediawiring ./internal/servicehost`
      全绿；`openspec validate keel-bot-media-models --strict` valid；
      `node site/scripts/check-citations.mjs` 1500 OK。

## PR4：session artifact 读回与 Range（2026-12-12）

> 范围：`GET/HEAD /v1/sessions/{id}/artifacts/{sha256:<64hex>}`、session-scoped
> `session.read` + Range + 元数据驱动 Content-Type + 流式读回；不做 UI/BFF、
> per-input override 与真实 provider 生成 E2E。
> 基线：`origin/main` @ `1604e4e3`（PR3 已合入）；工作树
> `/Users/kzf/Development/GitHub/jixoai/fde2e/.worktrees/keel-media-artifact-readback`，
> 分支 `task/keel-media-artifact-readback`。

- [x] 4.1 路由与访问：`internal/harnessapi/session_artifacts.go` 的 GET/HEAD handler；
      `internal/accessgate/matrix.go` 声明 session 资源的 `session.read`（GET 与 HEAD
      各一条）；harnessapi mux 同时注册 GET 与 HEAD，满足 `internal/httpapi`
      的双向 route drift 检查。错误 session/租户/未授权按既有语义 404/403，不泄露
      blob 存在性；capability 增加 `session.artifacts`。
- [x] 4.2 归属与元数据：`internal/artifactstore` 的严格 `ParseBlobRef`
      （`sha256:` 前缀 + 64 hex，大小写不敏感、规范化小写）、owner 作用域
      `MetadataStore`（`<layerfs root>/artifacts/owners/<hash(tenant,session)>/
      <sha256>.json`，与 owner marker 同目录，原子写、大小/JSON/MIME/可服务性
      校验；同字节不同租户/session 元数据互不覆盖）、`OwnerStore`
      （`<root>/artifacts/owners/<hash(tenant,session)>/<sha256>`，canonical
      UUID 对，关闭另一租户同 session UUID 的碰撞）、`Reader.OpenSessionArtifact`
      （tenant+session 产生标记 + layerfs 引用 → 该 owner 的元数据 → 打开 CAS
      对象，绝不嗅探）。`internal/mediaadapter.LayerFSStore.Put` 在 CAS 之后、
      保留引用之前写 owner 元数据与 owner marker（tenant 来自
      `agentcore.ToolRunScope`；无 scope 不写元数据）；任一写失败使工具调用失败，
      不返回不可读引用。MIME 写入时 `mime.ParseMediaType` 规范化；不可解析、
      非 `image/`/`video/`/`audio/`/`application/octet-stream`、或 family 与 kind
      不匹配的值直接拒绝（不再回退 family 默认），`application/octet-stream`
      可用于任意媒体 kind。
- [x] 4.3 Range/HEAD：handler 设置元数据 `Content-Type`、`X-Content-Type-Options:
      nosniff`、CSP `default-src 'none'; sandbox`、`Cache-Control: private, no-cache`
      与表示级强 `ETag`（owner + blob + canonical MIME + size），交给
      `http.ServeContent`；单段 `start-end`/`start-`/`-suffix` 为 206 +
      `Content-Range`，越界/非法 416（越界带 `bytes */size`），HEAD 只回头不回体。
- [x] 4.4 流式红线：ServeContent 从 `*layerfs.Object` 以固定缓冲 `io.CopyN`；
      32 MiB 全量读回用例断言 handler 累计分配 `50496` 字节（远小于 32 MiB）。
- [x] 4.5 测试（不依赖真实 provider）：
      `TestSessionArtifactRouteReadsExactBytesAndContentType`（200/`image/png`/
      `Content-Length`/body sha256 == blobId/`nosniff`/private cache/大写 ref）、
      `TestSessionArtifactRouteRangeForms`（三种形态 + 整文件 + end 越界截断）、
      `TestSessionArtifactRouteRejectsUnsatisfiableRanges`（start≥size、反向、非法单位/
      语法 → 416）、`TestSessionArtifactRouteHead`（200/206、空体、同头）、
      `TestSessionArtifactRouteHidesOtherSessionsAndTenants`（同租户错误 session、
      跨租户、**另一租户持相同 session UUID**、未知 ref、无元数据、`text/html` 都 404）、
      `TestSessionArtifactRouteNeedsSessionRead`（403 + `requiredKey=session.read`）、
      `TestSessionArtifactRouteRejectsMalformedBlobRefs`（裸 hex、短/长、错误前缀、
      非 hex、空格、encoded traversal → 400）、`TestSessionArtifactRouteNotWired`
      （501）、`TestSessionArtifactRouteStreamsWithoutWholeFileAllocation`；
      `internal/artifactstore` 覆盖 `ParseBlobRef`、元数据往返/腐坏、错误 session、
      缺失/非法元数据、对象缺失、未配置；`internal/mediaadapter` 覆盖
      `LayerFSStore.Put` 写可读元数据且其它 session 不可读。复核修复新增
      `TestLayerFSStoreSameBytesKeepPerOwnerMetadata`（跨租户/同租户不同 session
      同字节元数据隔离 + 跨租户 404 + 无全局记录）、
      `TestLayerFSStoreWithoutRunScopeWritesNoMetadata`、
      `TestLayerFSStoreRejectsUnservableMime`（text/html、kind/family 不匹配、
      非法 MIME 均失败且无 CAS/retain；image/jpeg、octet-stream 成功）、
      `TestMetadataStoreIsolatedByOwner`、`TestMetadataStoreRejectsUnservableMime`、
      `TestReaderIgnoresLegacyGlobalMetadata`；GET/HEAD/206 断言精确 ETag 与 CSP；
      第二轮复核新增 `TestReaderETagCoversOwnerAndRepresentation`、
      `TestSessionArtifactRouteETagTracksRepresentation`、
      `TestSessionArtifactRouteETagSeparatesTenants`（同表示 304、元数据变化旧 ETag
      200 + 新 MIME、跨租户同 session UUID/同 blob 不同 MIME 旧 ETag 200）、
      wildcard subtype 与脏 kind/family 记录读回 404；
      `internal/accessgate.TestSessionArtifactRouteUsesSessionRead` 覆盖 GET/HEAD
      决策与 `media.read` 不授权；`internal/httpapi` 的
      `TestEveryV1RouteHasPermissionDeclaration` 覆盖 matrix↔mux 双向 drift。
- [x] 4.6 spec/design：新增 `specs/session-artifacts/spec.md`；design §9 记录路由/
      归属/元数据/Range/流式与不做项；proposal 更新 PR4 范围、能力与影响。
- [x] 4.7 门禁：`gofmt -l .` 空；`go vet ./...` 0；`go build ./...` 0；
      `go test ./...` exit 0（112 个包 ok + 24 个无测试包）；
      `go test -race -p 1 ./internal/artifactstore ./internal/mediaadapter
      ./internal/accessgate ./internal/harnessapi ./cmd/keel` 全绿；
      `openspec validate keel-bot-media-models --strict` valid；
      `node site/scripts/check-citations.mjs` 1500 OK。
- [x] 4.8 真实 provider E2E：**阻塞于部署通道**。PR3 已记录 Magpie 无 video 模型、
      A6API 反爬/TLS、S2API `/v1/videos` 404；本 PR 不伪造生成证据，真实图片/视频
      （含 i2v）E2E 作为部署配置前置（启用 OpenAI videos 通道并实际计费一次）。

### PR4 验收记录（2026-12-12）

- 工作树 `.../.worktrees/keel-media-artifact-readback`，分支
  `task/keel-media-artifact-readback`，基线 `origin/main` @ `1604e4e3`。
- 路由：`GET|HEAD /v1/sessions/{id}/artifacts/{sha256:<64hex>}`；
  矩阵规则 `session.read` + `session`/`path:id`；错误 session、跨租户、未知 ref 与
  无元数据对象统一 404，`session.read` 缺失 403。
- 归属：`Put` 写 tenant+session owner marker；`Reader` 同时要求该 marker 与
  `layerfs.Store.Refs` 的 `Session == sessionID`。handler 的 `requireSession` 先完成
  tenant/session 行校验；同一 ref 在另一个 session、以及**另一租户持有相同 session
  UUID** 的场景均为 404（后者是本轮复核关闭的碰撞）。
- 元数据：`LayerFSStore.Put` 写 `<CAS root>/artifacts/owners/<hash(tenant,session)>/
  <sha256>.json`（无 run scope 时不写）；读回只读请求 tenant/session 的 owner 记录，
  同字节跨租户/跨 session 的 MIME/kind/name 互不覆盖；`text/html`、kind/family
  不匹配与非法 MIME 在写入时即失败，旧全局 `<CAS root>/artifacts/<sha256>.json`
  不回退读取（404）。
- P1 复现：`TestLayerFSStoreSameBytesKeepPerOwnerMetadata` 修复前 A 读到 B 覆盖后的
  `image/jpeg`/`b.jpg`（全局 `<hash>.json` 被后写者覆盖）；修复后 A/B 与同租户不同
  session 均读到各自声明的 MIME/name，跨租户 B-only 对象 404，且无全局记录。
- P2 复现：`TestLayerFSStoreRejectsUnservableMime` 修复前 text/html、kind/family
  不匹配、非法 MIME 均 Put 成功并返回 blobId；修复后全部 typed `invalid_request`
  失败，CAS/retain 均为 0，image/jpeg 与 application/octet-stream 仍成功。
- Range：`bytes=0-15`、`bytes=1000-`、`bytes=-16`、`bytes=0-` 均为 206 且切片/
  `Content-Range` 精确；`bytes=4096-` 为 416 + `bytes */1024`；HEAD 200/206 空体。
- 流式证据：32 MiB fixture 全量读回 `streamed 33554432 bytes with 50496 bytes
  allocated`。
- mutation（均修复后还原并复跑绿）：
  - 关闭 `Reader` 的 tenant+session owner marker 检查（`if false && !owned`）→
    `TestSessionArtifactRouteHidesOtherSessionsAndTenants` 变红（另一租户同 session
    UUID 返回 200；layerfs 引用字符串无法区分租户，正是该 marker 的职责）。
  - handler 改为 `io.ReadAll` 整文件写出 → 流式用例变红
    （`allocated 77271192 bytes; the handler must stream`）。
  - `ParseBlobRef` 接受裸 64 hex → 非法 ref 用例变红（bare hex 200）。
  - 移除 handler 的 ETag 设置 → `TestSessionArtifactRouteReadsExactBytesAndContentType`、
    `TestSessionArtifactRouteRangeForms`（206）、`TestSessionArtifactRouteHead` 变红
    （`ETag = ""`）；只移除 CSP → GET/HEAD 用例变红
    （`Content-Security-Policy = ""`）。均已还原并复跑绿。
- citations：matrix/api/serve 的行号漂移使 lock 过期；先按旧行文本把 site 引用逐条
  重定位（仅 line number 变化，未改 claim），再 `--update` 重建 lock
  （1500 citations / 565 targets / 71 documents）。

### PR4 残余风险与未覆盖

- 本 PR 之前写入、没有 owner 作用域元数据记录的 layerfs 对象（含旧全局
  `artifacts/<sha256>.json`）不可读回（404）；Alpha 零兼容，不迁移、不嗅探、不回填。
- 单段 Range 是契约并已测试；多段 Range 仍由 net/http 返回 multipart/byteranges，
  未纳入契约/测试。语法非法范围的 416 不保证携带 `Content-Range`（net/http 只在
  越界时设置），spec 只对越界要求该头。
- 真实 provider E2E（图片 + 视频 + i2v，实际计费一次）仍阻塞于部署通道；本 PR 的
  证据是 fixture artifact + 真实 SQLite/layerfs/HTTP/accessgate。
- 元数据记录、owner marker 与 P3 journal 一样不主动清理；每个 (tenant, session,
  artifact) 一个小 JSON 和一个小 marker 文件。TTS/STT 也走 `LayerFSStore.Put`，
  因此同样写 owner 元数据与 owner marker（读回路由只接受媒体家族）。
- UI/BFF、per-input 模型覆盖与 omni-v2 的 tool.result 帧/artifact 代理不在本 PR。

### PR4 第二轮复核修复（2026-12-12）

- P2 表示级 ETag/缓存：复现「同 owner 同字节元数据 image/png → image/jpeg 后旧
  `If-None-Match` 返回 304、`Content-Type=""`」以及「跨租户同 session UUID/同 blob
  不同 MIME 带 A 的 ETag 返回 304」。修复后 ETag 为
  `"repr-"+hex(sha256(ownerKey + blobId + canonical MIME + size))`，由
  `artifactstore.SessionArtifact.ETag` 暴露、handler 直接使用；`Cache-Control` 改为
  `private, no-cache`（允许私有存储、每次复用 revalidate，保留 304 收益且不用
  `Vary`）。同一表示条件请求仍 304；元数据变化/跨租户不同表示旧 ETag 均 200 + 各自
  MIME。
- P3：`servableMime`/`ValidateServableMime` 显式拒绝 `image/*`、`video/*`、
  `audio/*`、`*/*`；读回端对既有 owner 记录重新执行同一 `ValidateServableMime`，
  脏记录 `kind=image` + `MIME=video/mp4` 与 wildcard 均 404；
  `TestMetadataStoreIsolatedByOwner` 的 payload 长度与 `Size` 改为一致。
- 测试：`TestReaderETagCoversOwnerAndRepresentation`（ETag 强校验器、同表示稳定、
  name-only 不变、MIME 变化改变、owner 变化改变）、
  `TestSessionArtifactRouteETagTracksRepresentation`（同表示 304、元数据变化后旧
  ETag 200 + image/jpeg + 新 ETag、`private, no-cache`）、
  `TestSessionArtifactRouteETagSeparatesTenants`（跨租户同 session UUID/同 blob 不同
  MIME 的 ETag 不同、带 A 的 ETag 请求 B 返回 200 + image/jpeg）；
  `TestMetadataStoreRejectsUnservableMime`、`TestLayerFSStoreRejectsUnservableMime`、
  `TestReaderRefusesWithoutServableMetadata` 增加 wildcard/kind-mismatch 覆盖。
- 门禁：`gofmt -l .` 空；`go vet ./...` 0；`go build ./...` 0；
  `go test -count=1 -p 1 -timeout 30m ./...` 0；targeted race（PG DSN，
  `./internal/artifactstore ./internal/mediaadapter ./internal/accessgate
  ./internal/harnessapi ./internal/httpapi ./cmd/keel`）全绿；
  `openspec validate keel-bot-media-models --strict` valid；citations 1500 OK。
- 后续（不做）：`image/svg+xml` 显式拒绝/`Content-Disposition`（CSP sandbox 已验证
  阻断脚本，保留现状）；非 canonical session UUID 的 retention 规范化（生产总是
  canonical）；并发 last-write-wins 与 symlink 专项测试。
