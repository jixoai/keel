# Tasks: keel-search-citations-render

> Issue `jixoai/keel#777` 第 3 点（前端 `webSearch` 块与 citations 渲染）。
> Base: `origin/main` @ `eabaec896`. 代码+测试 head：`2173d909a`；证据树
> `8ae59b701`；证据提交 `c7a051d85`。本文件仅记录已实跑的项。

## 1. OpenSpec

- [x] 1.1 Create `openspec/changes/keel-search-citations-render/` (proposal,
      tasks, spec delta). — 已存在（提交 `672f3dec9`，`c7a051d85` 前未改）。
- [x] 1.2 `pnpm exec openspec validate keel-search-citations-render --strict`
      passes. — 实跑
      `/Users/admin/Development/GitHub/jixoai/fde2e/node_modules/.bin/openspec validate keel-search-citations-render --strict`
      → `Change 'keel-search-citations-render' is valid`（exit 0）。

## 2. Core projection

- [x] 2.1 `packages/chat-surface/src/types.ts`: additive optional
      `WorkSegment.webSearches?` / citations view shape (no existing field
      semantics changed). — `webSearches?: WebSearchView[]`（`provider?`、
      `queries[]`、`results[]`：`url`/`title?`/`pageAge?`/`content?`、`error?`）与
      `citations?: TextCitationView[]`（`type?`/`url`/`title?`/`citedText?`/
      `startIndex?`/`endIndex?`）；`replay`/`encryptedContent`/`encryptedIndex`
      不进契约；无搜索时两字段均省略。
- [x] 2.2 `packages/chat-surface/src/events.ts`: parse `webSearch` blocks and
      text-block `citations` tolerantly (malformed/missing fields never throw).
      — `parseAssistantMessage` 识别 `webSearch`/`web_search`/`web-search` 块、
      `text` 块 `citations[]`、平铺 `webSearch`/`webSearches`/`citations`/`query`；
      error 容忍字符串与 `{message|code|errorCode|error_code}` 对象；畸形项跳过，
      不抛错；丢弃 `replay` 与 provider encrypted token。
- [x] 2.3 `packages/chat-surface/src/projection.ts`: attach searches/citations
      to the segment, merge repeated searches, de-dupe replay by event identity.
      — `onAssistantMessage` 按 segment 附加；内容级去重（provider/error/queries/
      results url+title 比较；citation 全显示字段比较）使同一事件经 snapshot
      replay + live 帧重复 apply 只列一次、同消息重复搜索不重复、不同搜索按账本
      顺序合并；`recomputeAssistantOutput` 未改（`assistantOutput` 仍只含文本）。
- [x] 2.4 `web/src/data/wire.ts` / `contract.ts`: expose the additive fields
      and document the block shape. — `contract.ts` 重导出三类型；`wire.ts`
      `ContentBlock` 增加 `citations?`/`provider?`/`queries?`/`results?`/
      `error?`/`replay?`（注释标明 replay/encryptedContent 永不渲染）。

## 3. Renderer

- [x] 3.1 `web/src/weights/workspace-chat/messages-weight.tsx`: render a search
      sources block (queries, results with clickable links + title/pageAge,
      error row) and citations, using kit components; links call `openUrl` and
      report a failure via `store.flash`; `replay` never rendered. — 新增
      `SearchSources`/`SearchSourceRow`/`SearchTerminalSourceRow` +
      `search-sources.ts`（纯模型：结果与 citation 按 url 合并、queries/errors
      去重、仅 http(s) 可打开、空搜索判定）；图形分支 kit `Card`/`CardHeader`/
      `CardContent`/`Link`/`Badge`/`Icon` + `Text`，queries、来源标题（`Link`
      无 href，`onPress` → `openSearchSource` → `openUrl`，`!opened`/reject 均
      `store.flash`）、host、pageAge Badge、仅 citation 来源、错误行、无来源行；
      `replay` 不在视图模型内；`turnFactsOf` 的 `maintenanceOnly` 计入
      `webSearches`/`citations`（仅搜索的 segment 不会被判为 synthetic）。
- [x] 3.2 TUI idiom renders a plain-text search/source summary (no pixel-only
      assumptions). — `platform.idiom === "terminal"` 分支输出纯文本行：
      「搜索：…」「来源：title（url，age）」「引用：title（url）」、错误行、
      空行；`wrapCells` 按终端宽度折行；可点行沿用 kit `Link` 的 `onPress`。
- [x] 3.3 Locales: add new `conversation.webSearch.*` (or equivalent) keys in
      both `zh-CN.json` and `en.json`; no new hardcoded zh/en. — 两语言各新增
      17 条 `conversation.webSearch.*`（`title`/`a11y`/`queries`/`sources`/
      `sourcesOne`/`sourcesCount`/`citations`/`error`/`empty`/`open`/
      `openFailed`/`openError`/`noTitle`/`queryLine`/`sourceLine`/
      `sourceLineAge`/`citationLine`）；`i18n-lint` fresh 0。

## 4. Tests and evidence

- [x] 4.1 `packages/chat-surface/test/`: parser + projection tests (parse,
      malformed tolerance, replay idempotence, no-search unchanged). — 新增
      `test/web-search.test.ts`（13 tests）+ `test/fixtures.ts` 可选
      `webSearches`/`citations`；`bun test` 144 pass / 0 fail（1461 expect，
      11 files）。P2 复核修复：内容去重限定在单个事件内（`dedupeWebSearches`/
      `dedupeCitations`），跨事件重放幂等由 seq watermark（`apply`/`hydrate`/
      `hydrateWindow` 均在 `applyOrdered` 前跳过已应用 seq）保证；新增用例
      「不同事件（seq 2/4）同搜索保留 2 条、同事件重放仍 1 条」并实测在旧
      cross-event 去重实现下失败。
- [x] 4.2 Web/TUI tests: rendered source titles/links/query/error appear; no
      search block renders unchanged; negative control (drop results → fails).
      — 新增 `web/src/screens/web-search.harness.tsx`（生产
      `ConversationProjection` → `TurnRow`，含 replay/encrypted 哨兵）、
      `web/src/screens/web-search.test.tsx`（9 tests）、
      `web/src/weights/workspace-chat/search-sources.test.ts`（6 tests）、
      `per-weight.machine.test.ts` 增搜索/citation 的 `maintenanceOnly` 用例、
      `web/src/screens/web-search.evidence.test.tsx`（4 tests，证据/浏览器分支；
      `writeShot` 对 `app.screenshot(path)` 写文件失败容忍，断言只读内存 dump）。
      实跑：headless 9/9（2.4s）、`--target tui` 9/9（7.3s）、`--target web`
      9/9（15.1s）、纯模型+machine 34/34（headless 与 tui）、相关既有套件
      （message-markdown / transcript-ai-elements / weights.tui / window）53/53。
      负向控制：`dropped` 场景下 source selector `waitFor` 超时抛错（真实结果
      场景同一断言通过）。
- [x] 4.3 Gates: `cd packages/chat-surface && bun test`; `cd web && nsh check`;
      targeted `nsh test`; `node scripts/i18n-lint.mjs --web web` fresh 0;
      `node scripts/web-tests-shards.mjs --check` (if new test files);
      `check-test-practice`; `openspec validate --strict`; `git diff --check`;
      screenshots/evidence under `openspec/changes/keel-search-citations-render/evidence/`
      bound to the code head. — 全部实跑：`bun test` 144/0；`nsh check`
      `✓ No type errors in .`；`i18n-lint` keys 3340 / fresh 0（exit 0）；
      `web-tests-shards --generate` 后 `--check` 261 files（a=90,b=86,c=85，
      仅声明本轮 3 个新测试文件，main 新增的 3 个文件保持自动分配）；`check-test-practice`
      clean（273 files）；`ui-doctrine-lint` 0 新增（基线 570）；`kit-imports`
      clean；`kit-size-lint` clean；`ui-composition-lint` 0 新增（基线 72）；
      `openspec validate --strict` valid；`git diff --check` clean；证据
      `evidence/README.md` 绑定 `2173d909a`（证据树 `8ae59b701`），tui/*.json+txt
      与 web/*.png 均入库并有 sha256。CI 修复后追加实跑：无 `/tmp` 产物目录时
      `--target tui` 4/4、`--target web` 4/4 仍通过（断言读内存 dump），目录存在
      时 4 个 JSON 落盘；负向探针（篡改断言）在该状态下失败。
