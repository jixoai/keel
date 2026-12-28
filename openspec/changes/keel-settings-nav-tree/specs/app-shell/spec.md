# Spec delta: app-shell (keel-settings-nav-tree, #672)

## MODIFIED Requirements

### Requirement: 设置面

设置导航 MUST 是**二级菜单树**：一级为 `settings-nav.ts` 的 6 个分组，二级为分组内
sections 直接嵌套显示；唯一 IA 表保持不变。设置路由 MUST NOT 使用 `NativeShell` 的
`secondaryNav` 列，MUST NOT 出现页面内二级 tabs（`settings-section-tabs`）。≥1280 为
卡片内左侧树列 `settings-nav`（宽 `SETTINGS_NAV_WIDTH_PX`）+ 阅读列
`settings-content`；<1280 首页为单列树 `settings-home-nav`，分区页由面包屑按钮
`settings-nav-button` 打开 `settings-nav-sheet`。展开态按设备持久化到
`keel:settings:nav-expanded-groups`。分区至少：通用、外观、模型与 Provider、密钥、
插件、快捷键、关于；模型/Provider MUST 以结构化表单呈现（原始 JSON 只在「高级」折叠
内）；密钥 MUST 只输入不回读。

#### Scenario: 配置不越界
- **WHEN** 浏览工作区（非设置面）
- **THEN** 除「本会话模型」chip 外不出现任何配置项

#### Scenario: 宽屏树列与内容
- **WHEN** 1440/1280 打开设置并进入外观分组的分区
- **THEN** `settings-nav` 位于 `native-canvas` 内且在 `settings-content` 左侧，
  `settings-nav-tree` 显示 6 个分组树项，当前分区树项被选中并有当前标记
- **AND** 不存在 `settings-section-tabs`，也不存在设置路由的
  `native-secondary-nav` 列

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

## REMOVED Requirements

### Requirement: 设置二级导航在浮层卡片内保持原生 slot

**Reason**: 取代为二级菜单树：pinned sg `NativeShell` 的 `secondaryNav` 行是扁平的
（无 children/展开态/`aria-expanded`），无法承载分组下的 sections；设置导航改由设置页
自己在 fill 内容内绘制树列（≥1280）或打开同一棵树（<1280），见 MODIFIED「设置面」。

**Migration**: 删除 `web/src/screens/settings-secondary-nav.ts`、`web/App.tsx` 中
设置路由的 `secondaryNav` 接线与 `SectionTabs`（`settings-section-tabs`）；测试改按
`settings-nav-tree` / `settings-nav-group-*` / `settings-nav-section-*` 寻址。
