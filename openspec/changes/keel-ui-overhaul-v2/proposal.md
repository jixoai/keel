# Proposal: keel-ui-overhaul-v2

> Issue #228 · 2026-12-17 · Owner 将 Keel 客户端前端彻底升级交给 vision 子代理，
> 自由设计、不使用 OpenDesign。本 change 是 **Slice 1：Studio shell & workspace**
> 的可验收切片，不代表 #228 整体完成。

## Why

当前客户端已有 Quiet/Editorial Workshop 的结构、语义令牌、能力门和 720px 阅读列，
但真实打包产物的审计（`design/UI-V3.md` §0，`evidence/audit-before/` 28 张截图）显示首屏
仍然不像一件完成的产品：

- 外壳/导航由 `t()` 提供英文，工作区、欢迎页与输入区硬编码中文 → 英文环境下同一屏中英混排；
- `/settings` 在 1280 同时渲染分组栏、二级 section 栏和内容卡里的分组列表，三层导航重复；
- 工作列头部把实心主按钮给了低频的「新建项目」，高频「新建」是 ghost；每行常驻 `...`
  与 3–4 行元信息，信息噪声压过标题；
- 欢迎页 40px 标题 + 无容器建议行 + 远离的输入区，留白未组织；输入面 hover 变色且 light
  下无边界；
- 390 打开会话时顶栏面包屑被挤成 `Work > 发`。

## What Changes

- **外壳与导航**：一级导航选中态（3px 玉色竖条 + accent 底 + semibold）+ 手机底栏一致；
  390 会话态顶栏面包屑只保留章节名，不再截断。
- **设置首页**：本 slice 不改（Owner 2026-12-17 对 #381 裁决：先不动设置首页，先上线原生
  材质与 shell 导航）；早期草案中的首页去重/网格改动已回退。1280 权限态双工作列是基线既有
  问题（ABC 复核确认），本 slice 明确不修、不声称修复。
- **工作区/会话索引**：列头 17px 标题 + 唯一实心「新建」，「新建项目」为 ghost；搜索框带
  搜索图标与边框；行改为可扫读结构（标题 15 + 预览 13 + 时间 11，第三行仅在有项目/共享时）；
  桌面端行尾操作按 hover/聚焦/当前行显现（保持挂载/可聚焦，TUI 与触控常显）；选中行竖条 +
  选中底；分组/置顶 caption 与空/错/载/权限态统一。
- **欢迎页与输入面**：欢迎块居中左对齐、最大宽 600，含 kicker、40px 主句、17px 说明和一个
  16px 圆角边框容器收纳三条 56px 建议行（图标块 + 文案 + 箭头，hairline 分隔，只预填不发送）；
  `ComposerSurface` 加 1px 边框与轻阴影、移除 hover 底色变化、保留 focus ring。
- **本地化一致性**：外壳、工作区/欢迎/输入区、右侧状态栏事实、`reasoningLabel` 与错误面
  可见文案走 `t()`，同步补齐 `zh-CN` 与 `en`；中文保持现有字面，英文同等完整；fixture 用户
  内容不翻译，错误原因不出现 `fixture` 内部词。模型选择器对话框、对话正文/审批卡、Projects
  深层与 Project 表单留待 Slice 2/4。
- 保留所有现有能力门、SSE/队列/审批/草稿/滚动/路由/TUI 语义；不新增组件库，不动 API/DB。

## Capabilities

### Modified Capabilities

- `ui-craft`：导航层级、按需行操作、欢迎与输入面构图、五态规范。
- `localization`：工作区与外壳文案双语一致、无中英混排。
- `app-shell`：工作列层级、390 gutter/触控、390 面包屑、状态栏打开时头部让位。

## Impact

- `design/UI-V3.md`（方向与审计）、`web/locales/en.json`、`web/locales/zh-CN.json`。
- `web/src/screens/books/shell.tsx`、`web/src/screens/system-bar.tsx`、
  `web/src/screens/work-navigation.tsx`、`web/src/screens/messages.tsx`、
  `web/src/screens/composer.tsx`、`web/src/screens/session-status-pane.tsx`、
  `web/src/ui/kit/layout/composer-dock.tsx`、`web/src/ui/kit/tokens.ts`、
  `web/src/ui/run-state.ts`、`web/src/data/http.ts`、`web/src/data/fixture-identity.ts`、
  `web/src/data/wire.ts`、`web/App.tsx`。
- 测试：受影响 TUI/web 测试更新或新增（不删既有断言）；新增 `keel-ui-overhaul-v2` 证据脚本
  与 before/after 截图、HTML 报告。
- API/schema/migration：无。
- 上线：主线程把 PR 产物部署到 alpha 预览子域并安排独立 A/B/C 复核。

## Acceptance

- `cd web && nsh check`、`cd web/kit && nsh check && nsh test`、kit lint 脚本通过。
- 受影响 `nsh test --target tui` 文件与 `nsh test --target web src/screens/board/board.web.test.tsx` 通过。
- `openspec validate keel-ui-overhaul-v2 --strict` 通过；`git diff --check` 干净。
- 真实打包产物 1280×900 / 390×844 × dark/light 的 before/after 截图与五态覆盖；
  每个改动生产 UI 文件有映射，`UNCOVERED=0`；HTML 报告由脚本生成；0 console/page 错误、
  0 横向溢出。
