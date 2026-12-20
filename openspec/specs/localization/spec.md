# localization Specification

## Purpose
Define the app's localization foundation and the contract for the identity
surfaces this change touches.

## Requirements

### Requirement: The app loads English and Chinese translations

The app MUST provide `web/locales/en.json` and `web/locales/zh-CN.json` through
NSH's `locales/` mechanism and MUST use `t(key)` from `nsh/i18n` for displayed
text. Every key used by the touched identity, account, Bot, permission and
settings surfaces MUST exist in both files with the same `%{name}` parameters.

#### Scenario: both languages resolve
- **WHEN** the app is opened with `locale: "zh-CN"` or `locale: "en"`
- **THEN** every touched identity string resolves from the matching file
- **AND** a missing key is visible as `<locale>.<key>`, never silently blank

#### Scenario: fallback
- **WHEN** the requested locale has no translation for a key
- **THEN** NSH falls back through the shorter tags and then English
- **AND** the app does not crash or render an empty control

### Requirement: Locale defaults to the system and can be switched

The app MUST follow the user's preferred language by default. Settings → 外观
MUST offer system / 中文 / English; a choice MUST apply immediately through
`setLocale`, MUST persist under `keel:locale`, and MUST be restored at boot.
Choosing system MUST call `setLocale(null)`.

#### Scenario: system default
- **WHEN** no preference is stored
- **THEN** the app shows the first preferred language it has translations for
- **AND** an unsupported preferred language falls back to English

#### Scenario: switch and restart
- **WHEN** the reader chooses English
- **THEN** the touched identity surfaces render English without a reload
- **AND** the next launch restores English from storage

### Requirement: New strings are keyed, not hardcoded

Every new identity/account/Bot/permission string MUST be added as a translation
key in both locales. Untouched legacy screens MAY remain hardcoded for this
change, but the remaining migration MUST be documented in the change tasks so a
later change can finish it without re-discovering the gap.

#### Scenario: review a new string
- **WHEN** a new identity string is added
- **THEN** the same key exists in `en.json` and `zh-CN.json`
- **AND** the component calls `t` at render time, so a language switch updates it

#### Scenario: documented remainder
- **WHEN** the change closes
- **THEN** `tasks.md` lists the surfaces still hardcoded
- **AND** the list is honest about what this change did not migrate

### Requirement: 工作区与外壳文案双语一致

本次改动的外壳、工作列默认视图（Sessions/Bots/权限态等）、欢迎页、输入区、右侧状态栏事实文案、
`reasoningLabel` 与错误面文案 MUST 经 `t(key)` 渲染并在 `en`/`zh-CN` 同时存在同参数 key；
中文保持既有字面，英文完整。fixture 用户内容可保持原文；错误原因 MUST 走 locale 且不得
出现 `fixture` 等内部词。模型选择器对话框、对话正文/审批卡、Projects 深层与 Project 表单
留待 Slice 2/4，MUST 在 tasks.md 与 PR 列明。

#### Scenario: 英文环境工作区
- **WHEN** 以 `locale: "en"`（或英文系统）打开 `/?fixture=1`
- **THEN** NativeShell 工具条/标题/分组、完整 `labels`、一级导航、工作列头/模式/搜索/空态/欢迎页/输入面占位、右侧状态栏事实与模型思考档均为英文
- **AND** 除 fixture 用户内容外，无中文硬编码标签；错误面不含 `fixture` 内部词

#### Scenario: 中文环境不回归
- **WHEN** 以 `locale: "zh-CN"` 打开同一路由
- **THEN** 工作区关键文案保持既有中文字面（工作、新建、新建项目、搜索工作等）
- **AND** 切换语言后无需刷新即生效

#### Scenario: 390 顶栏不截断
- **WHEN** 390 宽度打开会话
- **THEN** NativeShell 手机工具条隐藏 `headerMeta`；桌面上下文按 `!isMobile()` 不进入「更多」sheet
- **AND** 标题/返回与最小关键动作按当前语言渲染，不出现被截断的会话标题单字
