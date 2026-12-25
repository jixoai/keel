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
- [ ] 5.4 #473 未交付：产品侧 390 长会话虚拟化行仍越过裁剪顶；恒真断言与 CI 门已撤销，该用例继续排除在 CI 门外（已知基线缺陷，另案修复）。

## 6. 测试与证据
- [x] 6.1 更新/新增 TUI/web 测试：Board 工具层/行节奏、Bots/Teams 去噪与双语、设置内容页/插件/登录双语与五态、审批回执、命令面板截断。
- [x] 6.2 `cd web && nsh check`、kit `nsh check`/`nsh test`、kit lints、`git diff --check`。
- [x] 6.3 打包 before/after，脚本生成 1280/390 × dark/light × zh/en、五态、per-file audit、HTML 报告；UNCOVERED=0、console/overflow 0。
- [x] 6.4 提交（`🤖jixoai/keel@quarry49⌨️`）、push、开 PR（不合并）；在 #228 写证据/取舍/未覆盖项。

## 7. 结果记录（2026-12-18）

- 代码：Board 工具层收敛（390 频道上下文收进筛选 Sheet、筛选入口与子 chips 同行、队列行改为标题主行 + 状态/ID 次行 + 紧凑元信息）；Bots/Teams 去掉裸 UUID 与常驻空列；Teams 全量双语；设置模型/密钥/插件 section、独立插件页与登录门主内容双语；审批回执解析 `answeredAt`/`answeredBy`；390 Pause ≥44px、命令面板短占位。`#473` 产品裁切未修，恒真断言与 CI 门已撤销。
- 测试（本地实跑）：`web nsh check` 0；`web/kit nsh check` 0；kit 48/48；kit lints（ui-alignment / kit-size / kit-icon / kit-imports 含 self-test）clean；`git diff --check` clean；`openspec validate keel-ui-overhaul-slice3 --strict` valid。
- 套件：board TUI 44/44、board web 11/11、conversation TUI 18/18、conversation web 10/10、settings-models TUI 30/30、settings-provider-add 34/34、settings-capabilities 6/6、settings-secrets 4/4、settings-ia 9/9、plugins-403 2/2、login 12/12、store.auth 8/8、store.local-admin 13/13、auth-gate 4/4、native-shell 1/1（另 1 skip）、App TUI 28/28、table-geometry 3/3、bots-teams TUI 31/31（含 Teams English）、approval-answered-receipt 2/2、approval-prompt 15/15、command-palette 3/3、books i18n English 10/10、task-panel 9/9。
- 证据：`evidence/20261218-slice3/` 913/913 checks、554 shots（按 sha256 439 唯一）、UNCOVERED=0、console 0/0、overflow 0；light 亮度 231.5–253.7、dark 17.1–51.6，277 组 light/dark 成对断言全部通过；五态为 before/after × 390/1280 × light/dark × en/zh 全矩阵，answered 与 answered-no-facts 共 6 张；报告记录 `baseCommit=1e6710ce`、`codeCommit=3adc8886`、`captureStartedAt`、`generatedAt`（文件生成时刻，晚于提交）与 `sourceDirtyAtCapture=[]`；83 组 before/after 同图为未变页面/状态保留，不作为前后差异证据。
- 复核回执（P1 同批）：登录错误行换行、Teams 状态 pill/复数、PageError/队列/插件权限/登出提示/模型空态/能力行英文、插件条 390/1280 占位、审批 390 顶部实底 veil。P2 记录未做：Board 1280 六层控制与依赖噪声、Bots model-kind 列、Teams Mission 截断（状态列已加宽）、Secrets 英文行参差、设置首页三栏浪费（#381 不动）；错误态 0 计数徽标；settings-models 390 顶部 Model access 胶囊重复；价格行 `· / 1M tokens` 孤立断行；Bots Model kind 表头折行；Secrets Delete 折行参差、loading 用 spinner 非骨架、permission 场景实为 storage-disabled 命名；settings/secrets/plugins 五态图缺顶栏导航壳。
- 复核回执（第三轮）：模型参数对话框能力声明 hint 改走 `settings.models.enforcement.capabilityHint`（en/zh）；`settings-models` 英文测试打开「高级」断言英文 hint。记录页路由门与 403 面的 capability 改走 `capabilityLabel`，新增英文断言 `View records` 且无「查看记录」。两处均不在已采截图范围内，证据未重采（仍对应 `codeCommit=3adc8886`），证据 README 已加 post-capture addendum 说明该漂移与视觉结论不变。
- 未覆盖/已知缺口（不冒充完成）：Provider 配置/添加 Provider/模型参数/更换默认模型的深层对话框仍为基线中文（主内容与主要动作已双语）；设置首页按 Owner #381 未改；#473 的 390 长会话产品裁切仍是基线缺陷，用例继续排除在 CI 门外；真实后端/DB、原生窗口与真机触控未覆盖。
