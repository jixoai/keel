# Tasks: keel-bot-reasoning-avatar

> 只动 Bot 身份面的两个事实与其解析路径；权限键、`defaultModel` 契约、BFF 仓库不动。
> 每个任务完成即以真实测试/门禁验证，不把「写了代码」当完成。

## 1. 领域模型（internal/botteam）

- [x] 1.1 `botteam.go`：`Bot` 增加 `DefaultReasoning string`（`json:"defaultReasoning,omitempty"`）
      与 `Avatar *Avatar`（`json:"avatar,omitempty"`）；`Normalized` 去空白/小写化。
- [x] 1.2 `botteam.go`：新增统一思考档词汇 `off|minimal|low|medium|high|xhigh|max`
      与 `ValidReasoningLevel` / `KnownReasoningLevels`。
- [x] 1.3 `botteam.go`：新增 `Avatar{Kind, FileID, Text, Preset *int, Nonce *int}` 与
      `AvatarKind` 词汇 `text|image|mascot`；`Normalized` 裁剪文本/折叠 kind。
- [x] 1.4 `validate.go`：新增 `CodeInvalidReasoningLevel`、`CodeMissingAvatarKind`、
      `CodeInvalidAvatarKind`、`CodeInvalidAvatarValue`；`validateBot` 校验档位词汇与头像
      形状（kind 必填；text 1–8 字符；image `fileId` 为 UUID；不属于该 kind 的字段拒绝；
      preset/nonce 非负）。
- [x] 1.5 `botteam_test.go`：合法/非法档位、四种头像形状、跨 kind 字段、0 值 preset/nonce、
      `Normalized` 的用例。

## 2. 存储（PG + SQLite 双引擎）

- [x] 2.1 `internal/store/schema.sql`：`bots` 增加
      `default_reasoning text NOT NULL DEFAULT ''` 与 `avatar jsonb`（NULL＝未设置），
      以 `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` 追加，符合既有演进方式。
- [x] 2.2 `internal/store/bots.go`：`BotRecord` 增加 `DefaultReasoning string`、`Avatar
      json.RawMessage`；`validateBotRecord` 证明 avatar 文档是合法 JSON（空＝NULL）；
      所有 INSERT/UPDATE/SELECT/RETURNING 与 `scanBotRow` 覆盖新列。
- [x] 2.3 `internal/store/sqliteadapter/schema.go`：append-only `tenantSchemaV20` 给 `bots`
      加同名列（TEXT，NULL 头像），`tenantSpec.version = 20`；新增
      `schema_v20_test.go` 钉住 v19 → v20 升级（旧行保留、新列默认值、可写、租户 guard、
      ledger 记录 v20）。
- [x] 2.4 `internal/store/sqlite_identity.go`：`botColumns`、3 个 INSERT、UPDATE、扫描器同步
      新列；NULL 头像扫描为 nil。
- [x] 2.5 `internal/store/bots_test.go` / `sqlite_identity_store_test.go`：PG 与 SQLite 各一组
      往返用例（写入默认档头像 → 读回同一值；头像清除为 NULL；旧行升级后默认档为空）。

## 3. HTTP 写面/读面（internal/harnessapi）

- [x] 3.1 `bots.go`：`botView` 增加 `DefaultReasoning` 与 `Avatar`；`botViewOf` 从记录投影
      （损坏/空的 avatar 不投影，不伪造）。
- [x] 3.2 `botWriteRequest` 增加 `DefaultReasoning *string` 与 `Avatar json.RawMessage`；
      `botRecordFrom` 处理：缺省＝不变、空串/`null`＝清除、对象＝规范化后持久化。
- [x] 3.3 `bots.go`：写入时 `validateBotReasoning`——默认模型在当前模型目录可解析时，
      档位必须在该模型声明的 values 内；词汇校验仍由领域层负责。
- [x] 3.4 `bots.go`：写入时 `validateBotAvatar`——`image` 的 `fileId` 必须是同租户、
      `complete=true`、`image/*` 的 blob；缺失/未完成/非图片一律字段级 400。
- [x] 3.5 `identity_bots_pg_test.go`（或新增 SQLite 侧 HTTP 用例）：PATCH 写入 → GET 读回 →
      列表投影；非法档位/非法头像 400；`avatar:null` 清除；只带 `defaultModel` 的 PATCH
      不清空 `defaultReasoning`。

## 4. 解析与审计（internal/agent + internal/servicehost）

- [x] 4.1 `internal/agent/binding.go`：`SurfaceModelBinding` 增加 `ReasoningLevel`；
      `MergeSelectionDefaultModel` 更名为 `MergeSelectionDefaults`，在输入事实未携带档位、
      且使用该 Bot 默认模型（或未指定模型）时补默认档；输入档位/另一个模型不被覆盖。
- [x] 4.2 `internal/servicehost/binding.go`：`commandModelBinding` 携带 Bot 的
      `DefaultReasoning`；submit-time `ValidateSelection` 与 run path 共用同一 merge。
- [x] 4.3 `internal/agent/runner.go`：`RunSummary` 增加 `ReasoningLevel`，从解析出的
      `model.ThinkingLevel` 写入；`run.finished` 因此可审计实际档位。
- [x] 4.4 测试：`agent/binding_test.go` 的 merge 用例（默认档、输入覆盖、另一个模型不继承、
      0 值/空档）；`servicehost` 的绑定解析用例（Bot 默认档进入 RunSurface）；run path 用例
      断言 `run.finished.reasoningLevel`。
- [x] 4.5 `servicehost` 词汇钉死用例：`botteam.KnownReasoningLevels()` 与
      `agentcore` 的思考档常量逐字一致（防两套词汇漂移）。

## 5. 门禁与真实 HTTP 证据

- [x] 5.1 `gofmt -l .` 无输出；`go vet ./...` 通过；`go build ./...` 通过。
- [x] 5.2 `go test ./...` 通过（本地无 `KEEL_TEST_DSN` 时 PG 集成用例按既有约定 skip；
      SQLite 套件必须全绿）。
- [x] 5.3 `OPENSPEC_TELEMETRY=0 openspec validate keel-bot-reasoning-avatar --strict` 通过；
      `openspec validate --all --strict` 与同一 CLI 在 `origin/main` 的基线
      （60 passed / 51 failed / 111 items）对比：本分支 61 passed / 51 failed / 112 items，
      只多出本 change 的通过项，不新增失败项。
- [x] 5.4 本地起 `keel serve`（SQLite + `local-only` + `KEEL_DEMO_PROVIDER=1`），用真实
      HTTP curl 证明：
      - `PATCH /v1/bots/{id} {defaultReasoning:"high"}` → 200；`GET` 读回 `high`；
      - 新建会话 + 无 selection 输入 → `GET /v1/sessions/{id}/events` 的
        `run.finished.reasoningLevel == "high"`；
      - 输入 `{"reasoningLevel":"low"}` → run 记录 `low`（输入优先）；
      - 非法档位 → 400；
      - `POST /v1/files` 上传 PNG → `PATCH avatar {kind:image,fileId}` → GET 读回同一头像；
        `avatar:null` 清除；不存在的 fileId → 400；
      - `PATCH {"avatar":{}}` 与 `POST /v1/bots {"avatar":{}}` → 400（`avatar.kind`，
        `missing_avatar_kind`），既不落空 kind 行也不破坏已有头像。
- [x] 5.5 证据落盘到 `openspec/changes/keel-bot-reasoning-avatar/evidence/`：复核轮的逐行矩阵
      `live-http-2026-12-11.md` 与未裁剪的 `raw/live-http-2026-12-11/` 原始响应（`*.status` 为
      HTTP 状态码）；不含凭据，缺失字段按 `absent` 记录。本轮复审后按提交 head 重放：
      新增 `PATCH {"avatar":{}}` 与 create `avatar:{}` 两路，并重跑原有矩阵。

## 6. 提交与 PR

- [x] 6.1 子仓任务分支提交（commit 带 `🤖jixoai/fde2e@pride9⌨️`），不 force push、不 merge、
      不动他人分支。
- [x] 6.2 `gh pr create` 到 `jixoai/keel` main，标题/正文带 🤖 并链接 #66；正文列明
      Profile/Role 头像与 Bot 删除的范围裁决、以及 blob 引用治理的残余风险。
- [x] 6.3 回收本地 `keel serve` 进程与临时目录，确认无孤儿进程。

## 7. 本轮复审修复（PR #136）

- [x] 7.1 缺 `kind` 的头像文档（`{}`、`{"kind":"   "}`）在 `botRecordFrom` 严格解码后、
      合并前用 `avatar.Validate()` 拒绝：create 与 patch 都返回字段级 400
      （`avatar.kind` / `missing_avatar_kind`），已有头像原样保留；测试覆盖两路与旧值不变。
- [x] 7.2 租户默认档只在输入事实指向租户自己的模型（或未指定模型）时继承；指向另一个模型时
      该模型自己的默认档为准，不让租户档位跨模型硬失败。修正
      `TestModelServicePerInputSelectionWins` 的误导注释，新增同 id 异 provider 用例。
- [x] 7.3 `MergeSelectionDefaults` 不再把非字符串的 `options.reasoningLevel`（含别名）洗成
      字符串；只在键缺失或值为字符串时写入，其余原样保留交给严格模型门禁拒绝；测试覆盖
      数值/对象/别名与 Bot 模型分支。
- [x] 7.4 规格补「未完成上传被拒」「跨租户文件被拒」场景；HTTP 测试用未 `CompleteBlob` 的
      blob 与另一租户的完整图片 blob 证明字段级 400、Bot 行不被写入。
- [x] 7.5 web 数据面识别新字段：`BotView`/`CreateBotInput`/`UpdateBotInput`/`parseBot` 携带
      `defaultReasoning` 与 `avatar`（kind 联合类型，0 值 preset/nonce 保留），
      `http.ts` 与 fixture 按「缺省不变 / `""` 清档 / `null` 清头像」往返，补解析测试。
      Bot 页的编辑控件不在本 PR 范围，已在 PR 正文写明。
- [x] 7.6 本文件错误码 `CodeInvalidAvatarValue`、基线计数已校正；
      `TestTriggerCatchUpUsesDurableCursorE2E` 偶发失败已挂 issue #168（CI 原始失败日志与重试记录）。
- [x] 7.7 合并最新 `origin/main`（`b737cf93`，#153 模型分类 / #157 看板默认 / #163 交付节奏）：
      冲突出现在 `site/citations.lock.json` 与 EN/ZH 权限文档，lock 由
      `check-citations --update` 重建、锚点按 pinned line hash 定位；#66 语义与 main 新语义都保留，
      schema 版本仍以 main 的 tenant v20 为准（本 change 即 v20）。合并后 gates 与 live HTTP
      重放在合并 head `711072e3` 上通过。
