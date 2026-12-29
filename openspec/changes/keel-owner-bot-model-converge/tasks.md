# Tasks: keel-owner-bot-model-converge

> Issue #714. 全部验收命令见每项；合并前全绿。

## 1. Settings 写入收敛

- [x] 1.1 `harnessapi.Config` 新增可选 `ModelSettingsApplied func(ctx, tenantID)`
      （`internal/harnessapi/api.go`）。
- [x] 1.2 `applyModelSettings` 仅在存储+`ApplyModels` 成功后调用
      `notifyModelSettingsApplied`；400 校验拒绝 / 422 reload 失败回滚不调用。
- [x] 1.3 `deleteModelSettings` 在 DELETE 实际清掉 override + `ApplyModels(nil)`
      成功后调用同一回调；幂等空 reset 不调用；部署文档无完整模型时回调
      no-op（不改 bot）。
- [x] 1.4 `cmd/keel/serve.go` 注入 `ModelSettingsApplied` →
      `ownerBotModelSettingsApplied`（`cmd/keel/owner_bot.go`）。
- [x] 1.5 `seededOwnerBotEligible` 抽出 boot reconcile 的 guard（archived /
      operator-managed profile / account / role 绑定 / 独立 active bot /
      super-admin / all-scope），`reconcileSeededOwnerBot` 与
      `convergeSeededOwnerBotModel` 共用。
- [x] 1.6 `convergeSeededOwnerBotModel` 只更新 `default_model`（incomplete 或
      placeholder 才替换；完整 custom 模型保留），失败只记日志不影响
      settings 结果。

## 2. 运行路径 placeholder 兜底

- [x] 2.1 `botteam.ModelRef.IsPlaceholder()`（大小写+trim 匹配 fake/fake），
      `cmd/keel.isPlaceholderModel` 委托。
- [x] 2.2 `servicehost.commandModelBinding` 对 placeholder 返回 nil，使
      `MergeSelectionDefaults` 落回 tenant default。
- [x] 2.3 真实未知 provider 仍 fail-closed（测试断言）。

## 3. 回归测试与负控

- [x] 3.1 `cmd/keel/owner_bot_model_test.go`：local-only seed fake → PUT models
      → 不重启收敛并发起 runner 到 mock vendor → 重启一致 → model-less reset
      no-op → guard 用例。
      证据：`go test ./cmd/keel -run 'TestOwnerBotModel' -count=1` 通过。
- [x] 3.2 负控（去掉 `notifyModelSettingsApplied` 的调用）：PUT 后 bot 模型
      仍为 fake/fake，测试失败（`owner_bot_model_test.go:274`）。
- [x] 3.3 `internal/servicehost/binding_test.go`：placeholder 无绑定、真实
      未知 provider 拒绝；负控（去掉 placeholder 分支）两条均失败。
- [x] 3.4 `internal/harnessapi/settings_applied_test.go`：回调仅在接受的
      PUT/DELETE 触发一次；400/422/幂等 reset 不触发。

## 4. 门禁与提交

- [x] 4.1 `gofmt -l <改动文件>` 为空；`go build ./...` 通过。
- [x] 4.2 `go test ./cmd/keel ./internal/harnessapi ./internal/servicehost
      ./internal/agent -run '<相关>' -count=1` 全绿。
- [x] 4.3 `git diff --check` 干净；`node site/scripts/check-citations.mjs`
      通过（如改到被引用行号则重指并更新 lock）。
- [x] 4.4 本地 commit（显式路径，trailer 别名 `🤖jixoai/keel@<alias>⌨️`）。
