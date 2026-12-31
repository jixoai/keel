# Spec delta: app-shell (keel-settings-nav-tree-selected-face, #748)

## MODIFIED Requirements

### Requirement: 设置面

设置导航 MUST 是**二级菜单树**：一级为 `settings-nav.ts` 的 6 个分组，二级为分组内
sections 直接嵌套显示；唯一 IA 表保持不变。单子项分组 MUST NOT 重复列出同名子项
（组行直接是目的地）；分组与子项的文案、图标 MUST 各自唯一。组行与子项 MUST 有
字号/字重级差。当前分区 MUST 有**唯一**整行选中面：由 sg `Tree` 自身的 selected pane
（`itemClass` `selected:bg-glass-state`）提供，`renderItem` MUST NOT 再画第二层底色；
当前行另有一条固定 3px 左指示（未选中槽位透明占位，选中不得位移图标/文字）。
分组行 MUST NOT 佩戴该选中面：展开的分组行与当前分区并存时只有分区行被选中；
折叠态分组可在其所属分区为当前时以左指示作为组级提示，但不得同时自绘底色。
行内容 MUST 占满 44px 行盒并垂直居中；子项缩进线 MUST 贯穿行高并与分组 chevron 对齐。
键盘 cursor 移动由 sg `Tree` 负责；鼠标按下折叠分组行后选中态 MUST 回到当前目的地行。
设置路由 MUST NOT 使用 `NativeShell` 的 `secondaryNav` 列或页面内二级 tabs
（`settings-section-tabs`）。≥1280 为卡片内左侧树列 `settings-nav`（宽
`SETTINGS_NAV_WIDTH_PX`）+ 阅读列 `settings-content`；<1280 首页为单列树
`settings-home-nav`，分区页由 `settings-nav-button` 打开 `settings-nav-sheet`。
展开态按设备持久化到 `keel:settings:nav-expanded-groups`。分区至少：通用、外观、
模型与 Provider、密钥、插件、快捷键、关于；模型/Provider MUST 以结构化表单呈现
（原始 JSON 只在「高级」折叠内）；密钥 MUST 只输入不回读。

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

#### Scenario: 单一选中面只在当前分区
- **WHEN** 1280 打开 `/settings/about` 且「部署与诊断」已展开
- **THEN** 仅 `关于` 树项 `aria-selected=true`，其行盒背景来自 sg `Tree` 的 selected pane，
  `renderItem` 内容层无自绘底色；「部署与诊断」组行未被选中且无选中底色
- **AND** 当前行有 `settings-nav-current-section-about` 竖条；未选中行的竖条槽位占位透明，
  选中前后图标与文字 x 坐标一致

#### Scenario: 组行展开/收起不抢当前分区选中面
- **WHEN** 当前分区为 `关于`，读者在树上按下「部署与诊断」组行将其收起，再按下展开
- **THEN** 收起态组行 `aria-selected` 不指向组行（仅 `settings-nav-current-group-deployment`
  竖条行业提示），展开后当前分区树项重新是唯一 `aria-selected=true` 的整行选中面
- **AND** 组行自绘内容不出现第二层底色

#### Scenario: 行内容满行高、缩进与 rail 对齐
- **WHEN** 任意已渲染的分组行或子项行在 web 上布局
- **THEN** `settings-nav-group-*` / `settings-nav-section-*` 内容高度等于行盒高度（44px），
  与行盒垂直中心重合；子项缩进 1px 线贯穿行高并居中于其分组 disclosure chevron 下方
- **AND** 当前行 rail 中心与行盒垂直中心重合

#### Scenario: 键盘 cursor 仍由 sg Tree 驱动
- **WHEN** 树获得焦点后按 Up/Down/Home/End
- **THEN** 选中行随键盘在可见行间移动，`aria-selected` 跟随；
  Enter 打开分区、Space/Left/Right 展开或收起分组
