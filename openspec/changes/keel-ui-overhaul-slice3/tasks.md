# Tasks: keel-ui-overhaul-slice3（Board / Bots / Teams / 设置内容页 / 插件 / 登录）

## 1. 方向与契约
- [ ] 1.1 读 `design/UI-V3.md` §0.4/§2 Slice 3–5、Slice 2 复核遗留与 #473，确认本批范围。
- [ ] 1.2 新建本 change（proposal + tasks + specs delta），`openspec validate --strict` 通过；不改不归档 v2/slice2。
- [ ] 1.3 在 #228 记录本批范围、后端/证据需求与需主线程的 alpha/复核支持。

## 2. Board
- [ ] 2.1 工具层收敛：头部视图 tabs + 通道上下文收进单一工具带；390 状态 tabs/chips 不堆第三层。
- [ ] 2.2 队列行 390 节奏：标题主行、状态/ID 次行、元信息最多两行；行与行内动作 ≥44px。
- [ ] 2.3 任务详情层级：问题摘要、事实、负责人/租约、动作分区；长文本与复制不挤占主信息。
- [ ] 2.4 五态：loading/empty/error/permission/success 使用同一标题+说明+动作结构；保留既有 testID。
- [ ] 2.5 双语补齐本批新增可见文案（保留既有中文字面）。

## 3. Bots / Teams
- [ ] 3.1 Bots 表格去噪：主列去掉裸 UUID 副行；删除常驻空列「最近活动」及解释段。
- [ ] 3.2 Bots 390 卡片：名字/账号/模型/状态层级，行内动作 ≥44px；五态统一。
- [ ] 3.3 Teams 全量双语：索引、详情、成员/使命/运行/记录、表单与确认框。
- [ ] 3.4 Teams 表格去噪：主列去掉裸 UUID；删除常驻空列「最近运行」及解释段；状态/成员/队长可扫读。
- [ ] 3.5 Teams 390 卡片与五态；权限/错误/空态有人话与下一步。

## 4. 设置内容页 / 插件 / 登录
- [ ] 4.1 模型接入内容页（当前默认、Provider 列表、诊断、错误/加载/空/权限）可见文案与 a11y 双语。
- [ ] 4.2 密钥 section（列表、掩码、表单、删除确认、不可用说明）双语；五态与 44px。
- [ ] 4.3 设置内插件 section 双语；插件清单/卡片/触发器/诊断/空错权限五态。
- [ ] 4.4 独立插件页（inventory、卡片、详情、触发器、失败/权限/加载）双语。
- [ ] 4.5 登录门五态（required/bootstrap/must-change/offline/denied/success）双语；390 输入/按钮 ≥44px。
- [ ] 4.6 设置首页（分组/卡片）**不改**（Owner #381）。

## 5. Slice 2 遗留
- [ ] 5.1 审批已答态：解析 `answeredAt` 与 `answer.answeredBy`，显示审批人与时间；缺字段时不编造。
- [ ] 5.2 390 审批 Pause/Details 触控 ≥44px；窄板 288px 标题/说明/选项不裁切。
- [ ] 5.3 390 英文命令面板占位单行省略，不出现半截词。
- [ ] 5.4 #473：390 长会话消息不顶进表头；`--target web` 用例修复并纳入 CI 门。

## 6. 测试与证据
- [ ] 6.1 更新/新增 TUI/web 测试：Board 工具层/行节奏、Bots/Teams 去噪与双语、设置内容页/插件/登录双语与五态、审批回执、命令面板截断、390 长会话。
- [ ] 6.2 `cd web && nsh check`、kit `nsh check`/`nsh test`、kit lints、`git diff --check`。
- [ ] 6.3 打包 before/after，脚本生成 1280/390 × dark/light × zh/en、五态、per-file audit、HTML 报告；UNCOVERED=0、console/overflow 0。
- [ ] 6.4 提交（`🤖jixoai/keel@quarry49⌨️`）、push、开 PR（不合并）；在 #228 写证据/取舍/未覆盖项。
