# nsh-toolchain delta (keel-nsh-010)

## ADDED Requirements

### Requirement: NSH 工具链固定到具体 release（当前 0.11.0）

客户端的构建与发布 MUST 把 NSH 固定到具体 release，MUST NOT 跟随 nightly 或浮动
minor。T0 基线为 `v0.10.0`；PR #527 曾升到 `v0.10.1`，现由 PR `chore/sg-v2.3.0-bump`
升到现行 pin `v0.11.0`。发布
workflow 的每个构建 job MUST 通过官方 `native-shell/setup-nsh@v1` 的
`with: version` 安装同一版本，并在安装后断言解析出的版本恰为 `0.11.0`；CI 与 release 的
NSH 缓存键 MUST 随工具链版本换代。`web/nsh.json` 的 `nsh-extra` MUST 锁定到与 CLI 同版本的
`^0.11.0`，`web/nsh.lock` MUST 记录 0.11.0 的 checksum 与目录（`sha256-be71f8d9…`, `dir: nsh-extra/0.11.0`）。

#### Scenario: CI 与 release 同一 pin

- **WHEN** 检查 `.github/workflows/ci.yml` 与 `.github/workflows/release.yml`
- **THEN** 每个安装 NSH 的 job 都用 `native-shell/setup-nsh@v1` + `with: version: v0.11.0`
- **AND** 每个 job 都在安装后断言 action 输出 `version` 等于 `0.11.0`
- **AND** CI 的 `nsh-web-tests-*` 与 release 的 `nsh-native-*` 缓存键含 `0.11.0`

#### Scenario: 打包脚本拒绝错版本

- **WHEN** 用非 0.10.x 的 nsh 运行 `scripts/package-web.sh`、`scripts/package-native.sh`
  或 `scripts/native-client-package`
- **THEN** 脚本以明确的版本错误退出，不产出半套产物

#### Scenario: nshm 与 CLI 同版本

- **WHEN** 读取 `web/nsh.json` 与 `web/nsh.lock`
- **THEN** `nsh-extra` 的要求是 `^0.11.0`
- **AND** lock 记录 `version: 0.11.0`、对应的 `sha256-…` checksum 与 `dir: nsh-extra/0.11.0`

### Requirement: 0.10 破坏性变更在客户端内消化

客户端 MUST 处理 0.10 中会影响它的破坏性变更，MUST NOT 依赖 0.9 的旧行为或旧字段。
`nsh package --target macos` 在 0.10 只在 `--sign` 时签名（更新包只在应用配置了 `updater`
时才是发布物），因此打包脚本 MUST 传 `--sign -` 以保留原来的 ad-hoc 签名。`Combobox`/`Slider`
组件 ref、wgpu/updater/package Rust API 等不适用于本仓的变更 MUST 在 change 或
`web/README.md` 记录理由，而不是静默跳过。

#### Scenario: macOS 包保留 ad-hoc 签名

- **WHEN** `scripts/package-native.sh` 调用 `nsh package --target macos`
- **THEN** 命令带 `--sign -`
- **AND** 产物包含 `Keel.app`，`codesign -dv` 可见 ad-hoc 签名
- **AND** 本仓未配置 `updater`，不把「更新包存在」当作本仓验收条件

#### Scenario: 不适用的 Rust 侧变更

- **WHEN** 仓内不存在 Rust crate
- **THEN** wgpu/updater/package 的 Rust API 变更不产生代码改动
- **AND** 该结论记录在 change 与 `web/README.md`

#### Scenario: 主题与 ref 变更不静默

- **WHEN** 审查 0.10 的主题步骤令牌与 `Combobox`/`Slider` 组件 ref
- **THEN** 记录本仓未定义 `radius-*`/`text-*` 步骤令牌、未使用这两个组件的 `focus()` ref
- **AND** 完整套件与 `nsh check` 作为回归门

### Requirement: nsh-testing wasm32 临时补丁已删除

客户端 MUST NOT 在 CI 或本地测试前改写 cargo registry。0.10.0 已包含上游
longbridge/nsh#5115 的 `nsh-testing` wasm32 修复，临时补丁脚本与所有调用 MUST 删除；
web target 测试 MUST 从干净的 cargo 缓存可复现。

#### Scenario: 无补丁的 web target 测试

- **WHEN** 在 0.10.0 上运行 `nsh test --target web src/screens/board/board.web.test.tsx`
- **THEN** 不运行 `scripts/patch-nsh-testing-wasm.mjs`（该文件已不存在）
- **AND** 测试通过，冷 cargo 缓存也不出现 `Screen::chain` 的 E0599

#### Scenario: 文档不再引用临时补丁

- **WHEN** 搜索 `patch-nsh-testing`
- **THEN** 仓库中没有该脚本或调用
- **AND** 相关说明只保留「fixed in nsh 0.10.0」的历史结论

### Requirement: T1–T4 计划不得冒充已交付

本 change MUST 把 T1–T4 记为后续工作，MUST NOT 把计划中的用户可见能力写成已实现。
T3 的 Android 体验 TODO MUST 收口到一个 tracking issue；T1–T4 的每一项 MUST 有 owner 价值、
影响文件/模块、破坏风险、前置、验证门与切片大小。

#### Scenario: 本 change 只交付 T0

- **WHEN** 检查本 change 的 tasks 与 PR 正文
- **THEN** T0 的验证门有实际命令与结果
- **AND** T1–T4 的任务保持未完成，PR 明确写「计划，不是实现」

#### Scenario: Android 只收口

- **WHEN** 检查 T3
- **THEN** 存在一个链接 #423 的 Android tracking issue
- **AND** 本 change 没有新增 Android 宿主代码或声称 Android 已验证

#### Scenario: 每项计划可被独立立项

- **WHEN** 阅读 `design.md` 的 T1–T4 表
- **THEN** 每一项都有 owner 价值、影响面、破坏风险、前置、验证门与切片大小
- **AND** 需要原生平台或上游 API 的项明确写出阻塞条件，不用前端假实现替代
