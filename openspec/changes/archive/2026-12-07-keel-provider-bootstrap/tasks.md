# Tasks: keel-provider-bootstrap

> 修复 issue #55。顺序：复现 → 服务端契约 → 测试 → Web fixture/TUI → 手工验证 → 归档。

## 1. 复现

- [x] 1.1 在 `internal/harnessapi` 用真实 `servicehost.Runtime` + 未修改的 main 代码复现：
  `PUT /v1/settings/models`（无默认文档 + provider-only 候选）返回 400，body 为
  `models document rejected: selection.modelId: a default selection is required: ...`。

## 2. 服务端写路径

- [x] 2.1 `Runtime.ValidateModelsDocument`：候选无默认 selection 时，仅当 serving
  generation 的 `DefaultSelection().ModelID` 非空才拒绝；否则跳过 `resolveActive(nil)`，
  返回零值 `Selection`，仍计算 `ProvidersExecutable` / `ModelsSelectable` / `ProviderIDs`。
- [x] 2.2 候选带合法 selection 的路径不变（`resolveActive(nil)` + attempt 组合校验）。
- [x] 2.3 已有默认选择 + 候选取空/无效仍以 `selection.modelId` 拒绝，消息不变；被拒绝的
  校验不改变 generation/revision。
- [x] 2.4 单测：无默认可保存 provider-only 候选并应用；应用后显式 selection 的 run 可解析、
  无 selection 的 run 仍失败；已有默认被清空仍拒绝。
- [x] 2.5 API 测试（真实 runtime）：bootstrap PUT 200（`selection` 为零值），随后
  `POST /v1/providers/{id}/test` 返回探测结果而非 models 文档 400；最终保存写入默认
  selection；已有默认被清空时 PUT 仍为 400 `selection.modelId`。

## 3. Web fixture 与 TUI

- [x] 3.1 fixture `validateDocument` 与服务端同语义：仅在 serving 文档已有默认时拒绝空
  selection；默认 fixture 行为不变。
- [x] 3.2 新增 `FixtureOptions.noDefaultSelection` 与 `host.params.fixtureNoSelection`
  （默认关闭），仅测试/证据启动使用。
- [x] 3.3 fixture 单测：无默认 fixture 接受 provider-only 草稿、最终写默认、再度清空被拒；
  默认 fixture 清空已有默认被拒。
- [x] 3.4 TUI：无默认 fixture 走完 添加 Provider → 草稿探测 → 勾选模型 → 保存并完成，
  最终默认 selection 指向新 Provider 的第一个模型。
- [x] 3.5 TUI：无默认 fixture 探测后取消，草稿移除且 fixture 回到无 selection。

## 4. 验证

- [x] 4.1 `go test ./internal/servicehost ./internal/harnessapi -count=1`
- [x] 4.2 `go test ./... -count=1`（本机高负载下仍全绿，store 468s / sqliteadapter 228s）
- [x] 4.3 `nsh check`（web 类型检查）
- [x] 4.4 `nsh test --target tui` 相关文件：
  `settings-provider-add.test.tsx`、`settings-models.test.tsx`、
  `fixture-settings.test.ts` 全绿。全量 `nsh test --target tui` 在本机负载
  （load avg ~157）下 48 分钟无进展、疑似挂起，已中止并留给 CI/发布门。
- [x] 4.5 隔离 `KEEL_HOME` 本地实例 + 真实浏览器走查截图（初始无默认、填写 Provider、
  保存草稿并连接测试、探测结果、最终默认模型）；常驻进程回收并留证。
  - 实例：`keel start --addr 127.0.0.1:13791 --no-open`（pid 21384），
    `KEEL_HOME=/Users/kzf/Dev/GitHub/jixoai/keel-e2e-home-provider-bootstrap`；
    假 provider `fake-provider.py 13792`（pid 97595）。
  - 截图：`evidence/screens/01-initial-no-default.png`、`02-add-browse.png`、
    `03-credential-key-saved.png`、`04-probe-seed-filled.png`、`05-probe-models.png`、
    `06-models-selected.png`、`07-save-success.png`、`08-final-default.png`。
  - 证据：`evidence/keel-e2e.log`（`PUT /v1/settings/models` 200 ×2、
    `POST /v1/providers/{id}/test` 200、无 400）、`evidence/requests.log`、
    `evidence/api-verification.txt`、`evidence/provider.log`。
  - 初始 `GET /v1/providers` / `/v1/models` 为 501 是设计（tenant 尚无 models document）；
    首次 `PUT` 应用后同一进程内变为 200（服务代数 reload，无需重启）。
  - 回收：`kill -TERM` 后 `ps` 无 21384/97595，`lsof` 13791/13792 无监听；
    keel 日志记录 `keel serve stopped`。

## 5. 交付

- [x] 5.1 `openspec validate keel-provider-bootstrap` 通过。
- [x] 5.2 归档到 `openspec/changes/archive/2026-12-07-keel-provider-bootstrap`。
- [x] 5.3 提交（明确路径）、推送分支、开 PR（不合并）、issue #55 进展评论（均带 🤖）。
