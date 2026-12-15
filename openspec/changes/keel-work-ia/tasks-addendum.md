# 实施切片（T0，补 schema/API/投影；视觉由 #228 v2 消费）

> 2026-12-13。设计与原 tasks 不变；本文件补「先于视觉完成的数据层」顺序。

- [x] S.1 Schema：`projects`、`project_members`（显式）、`project_sessions`（M2M + created_at）、
      `session_pins`（账号级 sort_key/sort_version）；PG + SQLite 双实现、索引、RLS；只加不删。
- [x] S.2 API/CLI-first：Project CRUD、成员增删、Session 关联/解除、pin/unpin/reorder（409）、
      投影补 `bot` 摘要、`last_user_message_at`、`latest_session_created_at`、`projectChips`；
      先 `keel project …` / `keel session pin …` 跑通再写 UI。
- [x] S.3 事件与排序：session 列表事件携带 project/pin 变更；Bots 按 Owner 最近消息、
      Sessions 按 updated_at、Projects L2 按会话 create_time（服务端权威）。
- [ ] S.4 视觉（#228/DESIGN-LANGUAGE-V2）：顶栏、索引、命令面板 EntityRef、通知中心、会话卡片
      统一消费 S.2 字段，禁止客户端猜 Bot/Project。

## 复核遗留（A 轴 2026-12-13，均已验证为真）

- [x] A1 pin 泄露：列表过滤了不可见 pin，但 409 冲突体与 reorder 成功响应返回 store 全集。
      已修（`fac56f50`）：三处统一走 `session.pin` 可见性，拒绝时返回空表。
- [x] A2 pin 卡死：隐藏 pin 计入 reorder 全集，导致可见子集永远无法提交、也无法清理。
      已修（`fac56f50`）：服务端把不可见 pin 按原序追加到尾部。
- [x] A3 `project.read` 越权读 session：详情直接用 `ListSessionSummariesMode`，未过滤。
      已修（`fac56f50`）：新增 `visibleProjectLinks`，与 session 列表同一权威、seam 缺失 fail closed。
- [x] A4 `openspec validate --strict` exit 1（四条超长 requirement）。
      已修（`fac56f50`）：拆成单一行为，原 scenario 全部保留，现 exit 0 零 warning。
- [x] A5 跨租户写入无负向测试。已补（`3a428116`），写入侧边界成立。
- [ ] **A6 乐观锁 ABA（P2，未修）**：`pinVersion` 取 `MAX(sort_version)`（`internal/store/projects.go:908-920`），
      删光 pin 后版本归 `0`；重新 pin 同一集合会把版本推回同一个数字，于是持有旧 `sortVersion`
      的客户端可以再次匹配并**覆盖别人的新顺序**。修复需要账号级单调版本持久化
      （新表或 `accounts` 上的列 + 只在 pin 变更时递增），属于 schema 变更。
      单独开 change 做，不塞进本 lane——理由：本 lane 已合并在即，schema 变更需要自己的
      PG/SQLite 双实现、迁移与并发测试，混进来会推迟 S.4 与 v2 的依赖。
- [ ] A7 真实 PG/RLS 未验证：本机无 `KEEL_TEST_DSN`，`projects_pg_test.go` 全部 skip。
      必须由 CI 的 PostgreSQL job 补证，在此之前不计为通过。

## Phase 3a — WorkNavigation Web slice（2026-12-14；三态证据齐全，独立复核待完成）

- [x] 三视图共用 Session 投影；Bots/Projects 排除共享会话、Sessions 纳入共享会话；视图偏好本机持久化。
- [x] Project 层级、Session Project chips 跳转、显式 Bot 成员创建；来源 Session 只预选其 Bot，提交集合由最终勾选确定。
- [x] 成员变化后重读 Project detail；不从成员变更推演 Session 关联。Pin 使用账号级 API，409 时刷新服务端顺序。
- [x] WorkApi HTTP 路由/投影、Fixture API、既有 sessions SSE 刷新与相关状态测试；近期记录：WorkNavigation 5/5、FixtureIdentity 6/6、HTTP Identity 12/12、IdentityStream 23/23。
- [x] 重基后的 Web package 构建成功；fixture E2E HTML 10 步 PASS（不替代真实后端证明）；视觉覆盖报告 16 个改动文件、UNCOVERED=0，5 张 PNG 已解码并通过像素健全门。
- [x] TUI test-seam 验收：历史 wall-clock 5 轮顺序复测中 3 绿、2 红（同一压缩会话行 “has no native view”）；等待 test id 与改动画触发条件均不能消除复现。测试改用 NSH 官方手动时钟后，隔离旅程 8/8 通过；5 轮全套逐一核对日志与 JUnit，均为 21/21，failure/error/skipped 均为 0，作为 test-seam 修正验收证据，不宣称生产 native-view 根因已修复。无固定 sleep、重试或放宽断言。逐轮 transcript/JUnit 在忽略报告目录 `tui-flake-matrix/`、`tui-manual-clock/`、`tui-manual-clock-full/`。
- [ ] 独立 A/B/C 复核与 P0/P1 销账；实现方不自评替代复核。

## 轴 C 证据补充（2026-12-14；三态视觉证据齐全，独立复核待完成）

- [x] 390×844 light 实际截图：Bots、Projects、Sessions；Session pin 区和置顶操作菜单；Project 创建表单。截图位于忽略报告目录 `visual-audit/axis-c/`。
- [x] 真实复合项目标志（🚀+文字、蓝/青渐变、点阵、圆形）已在 Project 行与 Session Project chip 的截图中呈现；三层可见行右侧菜单按钮有实际屏幕证据，Session 右侧按钮已打开菜单验证。
- [x] Loading 真实导航骨架截图：IAB fixture projection delay 下，1280×900 dark 与 390×844 light；证据 `visual-audit/axis-c/states/loading-1280-dark.png`、`loading-390-light.png`。这是 WorkNavigation 列表 skeleton，不是全局 reconnect overlay。
- [x] TUI/head 状态断言：一次性 navigation projection 错误可见 Retry，点击后 FixtureIdentity 恢复并显示项目；缺 `project.read` 时 capability gate 展示 `需要 project.read 权限才能浏览项目。`。重基后五轮完整手动时钟 App TUI 均 25/25、0 failure；日志 `tui-manual-clock-post-291/`。
- [x] navigation-data error 实际 IAB fixture 截图：`visual-audit/axis-c/states/error-390-light.png`（390×844 light，项目加载错误 + Retry，无 global reconnect 遮挡）。
- [x] permission-denied 实际 IAB fixture 截图：`visual-audit/axis-c/states/permission-denied-390-light.png`（390×844 light，`project.read` capability denial 及解释文案）。
- [x] Axis A/B/C 复核修正：创建表单渐变输入在 flex wrapper 中受约束；Project chip 定位的旧 Session 行显式高亮并有「已定位」标记，手动一次收起立即隐藏；TUI 覆盖项目展开、标记和折叠标签/行消失。当前 WorkNavigation 重新承载插件侧栏槽；受影响的会话测试显式选 Sessions，避免默认 Bots 视图造成导航前置条件错位。
- [x] 复验：App TUI 25/25；plugins/slots TUI 3/3；kit-size、kit-icon、shard integrity 与 diff-check PASS。conversation TUI 单文件 13/14；剩余长历史测试独立运行时在长列表操作后以「host did not take the step in 30 s」失败（含无 trace 的过滤复测），非产品断言失败；记录为待解决的 TUI runner/长历史执行问题，未放宽断言。390×844 创建表单最新截图及含 11 张 Axis-C 图像的本地审计报告位于忽略报告目录。
- [ ] 代码复核与 A/B/C 独立复核、P0/P1 销账仍待完成；长历史 TUI runner 超时也待独立诊断。评审未完成前不归档整体 change。历史 wall-clock 3/5 及手动时钟 5×21/21、22/22 仅为历史记录，不代表最新实现的复验。
- [ ] Device/Sandbox、Board 关联与其它后续切片未在本 Phase 3a UI slice 中实现；不得据此勾选或归档整体 change。

## A 轴复核修复（#293 P2，2026-12-14）

- [x] P2-1 导出能力门修正：`web/src/screens/work-navigation.tsx` 的会话行菜单改用 `exportAvailable()`
      （capability 双半门），不再用权限键 `can("session.export")` 导致普通账号恒 disabled；按 DESIGN 6.3
      无能力时隐藏该行。新增 `web/src/screens/work-navigation.test.tsx`：无 export capability 时菜单已打开
      仍不出现「导出会话」，有 capability 时出现。
- [x] P2-2 账号级 UI/搜索缓存清理（同时覆盖 B 轴 P1-1：logout/换账号后旧账号搜索词、创建 Sheet
      与来源 session 存活）：搜索词与新建项目草稿移入 `WorkNavigationStore`；UI 清理单独注册为
      `store.registerSessionClearer`，不挂在 `clearSession()` 上——后者也会在**同账号**权限 scope/transport
      变化时运行，不能误清正在编辑的草稿。`SessionQueryAccess.search()` 开始新查询即清旧 hits，
      `sessionQueryAccess.clear` 也注册到同一清理链；`ProjectCreateSheet` 提交以实时 `source()` 为准，
      来源会话已消失则不发送 `sourceSessionId`。单测覆盖 A 输入搜索词/打开 Sheet/选来源 → 切到 B 后
      搜索词、hits、Sheet、sourceSessionId、memberIds 全空，且之后提交不带旧 sessionId。
- [ ] A 轴 P1-1 后端 project-side session link 越权属主分支既有问题，按复核结论单独开 issue/后续 PR，
      不在本次修复内（与上面 B 轴 P1-1 的 logout 状态问题不是同一项）。

## 测试稳定性（#318，2026-12-15）

- [x] fixture seed 的 `add()` 改为从最早事件时间戳派生 `createdAt`，不再使用构造时 `nowISO()`；同毫秒并列不再决定 Bot 组最新会话，`demo-approval` 稳定晚于 `demo-parked`。未加 retry、未放宽 5s 等待，`App.tui.test.tsx` 原断言不变。
- [x] 证据：`nsh test --target tui App.tui.test.tsx --filter "Project chip"` 顺序 20/20 通过；完整 `App.tui.test.tsx` 25/25 通过；`nsh check` 与 `node scripts/web-tests-shards.mjs --check` 通过。scratch copy 旧代码叠加 5ms seed tick（复现 CI 慢分片跨毫秒）在 TUI target 复现原失败：`text:收起` 5000ms 未出现、`查看其余 1 条会话` 且 `demo-parked` 首行；同 tick 下修复版 5/5 通过。

## Phase 3b — Device/Sandbox read & management surfaces（2026-12-15；C.4 拆片，C.5 未动）

- 交付面（全部走合并后的后端路由，无自有 SSH 运行时、无 `sandbox run`）：
  - Settings › 部署与诊断 › 设备 = 双 tab 管理面。设备 tab：状态/SSH 地址/来源/根 Sandbox、探测（`POST /v1/devices/{id}/probe`）、添加设备（`POST /v1/devices`，默认探测 + 显式跳过探测开关）、移除对话框沿用 #252 依赖清单；Sandbox tab：`GET /v1/device-sandboxes` 按设备分组的树（地址、父地址、所有者、默认访问），加载/空/错+重试/权限/成功五态。
  - Sandbox 详情面板：`GET /v1/device-sandboxes/{address}`；地址身份 + 项目/Bot/会话授权 + `effectiveAccess`；不渲染主机绝对路径或 ENV 值（解析器只保留脱敏 profile 字段并丢弃其它字段；profile 尚未绑定时显示「未绑定」）；`sandbox.read` 门；404（不存在或不可见）与不可读文档共用同一张脸。
  - 三张关联面板：项目 Sandbox 授权组（`project.read`/`project.manage`；只写 `project_sandboxes`）、Bot 有效授权（`sandbox.read`/`sandbox.manage`；来源 project/bot/owner_bot，只有 bot 行可改/移除）、Session Bash Sandbox（候选 = Bot 有效授权；`sandbox_not_authorized` 显示为句子）。入口分别在项目菜单、Bot 菜单（含项目内 Bot）、会话菜单。
- 后端事实校正（记录，不掩盖）：DESIGN §5.5 写的 `sandbox.grant` 在合并后端不存在；Bot/Session 授权路由由 `sandbox.manage` 把关，项目授权组由 `project.manage` 把关，UI 一律按后端键。`deviceView` 没有 `source` 字段，设备行因此显示「未记录」而不猜「本机/SSH 配置/手动」。`deviceView` 也没有「最近探测时间」与 Sandbox 数之外的计数，Sandbox 授权数只在详情里给出（列表接口不带授权）。
- 显式未并入：章节「05 设备」入口与 `#devices`/`#sandboxes` 深链；Sandbox 新建/编辑/删除表单（仍为 C.3b CLI，空态给出命令）；项目设置 Sheet 的 基本/成员/Board 分节（Sandbox 面板以其内容先行独立挂载）；C.5 SSH 运行时（SSH client、known_hosts、密钥引用、探测错误映射、Bash 执行层策略）保持未动。
- 契约与测试：`web/src/data/sandboxes.ts`（解析/写路径 + 树投影）、`src/data/sandboxes.test.ts`（脱敏 profile、畸形文档 fail closed、访问规范化、树深度/环）、`settings-devices.tui.test.tsx` 20/20、`sandbox-grants.tui.test.tsx` 8/8、`work-navigation.test.tsx` 8/8、`settings-ia.tui.test.tsx` 9/9；`nsh check`、kit size/icon/imports/alignment/table/vocabulary 全绿；`openspec validate keel-work-ia --strict` exit 0（顺带把超长 requirement 拆成单行为三条，去掉原有 warning）。
- 证据：`evidence/sandbox-ui/report.html`（脚本 `scripts/sandbox-ui-evidence.mjs`，两阶段打包：before=983b27d5、after=本分支；1280/390 × dark/light；five states；每个改动文件 before/after 行；UNCOVERED=0；报告绑定 base/after head 与两个 package sha256）。设备/Sandbox HTTP 路由由脚本自身的脚本化服务回答，身份/会话走 `?fixture=1`；这是证据页面的服务替身，不冒称真实后端。
