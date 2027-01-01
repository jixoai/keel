# Proposal: keel-search-citations-render (#777 point 3)

> 来源：Owner 2027-01-01 真机实测 follow-up（issue `jixoai/keel#777` 第 3 点；Go 侧已在
> PR #787 `c908710a0` 合并）。基线 `origin/main` @ `eabaec896`。分支
> `feat/search-citations-ui`，worktree `/private/tmp/keel-search-citations-ui`。

## Why

`keel-native-web-search`（#761 / #764）在 Anthropic/OpenAI/Responses 三个 wire 上把
provider-native 搜索落进了 transcript：assistant message 里会有持久的
`webSearch` 内容块（`internal/agentcore.WebSearchContent`：`provider`、`queries[]`、
`results[{url,title,pageAge,encryptedContent,content}]`、`error`、`replay`）以及
`text` 块上的 `citations[]`（`TextCitation`：`url`、`title`、`citedText` 等）。
真机（#761 comment 8272901953）里这些块确实写进了事件日志，但前端完全不认识：

1. **投影层丢弃**：`packages/chat-surface/src/events.ts` 的 `parseAssistantMessage` 只
   识别 `text` / `thinking` / `toolCall`，`webSearch` 块被忽略；`text` 块上的
   `citations` 也无人读取。`WorkSegment`（冻结契约 `types.ts`）只有
   `assistantText` / `assistantThinking` / `toolCalls`。
2. **渲染层无输入**：`web/src/weights/workspace-chat/messages-weight.tsx` 只渲染
   `assistantText` 的 Markdown 与工具组，无法展示「搜索了什么、来源有哪些、引用在哪」。
   `web/src/data/wire.ts` 的 `ContentBlock` 也没有 `webSearch`/`citations` 字段说明。

## What changes

- **契约/投影（additive，保持冻结形状兼容）**：
  - `packages/chat-surface/src/types.ts`：在 `WorkSegment` 上新增可选
    `webSearches?: WebSearchView[]`（或等价形状：`provider?`、`queries: string[]`、
    `results: WebSearchResultView[]`（`url`、`title?`、`pageAge?`、`content?`）、
    `error?`），并在 `assistantText` 的输出里保留文本 citation 信息（例如
    `WebSearchView.citations?: TextCitationView[]` 或 `WorkSegment.citations?`）。
    只新增 optional 字段，不动已有字段语义（参照 #745 给 `WorkSegment` 加
    `contextTokens` 的先例）。
  - `packages/chat-surface/src/events.ts`：`ParsedAssistantMessage` 增加
    `webSearches[]` 与 citations 解析（宽容解析：`type === "webSearch"`，results 允许
    `url`/`title`/`pageAge`/`content`，error 字符串；text 块 `citations[]` 允许
    `url`/`title`/`citedText`/`type`；缺失/畸形不抛错）；`parseAssistantMessage` 收集。
  - `packages/chat-surface/src/projection.ts`：`onAssistantMessage` 把
    `webSearches` 追加到当前 segment（`segment.webSearches`，多次同名搜索合并追加），
    citations 归并到对应文本段（如 `segment.citations` 或在 webSearch view 里）。
    `recomputeAssistantOutput` 不受影响（`assistantOutput` 仍只含文本）。窗口化/补洞/
    重放幂等：同一事件重复 apply 不应重复追加（沿用 `toolCallIndex` 的幂等模式或按
    event seq 去重）。
  - `web/src/data/contract.ts`：`WorkSegment` 等类型经 `export type` 从
    `packages/chat-surface/src/types` 透传（已存在），必要时补 re-export。
  - `web/src/data/wire.ts`：`ContentBlock` 增加可选 `citations?`、`webSearch` 相关
    宽容字段；如 `core.ts` 需要（非必须）可加 `searchIndex`。
- **渲染（`web/src/weights/workspace-chat/messages-weight.tsx`）**：
  - 每个 segment 若 `webSearches` 非空，在答案正文前后适当位置渲染**搜索来源**块：
    使用 kit 组件（`Card`/`Collapsible`/`Badge`/`Link` 或 `Text` + `onPress`
    `openUrl`；参考 `message-markdown-weight.tsx` 的 `openExternal` 链接打开方式与
    `ToolRow` 的折叠模式），展示 queries（如「搜索：keel runtime」）与 results 列表
    （标题为可点链接、域名或 `pageAge` 作为 `Badge`/次要文本；`error` 时展示失败行，
    不伪造结果）；**链接可点**（`openUrl(url)`，仅 http/https，失败走 `store.flash`
    同 `message-markdown-weight` 的模式）；搜索块内部 `replay` 永不渲染。
  - 文本 citations：若 `text` 块带 citations，渲染当前答案下方的引用列表（标题 +
    链接）或最少在搜索来源块里列出；与搜索块结果去重（同一 url 不重复列两次）。
    若实现成本高，最低可交付：搜索块（queries + results + error）+ 引用来源列表
    （来自 text citations），两者都来自投影数据而非渲染器自造。
  - 终端（TUI）idiom：与 `AssistantText` 一致，终端用纯文本行（例如
    「搜索：… / 来源：title (url)」），不依赖像素布局；不得让 TUI 测试崩溃。
  - i18n：新增文案同时写 `web/locales/zh-CN.json` 与 `en.json`（如
    `conversation.webSearch.title`、`queries`、`sources`、`error`、`empty` 等），
    不新增硬编码中文/英文（i18n-lint fresh 0）。
- **测试**：
  - `packages/chat-surface/test/`（bun test）新增：`parseAssistantMessage` 解析
    `webSearch` 块 + citations（含畸形/缺省宽容）；projection 把搜索块落到 segment、
    重复 apply 幂等、多段合并、无搜索块时 `webSearches` 缺省/空且既有断言全绿
    （`bun test` 在 `packages/chat-surface` 下跑；注意仓库 CI 是否跑 bun test——
    若 CI 没跑，必须在 PR 说明并在 web 侧测试也覆盖同一路径，见下）。
  - web 侧（`nsh test`）：`web/src/data/wire.test.ts` 或 `web/src/screens/message-search.test.tsx`
    / TUI 渲染测试：构造含 `webSearch` 块与 citations 的 `TurnView`（可用
    `ConversationProjection` 从 wire 事件生成，参考 `message-markdown.harness.tsx`），
    断言来源标题/链接/查询文本出现在渲染树中、error 态文本出现、无搜索块时渲染不变；
    含负向控制（去掉 results 后断言失败）。
  - 若改 `packages/chat-surface` 需要同步 `web/src/data/window.test.ts` 等快照断言
    （若有 deepEqual 视图对象，新增 optional 字段需仅在存在时出现，避免破坏旧断言）。
- **证据**：打包 web（`nsh package --target web`）或 headless TUI 截图，展示
  有搜索来源的 assistant 消息（1280/390 × dark 即可）；scripts 生成更佳，放
  `openspec/changes/keel-search-citations-render/evidence/`（含 README 绑定 head）。
- **OpenSpec**：`openspec/changes/keel-search-citations-render/`（proposal + tasks +
  `chat-search-citations` spec delta 或复用现有 spec 名）。

## Non-goals

- 不改 Go 后端（`internal/agentcore`/provider 已产出这些块；#777 前两点已在 #787 合并）。
- 不改 `docs/CHAT-SURFACE.md` 的事件语义（如补一行 webSearch 说明可接受）。
- 不做搜索结果的全文预览/网页抓取、不做天气卡片等其他 provider 工具。
- 不改 `AssistantText` 的 Markdown 渲染约定（搜索来源是独立块，不进 markdown 文本）。
