# Design: keel-open-intelligent-chat-render

> 一工具、一组件、一渲染器。独立于尚未定案的 Surface Model / OpenUI Lang / A2UI。

## 形状

```
模型调用 open_intelligent_render({component:"Stat", props:{...}})
        │
        ├─ 服务端 builtin in-process 工具（keel.open-intelligent 的 provides.tools）
        │     Content / Details / StructuredContent 同为 {component, props}
        │
        ▼
tool.result 事件（真实 kernel 校验 + 真实会话日志）
        │
        ▼
conversation.tsx → ToolRow → PluginToolRendererSlot
        │   registry.toolRenderer("open_intelligent_render", "web") → ready chunk
        ▼
web/src/plugins/chunks/open-intelligent-render.tsx
        │  openIntelligentRenderModel(result)（纯函数）
        ├─ Stat     → <Stat {...parseStatJson(props)} />（vendored 上游组件）
        ├─ 未知组件 → 可读占位「暂不支持组件「X」，当前仅支持 Stat」
        └─ 非法参数 → 可读占位「组件参数无效：<原因>」
```

## 为什么选 Stat

- 纯 JSON props（label/value/可选 detail/delta/trend/icon），无回调、无受控状态、无副作用，
  是「模型给数据、组件画」的最小可证形状；DataTable 需要更多结构，表单则需要交互回路。
- 上游 `open-intelligent-nsh` 的 `Stat` 已经是普通函数组件，语言面与 Keel 的令牌同源。

## 信任边界

- 服务端：`DisallowUnknownFields` + 枚举/非空校验，未知组件与非法 props 返回 `isError` 且
  `details.error` 保留原因；工具从不执行网络/文件副作用。
- 客户端：`parseStatJson` 只读白名单字段并校验 `IconName`，渲染器对任何非法输入只画占位，
  不抛错、不空白（render 的异常由宿主 `safeRender` 兜底，但本渲染器自己不抛）。

## 与既有契约的关系

- 插件仍是 client-builtin 的路由 + 新增 tool-renderer 两个贡献；服务端多一个 builtin 清单。
- 库存同步（`sync.ts`）遇到「enabled 但没有任何 UI 声明」的运行时行时只记录工具、不注册 UI：
  否则同 id 的客户端内置贡献会被空声明替换（#241 P3 实测回归，已加负例测试）。
- 工具行/工具家族在存在就绪渲染器时默认展开：渲染器藏在二次点击之后等于没有。

## Non-goals

- 不建 Surface Model、不解析 OpenUI Lang、不做 A2UI 适配。
- 不移植第二个组件；新增组件 = 渲染器里加一个分支，不是新协议。
- 不改 `ToolCallView` 冻结契约；渲染器只读工具结果里的 `details`。
