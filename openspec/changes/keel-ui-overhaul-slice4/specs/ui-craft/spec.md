# ui-craft delta (keel-ui-overhaul-slice4)

## ADDED Requirements

### Requirement: Records 表格以事件为主信息

Records 表格 MUST 把「事件」作为主信息，MUST NOT 让事件句子被操作者/对象列挤成截断的半句。
表格列 MUST 收敛为时间、事件、结果三列：事件单元格包含主行与「操作者 → 对象」次行，
结果单元格只放一个结果徽标。时间 MUST 单行显示。详情 MUST 使用「标题/徽标 → 事实 →
拒绝原因 → 相关动作」层级。390 MUST 使用卡片化布局，事件为主行，结果在右上。

#### Scenario: 1280 Records
- **WHEN** 1280×900 打开 Records
- **THEN** 事件句子为主行且不被截断，操作者/对象在次行，结果列只有一个徽标
- **AND** 详情显示标题、事实、拒绝原因（若有）与相关动作四个层级

#### Scenario: 390 Records
- **WHEN** 390×844 打开同一页
- **THEN** 每个条目是一张卡片：事件主行、时间 · 操作者 · 对象次行、结果在右上
- **AND** 卡片与筛选控件命中区 ≥44px，无横向溢出

### Requirement: Records 选中行可辨认

1280 列表 MUST 给当前详情对应的行一个整行选中态（底色或左色条），默认打开第一条时
也要显示。两条记录句子相同时，MUST 靠行选中态区分，MUST NOT 只靠详情标题区分。
403 读取拒绝 MUST 是整页权限门禁，MUST NOT 在权限面之上保留可点的导出与筛选栏。

#### Scenario: 1280 同名记录
- **WHEN** 详情默认停在最新一条，读者点第二条同名事件
- **THEN** 整行选中态从第一行移到第二行，详情随行切换
- **AND** 首屏未点击时第一条已带整行选中态

#### Scenario: Records 权限
- **WHEN** 账本读取返回 403
- **THEN** 页面只显示权限面，不渲染 Export CSV 或筛选栏

### Requirement: Identity 列表列有意义且详情分层

账号表 MUST NOT 保留与账号副行重复的独立「类型」列；类型 MUST 并入账号副行。
权限组表 MUST 用同一种徽标语言表达 Built-in/Custom。英文标题 MUST 使用复数
「Accounts」，成员数 MUST 使用正确单复数。账号/权限组详情 MUST 使用稳定的
「标题 → 事实 → 动作」层级，390 MUST 保持卡片化与 44px 命中区。390 账号卡的权限组
与最近活动 MUST 分行显示，英文「Last active …」MUST NOT 被截成 `last Today …`。

#### Scenario: 英文账号与权限组
- **WHEN** 以 `locale: "en"` 打开账号与权限组索引
- **THEN** 标题为 Accounts/Groups，类型与成员数语法正确，无重复类型列
- **AND** 空/错/权限态与详情动作均为英文

#### Scenario: 390 详情
- **WHEN** 390×844 打开一个账号或权限组详情
- **THEN** 标题、事实与动作顺序稳定，按钮命中区 ≥44px，无横向溢出

### Requirement: Board 工具层与行内噪声

Board 队列在 1280 MUST 把主状态、子状态与筛选入口收在两层工具内：主状态 tabs 一行，
子状态 chips 与筛选入口一行；五个筛选与通道管理 MUST 收进同一个渐进披露，MUST NOT 在
首屏平铺五个 Select。Filters 入口 MUST 在每一个主 tab（打开/已完成/已失败/已取消/全部）
上可见并可打开 Sheet，MUST NOT 被 `打开` 一档门控。390 MUST 保持 Filters 按钮打开
BottomSheet。行内 MUST NOT 在任务没有依赖时渲染「无依赖 / No dependencies」。

#### Scenario: 1280 队列首屏
- **WHEN** 1280×900 打开 Board 队列
- **THEN** 首屏只有主状态 tabs、子状态 chips + Filters 一行与队列行，没有平铺筛选带
- **AND** 展开 Filters 后可以看到通道/项目/标签/创建者/指派对象/归档

#### Scenario: 任一主 tab 的 Filters
- **WHEN** 1280 或 390 切到已完成/已失败/已取消/全部
- **THEN** Filters 入口仍然可见，点击打开同一个 Sheet
- **AND** 子状态 chips 只在打开档出现

#### Scenario: 无依赖任务
- **WHEN** 队列里一个任务没有前置依赖
- **THEN** 行内不出现「无依赖」或「No dependencies」

### Requirement: 设置内容页的稳定排版

设置内容页 MUST NOT 在只有一个 section 的组里渲染重复的 section tab。模型价格与计费单位
MUST 作为一个不可拆分的语义整体显示，MUST NOT 让 `·` 或 `/ 1M tokens` 孤立成行；
390 的窄版事实 MUST 把价格与单位放进同一句，MUST NOT 让单位独占第三行。
密钥加载 MUST 使用与行同形的骨架（MUST NOT 使用 spinner）。密钥行 MUST 使用稳定的
两行布局：名称/预览一行，时间与 Delete 一行且 Delete 不折行。

#### Scenario: 390 模型接入
- **WHEN** 390×844 打开 设置 → 模型接入
- **THEN** 页面标题只出现一次（breadcrumb 之外不再有重复 section tab + 标题）
- **AND** 价格与 `per 1M tokens` 不出现孤立的 `/ 1M tokens` 行

#### Scenario: 390 密钥
- **WHEN** 390×844 打开 设置 → 密钥
- **THEN** 加载态是与密钥行同形的骨架，完成后每行两行布局，Delete 完整单行

### Requirement: 管理列表的错误/空/成功态

Bots 与 Teams 的错误态 MUST NOT 显示伪造的 0 计数徽标。空态 MUST 只有一个创建动作：
如果头部与空态都会渲染同一个 Add，其中一个 MUST 让位。

#### Scenario: Bots 错误态
- **WHEN** 列表读取失败
- **THEN** 头部不显示「0 个 / 0 可用」这类未读到的计数
- **AND** 页面显示错误原因与重试

#### Scenario: Teams 空态
- **WHEN** 没有任何团队
- **THEN** 页面上只有一个「New team」创建入口

### Requirement: Bots/Teams 表格列

Bots MUST 把 Model kind 与 Default model 合并为一列：模型名为第一行，provider（以及
非 text 的 kind）为第二行；表头 MUST NOT 折成两行。Teams 的使命列 MUST 在 1280 获得足够
宽度显示完整一句，成员列 MUST 收窄为数字。

#### Scenario: 1280 Bots 表头
- **WHEN** 以英文打开 Bots 索引
- **THEN** 表头「Model」不折行，同一列显示模型名与 provider

#### Scenario: 1280 Teams 使命
- **WHEN** 1280×900 打开 Teams 索引
- **THEN** 使命列显示完整一句（fixture 的使命），不被 12 字截断
