# Tasks: keel-report-signoff-publish-permissions

> Keel 侧只做目录与授权能力；Lens 的报告状态机与报告 ACL 属于 Lens 仓自己的 change。
> 本仓不新增路由、不新增表、不新增身份类型。

## 1. Permission registry

- [x] 1.1 `internal/access/keys.go`：新增 `KeyReportSignoff` / `KeyReportPublish` 常量与两条
      `KeySpec`（domain `report`；display name `Sign off reports` / `Publish reports`；
      risk `high` / `critical`；`RelationNone`；scope 闭集 `tenant | all`）。
      验证：`go test ./internal/access`，包 init 的 `SelfCheck` 通过。
- [x] 1.2 确认超级管理员短路与普通账号 grant 路径无需改动：
      `Authorize` 先于 grant 读取短路超管；`accesswire.Bridge.Effective` 与
      `cmd/keel/owner_bot.go` 枚举 `access.Keys()/All()`，种子预设与 Owner Bot Harness 自动跟随。
      验证：`TestReportKeysFollowTheGrantModel`（超管 allow/all；普通账号 missing_grant；
      单键授予不连带；组授权可用；Bot Harness 仍收窄）。

## 2. Test coverage

- [x] 2.1 `internal/access/keys_test.go`：`TestRegistryCoversAcceptanceSurface` 补两键；
      新增 `TestReportKeysAreTenantLevelProductActions`（存在性、domain、显示名、risk、
      无 relation、scope 闭集），并把 `report.publish` 纳入 critical 风险 pin。
      验证：`go test ./internal/access -run 'TestRegistry|TestReport|TestCatalog'`。
- [x] 2.2 `internal/access/authorize_test.go`：`TestReportKeysFollowTheGrantModel` 覆盖
      超管短路、未授予拒绝、逐项授予、组授予、Harness 收窄。验证：同文件包测试通过。
- [x] 2.3 `internal/access/coverage_test.go`：`TestReportKeysAreUnusedWarningsNotFailures` 证明
      Keel 路由目录没有这两个键时 gate 仍 `OK()`，两键只出现在 `UnusedKeys`（警告）。
      验证：该测试通过，未删除或放宽既有 unused-key 测试。

## 3. Display catalog and docs

- [x] 3.1 `web/src/data/permission-catalog.ts`：加入两条 `spec(...)`（`report.signoff` high、
      `report.publish` critical，`TENANT_SCOPES`）与 `report` 域的显示顺序/图标。
- [x] 3.2 `web/locales/{zh-CN,en}.json`：新增 `identity.capability.report_signoff` /
      `identity.capability.report_publish` 文案。
- [x] 3.3 `docs/HARNESS.md`：新增「报告签核/发布权限键」小节，记录两键元数据、拆键理由、
      超管短路/逐项授予模型、无 relation 语义、unused-key 警告口径与零兼容边界。

## 4. Verification gates

- [x] 4.1 `gofmt -l .` 无输出；`go vet ./...` 通过。
- [x] 4.2 `go test ./internal/access ./cmd/keel ./internal/accessgate ./internal/toolsurface ./internal/accesswire ./internal/httpapi ./internal/harnessapi` 通过
      （无 `KEEL_TEST_DSN` 时 PG 套件按既有约定 skip）。
- [ ] 4.3 `go test ./...` 通过（同上 skip 口径）。
- 事实：本机未完整跑完 `go test ./...`。其余包全部通过；`internal/fileplugin` 的
  `TestCaptureOneHundredThousandFilesIsOneEvent`（10 万文件规模门）在 main 上即预存超时
  （默认 10 分钟 panic），该包不引用 `internal/access`，与本改动无关。CI 已覆盖全量：
  run 47817491617（head `10640fdf`，push 事件）`test`/`test-windows`/`image` 全部 success。
- [x] 4.4 `openspec validate --strict keel-report-signoff-publish-permissions` 通过。
- [ ] 4.5 Web 侧：`nsh test --target tui web/src/screens/books/books.tui.test.tsx`（或等价
      目录级）确认能力计数断言随目录增长更新；记录命令与结果。
- 事实：本机未执行。`nsh` 为 0.8.0，而 `web/nsh.json` 要求 `nsh-extra ^0.8.1`，0.8.0 拒绝
  构建；换用 0.8.1 后 Rust 依赖解析被环境代理阻断。已改用静态核对：`permission-catalog.ts`
  与 zh/en locale 的 60/60 键与文案一一对齐（目录规模断言 58→60 已随之更新）。CI 无 web 步骤。

## 归档后实证（Lens E2E，隔离实例 127.0.0.1:13765，二进制 `cf1fa4d1`）

- 超管 `lens-admin`：`isSuperAdmin=true`，`report.signoff=all`、`report.publish=all`（60 keys）。
- reviewer `lens-reviewer`：由权限组只授 `report.signoff`+tenant，`report.publish` 缺失（1 key）。
- 未授权 `lens-noaccess`：两键均缺失（0 keys）。
- 结论：拆键、超管短路、逐项授予、单键不连带在真实部署中成立；Lens E2E 已通过（PR #2
  evidence commit `3e749609`）。

## Workflow follow-up

- 归档到 `openspec/specs/identity-access/spec.md`（本 change 完成且验证通过后）。
- PR 合并后由 Lens 侧把 `report.signoff` / `report.publish` 映射进
  `apps/lens-web/src/data/capabilities.ts`（Lens 仓自己的 change）。
