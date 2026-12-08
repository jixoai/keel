# Proposal: keel-provider-bootstrap

> 立项：2026-12-07。基线：`main` @ `f67047c5`。修复 GitHub issue #55。

## Why

全新部署的 tenant models document 还没有 `selection`（或默认选择被清空回到部署文档）时，
设置页「添加 Provider」的第 3/4 步无法使用：`runProviderAddProbe` 先写一份只含 Provider
的探测草稿（`selectModel: []`），而 `PUT /v1/settings/models` 的
`Runtime.ValidateModelsDocument` 无条件要求候选文档带默认 selection。结果草稿保存直接返回

```
models document rejected: selection.modelId: a default selection is required: every run that
carries no selection of its own resolves it
```

探测请求从未发出，新部署因此**加不了第一个 Provider**。

运行时本身允许「无默认选择」的文档：`defaultSelectionIssues` 对空 selection 返回 nil，
`newModelsService` 也能正常装配；只有写路径额外收紧了。注释写明的意图是「客户端不得静默
清掉已有默认选择」，实现却把「首次建立默认选择之前的草稿」一并拒绝。

## What Changes

- **服务端写路径**：`Runtime.ValidateModelsDocument` 只在「当前 serving 文档已有默认
  selection，而候选文档没有」时返回 `selection.modelId` 拒绝；当前 serving 文档本来就没有
  默认选择时，允许候选文档继续没有 selection，跳过 `resolveActive(nil)`，摘要返回零值
  `Selection`。已有的字段级 400 语义与错误消息保持不变。
- **应用与运行期**：无 selection 的文档仍可 `ApplyModels`；带显式 selection 的 run 正常
  解析；不带 selection 的 run 仍然失败（文档没有默认可继承）。
- **Web fixture**：`validateDocument` 采用与服务端相同的「只拒绝清空已有默认」语义；
  增加测试启动参数 `fixtureNoSelection`（默认关闭），使 TUI 测试能走全新部署路径。
- **测试**：服务端单测、真实 runtime + HTTP 的 API 测试、fixture 单测与 TUI 添加 Provider
  全流程测试。
- **不做**：不新增/修改 Provider probe 协议；不保留旧字段/旧文档兼容层（alpha 零兼容）；
  不放宽「已有默认选择不得被静默清空」。`deleteProvider` 删除最后一个 Provider 时仍会被
  服务端拒绝（客户端显式清空 selection 后，候选文档与 serving 默认冲突），这是同一契约的
  既有边界，不在本 change 扩大处理；测试只钉住现状（空 providers + 空 selection 在无默认
  时合法，已有默认时拒绝），不代表本次实现了「删除最后一个 Provider 并自动回落」的产品流程。

## Capabilities

### New Capabilities

- `provider-bootstrap`: 模型配置写路径在「尚未建立默认选择」时的 bootstrap 语义，以及
  Provider 添加流程（草稿探测 → 选择模型 → 最终保存）与该语义的衔接。

## Impact

- 代码：`internal/servicehost/host.go`（`ValidateModelsDocument`）、
  `web/src/data/fixture.ts`、`web/src/data/store.ts`。
- 测试：`internal/servicehost/modelsettings_test.go`、
  `internal/harnessapi/provider_bootstrap_test.go`（真实 runtime + HTTP）、
  `web/src/data/fixture-settings.test.ts`、
  `web/src/screens/settings-provider-add.test.tsx`。
- 契约：`PUT /v1/settings/models` 在「当前无默认 + 候选取空」时由 400 变为 200（零值
  selection 摘要）；`POST /v1/providers/{id}/test` 在草稿应用后可正常执行。已有默认被清空
  时仍为 400 `selection.modelId`。
