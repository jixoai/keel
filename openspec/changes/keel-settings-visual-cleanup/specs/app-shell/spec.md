# Spec delta: app-shell (keel-settings-visual-cleanup, #713)

## MODIFIED Requirements

### Requirement: 设置面

设置导航 MUST 是**二级菜单树**：一级为 `settings-nav.ts` 的 6 个分组，二级为分组内
sections 直接嵌套显示；唯一 IA 表保持不变。单子项分组 MUST NOT 重复列出同名子项
（组行直接是目的地）；分组与子项的文案、图标 MUST 各自唯一。组行与子项 MUST 有
字号/字重级差；当前分区 MUST 有整行选中表面与左指示（不得只靠右侧勾）。栏顶
MUST NOT 重复「设置」标题。面包屑行 MUST 只有一个返回/首页入口。设置路由 MUST NOT
使用 `NativeShell` 的 `secondaryNav` 列或页面内二级 tabs（`settings-section-tabs`）。
≥1280 为卡片内左侧树列 `settings-nav`（宽 `SETTINGS_NAV_WIDTH_PX`）+ 阅读列
`settings-content`；<1280 首页为单列树 `settings-home-nav`，分区页由 `settings-nav-button`
打开 `settings-nav-sheet`。展开态按设备持久化到 `keel:settings:nav-expanded-groups`。
模型/Provider MUST 以结构化表单呈现（原始 JSON 只在「高级」折叠内）；密钥 MUST 只输入不回读。
「关于」页 MUST 含品牌块（图标/字标 + 产品名 + 版本标题级）、Key-Value 网格与诚实空态
（开发构建不得显示假徽章或「—」）；折叠行 MUST 传描述性标题、说明与语义图标，
且 MUST 只呈现一层边框。

#### Scenario: 配置不越界
- **WHEN** 浏览工作区（非设置面）
- **THEN** 除「本会话模型」chip 外不出现任何配置项

#### Scenario: 宽屏树列与内容
- **WHEN** 1440/1280 打开设置并进入外观分组的分区
- **THEN** `settings-nav` 位于 `native-canvas` 内且在 `settings-content` 左侧，
  `settings-nav-tree` 显示分组树项，当前分区树项被选中并有整行选中表面
- **AND** 不存在 `settings-section-tabs`，也不存在设置路由的
  `native-secondary-nav` 列

#### Scenario: 单子项分组不重复
- **WHEN** 分组下只有一个与分组同名的 section（例如团队与权限）
- **THEN** 该分组行直接是目的地，不出现同名子项
- **AND** 无任何分组与其子项共用同一文案或图标

#### Scenario: 展开、收起与持久化
- **WHEN** 在树上按下折叠的分组行（或聚焦后按 Enter/Space/Right）
- **THEN** 该分组树项 `aria-expanded` 为 true，其分区行出现，展开集合写入
  `keel:settings:nav-expanded-groups`
- **AND** 以该存储值重新打开应用时，该分组仍展开

#### Scenario: 深链展开归属分组
- **WHEN** 以 `/settings/secrets` 进入设置
- **THEN** `account` 分组自动展开，`密钥` 树项被选中，内容显示密钥分区
- **AND** 用户随后收起该分组时不再被强制展开

#### Scenario: 窄屏与手机同一棵树
- **WHEN** 768/1024 或 390 打开 `/settings`
- **THEN** 页面不渲染 `settings-nav` 列，内容为单列树（`settings-home-nav`）
- **AND** 进入分区后按 `settings-nav-button` 打开 `settings-nav-sheet`，其中是同一棵树；
  按下分区后抽屉关闭并进入该分区

#### Scenario: 权限不足的分区行
- **WHEN** 缺少 `model.read` 时打开设置
- **THEN** 模型分组的分区行带锁标记（`settings-nav-locked-models`）且仍可按下
- **AND** 进入该分区显示页面级权限面，且不发出该分区的读取请求

#### Scenario: 面包屑只有一个返回入口
- **WHEN** 1280 打开 `/settings/about`
- **THEN** 面包屑行只有一个返回工作区/首页入口，且其标签明确
- **AND** 不出现无标签的 `panel` 图标按钮

#### Scenario: 关于页品牌与空态
- **WHEN** 在本机开发构建打开 `/settings/about`
- **THEN** 页面显示品牌块、产品名与版本
- **AND** 空值不显示假徽章或「—」占位行，缺失行直接隐藏

#### Scenario: 折叠行单层边框
- **WHEN** 展开「高级」折叠区
- **THEN** 折叠区域只有一层可见边框（外层 Card 是唯一的面，Collapsible 为 bare 形态）
- **AND** 折叠行有具体动作标题、说明与语义图标
