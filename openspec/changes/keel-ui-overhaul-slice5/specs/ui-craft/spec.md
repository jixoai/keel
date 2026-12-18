# ui-craft delta (keel-ui-overhaul-slice5)

## ADDED Requirements

### Requirement: Board Filters 关闭路径保留筛选

Board Filters 的任何关闭路径（Done/Reset 之外的 Escape、backdrop、页面 Escape、sheet 自身
`onOpenChange`）MUST 经过同一个关闭函数：先记录当前 query，关闭后恢复被 overlay 的 history
回退改写的地址。MUST NOT 只把 `filterSheetOpen` 置 false 而绕过恢复逻辑。

#### Scenario: 1280 / 390 Escape 关闭
- **WHEN** 打开 Filters，选「只看归档」后按 Escape
- **THEN** Sheet 关闭，工具栏仍显示 `Filters · 1` 与活动 chip
- **AND** 地址仍带 `archived=1`，刷新后筛选不丢失

#### Scenario: 页面 Escape
- **WHEN** Filters 打开时按页面 Escape
- **THEN** 与 Sheet 自身 Escape 走同一关闭路径并保留筛选

### Requirement: 键盘焦点与 Tab 顺序可见

Board 工具条、Records 筛选与本页首行 MUST 在键盘 Tab 下按阅读顺序获得焦点，并显示
不依赖浏览器默认样式的焦点环（2px 前景色）。焦点进入 overlay 后 Tab MUST 留在 overlay
内，Escape MUST 关闭 overlay 并把焦点还回触发控件。

#### Scenario: Board 键盘行走
- **WHEN** 1280 打开 Board，连续按 Tab
- **THEN** 焦点依次经过筛选入口与队列首行，焦点环可见
- **AND** 打开 Filters 后 Escape 关闭且焦点回到 Filters 入口

#### Scenario: Records 键盘行走
- **WHEN** 1280 打开 Records，连续按 Tab
- **THEN** 焦点经过时间范围、结果筛选与首行，行有焦点环

### Requirement: 减弱动态

`prefers-reduced-motion` 下所有 App 层动效 MUST 归零：列表增删的布局动画、卡片淡入、
流式光标脉冲 MUST 停止或立即完成；颜色、焦点与交互结果 MUST 保留。MUST NOT 用固定
时长动画绕过宿主 reduceMotion。

#### Scenario: reduced motion 列表
- **WHEN** 以 `reducedMotion: true` 打开工作区并新增/删除会话
- **THEN** 列表行立即重排，无 220ms 过渡
- **AND** 选中态与焦点仍正确

#### Scenario: 普通动效保留
- **WHEN** reducedMotion 关闭
- **THEN** 列表动画与既有反馈仍按设计出现

### Requirement: 390 页头主操作独占一行

390 的书籍页头 MUST 把主操作放在标题与描述之下的一整行（右对齐），MUST NOT 与标题
抢同一行导致标题被挤成两行或动作贴边。1280 保持标题行右侧动作。

#### Scenario: 390 页头
- **WHEN** 390×844 打开 Bots/Teams/Records 页头
- **THEN** 主操作在独立一行，标题完整显示
- **AND** 操作命中区 ≥44px

### Requirement: 表格加载骨架与行同形

表格加载骨架 MUST 与实际表头和行结构同形：一行表头条 + 至少 5 行、每行有与列数对应
的文本条/头像块，行高与真实行一致；MUST NOT 只有一条脱离行结构的文本条。

#### Scenario: Records 加载
- **WHEN** 打开 Records 且读取未返回
- **THEN** 骨架显示表头条与 7 行三列条块，行高与真实行一致

#### Scenario: Identity 加载
- **WHEN** 打开账号/权限组索引且读取未返回
- **THEN** 骨架与对应表的列结构一致，无 spinner

### Requirement: Board 频道入口与错误态

Board MUST NOT 在页头保留与 Filters 内频道筛选重复的「频道与视图」折叠行；频道切换与
频道管理 MUST 收进 Filters 渐进披露。队列读取失败且没有可显示行时，页头 MUST NOT 显示
绿色 `Live`；MUST 显示与连接状态一致的「未连接/已断开」中性或警告态。

#### Scenario: 1280 页头
- **WHEN** 1280 打开 Board
- **THEN** 页头只有 View tabs 与 Filters，没有第二个频道折叠行
- **AND** 打开 Filters 可切换频道并进入频道管理

#### Scenario: 错误态徽标
- **WHEN** 队列读取失败、零行可显示
- **THEN** 页头徽标不是绿色 Live，且错误面与徽标状态一致

### Requirement: Teams 使命可读

Teams 列表的使命列 MUST 显示两行并带完整 mission 的 tooltip（悬停/聚焦可读全文）；
390 卡片与详情摘要同样保留两行与 tooltip。MUST NOT 只截断两行而无处查看全文。

#### Scenario: 1280 使命
- **WHEN** 1280 打开 Teams，某使命超过两行
- **THEN** 单元格显示两行省略，tooltip 显示完整使命

#### Scenario: 390 使命
- **WHEN** 390 打开 Teams 卡片
- **THEN** 使命显示两行，点击卡片可进入详情查看全文

### Requirement: 筛选计数单复数

Board 的筛选计数 MUST 在英文中按数量使用 `1 filter` / `N filters`，中文保持「N 个筛选」；
工具栏与 Sheet 内计数 MUST 使用同一规格。

#### Scenario: 单个筛选
- **WHEN** 英文界面只应用一个筛选
- **THEN** 显示 `Filters · 1` 或 `1 filter`，不出现 `1 filters`

### Requirement: Records 整行可点与详情可达

1280 Records 的时间、事件、结果三个单元格 MUST 都能打开同一详情；390 详情 sheet MUST
提供足够高度与滚动底部留白，使 Related 动作与 Close 均可达，不被页脚裁切。

#### Scenario: 1280 非事件格
- **WHEN** 点击时间格或结果格
- **THEN** 详情切换到该行，选中态保持一致

#### Scenario: 390 详情底部
- **WHEN** 390 打开拒绝记录的详情并滚到底
- **THEN** Related 动作完整可见，Close 固定在页脚且不遮挡内容

### Requirement: 五态使用真实 App 壳

五态证据 MUST 在真实 App 壳（系统栏 + 一级导航 + 内容区）拍摄；MUST NOT 用只挂载内容页
的 harness 裸屏冒充。开发 fixture MAY 提供 evidence-only 状态开关，但产品路径 MUST NOT
读取这些开关。

#### Scenario: Records 五态
- **WHEN** 以 `?fixture=1&recordsState=error|loading|forbidden|unavailable|empty` 打开真实 App 的 Records
- **THEN** 截图包含系统栏与一级导航，内容区显示对应状态

#### Scenario: 产品路径
- **WHEN** 普通产品启动（无 fixture 参数）
- **THEN** 状态开关不生效，读取真实接口
