# Proposal: keel-owner-bot-model-converge

> Issue: [jixoai/keel#714](https://github.com/jixoai/keel/issues/714) (P1).
> Baseline: `origin/main` @ `5a416cc54`.
>
> Owner 2026-12-29 反馈「配置了 Provider，结果根本工作不了」。根因：
> 本地零配置首次启动把 Owner Bot 的 `default_model` seed 成占位
> `fake/fake`（`cmd/keel/owner_bot.go:537-563`），而 Settings 写入路径
> `internal/harnessapi/settings.go:326-356 applyModelSettings` 只
> `ApplyModels`、不重对 Owner Bot；重对逻辑 `reconcileSeededOwnerBot` 只在
> boot 跑一次（`cmd/keel/serve.go:3345`）。运行路径
> `internal/agent/runner.go:881` 把 Bot 默认模型并入输入后 resolver 报
> `modelcfg: fake is not executable: providerId: unknown provider "fake"`。

## Why

- 「先启动、后配 Provider」的实例永远停在 fake/fake：Settings 已保存
  aiweb/group/deepseek-v4.1-flash-1214 且 executable，但 9 次 run 全部以
  unknown provider "fake" 失败（2026-12-29 本机 0.38.0 实例实查）。
- 重启只是临时绕过；用户按 Settings 界面操作后的正常预期是「保存即生效」。
- 同时运行路径把占位 `fake/fake` 当作真实模型绑定去解析，违背了占位
  「仅证明可见性、不是可执行模型」的语义（owner-bot spec 已写
  placeholder 不是 durable identity）。

## What Changes

### 1. Settings 写入/重置后收敛 seeded Owner Bot（主修复）

- `internal/harnessapi` 新增可选回调 seam
  `Config.ModelSettingsApplied func(ctx, tenantID)`：仅在 PUT 存储+应用成功
  或 DELETE 实际清掉 override 并应用成功后调用一次；校验拒绝、reload 失败
  回滚、幂等空 reset 不调用；回调无 error 返回，失败不影响已接受的 settings。
- `cmd/keel/serve.go` 注入该回调 → `ownerBotModelSettingsApplied`：
  复用 boot 的 `seededOwnerBotEligible` guard（确定性的 Profile/Account/Role、
  非 archived、独立 active bot 账号、无 super-admin/all-scope）与占位替换
  规则（仅 incomplete 或 `fake/fake` 才替换；操作者选定的完整模型保留），
  只更新 `default_model` 一列，不重写 tools/role/身份事实。
- 解析 reconcile actor：local-only 用 `opts.LocalAdmin.AccountID`，否则取
  `firstSuperAdminAccount`；无 actor 或无 seeded row 为 no-op。
- 重置（DELETE → ApplyModels(nil)）走同一回调：若部署文档此时无完整默认
  模型则 no-op（保留原行，不把 bot 改坏）；若部署文档重新提供可执行默认
  模型（例如初始有部署文档或 reset 回到有模型的部署文档），则收敛到该
  模型。

### 2. 运行路径 placeholder 兜底（第二道防线）

- `commandModelBinding`（`internal/servicehost/binding.go`）把
  `fake/fake` 视为「无绑定」返回 nil，使 `MergeSelectionDefaults` 让
  tenant default（`modelsService.Resolve` 的 `m.selection`）生效。
- 只有 placeholder 被吞掉：真实未知 provider 的完整选择仍 fail-closed。
- `botteam.ModelRef.IsPlaceholder()` 抽为 domain 方法，`cmd/keel` 的
  `isPlaceholderModel` 委托它，避免两处大小写/trim 规则漂移。

### 3. 回归覆盖

- `cmd/keel/owner_bot_model_test.go`：SQLite + 真实 `servicehost` runtime +
  真实 `harnessapi` 设置端点，local-only seed fake → PUT models → 不重启
  即收敛并发起真实 runner 到达 mock vendor（断言 model id）；重启（从
  stored override 重新 boot）一致；model-less reset no-op；guard 用例
  （operator-managed、archived、complete custom model、model-less runtime）。
- `internal/servicehost/binding_test.go`：placeholder 绑定无效果、真实未知
  provider 仍拒绝。
- `internal/harnessapi/settings_applied_test.go`：回调只在校验通过的
  PUT/DELETE 触发，400/422/幂等 reset 不触发。

## Capabilities

### Modified Capabilities

- `owner-bot`：占位模型下的 seeded Owner Bot 在 Settings 写入/重置应用后
  立即收敛（不重启），guard 与 boot reconcile 一致一致。
- `provider-bootstrap`：新增「default selection 应用后收敛 seeded identity」
  行为契约。

## Impact

- `internal/harnessapi/api.go`、`internal/harnessapi/settings.go`。
- `internal/servicehost/binding.go`、`internal/botteam/botteam.go`。
- `cmd/keel/owner_bot.go`、`cmd/keel/serve.go`。
- 新增测试：`cmd/keel/owner_bot_model_test.go`、
  `internal/harnessapi/settings_applied_test.go`；扩展
  `internal/servicehost/binding_test.go`。
- 不改变任何 wire 契约、stored models 文档格式、默认模型解析规则或
  `reconcileSeededOwnerBot` 的 guard；现有 boot 行为不变。
