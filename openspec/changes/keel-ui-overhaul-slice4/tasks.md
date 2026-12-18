# Tasks: keel-ui-overhaul-slice4（人与组织 + Slice 3 P2）

## 1. 方向与契约
- [ ] 1.1 读 `design/UI-V3.md` §0.4/§2 Slice 4–5、Slice 3 证据 README 的 P2 清单与
  #228 合并回执，确认本批范围。
- [ ] 1.2 新建本 change（proposal + tasks + specs delta），`openspec validate --strict`
  通过；不改不归档 slice3/v2。
- [ ] 1.3 在 #228 记录本批范围、后端/证据需求与需主线程的 alpha/复核支持。

## 2. Records
- [ ] 2.1 全量双语：标题/描述/事实、范围与类型/结果筛选、搜索、表头、事件类型与结果词、
  五态、详情事实/动作、CSV 表头、a11y；中文保持既有字面。
- [ ] 2.2 表格去噪：三列（时间 · 事件 · 结果）；事件主行 + 操作者 → 对象次行；
  超级管理员标记并入次行；时间单行；事件不被截成半句。
- [ ] 2.3 详情层级：标题/徽标、事实、拒绝原因、相关动作四段；动作保留既有 testID。
- [ ] 2.4 390 卡片：事件主行、时间 · 操作者 · 对象次行、结果右上；触控 ≥44px。
- [ ] 2.5 五态（loading/empty/error/permission/unavailable）同一标题+说明+动作结构，
  保留既有 testID。

## 3. Identity（账号 / 权限组 / 记录）
- [ ] 3.1 账号表去掉重复「类型」列，类型并入账号副行；英文标题用 `Accounts`。
- [ ] 3.2 权限组表统一类型徽标；英文成员数复数正确；列宽不再挤压名称。
- [ ] 3.3 账号/权限组详情与 390 卡片：标题、事实、动作层级稳定；五态与 44px 不回归。
- [ ] 3.4 英文用例覆盖账号/组列表与详情的标题、列名、空/错/权限态，无中文硬编码。

## 4. Bots / Teams P2
- [ ] 4.1 Bots 合并 Model kind 与 Default model 为一列；kind 仅在非 text 时出现，
  provider 为次行；表头不折行。
- [ ] 4.2 Teams 使命列加宽、成员列收窄，1280 不再只剩 12 字；英文列头不折行。
- [ ] 4.3 错误态不显示 0 计数徽标；空态只保留一个 Add（头部创建动作让位空态主动作）。
- [ ] 4.4 390 卡片与详情不回归；相关 TUI/web 用例更新。

## 5. Board 1280
- [ ] 5.1 工具层收敛：主状态 tabs 一行；子状态 chips 与 Filters(n) 一行；五个筛选与
  通道管理收进同一个渐进披露；活动筛选 chips 保留。
- [ ] 5.2 390 保持 Filters 按钮 + BottomSheet 方向；触控 ≥44px。
- [ ] 5.3 行内 `No dependencies` 噪声清理：无依赖时不渲染该词。
- [ ] 5.4 #473：评估 390 长会话顶表头；真修产品并恢复严格断言，或如实记录不做。

## 6. 设置与审批 P2
- [ ] 6.1 单 section 组不渲染重复 section tab（390 Model access 不再三连）。
- [ ] 6.2 价格/计费单位不再孤立断行（`per 1M tokens`、`·（unit）` 整体）。
- [ ] 6.3 密钥 loading 改同形骨架（非 spinner）；密钥行两行布局，Delete 不折行；
  storage-disabled 场景如实命名。
- [ ] 6.4 审批已答回执：缺审批事实时只说明不可撤销，不重复「已记录」。

## 7. 测试与证据
- [ ] 7.1 更新/新增 TUI/web 测试：Records 双语与结构、Identity 列与英文、Bots/Teams
  P2、Board 工具层与无依赖、设置模型/密钥、审批回执。
- [ ] 7.2 `cd web && nsh check`、kit `nsh check`/`nsh test`、kit lints、`git diff --check`。
- [ ] 7.3 打包 before/after，脚本生成 1280/390 × light/dark × zh/en、五态、per-file audit、
  HTML 报告；UNCOVERED=0、console/overflow 0；light/dark 亮度断言。
- [ ] 7.4 提交（`🤖jixoai/keel@quarry49⌨️`）、push、开 PR（不合并）；在 #228 写
  证据/取舍/未覆盖项。

## 8. 结果记录
- [ ] 8.1 记录实际结果、测试输出、证据路径与未覆盖项。
