# Proposal: keel-native-search-777

> Owner 2027-01-01 真机实测 follow-up（issue `jixoai/keel#777`）。基线 `origin/main`
> @ `718dc3771`。分支 `fix/native-search-777`，worktree `/private/tmp/keel-777-native-search`。

## Why

`keel-native-web-search`（#761 / #764）在真机（gateway Claude Haiku，2027-01-01）上跑通
了 Anthropic Messages 原生搜索，但实测暴露两处缺陷（证据评论 #761 comment 8272901953）：

1. **usage ledger `web_search_requests` 恒 0**：网关 SSE 只回 `server_tool_use` /
   `web_search_tool_result` 块，省略 `usage.server_tool_use.web_search_requests`；
   `internal/provider/anthropic.go` 只读该 usage 字段（`webSearchRequests` 只在
   `message_start.message.usage` / `message_delta.usage` 赋值），于是 3 条 Haiku
   settled 行的 `web_search_requests=0`，`keel admin usage show` total=0。
2. **selection 继承缺 `isTenantModel` 守卫**：租户 selection 置 `nativeWebSearch:true`
   后，owner bot 的 `defaultModel` 仍为网关 DeepSeek 的会话直接失败
   （`nativeWebSearch: model does not support provider-native web search`）。
   `internal/servicehost/models.go` 的 `resolveActive` 在 `fact.ModelID != ""` 分支把
   `m.selection.NativeWebSearch` 无条件继承给任何被 fact 命名的模型，而不是只继承给租户
   自己的默认模型（`m.isTenantModel(fact)`），且未按模型能力/wire 判断。

## What changes

- `internal/provider/anthropic.go`：解码完成后，若 usage 字段未报告 `web_search_requests`
  （`d.webSearchRequests == 0`），按 `server_tool_use`（`name == "web_search"`）与
  `web_search_tool_result` 块计数回退；usage 字段存在时仍以其为准，不双计。回退值写入
  `Usage.WebSearchRequests`，自然流向 usage stream / ledger。
- `internal/servicehost/models.go`：`resolveActive` 中 `NativeWebSearch` 继承加
  `m.isTenantModel(fact)` 守卫（仅命名租户默认模型时才继承租户默认 selection 的
  `nativeWebSearch`；fact 显式给出的 `nativeWebSearch` 仍按原样生效并 fail closed）。
- OpenSpec delta：`openspec/changes/keel-native-search-777/`（proposal + tasks +
  `agent-execution` spec delta；requirement ≤500 字符）。
- 测试：`internal/provider/nativesearch_test.go` 新增网关缺 usage 字段时按
  `server_tool_use` 块计数回退 + 有 usage 字段时不双计 + 无任何搜索块时不回退 +
  usage 计数器全 0 时回退计数仍物化 `Usage`；`internal/servicehost/nativesearch_test.go`
  新增「租户 selection `nativeWebSearch:true` + owner bot 命名另一模型（网关 DeepSeek）
  不再因继承 true 失败（回退能力推断/false）」「fact 显式 `nativeWebSearch:true` 仍 fail
  closed」「命名租户默认模型（网关端点）时仍继承 true」用例。
- 文档/证据：`openspec/changes/keel-native-search-777/evidence/tests.txt` 记录实际命令输出。
- 前端 `webSearch`/citations 渲染属于 UI lane，单独跟踪；本 change 仅覆盖 Go 侧两处缺陷。

## Non-goals

- 不改 DeepSeek/网关线是否支持原生搜索的规则（`internal/nativesearch/rules.go`
  `anthropic-messages` 仅 `claude-*`，fail-closed 是预期行为）。
- 不改数据库 schema（`web_search_requests` 列已存在于 v36）。
- 不改 `web/`（前端 follow-up 在 issue #777 第 3 点，另行排程）。

## Impact

- 网关省略 usage 字段时 usage ledger 不再恒 0；多模型切换不再被租户 selection 的
  `nativeWebSearch:true` 误阻断。
- Specs touched: `agent-execution`（usage 回退计数 + selection 继承守卫）。
