# agent-board delta (keel-board-i18n)

## ADDED Requirements

### Requirement: 任务面文案必须由 locale 驱动

任务面的所有可见文案 MUST 来自 `web/locales/{en,zh-CN}.json` 的 `board.*`
命名空间：状态、筛选、租约/期限、空态、错误、确认、频道、新建任务、监视器、
定时任务、权限提示与动作反馈。`web/src/data/board.ts` 与 board 屏幕 MUST NOT
把中文字面量直接作为渲染文案；注释、用户/服务器数据（任务标题、人名、频道名、
服务端错误原文）不属于界面文案。

两种 locale 的 `board.*` 键集合 MUST 一致。缺失键 MUST 由运行时显示为
`<locale>.<key>`（nsh 的缺键行为），MUST NOT 回退到写死中文；测试 MUST 断言
缺键可见。切换 locale 后已挂载的 board MUST 原地更新，MUST NOT 需要重载。

#### Scenario: 英文 locale 的主路径没有中文

- **WHEN** 设备 locale 为 `en`，用户打开任务面队列、任务页、新建任务、同步或自动化
- **THEN** 渲染文本中的界面文案为英文
- **AND** 除 fixture/用户数据外没有中文字符
- **AND** 队列、状态、空态、错误、确认、频道与筛选文案都来自 `board.*`

#### Scenario: 中文 locale 保持既有文案

- **WHEN** 设备 locale 为 `zh-CN`，用户打开同一组页面
- **THEN** 界面显示既有的中文文案（任务队列、新建任务、全部频道、打开、已认领、
  前置依赖等）
- **AND** 不显示英文占位文案

#### Scenario: 缺键可见而不是中文兜底

- **WHEN** 代码读取一个两种 locale 都不存在的 `board.*` 键
- **THEN** 运行时返回 `<locale>.<key>`（例如 `en.board.missing.key`）
- **AND** 返回值不是空串，也不是任何写死的中文

### Requirement: 任务面控件按角色使用 kit 尺寸令牌

任务面控件 MUST 按角色映射到组件库尺寸令牌，MUST NOT 为单个页面新增一次性高度
数字：标准动作、表单字段、对话框与空态动作使用 `field`（34px）；视图与状态 tab
使用 38px 的 `rowHeight.line` tab 线；dense 行内/图标动作使用 `default`（28px）；
手机 MUST 经 `touchStyle()`/`touchHeightProp()` 清过 44px 触控下限。本要求只收敛
尺寸与令牌，不改变 #197 负责的视觉结构（状态 tab IA、403 页头、Sheet 尺寸、状态色、
同步开关、错误文案、行高/纸面宽度）。

#### Scenario: 1440 的角色高度

- **WHEN** 1440 视口打开任务面
- **THEN** 标准按钮与字段高度为 34px
- **AND** 视图/状态 tab 高度为 38px
- **AND** dense 图标动作为 28px

#### Scenario: 390 的触控下限

- **WHEN** 390 视口打开任务面、新建任务或筛选
- **THEN** 同一组按钮、tab、字段与 sheet 动作的实测高度 ≥44px

#### Scenario: 尺寸不改变行为

- **WHEN** 仅应用尺寸/令牌收敛
- **THEN** 频道切换、断线重连、新建任务、筛选、监视器/定时任务与五态行为不变
- **AND** 既有 test ID 与路由深链不变
