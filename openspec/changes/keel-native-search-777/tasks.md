# Tasks: keel-native-search-777

> Issue `jixoai/keel#777`（Owner 2027-01-01 真机实测 follow-up）。Base:
> `origin/main` @ `718dc3771`.

## 1. OpenSpec

- [ ] 1.1 Create `openspec/changes/keel-native-search-777/` (proposal, tasks,
      `agent-execution` delta).
- [ ] 1.2 `pnpm exec openspec validate keel-native-search-777 --strict` passes.

## 2. Anthropic usage fallback

- [ ] 2.1 `internal/provider/anthropic.go`: when no
      `usage.server_tool_use.web_search_requests` was reported, count
      `server_tool_use` (name `web_search`) / `web_search_tool_result` blocks
     ; usage field still wins and is never summed with the block count.
- [ ] 2.2 Tests: gateway-omits-usage fallback (terminal `Usage.WebSearchRequests`
      == block count), usage-wins-no-double-count, no-search-blocks stays 0.

## 3. Selection inheritance guard

- [ ] 3.1 `internal/servicehost/models.go`: the `NativeWebSearch` inheritance in
      `resolveActive` only applies when `m.isTenantModel(fact)`; a fact naming
      another model does not inherit the tenant default switch.
- [ ] 3.2 Tests: tenant selection `nativeWebSearch:true` + owner-bot fact naming
      gateway DeepSeek resolves without the unsupported error; naming the tenant
      default model still inherits `true`; fact explicit `true` still fails
      closed on unsupported models.

## 4. Gates

- [ ] 4.1 `go test ./internal/provider/... ./internal/servicehost/... -count=1`
      (targeted); `gofmt -l`; `go vet` on touched packages.
- [ ] 4.2 `openspec validate keel-native-search-777 --strict`; evidence
      `openspec/changes/keel-native-search-777/evidence/tests.txt` committed.
