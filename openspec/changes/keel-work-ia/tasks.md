# Tasks: keel-work-ia

> 状态：设计先行；实现待 #195 的 6 项拍板。切片顺序即 PR 顺序，每片独立 CI 绿门 + 独立复核。

## D. 设计（先行）

- [x] D.1 读 #195 与现有 `SessionList`/`App.tsx`/store 投影，产出 IA 规格（三模式层级、菜单矩阵、Pin 行为、五态、响应式 390/768/1440）。
- [x] D.2 OpenDesign 设计板：Bots / Projects / Sessions 三模式 + Pin 的 LayoutAnimation + fade 回退（共享元素待能力勘察）+ Project 创建/文件夹管理 + 空/加载/错/权限不足/成功。
- [ ] D.3 独立视觉评审（P0/P1 清零）后交 Owner 确认。

## A. 导航骨架与文案（不依赖新数据）

- [ ] A.1 「工作区」→「工作」；测试与 locale 同步。
- [ ] A.2 二级导航三模式切换器（无 Project 数据时 Projects 空态）；保留现有会话数据路径。
- [ ] A.3 工作区级列表投影：`SessionSummary` 带 Bot 摘要 + Project chips（可为空）；`botId` 进入列表契约。
- [ ] A.4 实时重排：工作区列表事件流/等价机制；NSH 列表动画能力勘察，落选型说明。

## B. Project 核心

- [ ] B.1 数据模型：`projects`、`project_sessions`（M2M）、Project Logo（生成/上传）；PG + SQLite 租户 schema 递增；RLS。
- [ ] B.2 API：Project CRUD、Session 关联/解除、Project 列表（含 Bot 与最新会话）；权限键。
- [ ] B.3 UI：Projects tab 三级列表 + Project 创建/换 logo + Session chips 跳转定位。
- [ ] B.4 文件夹：Project 关联多个目录（登记/托管按拍板）；sandbox 挂载与多 Bot 共享；只接受共享挂载根目录/子路径，拒绝挂载外路径。
- [ ] B.5 Project↔Bot 成员（若拍板显式）：成员表 + UI + 权限；Session 关联始终显式，移除成员不自动关联/删除会话。

## C. Pin

- [ ] C.1 数据：`session_pins`（账号级/租户级按拍板）；API pin/unpin/list。
- [ ] C.2 UI：三 tab 的 Pin 区；Sessions tab 普通列表排除已 pin；先落 `LayoutAnimation.configureNext` + fade 回退；共享元素仅能力探测通过后增强（nsh-0.9）。
- [ ] C.3 实时：pin/unpin 推送与重排动画。

## E. Project × Board（正交，二阶段）

- [ ] E.1 Project↔channel 路径/前缀 映射（Keel 无自有 board 行；勿假设 `boards` 表）。
- [ ] E.2 Board 分发给 Bot：现有 relation subject 只有 account/group/team_bot，需新增 per-bot/team grant 或订阅层；拆分/归档交互。

## F. 验证与收尾

- [ ] F.1 E2E：三模式切换、Project 创建/关联/文件夹、Pin 的 LayoutAnimation + fade 回退、断线重连、重启后状态保持；每步截图 + HTML 报告。
- [ ] F.2 兼容性：alpha 零兼容；旧数据默认无 Project/Pin，列表仍可用。
- [ ] F.3 文档/OpenSpec 归档；按批发版 + release 产品变更清单。
