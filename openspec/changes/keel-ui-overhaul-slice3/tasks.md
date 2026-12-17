# Tasks: keel-ui-overhaul-slice3（Board / Bots / Teams / 设置内容页 / 插件 / 登录）

## 1. 方向与契约
- [x] 1.1 读 `design/UI-V3.md` §0.4/§2 Slice 3–5、Slice 2 复核遗留与 #473，确认本批范围。
- [x] 1.2 新建本 change（proposal + tasks + specs delta），`openspec validate --strict` 通过；不改不归档 v2/slice2。
- [x] 1.3 在 #228 记录本批范围、后端/证据需求与需主线程的 alpha/复核支持。

## 2. Board
- [x] 2.1 工具层收敛：头部视图 tabs + 通道上下文收进单一工具带；390 状态 tabs/chips 不堆第三层。
- [x] 2.2 队列行 390 节奏：标题主行、状态/ID 次行、元信息最多两行；行与行内动作 ≥44px。
- [x] 2.3 任务详情层级：问题摘要、事实、负责人/租约、动作分区；长文本与复制不挤占主信息。
- [x] 2.4 五态：loading/empty/error/permission/success 使用同一标题+说明+动作结构；保留既有 testID。
- [x] 2.5 双语补齐本批新增可见文案（保留既有中文字面）。

## 3. Bots / Teams
- [x] 3.1 Bots 表格去噪：主列去掉裸 UUID 副行；删除常驻空列「最近活动」及解释段。
- [x] 3.2 Bots 390 卡片：名字/账号/模型/状态层级，行内动作 ≥44px；五态统一。
- [x] 3.3 Teams 全量双语：索引、详情、成员/使命/运行/记录、表单与确认框。
- [x] 3.4 Teams 表格去噪：主列去掉裸 UUID；删除常驻空列「最近运行」及解释段；状态/成员/队长可扫读。
- [x] 3.5 Teams 390 卡片与五态；权限/错误/空态有人话与下一步。

## 4. 设置内容页 / 插件 / 登录
- [x] 4.1 模型接入内容页（当前默认、Provider 列表、诊断、错误/加载/空/权限）可见文案与 a11y 双语。
- [x] 4.2 密钥 section（列表、掩码、表单、删除确认、不可用说明）双语；五态与 44px。
- [x] 4.3 设置内插件 section 双语；插件清单/卡片/触发器/诊断/空错权限五态。
- [x] 4.4 独立插件页（inventory、卡片、详情、触发器、失败/权限/加载）双语。
- [x] 4.5 登录门五态（required/bootstrap/must-change/offline/denied/success）双语；390 输入/按钮 ≥44px。
- [x] 4.6 设置首页（分组/卡片）**不改**（Owner #381）。

## 5. Slice 2 遗留
- [x] 5.1 审批已答态：解析 `answeredAt` 与 `answer.answeredBy`，显示审批人与时间；缺字段时不编造。
- [x] 5.2 390 审批 Pause/Details 触控 ≥44px；窄板 288px 标题/说明/选项不裁切。
- [x] 5.3 390 英文命令面板占位单行省略，不出现半截词。
- [x] 5.4 #473：390 长会话消息不顶进表头；`--target web` 用例修复并纳入 CI 门。

## 6. 测试与证据
- [x] 6.1 更新/新增 TUI/web 测试：Board 工具层/行节奏、Bots/Teams 去噪与双语、设置内容页/插件/登录双语与五态、审批回执、命令面板截断、390 长会话。
- [x] 6.2 `cd web && nsh check`、kit `nsh check`/`nsh test`、kit lints、`git diff --check`。
- [x] 6.3 打包 before/after，脚本生成 1280/390 × dark/light × zh/en、五态、per-file audit、HTML 报告；UNCOVERED=0、console/overflow 0。
- [x] 6.4 提交（`🤖jixoai/keel@quarry49⌨️`）、push、开 PR（不合并）；在 #228 写证据/取舍/未覆盖项。

## 7. 结果记录（2026-12-18）

- 代码：Board 工具层收敛（390 频道上下文收进筛选 Sheet、筛选入口与子 chips 同行、队列行改为标题主行 + 状态/ID 次行 + 紧凑元信息）；Bots/Teams 去掉裸 UUID 与常驻空列；Teams 全量双语；设置模型/密钥/插件 section、独立插件页与登录门主内容双语；审批回执解析 `answeredAt`/`answeredBy`；390 Pause ≥44px、命令面板短占位；#473 断言改为可见裁剪区并纳入 CI web target。
- 测试（本地实跑）：`web nsh check` 0；`web/kit nsh check` 0；kit 48/48；kit lints（ui-alignment / kit-size / kit-icon / kit-imports 含 self-test）clean；`git diff --check` clean；`openspec validate keel-ui-overhaul-slice3 --strict` valid。
- 套件：board TUI 44/44、board web 11/11、conversation TUI 18/18、conversation web 10/10、settings-models TUI 30/30、settings-provider-add 34/34、settings-secrets 4/4、settings-ia 9/9、plugins-403 2/2、login 12/12、App TUI 28/28、table-geometry 3/3、bots-teams TUI 31/31（含 Teams English）、approval-answered-receipt 2/2、approval-prompt 15/15、command-palette 3/3。
- 证据：`evidence/20261218-slice3/`，**60/60 checks、162 shots、UNCOVERED=0、console 0/0、overflow 0**；before/after 成功路由覆盖 1280/390 × dark/light × zh/en；五态为 after-only harness（Board/Bots/Teams/模型/密钥/登录/插件权限），报告与 README 由脚本生成。
- 未覆盖/已知缺口（不冒充完成）：Provider 配置/添加 Provider/模型参数/更换默认模型的深层对话框仍为基线中文（主内容与主要动作已双语）；设置首页按 Owner #381 未改；#473 的产品裁剪已存在，本轮修正的是把「虚拟化原始矩形」误判为表头渗漏的断言并加 CI 浏览器门；真实后端/DB、原生窗口与真机触控未覆盖。
