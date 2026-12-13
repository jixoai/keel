# Tasks: keel-open-intelligent-chat-render

> 一个模型工具 + 一个 Stat 组件 + 一个工具渲染器；Issue jixoai/keel#241 P3。

## 1. open-intelligent-nsh：JSON 安全薄包装

- [x] 1.1 `src/ui/data.tsx` 增加 `parseStatJson`（纯函数，拒绝非对象、缺 label/value、
      非法 trend/icon/未知字段类型）与 `StatFromJson`；复用既有 `Stat`，不新造视觉组件。
- [x] 1.2 `src/json-stat-fixture.tsx` + `JsonStat.test.tsx`：合法 JSON 渲染出 label/value/
      delta；非法 value 与非法 icon 显示可读降级；纯函数负例断言。
- [x] 1.3 跑 `nsh check` / `nsh test`（相关用例）。

## 2. Keel 服务端：模型工具

- [x] 2.1 `internal/pluginpkg/builtin/keel.open-intelligent.yaml`：`provides.tools` 与
      `permissions.tools` 都声明 `open_intelligent_render`。
- [x] 2.2 `internal/harnessext/open_intelligent.go`：in-process 插件；入参
      `{component, props}`；成功时 `Content`/`Details`/`StructuredContent` 同为 UI 描述；
      未知组件与非法 props 返回 `isError` 且保留可读 `details.error`。
- [x] 2.3 `cmd/keel/serve.go` 注册 builtin factory；`plugin_builtin_test.go` 加入对偶。
- [x] 2.4 Go 单测：成功、未知组件、非法 props、manifest 工具名与发布名。

## 3. Keel 客户端：渲染器

- [x] 3.1 re-vendor `web/src/open-intelligent/ui/data.tsx`，更新 `UPSTREAM.md` 钉点。
- [x] 3.2 `web/src/plugins/open-intelligent.ts` 增加 `keel.ui.tool-renderer` 贡献
      （`toolName: open_intelligent_render`，web/native）；`bundled.ts` 增加 chunk。
- [x] 3.3 新增 chunk：解析 `call.result` 的 `{component, props}`；只渲染 `Stat`；未知组件/
      非法 props/错误结果显示可读占位；等待结果时不画空壳。
- [x] 3.4 `messages.tsx`：存在就绪渲染器的工具行默认展开，使 UI 不必再点开。
- [x] 3.5 web 测试：合法渲染；未知组件与非法 props 的负例文本；注册贡献与工具名绑定。

## 4. 真实链路证据

- [x] 4.1 构建 `keel` 与 `web/dist`，以 SQLite + local-only `keel serve` 启动（fake provider）。
- [x] 4.2 `GET /v1/plugins` 的 `tools` 含 `open_intelligent_render`（保存原文）。
- [x] 4.3 真实 session：fake agent 不能调用任意工具，明确标注；经真实 kernel 提交一条
      `open_intelligent_render` 的 tool call/result 事件（transport real, tool call synthesised），
      真实 HTTP/SSE 事件路径送达浏览器。
- [x] 4.4 真实 Chat 截图/HTML：Stat 卡画在工具行；未知组件负例截图与文本 transcript。
- [x] 4.5 回收所有 server/进程，`pgrep -fl` 留证。

## 5. 门禁

- [x] 5.1 `gofmt -l` 空、`go vet ./...`、`go test` 相关包通过。
- [x] 5.2 `nsh check`、相关 web 测试通过；`openspec validate --strict` 通过。
- [x] 5.3 提交带 `🤖jixoai/fde2e@quarry49⌨️`；两个 PR 均引用 #241 P3；不合并、不打 tag。

## 审查门禁（独立子代理；实现方不得兼任）

- [ ] A 安全红队：工具入参/权限、props 注入、无凭据外发；证据路径待复核代理补。
- [ ] B 功能与链路红队：模型工具面、真实事件、渲染成功/失败可读；证据路径待复核代理补。
- [ ] C 视觉与设备红队：五态、主题令牌、窄屏与明暗；证据路径待复核代理补。
- 说明：本切片自带证据为 openspec/changes/keel-open-intelligent-chat-render/evidence/
  （8/8 检查通过）；三轴复核需独立子代理另跑，本 PR 不声称已交付完成。
- [ ] P0/P1 清零后方可称「交付完成」；本 PR 停在「待独立复核」。