# Spec delta: nsh-toolchain（keel-nsh-0.9）

## ADDED Requirements

### Requirement: NSH 工具链固定到具体 release

客户端的构建与发布 MUST 把 NSH 固定到具体 release（`v0.9.0`），MUST NOT 跟随 nightly。发布
workflow 的每个构建 job MUST 通过官方 `native-shell/setup-nsh@v1` 的 `with: version` 安装同一
版本（不使用已删除的 `NSH_VERSION` / curl 安装），并在安装后断言解析出的版本恰为 `0.9.0`；
native 缓存键 MUST 随工具链版本换代，Rust 工具链 MUST 在本地打包脚本与 workflow 中固定到同一版本。

#### Scenario: 两个 release job 同一 pin
- **WHEN** 检查 `.github/workflows/release.yml`
- **THEN** `native-macos` 与 `web-client` 两个 job 都用 `uses: native-shell/setup-nsh@v1` +
  `with: version: v0.9.0` 安装 NSH
- **AND** 两个 job 都在安装后断言 action 输出 `version` 等于 `0.9.0`
- **AND** native 缓存键含 `0.9.0` 与固定的 Rust 版本

#### Scenario: 拒绝错版本
- **WHEN** 用非 0.9.x 的 nsh 运行 `scripts/package-{web,native,native-windows}.sh`
- **THEN** 脚本以明确的版本错误退出，不产出半套产物

### Requirement: 0.9 破坏性变更在客户端内消化

客户端 MUST 处理 0.9 中影响它的破坏性变更，MUST NOT 依赖 0.8 的旧名或旧字段：RichEditor 的
`listMarker` 样式键 MUST 写为 `bulletMarker` / `orderedMarker`；`nsh.json` MUST NOT 依赖
`window.defaultVisible`。不适用于本仓的 Rust 侧重命名 MUST 在 change 中说明理由，而不是静默跳过。

#### Scenario: 编辑器列表标记仍有样式
- **WHEN** Composer 的 RichEditor 渲染项目符号或编号列表
- **THEN** 两类标记都按 `bulletMarker` / `orderedMarker` 得到样式，`nsh check` 无诊断

#### Scenario: 无 Rust 侧迁移对象
- **WHEN** 仓内不存在 Rust crate
- **THEN** Rust API 重命名与结构字段变更不产生代码改动，且该结论记录在 change 与 `web/README.md`

### Requirement: 已知上游与 CI 缺口显式记录

未实际运行的目标 MUST 在 change 与 PR 正文中列为未验证，MUST NOT 由其它目标的绿灯推断。
被上游缺陷阻塞的测试套件 MUST 记录精确错误与受影响的目标，同时记录替代验证（打包/浏览器加载）
是否通过。

#### Scenario: web-target 测试被上游阻塞
- **WHEN** 在 0.9.0 上运行 `nsh test --target web`
- **THEN** 记录 `nsh-testing` 的 wasm 编译错误
  （`error[E0599]: &screen::Screen is not an iterator`，`nsh-testing-0.9.0/src/screen.rs:2789`）
- **AND** 记录 `nsh package --target web` 不受影响（不编译 `nsh-testing`）及其浏览器加载结果

#### Scenario: 未在本机运行的发布目标
- **WHEN** 只有部分平台在本机完成打包
- **THEN** 其余平台明确标记为「仅 CI / 未验证」
- **AND** 这些目标 MUST 在 `release.yml` 的构建 job 为绿（不是本机打包）；`release.yml` 只由
  `v*` tag 或要求 `tag` 的 `workflow_dispatch` 触发，dispatch 也直接发布，因此没有
  「不发布的 dry run」这种解除方式
- **AND** 未绿即不发布，且不得写成已验证，也不得由其它平台的绿灯推断
