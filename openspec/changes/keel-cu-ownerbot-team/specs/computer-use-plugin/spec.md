# computer-use-plugin

## ADDED Requirements

### Requirement: Desk 作为唯一 CU 执行核适配现有 sidecar

Keel 已有的官方 `keel.computer-use` sidecar（`computer_use`/`computer_capabilities`/`computer_status`/`computer_grant`，`computer-adapter/0.1` CLI 契约）MUST 继续是唯一 CU 工具面。Desk SHALL 提供 `computer-adapter/0.1` 兼容的本地 CLI/适配器（内部调用 Desk 本地 CU API），通过 `KEEL_CU_BIN`/`KEEL_CU_ARGS` 被现有 sidecar 调用；MUST NOT 新增第二个 Desk 专用 CU 工具桥或改变既有工具名/信封语义。旧参考执行核 `fde2e-cu` 的切换/回滚流程 MUST 写入文档并测试（迁移失败可切回）。

#### Scenario: Captain 只看到一套 CU 工具

- **GIVEN** 部署同时存在旧 `fde2e-cu` 参考 CLI 与 Desk 适配器
- **WHEN** 配置 `KEEL_CU_BIN` 指向 Desk 适配器并启动
- **THEN** 模型面只出现既有 `keel_computer-use_*` 工具
- **AND** 不出现第二个 Desk 专用工具名

#### Scenario: ActionReply 原样透传与回滚

- **WHEN** Desk 适配器返回 `ok:true`/`ok:false` 的 ActionReply
- **THEN** sidecar 保持信封逐字不变、截图只留路径
- **AND** 将 `KEEL_CU_BIN` 切回 `fde2e-cu` 后原有探针/命令仍可工作
