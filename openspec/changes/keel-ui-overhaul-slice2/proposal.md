# Proposal: keel-ui-overhaul-slice2

> Issue #228 · 2026-12-17 · Keel Studio Slice 2：对话正文、审批板与忙碌输入条。
> 本 change 是 #228 整体升级的第二片，不替代或归档 `keel-ui-overhaul-v2`。

## Why

Slice 1 已把外壳、工作列、欢迎页与输入面统一到 `design/UI-V3.md` 的
Keel Studio 方向，但对话正文仍是升级前的中文硬编码表面：`web/src/screens/messages.tsx`
的工具组、推理块、回合状态、失败横幅、离线横幅、审批卡与队列卡全部写死中文；
`model-picker.tsx` 的 a11y 与空态（`选择模型` / `模型未设置`）同样未迁移。
英文环境下读者在工作区看到英文外壳，进入对话却切换到中文，审批决策板也缺少统一的
状态层级与五态设计。Issue #228 的 P2 还记录了英文单复数、503 前缀重复、390 欢迎
主句孤字、欢迎输入面底部 inset、加载骨架非行形与证据元数据等问题。

## What Changes

- **对话正文层级**：消息头（Keel 标识 + 回合序号 + 时间/状态）、用户消息、助手正文、
  工作段头、推理块、工具族/工具行、运行摘要形成稳定层级；工作段内容加一条“工具活动脊”
  （左 2px 装饰竖轨，无阶段节点），把推理与工具证据收在正文旁边而不是与答案争主次。
- **工具组与推理块**：工具组摘要行读取 locale（数量、失败、未完成、家族名与家族明细），
  展开后的结果/参数层级沿用 kit；推理块按运行/已结算/未知时长读取 locale，中文保持既有字面。
- **审批决策板**：`ApprovalCard` 改为有边界的决策面板（16px 圆角、1px 边框、16px 内边距），
  统一标题/问题/倒计时/选项/备注输入/跳过/已答回执层级；忙碌等待用 warning 语汇，
  已确认用中性成功回执；补齐 loading（提交中）、empty（批量题说明）、error（超时）、
  permission（只读/冻结）、success（已确认）五态。
- **忙碌输入条**：窄输入面的两行工具条继续收口；Stop 从实心红降为次级 outline，Send 保持
  唯一实心主按钮；附件与 Queue/Guide 在左，提示在中间，Stop+Send 在右且不越出输入面。
- **模型选择器**：`model-picker.tsx` 的 chip、a11y、空态、错误卡片、恢复默认、租户默认、
  跨 surface 确认全部走 `t()`；空态/加载/错误/权限语义具备标题、说明与下一步。
- **本地化补齐**：对话正文、工具组、审批卡、命令调用行、队列/引导卡、回合失败与离线面
  的可见文案进入 `web/locales/{zh-CN,en}.json`；中文保持既有字面，英文完整；时间戳、
  工具家族与模型事实使用 locale。
- **#228 P2**：英文单复数（`status.tools.value` / `deliverable.count` /
  `work.bots.groupCount` / `composer.queueCount`）、503 前缀去重、390 英文欢迎主句换行、
  欢迎态输入面底部 inset 与会话态一致、工作列/对话加载骨架同形、证据脚本记录真实
  base/before 包元数据。
- **不做**：1280 权限态双工作列是基线既有问题（Slice 1 ABC 与 Owner 记录），仍 out-of-scope；
  设置首页、Board、Bots/Teams 内容页不在本 slice。

## Capabilities

### Modified Capabilities

- `ui-craft`：对话正文层级、工具活动脊、审批决策板与五态。
- `localization`：对话/审批/模型选择器双语一致。
- `app-shell`：忙碌输入条层级、欢迎输入面底部 inset、行形加载骨架。
- `error-surface`：503 用户前缀不重复。

## Impact

- `web/src/screens/messages.tsx`、`web/src/screens/composer.tsx`、
  `web/src/screens/model-picker.tsx`、`web/src/screens/conversation.tsx`、
  `web/src/screens/work-navigation.tsx`、`web/src/screens/session-status-pane.tsx`、
  `web/src/screens/command-invocation.tsx`、`web/App.tsx`。
- `web/src/data/wire.ts`、`web/src/data/model-catalog.ts`、`web/src/data/commands.ts`、
  `web/src/data/http.ts`、`web/src/ui/turn-error.ts`、`web/src/screens/tool-families.ts`、
  `web/src/surfaces/registry.ts`、`web/src/ui/kit/layout/composer-dock.tsx`。
- `web/locales/en.json`、`web/locales/zh-CN.json`。
- 测试：对话/审批/模型选择器/时间/工具家族/503 的新增或 locale pin；不删既有断言。
- API/schema/migration：**无**；不新增后端接口，不改 DB。
- 证据：`openspec/changes/keel-ui-overhaul-slice2/evidence/` 脚本生成 before/after
  1280×900 / 390×844 × dark/light、五态、zh/en 与 per-file audit。
- 上线：主线程把 PR 构建产物部署到 alpha 预览并安排独立 A/B/C + vision 复核。

## Acceptance

- `cd web && nsh check`、`cd web/kit && nsh check && nsh test`、kit lints 通过。
- 相关 `nsh test --target tui` 与 `nsh test --target web` 文件通过。
- `openspec validate keel-ui-overhaul-slice2 --strict` 通过；`git diff --check` 干净。
- 打包产物 1280/390 × dark/light before/after 截图、五态、zh/en 覆盖；
  `UNCOVERED=0`；console/page 错误 0；横向溢出 0；HTML 报告由脚本生成。
