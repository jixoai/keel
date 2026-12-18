# Proposal: keel-ui-overhaul-slice4

> Issue #228 · 2026-12-18 · Keel Studio Slice 4：人与组织（Bots / Teams / Identity / Records）
> + Slice 3 P2 打磨（Board 工具层、设置模型/密钥、审批回执）。
> 本 change 是 #228 整体升级的第四片；`keel-ui-overhaul`、`keel-ui-overhaul-v2`、
> `keel-ui-overhaul-slice2` 与 `keel-ui-overhaul-slice3` 保持归档/已合并形态不动。
> Owner 裁决：#381 设置首页保持基线（不重排/去重/网格），本 change 只改内容页与列表。

## Why

Slice 1–3 已统一外壳/工作区、对话/审批、Board/Bots/Teams/设置内容页/插件/登录，但复核仍留
下两组问题：

- **记录页仍是裸中文**：`web/src/screens/books/records.tsx` 的成功/空/错/不可用/详情面全部
  硬编码中文；表格把「事件」挤在 180px 里截成「调用 Bot 被拒: 缺…」，操作者/对象各占一列，
  结果列堆叠两个徽标导致行高不齐；详情的事实与动作没有分层。这是英文用户唯一整页不可读的
  交付面。
- **身份页表列与详情层级**：账号表把重复的「类型」单列、组表把 Built-in 用粗体而 Custom
  用徽标、英文标题错误显示单数「Account」、成员数写「1 people」；账号/权限组详情与
  390 卡片缺少稳定的「标题—事实—动作」层级。
- **Slice 3 P2 清单**：Bots「Model kind」表头在英文下折成两行、整列重复「Text/文本」；
  Teams 使命列在 1280 只显示约 12 个字即截断；错误态仍显示「0 个」计数徽标；空态在头部和
  空态各有一个 Add；Board 1280 首屏仍有主状态 tabs、子状态 chips、通道上下文与五个筛选
  共六层控制，行内常驻「无依赖 / No dependencies」；设置模型 390 出现 breadcrumb + 单
  section tab + 标题三重「Model access」、价格行的 `/ 1M tokens` 孤立断行；密钥行 Delete
  折行、loading 仍是 spinner 而非同形骨架、证据场景把「存储未启用」误命名为 permission；
  审批已答回执的说明重复「Recorded」。

## What Changes

- **Records 全量双语**：标题/描述/事实、筛选、事件与结果词、表头、五态、详情事实与动作、
  CSV 表头、a11y 全部走 `t(key)`；中文保持既有字面，英文完整。
- **Records 结构与 390**：表列收敛为「时间 · 事件（主行 + 操作者 → 对象次行）· 结果」，
  事件为主信息不再截断；超级管理员标记并入次行，结果列只保留一个徽标；时间不断行；
  详情按「标题/徽标 → 事实 → 拒绝原因 → 相关动作」分层；390 卡片主行是事件，次行是
  时间 · 操作者 · 对象，结果在右上；五态同一结构。
- **Identity 表列与详情**：账号表去掉重复的「类型」列并把类型并入账号副行；英文标题改为
  「Accounts」；权限组表统一类型徽标、英文成员复数；账号/权限组详情与 390 卡片使用稳定的
  标题/事实/动作层级；五态与 390 触控保持。
- **Bots / Teams P2**：Bots 合并「Model kind」与「Default model」为一列（kind 只在非
  text 时出现，provider 作为次行），表头不再折行；Teams 使命列加宽、成员列收窄；错误态
  不显示伪造的 0 计数徽标；空态只保留一个 Add（头部动作让位给空态主动作）。
- **Board 1280 工具层收敛**：主状态 tabs 一行，子状态 chips 与「Filters (n)」一行；
  五个筛选与通道管理收进同一个渐进披露（桌面内联 disclosure，390 保持 Filters 按钮 +
  BottomSheet）；行内不再常驻「No dependencies」；活动筛选 chips 保留。
- **设置模型/密钥 P2**：非三栏布局下只有一个 section 的组不渲染重复的 section tab（390
  「Model access」不再三连）；价格与计费单位不再用尾随 `·` 与孤立 `/ 1M tokens`
  （英文单位改为 `per 1M tokens`，宽布局把 `·（unit）` 作为一个整体）；密钥 loading 改为
  与行同形的骨架（非 spinner）；密钥行改为两行卡片（名称/预览 → 时间 + 右对齐 Delete），
  390 不再折行；证据场景把 storage-disabled 如实命名。
- **审批回执**：缺审批人/时间时只说明「此决定不可撤销」，不再重复「已记录」。

## Capabilities

### Modified Capabilities

- `ui-craft`：Records/Identity 表格与详情层级、Board 工具层、Bots/Teams 表格、设置内容页
  的加载/空/错/权限/成功五态与 44px 触控。
- `localization`：Records 全量双语；Identity 英文标题与成员复数；审批回执文案。
- `approval`：已答回执的不可撤销说明不与「已记录」重复。

## Impact

- `web/src/screens/books/records.tsx`、`accounts.tsx`、`groups.tsx`、`bots.tsx`、`teams.tsx`、
  `common.tsx`
- `web/src/screens/board/{page,queue,layout,state}.tsx`
- `web/src/screens/settings.tsx`、`web/src/screens/settings-frame.tsx`、
  `web/src/screens/settings-secrets.harness.tsx`
- `web/src/screens/messages.tsx`
- `web/locales/{zh-CN,en}.json`
- 测试：books/records/identity/board/bots/teams/settings-secrets/approval 的 TUI 与 web 用例
- API/DB：**无迁移、无新接口**。Records/Identity/Bots/Teams 均消费既有 Harness API 与
  fixture 契约；设置页只改呈现层。
- 证据：`openspec/changes/keel-ui-overhaul-slice4/evidence/<date>/`，脚本驱动真实打包产物，
  1280×900 / 390×844 × 真实 dark/light × zh/en、五态、per-file audit、HTML 报告。

## Acceptance

- `cd web && nsh check`；`cd web/kit && nsh check && nsh test`；kit lints 通过。
- 相关 `nsh test --target tui`、`nsh test --target web`（含 `--target web` 的 board /
  conversation 文件）与 `git diff --check` 通过。
- `openspec validate keel-ui-overhaul-slice4 --strict` 通过。
- 打包产物截图覆盖 Records/Identity/Bots/Teams/Board/设置模型与密钥的五态与双语；
  `UNCOVERED=0`；console/page 错误 0；横向溢出 0；HTML 报告由脚本生成并写入
  `codeCommit` / `baseCommit` / `sourceDirtyAtCapture`。
