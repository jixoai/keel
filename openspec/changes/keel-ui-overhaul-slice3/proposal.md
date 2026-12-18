# Proposal: keel-ui-overhaul-slice3

> Issue #228 · 2026-12-18 · Keel Studio Slice 3：Board / Bots / Teams / 设置内容页 / 插件 / 登录。
> 本 change 是 #228 整体升级的第三片；`keel-ui-overhaul-v2` 与 `keel-ui-overhaul-slice2` 保持归档不动。
> Owner 裁决：#381 设置首页保持基线（不重排/去重/网格），本 change 只改设置内容页。

## Why

Slice 1–2 已统一外壳、工作列、欢迎/输入面、对话正文与审批板，但管理与认证面仍是升级前的形态：

- Board 首屏工具层（视图 tabs、通道上下文、主/子状态 tabs、五个筛选）在 1280 占满上半屏，
  390 首屏三行筛选之后才行条目；行内 ID/状态/元信息在 390 换行到 3–4 行，节奏不稳。
- Bots/Teams 表格把裸 Bot/Team ID 放进主列副行，「最近活动/最近运行」常驻空列并附一整段
  解释；Teams 全部文案仍是中文硬编码。
- 设置内容页（模型/密钥/插件）、独立插件页与登录门的可见文案大量硬编码中文；加载/空/错/
  权限/成功五态虽存在，但层级与下一步动作不统一，390 触控目标不一致。
- Slice 2 遗留：审批已答态没有审批人与时间（wire 已带 `answeredAt` 与
  `answer.answeredBy`，客户端未解析）；390 审批 Pause/Details 触控小于 44px；
  390 英文命令面板占位被截断；审批板在右侧状态栏打开时约 288px 宽；#473 的 390 长会话
  消息顶进表头（基线既有）仍是已知缺陷，该浏览器用例继续排除在 CI 门外。

## What Changes

- **Board 工具层收敛**：视图切换与通道上下文收进头部单一工具带；主状态 tabs 与子状态
  chips 保持一行节奏（390 可换行但不堆第三层）；筛选在桌面保持一行、390 进入 BottomSheet。
  队列行在 390 改为「标题主行 + 状态/ID 次行 + 紧凑元信息」，行高与触控 ≥44px；
  任务详情把「问题/事实/负责人/租约/动作」分成稳定层级，长文本先给摘要。
- **Bots / Teams 去噪**：主列只保留名字与一句可扫读副行（去掉裸 UUID）；删除常驻空列
  「最近活动/最近运行」及其解释段，改为状态/成员/模型等真实事实；390 卡片化并保持 44px；
  加载/空/错/权限/成功五态使用同一结构；Teams 全量双语。
- **设置内容页 + 插件 + 登录**：模型接入、密钥、插件 section 与独立插件页、登录门
  （required / bootstrap / must-change / offline / denied / success）可见文案与 a11y 全量
  `t()`；五态具备标题、说明与下一步；390 表单/按钮/行内动作 ≥44px；设置首页不改。
- **审批回执**：解析并显示 wire 的 `answeredAt` 与 `answer.answeredBy`（无字段时退回
  「不可撤销」说明，不编造）；390 Pause/Details 触控 ≥44px；窄板 288px 的标题/说明/选项
  不裁切；390 英文命令面板占位单行省略。
- **#473**：本批不修产品裁切；不保留恒真的浏览器断言，该用例继续排除在 CI 门外并
  在 tasks 取消勾选。#228 记录为已知基线缺陷。

## Capabilities

### Modified Capabilities

- `ui-craft`：Board 工具层与队列/详情层级、Bots/Teams 表格去噪、五态结构、44px 触控。
- `localization`：Teams、设置内容页（模型/密钥/插件）、插件页与登录门双语完整。
- `app-shell`：登录门五态与 390 触控；命令面板占位截断。
- `approval`：已答回执显示审批人与时间；390 审批控件触控与窄板不裁切。

## Impact

- `web/src/screens/board/{page,queue,task,layout}.tsx`
- `web/src/screens/books/{bots,teams,common}.tsx`
- `web/src/screens/settings.tsx`（仅内容 section）、`settings-credential.tsx`、
  `settings-skills.tsx`（如触及）、`plugins.tsx`、`login.tsx`
- `web/src/screens/messages.tsx`、`command-palette.tsx`、`conversation.tsx`
- `packages/chat-surface/src/types.ts`、`web/src/data/http.ts`、`web/src/data/fixture.ts`
- `web/locales/{zh-CN,en}.json`
- 测试：board / bots / teams / settings / plugins / login / approval / conversation 的
  locale 与几何回归；不删既有中文断言。
- API/DB：**无迁移**。审批人/时间来自既有 wire 字段；若后端暴露面不足，先以
  `DecisionView.answeredAt` + `answer.answeredBy` 的现有契约实现并在 #228 记录。
- 证据：脚本生成 before/after 1280×900 / 390×844 × **真实** dark/light（应用外观设置键）、
  五态 before/after 双主题、zh/en、逐图亮度断言与 per-file audit；报告记录 `codeCommit`
  与干净检出状态。

## Acceptance

- `cd web && nsh check`；`cd web/kit && nsh check && nsh test`；kit lints 通过。
- 相关 `nsh test --target tui` 与真实 `--target web` 文件通过；`git diff --check` 干净。
- `openspec validate keel-ui-overhaul-slice3 --strict` 通过。
- 打包产物截图覆盖 Board/Bots/Teams/设置内容页/插件/登录五态与双语；
  `UNCOVERED=0`；console/page 错误 0；横向溢出 0；HTML 报告由脚本生成。
