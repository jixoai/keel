# Tasks: keel-work-ia

> 状态：设计已按 #195 Owner 确认结论重做；实现待设计终审。切片顺序即 PR 顺序，每片独立 CI 绿门 + 独立复核。

## D. 设计（先行）

- [x] D.1 读 #195 与现有 `SessionList`/`App.tsx`/store 投影，产出三模式 IA、菜单矩阵、Pin 行为、五态、响应式与 TUI。
- [x] D.2 OpenDesign 设计板：Bots / Projects / Sessions + Device/Sandbox 管理 + 项目/Bot/Session 关联面板 + Pin 区 + 复合 Logo + 五态。（原设计含 Pin 拖拽，Owner 2026-12-13 Q4 搁置；设计板保留，实装改为右键置顶/置底。）
- [x] D.3 按 Owner 2026-12-11T12:21:05Z 决策重做：Sandbox 正交模型、CLI-first 验收、共享只进 Sessions、复合 Logo、Pin 拖拽。
- [ ] D.4 独立视觉/模型评审（P0/P1 清零）后交 Owner 确认。

## A. 导航骨架与数据投影

- [ ] A.1 「工作区」→「工作」；测试与 locale 同步。
- [ ] A.2 二级导航三模式切换器；共享会话只进 Sessions，删除过滤条。
- [ ] A.3 工作区级列表投影：`SessionSummary` 带 Bot 摘要 + Project chips；`botId`、`last_user_message_at`、`latest_session_created_at` 进入契约。
- [ ] A.4 实时重排：工作区列表事件流/等价机制；NSH 列表动画能力勘察，落选型说明。

## B. Project 核心

- [ ] B.1 数据模型：`projects`、`project_members`（显式）、`project_sessions`（M2M）、复合 Logo 配置；PG + SQLite 租户 schema 递增；RLS。
- [ ] B.2 API：Project CRUD、成员增删、Session 关联/解除、Project 列表（含 Bot 与最新会话）；权限键。
- [ ] B.3 UI：Projects 三级列表 + Project 创建/复合 Logo + 创建时持久化成员/Sandbox 组与访问/来源 Session + Session chips 跳转定位；新项目顶部插入并展开。
- [ ] B.4 项目 Sandbox 授权组：`project_sandboxes` 关联/移除（只授权，不删除 Sandbox）；创建时写入所选 Sandbox 与访问；成员有效授权 = 项目组 ∪ Bot 额外 ∪ 所有者。
- [ ] B.5 权限：`project.read` / `project.manage`；零会话成员；移除成员不删 Session。

## C. Device / Sandbox

- [ ] C.1 数据：`devices`（SSH 地址、来源、状态；密钥引用只在设备管理）、`sandboxes`（device_id、parent_address、owner_bot_id、路径/命令策略、access；根 Sandbox 的 parent_address 为空）、`project_sandboxes`、`bot_sandboxes`、`session_sandboxes`；schema 递增。
- [ ] C.2 约束：一个 Sandbox 只属于一个 Device；设备本身是根 Sandbox；非根父链无环并到达设备根；根父地址为空；OwnerBot 当前设备全能力；删除有子级/会话在用拒绝。设备移除（#252）按「源 → 派生」四条验收：① 源不变 ⇒ 派生静默（读取依赖清单不写行、不发事件）；② 源变且派生需变 ⇒ 默认拒绝，结构错误逐项点名派生对象与原因（不是裸 conflict），且不落任何写；③ `--force` 必须携带清单 `planHash`；删除事务先按稳定顺序锁定设备行与全部 Sandbox 行（并发 insert 的 FK 等待或进入清单），再重算，不一致返回 `device_dependencies_changed` + 新清单且不删任何行（不重规划），一致才在同一事务内一起变，任一失败全回滚；④ GUI AlertDialog 与实际 force 路径共用同一份服务端依赖清单及其 hash（`GET /v1/devices/{id}/dependencies`，前端不自拼），409 时刷新并要求再次确认。
- [ ] C.3 CLI：`device list|add|remove|probe`、`sandbox list|create|update|delete|grant`、`project/bot/session sandbox` 关联；稳定错误码与 `--json`。
  - [x] C.3a `keel device list|add|probe`（SSH 地址校验、`device_exists`、`device_probe_failed`、`--json`）；`add` 默认探测，`--no-probe` 跳过并以 `probed=false`/`status=unverified` 记录且明文提示未验证（#195 Q1）。
  - [ ] C.3b `device remove`、`sandbox …` 与关联子命令（后续切片）。
    - [x] C.3b-1 `device remove` 保守拒绝（`device_has_dependencies` + 逐项依赖与原因）、`--force` 单事务级联、`device deps` 只读投影（#252）。
- [ ] C.4 UI：设备与 Sandbox 管理 Sheet（设备/Sandbox tab、添加/探测/新建/授权、五态）；项目设置 Sandbox tab；Bot 授权面板；Session Bash Sandbox 面板。
  - [x] C.4a 「设备与 Sandbox」管理面（Settings › 部署与诊断 › 设备）：**设备 tab**（状态、SSH 连接地址、来源、根 Sandbox、探测、添加设备含 `--no-probe` 等价开关、移除对话框与 #252 依赖清单）与 **Sandbox tab**（按设备分组树：地址、父地址、所有者、默认访问；五态：加载/空/错+重试/权限/成功）。入口沿用设置分区；章节 05 与 `#devices`/`#sandboxes` 深链未并入本切片。
  - [x] C.4b Sandbox 详情面板：`GET /v1/device-sandboxes/{address}` 的地址身份（地址、设备、父地址、所有者、默认访问）、项目/Bot/会话授权与 `effectiveAccess`；不显示主机绝对路径与 ENV 值（服务端只给脱敏 profile，客户端解析器丢弃其它字段）；`sandbox.read` 门；不存在与不可见共用同一张「地址读不到」的脸。
  - [x] C.4c 三张关联面板：项目 Sandbox 授权组（`project.read` / `project.manage`，添加/移除只改 `project_sandboxes`）、Bot 有效授权（`sandbox.read` / `sandbox.manage`，来源 project/bot/owner_bot；仅 `bot` 行可改或移除）、Session Bash Sandbox（候选 = Bot 有效授权，`sandbox_not_authorized` 显示为句子；`sandbox.read` / `sandbox.manage`）。三者各自五态。
  - [ ] C.4d 显式未并入本切片：设备与 Sandbox 的章节入口/深链（`05 设备`、`#devices`、`#sandboxes`）、Sandbox 新建/编辑/删除表单（仍走 C.3b CLI，空态给出命令）、项目设置 Sheet 的基本/成员/Board 分节、设备 `source` 列（合并后的 `deviceView` 未投影，UI 显示「未记录」而不猜）、`sandbox.grant` 权限键（后端不存在；Bot/Session 授权实际由 `sandbox.manage` 把关，UI 按后端键）。
  - [x] C.4e 契约与验证：`web/src/data/sandboxes.ts` 解析/写路径、`sandboxes.test.ts`（脱敏 profile、畸形文档 fail closed、访问规范化、树深度/环）、`settings-devices.tui.test.tsx`（设备与 Sandbox 两 tab 五态、详情、404 同一脸）、`sandbox-grants.tui.test.tsx`（三面板五态与写入）。
- [ ] C.5 运行时：SSH client、known_hosts/密钥引用、探测错误映射（`device_exists` / `device_probe_failed`）、Bash 执行层策略（可拆后续切片，但接口先定）。

## D. Pin 与复合 Logo

- [ ] D.1 数据：`session_pins(tenant_id, owner_account_id, session_id, pinned_at, sort_key, sort_version)`；pin/unpin/order API。
- [ ] D.2 UI：三 tab 的 Pin 区；Sessions 普通列表排除；重排只用**行右键「置顶 / 置底」**（Owner Q4 2026-12-13 搁置拖拽与键盘重排，nsh 官方未支持拖拽）；409 刷新；先落 LayoutAnimation + fade 回退。
- [ ] D.3 实时：pin/unpin/order 推送与重排动画。
- [ ] D.4 复合 Logo：文字/emoji、字号、图案、渐变起止色/角度、形状；项目行/chip/预览同步；NSH 实现。

## E. Project × Board（正交，二阶段）

- [ ] E.1 Project↔channel 路径/前缀映射（Keel 无自有 board 行；勿假设 `boards` 表）。
- [ ] E.2 Board 分发给 Bot：现有 relation subject 只有 account/group/team_bot，需新增 per-bot/team grant 或订阅层；拆分/归档交互。

## F. 验证与收尾

- [ ] F.1 E2E：三模式切换、Project 创建/成员/Sandbox 关联、Device/Sandbox 管理与 CLI 验收故事、Pin 右键置顶/置底与 409、复合 Logo、断线重连、重启后状态保持；每步截图 + HTML 报告。
- [ ] F.2 兼容性：alpha 零兼容；旧数据默认无 Project/Pin/Sandbox，列表仍可用。
- [ ] F.3 文档/OpenSpec 归档；按批发版 + release 产品变更清单。
