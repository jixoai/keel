# Spec delta: client-shell (keel-floating-canvas-adoption, #602)

## ADDED Requirements

### Requirement: 浮层壳下全路由保持 fill 与无外层滚动

`floatingCanvas` 开启时全部产品路由（workspace/board/teams/settings/plugins/
records/identity）MUST 继续以 `contentMode="fill"` 渲染在卡片内容列内：无可滚动
的 `native-shell-scroll`，页面/列各自拥有内部滚动且高度有界；390 无横向溢出；
390/768/1024 的卡片内容宽度 MUST 由实测断言（768 约 560 px，390 约 374 px）。

#### Scenario: 1440 路由遍历

- **WHEN** 1440 依次打开 workspace/settings/board/teams/plugins
- **THEN** 每路由 `native-shell-fill` 存在、`native-shell-scroll` 不存在，
  `native-canvas` 保持

#### Scenario: 390 单列

- **WHEN** 390 打开工作区会话
- **THEN** 页面内容对齐卡片内容宽度（约 374 px），无横向溢出，底部手机导航仍在

### Requirement: 浮层卡片内会话与输入区几何

会话页在浮层卡片内 MUST 保持既有几何契约：header 下沿与 `conversation-viewport`
上沿对齐，dock 在视口之外；390 的 20 px gutter 与 ≥44 px 触控保持；1440 右栏
关闭/开启两种状态下忙碌输入区 发送/停止/模式控件不溢出。上述断言 MUST 以卡片
内容坐标重写，MUST NOT 硬编码窗口宽度 390。

#### Scenario: 390 对齐

- **WHEN** 390 打开长会话
- **THEN** `conversation-viewport` 的 x 与宽度等于浮层卡片内容（实测 x=8、w=374），
  位于 `native-toolbar`（整窗 chrome 条）下沿之下；消息叶不越出卡片内容边界，无横向溢出
  （实测 2026-12-23：header 是 NativeShell 的整窗工具条 x=0/w=390，卡片在 8 pt inset
  之下，故以卡片内容坐标断言 viewport，不断言 header 等于卡片宽度）

#### Scenario: 右侧栏打开

- **WHEN** 1280 打开会话并展开右栏
- **THEN** `composer-send`/`composer-stop`/`composer-mode`/placeholder 全部位于
  `composer-surface` 内且不裁剪
