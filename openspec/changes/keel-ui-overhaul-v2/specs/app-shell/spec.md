# app-shell delta (keel-ui-overhaul-v2)

## ADDED Requirements

### Requirement: 工作列与 390 顶栏

工作列 MUST 提供单一主创建入口（新建）；新建项目为次级 ghost 入口。390 列表/欢迎/输入
MUST 共用 20px gutter，项目 chip 触控高度 MUST ≥44px；390 会话态系统栏面包屑 MUST 只显示
章节名。右侧状态栏打开、主列收窄时，头部状态/模型 chip MUST 让位，保证收起按钮可达。
设置首页 MUST 保持基线不变（Owner 2026-12-17 对 #381 裁决）；1280 权限态双工作列是基线
既有问题，本 slice MUST NOT 声称修复。

#### Scenario: 工作列创建入口
- **WHEN** 读者在工作列点击「新建」或「新建项目」
- **THEN** 各走既有创建/项目 sheet 路径，能力门与行为不变
- **AND** 主按钮样式仅出现在「新建」
- **AND** 390 列表/欢迎/输入共用 20px gutter，项目 chip 触控高度 ≥44px

#### Scenario: 390 会话顶栏
- **WHEN** 390 打开一个会话
- **THEN** 顶栏只显示章节名；会话标题与模型信息由工作区头部承担
- **AND** 返回列表、共享、右侧栏入口仍可达
