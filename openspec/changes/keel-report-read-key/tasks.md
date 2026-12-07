# Tasks: keel-report-read-key

> Keel 侧只做目录与授权能力；Lens 的报告读取与报告 ACL 属于 Lens 仓自己的 change。
> 本仓不新增路由、不新增表、不新增身份类型。

## 1. Permission registry

- [x] 1.1 `internal/access/keys.go`：新增 `KeyReportRead = "report.read"` 常量与一条 `KeySpec`
      （domain `report`；display name `Read reports`；risk `normal`；`RelationNone`；
      scope 闭集 `tenant | all`）。
      验证：`go test ./internal/access`，包 init 的 `SelfCheck` 通过。
- [x] 1.2 确认超级管理员短路与普通账号 grant 路径无需改动：
      `Authorize` 先于 grant 读取短路超管；`accesswire.Bridge.Effective` 与
      `cmd/keel/owner_bot.go` 枚举 `access.Keys()/All()`，种子预设与 Owner Bot Harness 自动跟随。
      验证：`TestReportKeysFollowTheGrantModel`（超管 allow/all；普通账号 missing_grant；
      单键授予不连带；组授权可用；Bot Harness 仍收窄）。

## 2. Test coverage

- [x] 2.1 `internal/access/keys_test.go`：`TestRegistryCoversAcceptanceSurface` 补新键（61 键）；
      扩展 `TestReportKeysAreTenantLevelProductActions` 到三个键（含 read 的 normal risk）。
      验证：`go test ./internal/access -run 'TestRegistry|TestReport|TestCatalog'`。
- [x] 2.2 `internal/access/authorize_test.go`：报告键集合扩为三键；新增
      `read does not imply sign-off or publish` 子用例，并让「单键授予」用例覆盖 read。
      验证：同包测试通过。
- [x] 2.3 `internal/access/coverage_test.go`：`TestReportKeysAreUnusedWarningsNotFailures` 扩到三键，
      证明 Keel 路由目录没有这些键时 gate 仍 `OK()`，只出现在 `UnusedKeys`（警告）。
      验证：该测试通过，未删除或放宽既有 unused-key 测试。

## 3. Display catalog and docs

- [x] 3.1 `web/src/data/permission-catalog.ts`：加入 `spec("report.read", "查看报告", "normal", TENANT_SCOPES)`
      并更新注释；目录规模 60 → 61。
- [x] 3.2 `web/locales/{zh-CN,en}.json`：新增 `identity.capability.report_read`
      （`查看报告` / `Read reports`）。
- [x] 3.3 `web/src/screens/books/books.tui.test.tsx`：超管「全部能力」规模断言 60 → 61。
- [x] 3.4 `docs/HARNESS.md`：报告键小节从两键扩为三键，记录 read 语义与三键独立性。

## 4. Verification gates

- [x] 4.1 `gofmt -l .` 无输出；`go vet ./...` 通过。
- [x] 4.2 `go test ./internal/access ./cmd/keel ./internal/accessgate ./internal/toolsurface ./internal/accesswire ./internal/httpapi ./internal/harnessapi`
      通过（无 `KEEL_TEST_DSN` 时 PG 套件按既有约定 skip）。
- [x] 4.3 `openspec validate --strict keel-report-read-key` 通过。
- [ ] 4.4 Web 侧：`nsh test --target tui` 未在本机执行（本机 nsh 早于 `web/nsh.json`
      要求的 `nsh-extra ^0.8.1`）。已做静态核对：`permission-catalog.ts` 与 zh/en locale
      61/61 键与文案一一对齐，目录规模断言 58→60→61 已随之更新。CI 无 web 步骤。

## Workflow follow-up

- 合并后归档到 `openspec/specs/identity-access/spec.md`。
- Lens 侧另立 change，把 `report.read` 映射进 `apps/lens-web/src/data/capabilities.ts`。
