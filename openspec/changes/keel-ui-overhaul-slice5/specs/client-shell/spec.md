# client-shell delta (keel-ui-overhaul-slice5)

## ADDED Requirements

### Requirement: TUI 列表的行层级与选中态

在 `--target tui` 下，对话、Board 队列、Records 与审批选项 MUST 用字形而不是背景色表达
选中与层级：当前行/当前选项 MUST 有显式前缀标记（如 `›`）；每条记录 MUST 保持主行 +
次行的两层结构；长句 MUST 在词边界截断或换到次行，MUST NOT 在窄列里折成多行后再压住
相邻行。颜色 MAY 继续使用，但 MUST NOT 是唯一区分手段。

#### Scenario: 终端 Board 队列
- **WHEN** 在 TUI 打开 Board 队列并用 j/k 移动
- **THEN** 当前行有 `›` 标记，标题与元信息分两层
- **AND** 移动后标记随选中行移动

#### Scenario: 终端 Records
- **WHEN** 在 TUI 打开 Records 并移动选中行
- **THEN** 当前行有显式标记，时间/事件/操作者→对象/结果不互相覆盖

#### Scenario: 终端审批
- **WHEN** 在 TUI 审批卡上用 ↑↓ 移动
- **THEN** 当前选项有显式标记，Enter 提交的是标记项

### Requirement: TUI 快捷键提示

Board 与 Records MUST 在终端显示快捷键提示（至少移动、打开、筛选/翻页），并与对话/
审批既有提示使用同一 muted 文本规格；提示 MUST 可聚焦或可点击以获得焦点。图形宿主
MUST NOT 显示这些终端专用提示。

#### Scenario: 终端 Board
- **WHEN** TUI 打开 Board 队列
- **THEN** 显示 `j/k 移动 · Enter 打开 · / 筛选`（英文对应文案）
- **AND** 点击提示后 j/k 生效

#### Scenario: 终端 Records
- **WHEN** TUI 打开 Records
- **THEN** 显示与 Board 一致的键盘提示规格

### Requirement: TUI 证据进入验收

每次 UI change 的验收 MUST 包含真实 `nsh test --target tui` 绘制的 cell dump（文本或
截图）覆盖对话、Board、Records、审批；MUST NOT 只用浏览器截图代替终端证据。

#### Scenario: 证据生成
- **WHEN** 生成 Slice 5 证据
- **THEN** 证据目录包含 TUI 文本/JSON cell dump 与对应断言输出
- **AND** 断言证明选中标记、提示行与行层级真实绘制
