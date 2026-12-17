# Tasks: keel-ui-overhaul-v2（Slice 1）

## 1. 审计与方向
- [x] 1.1 真实打包产物（`origin/main` `f72f4caa`）跑 1280/390 × dark/light × 主要路由截图，核对 console/溢出（28 张）。
- [x] 1.2 写 `design/UI-V3.md`：审计表（file:line + 证据）、Keel Studio 方向与数值规则、slice 路线、后端/上线需求。
- [x] 1.3 在 `jixoai/keel` issue #228 记录审计、方向、首版范围与需要的上线/复核支持。

## 2. 外壳与导航（呈现层）
- [ ] 2.1 `books/shell.tsx`：一级导航/手机底栏选中态（3px 玉色竖条 + accent 底 + semibold）；保留 testID 与能力门。
- [ ] 2.2 `system-bar.tsx`：390 会话态面包屑只保留章节名，修复 `Work > 发` 截断；不影响桌面面包屑与测试。
- [ ] 2.3 `settings-frame.tsx`：桌面 `/settings` 首页只渲染分组栏 + 首页内容，隐藏二级 section 栏；打开 section 仍为三栏。

## 3. 工作区 / 会话索引
- [ ] 3.1 `work-navigation.tsx` 头部：本地化标题、唯一实心「新建」（plus），「新建项目」ghost；保留 `session-new`/`work-new-project` testID 与能力门。
- [ ] 3.2 搜索框：搜索图标 + 1px 边框 + 10px 圆角 + 34px（390 44px）；`session-search` testID 与输入行为不变。
- [ ] 3.3 行结构：两行主体 + 条件第三行；选中竖条/选中底；桌面端行尾 `...` 仅 hover/聚焦/当前行可见（保持挂载与可聚焦，TUI/触控常显）；390 无横向裁切。
- [ ] 3.4 分组/置顶 caption、空/错/载/权限态统一层级与文案；保留既有 testID 与本地化 key。

## 4. 欢迎页与输入面
- [ ] 4.1 `messages.tsx` `EmptyConversation`：居中左对齐最大宽 600 的欢迎块（kicker + 40px 主句 + 17px 说明 + 边框容器内的三条 56px 建议行，图标块/文案/箭头，hairline 分隔）；保留 testID/预填语义/56px 行高。
- [ ] 4.2 `composer-dock.tsx` `ComposerSurface`：1px 边框、轻阴影、去掉 hover 底色变化、保留 focus-within ring；不改 dock 几何。
- [ ] 4.3 `composer.tsx`：必要时仅跟随文案本地化与 390 触控（工具条重排留 Slice 2）。

## 5. 文案与本地化
- [ ] 5.1 新增/复用 `web/locales/{zh-CN,en}.json` key：工作区、欢迎、输入区可见文案；中文保持现有字面，英文完整。
- [ ] 5.2 英文 locale（`?fixture=1` 系统 en）下 workspace 截图确认 chrome 与主区均为英文（fixture 数据除外）；中文 locale 不回归。

## 6. 测试、证据与收口
- [ ] 6.1 更新/新增受影响测试：work-navigation、conversation-welcome.layout、settings-ia、system-bar、App TUI；运行相关 TUI 测试与 board web 测试。
- [ ] 6.2 打包 before（`origin/main`）与 after（本分支）；脚本生成 1280/390 × dark/light 的 before/after、五态、per-file 覆盖与 HTML 报告；UNCOVERED=0；0 错误/溢出。
- [ ] 6.3 运行 `nsh check`、`web/kit nsh check/test`、kit lint、`openspec validate --strict`、`git diff --check`；回收本地 server/chrome 进程。
- [ ] 6.4 提交（带 `🤖jixoai/keel@quarry49⌨️`）、开 PR、PR/issue 写证据与需要的 alpha 部署/独立复核；不自行合并。
