# ownerbot

## ADDED Requirements

### Requirement: OwnerBot 是文本模型驱动的配置初始化基线

Keel SHALL 提供 OwnerBot 这一文本模型基线；OwnerBot MUST 在 TeamBot 运行前可用，负责为用户自动初始化配置：模型 Provider 与模型工具、本地 ASR/TTS、TeamBot/Roster/Captain 与 Desk App Profile 默认项。OwnerBot MUST NOT 直接执行 CU 动作。

#### Scenario: 首次自动初始化

- **GIVEN** 用户初次进入 Keel CU 配置且尚无可用 Team/模型配置
- **WHEN** 用户选择自动初始化
- **THEN** OwnerBot 通过文本模型完成配置并返回可读摘要
- **AND** 摘要不包含任何密钥/令牌明文

#### Scenario: 重复初始化幂等

- **WHEN** 用户再次执行自动初始化且配置未变化
- **THEN** 不产生重复 Team/模型/Profile 条目
- **AND** 返回无变化或最新版本号

### Requirement: 配置操作可审计可回滚且不泄漏凭据

OwnerBot 的配置变更 MUST 记录版本、差异与执行者；MUST 支持回滚。凭据 MUST 只以安全存储引用形式配置，MUST NOT 写入日志、模型回复、事件或 issue。

#### Scenario: 初始化失败回滚

- **GIVEN** 初始化过程中某个 Provider 校验失败
- **WHEN** OwnerBot 中止初始化
- **THEN** 已写入的部分配置回滚到上一版本
- **AND** 错误指出失败字段且不回显密钥值

#### Scenario: 回滚初始化

- **WHEN** 用户要求回滚上一次 OwnerBot 配置
- **THEN** Team/模型/Profile 恢复到前一版本并记录审计
