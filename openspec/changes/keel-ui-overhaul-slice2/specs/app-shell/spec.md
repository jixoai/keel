# app-shell delta (keel-ui-overhaul-slice2)

## ADDED Requirements

### Requirement: 欢迎态输入面底部 inset

欢迎/空会话态（`ComposerDock` draft 布局）的输入面底部 MUST 与普通会话态保持一致的
16px 呼吸（390 使用同一 gutter 体系），MUST NOT 贴在底部导航或视口边缘。

#### Scenario: 390 欢迎态
- **WHEN** 390×844 打开空会话欢迎页
- **THEN** `composer-surface` 底边与底部导航之间可见 16px inset，无横向溢出

#### Scenario: 1280 欢迎态
- **WHEN** 1280×900 无打开会话
- **THEN** 欢迎输入面与会话态输入面的底部 inset 差值 ≤1px

### Requirement: 390 英文欢迎主句

390 宽度下的英文欢迎主句 MUST 以词为单位完整换行，MUST NOT 出现单字/孤词独占一行
（如 "thing" 单独成行）；中文主句保持既有字面。

#### Scenario: 390 英文欢迎
- **WHEN** 390×844 英文 locale 打开欢迎页
- **THEN** "Start with one thing" 不产生孤词行，标题块不横向溢出
