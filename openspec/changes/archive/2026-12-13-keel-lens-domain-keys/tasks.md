# Tasks: keel-lens-domain-keys

> Keel 侧只做目录与授权能力；Lens 的路由判定与对象级 ACL 属于 Lens 仓自己的 change。
> 本仓不新增路由、不新增表、不新增身份类型。

## 1. Permission registry

- [x] 1.1 `internal/access/keys.go`：新增五个常量与五条 `KeySpec`
      （`source.read` normal / `source.manage` high / `bid.read` normal / `bid.manage` normal /
      `report.handoff` high；全部 `RelationNone`，scope 闭集 `tenant | all`）。
      验证：`go test ./internal/access`，包 init 的 `SelfCheck` 通过。
- [x] 1.2 确认超级管理员短路与普通账号 grant 路径无需改动：`Authorize` 先于 grant 读取短路
      超管；`accesswire.Bridge.Effective`、`cmd/keel/owner_bot.go` 与 `allKeysAt(ScopeTenant)`
      枚举 registry，种子预设与 Owner Bot Harness 自动跟随。
      验证：`TestLensDomainKeysFollowTheGrantModel`（超管 allow/all；普通账号 missing_grant；
      逐键不连带；组授权可用；Bot Harness 仍收窄）。

## 2. Test coverage

- [x] 2.1 `internal/access/keys_test.go`：`TestRegistryCoversAcceptanceSurface` 补五个新键
      （目录 61 → 66）；新增 `TestLensDomainKeysAreTenantLevelProductActions` 钉住五键的
      domain / display name / risk / 无 relation / scope 闭集；`TestReportKeysAreTenantLevelProductActions`
      扩到四个报告键（含 `report.handoff` 的 high），`TestCatalogStartsWithReviewedRiskLevels`
      钉住 `source.manage` 与 `report.handoff` 为 high。
      验证：`go test ./internal/access -run 'TestRegistry|TestReport|TestLens|TestCatalog'`。
- [x] 2.2 `internal/access/authorize_test.go`：报告键集合扩为四个；新增
      `read does not imply sign-off, publish or handoff`、`publish does not imply handoff`；
      新增 `TestLensDomainKeysFollowTheGrantModel`（超管、未授予、逐键授予不连带其它键、
      反向（`session.read` / `report.read` / `report.signoff` / `report.publish` 授予后五键仍
      `missing_grant`）、组授权与 Bot Harness 收窄）。
      验证：同包测试通过。
- [x] 2.3 `internal/access/coverage_test.go`：`TestReportKeysAreUnusedWarningsNotFailures` 纳入
      `report.handoff` 与四个 source/bid 键（`source.read` / `source.manage` / `bid.read` /
      `bid.manage`），证明 Keel 路由目录没有这些键时 gate 仍 `OK()`，只出现在 `UnusedKeys`
      （警告）。未删除或放宽既有 unused-key 测试。
      验证：该测试通过。

## 3. Display catalog and docs

- [x] 3.1 `web/src/data/permission-catalog.ts`：加入五条 `spec(...)` 与 `source` / `bid`
      两个 domain 标题；目录规模 61 → 66。
- [x] 3.2 `web/locales/{zh-CN,en}.json`：新增五条 `identity.capability.*` 与
      `identity.domain.{source,bid}`；zh/en 66/66 键与文案一一对齐。
- [x] 3.3 `web/src/screens/books/books.tui.test.tsx`：超管「全部能力」规模断言 61 → 66。
- [x] 3.4 `docs/HARNESS.md`：新增「Lens 域权限键」小节，记录五键表、风险/scope 理由、五键与
      既有报告键互不蕴含、以及 `bid.read` 的导出纯读契约（export/analysis GET 不得落库，
      未分析项目的导出由 Lens 返回 404/409）；报告键小节注明第四个键 `report.handoff` 的位置。
- [x] 3.5 复核 P1 修复（契约文档）：proposal / design / spec delta 同步 `bid.read` 纯读口径，
      spec delta 增 `只读标书不含分析写入副作用（Lens 侧义务）` scenario；未改键名/风险、
      未加 Keel 路由。

## 4. Verification gates

- [x] 4.1 `gofmt -l .` 无输出；`go vet ./...` 通过。
- [x] 4.2 `go test ./internal/access ./cmd/keel ./internal/accessgate ./internal/toolsurface
      ./internal/accesswire ./internal/httpapi ./internal/harnessapi`
      通过（无 `KEEL_TEST_DSN` 时 PG 套件按既有约定 skip）；`go test -p 1 ./...` 全仓通过。
- [x] 4.3 `openspec validate --strict keel-lens-domain-keys` 通过；`openspec validate --all --strict`
      的失败集合与基线 `9b8a3f05` 完全一致（38 个既有条目，无新增）。
- [x] 4.4 Web 侧：`nsh test --target tui src/screens/books/books.tui.test.tsx` 在本机以
      nsh 0.8.0 执行（临时把 `web/nsh.json` 的 nsh-extra 放宽到 `^0.8` 以匹配本机 nsh，
      跑完已还原，未进提交）：**33 tests, 33 passed, 0 failed**，含"全部能力（66 项）"断言。
      静态核对：`permission-catalog.ts` 与 zh/en locale 66/66 键与文案一一对齐。

## Workflow follow-up

- 合并后归档到 `openspec/specs/identity-access/spec.md`。
- Lens 侧另立 change，把这些键映射进 `apps/lens-web/src/data/capabilities.ts` 与相应路由判定。
