# Proposal: keel-open-intelligent-chat-render

## Why

jixoai/keel#241 P3。Owner 明确反馈「我现在在 Chat 中都没看过 AI 使用这个能力」。根因不是渲染器缺失，而是
Open Intelligent 没有进入模型可调用面：内置插件只有一个 `keel.ui.route`，没有 `provides.tools`，
也没有绑定工具名的 `keel.ui.tool-renderer`，所以模型没有可调用的名字，客户端也没有对应渲染入口。

本 change 做最小纵切：一个模型工具、一个组件、一个渲染器，让 AI 在 Keel Chat 里真实渲染一次
Open Intelligent UI。

## What Changes

- `keel.open-intelligent` 从「纯 UI、无 server manifest」改为同时携带一个 builtin in-process
  模型工具 `open_intelligent_render`。工具入参是 `{component, props}`，成功结果把同一份
  Open Intelligent UI 描述放进 `details` / `structuredContent`，文本内容仍是模型可读的 JSON。
- 首期只支持 `Stat`（open-intelligent-nsh 的统计卡）：`label/value` 必填，可选
  `detail/delta/trend/icon`，全部是普通 JSON 值；比 DataTable 更适合一次模型调用，也比表单没有
  副作用，适合作为最小纵切。
- open-intelligent-nsh 增加 `parseStatJson` 与 `StatFromJson`：只接受普通 JSON 对象、白名单字段
  与合法 `IconName`，非法 props 显式降级，绝不把未校验值送进组件。
- Keel 重新 vendor 该上游提交，并在 `web/src/plugins/open-intelligent.ts` 增加第二个贡献：
  `keel.ui.tool-renderer`，`toolName: open_intelligent_render`，`web/native` 目标；TUI 继续显示
  工具文本行。
- 工具行在存在就绪渲染器时默认展开，Owner 不必再点开一次才能看到 AI 的 UI。

## Impact

- 服务端：`internal/pluginpkg/builtin/keel.open-intelligent.yaml`、
  `internal/harnessext/open_intelligent.go`、`cmd/keel/serve.go` 的 builtin factory；
  `GET /v1/plugins` 的 `tools` 列表出现 `open_intelligent_render`。
- 客户端：`web/src/plugins/open-intelligent.ts`、`bundled.ts`、新增 renderer chunk、
  `web/src/open-intelligent/ui/data.tsx`（re-vendor）、`web/src/screens/messages.tsx`。
- 规格：`open-intelligent-components` 的「client-builtin / 不需要工具」要求被本切片取代；
  不是引入 Surface Model、OpenUI Lang 或 A2UI。
- 非目标：不做协议/解析器/适配层，不移植更多组件，不合并、不打 tag、不部署自定义域。