# voice-io

## ADDED Requirements

### Requirement: 文本 Captain 通过本地 ASR/TTS 获得语音能力

Keel SHALL 为文本 Captain 提供前置本地 ASR（音频→文本）与后置本地 TTS（文本→音频）的语音封装；MUST 支持本地小模型。语音输入 MUST 转为 Captain 可处理的文本，Captain 输出 MUST 可交给本地 TTS 播放。未配置或模型不可用时 MUST 返回可读错误并保留文本路径。

#### Scenario: 语音输入走文本 Captain

- **GIVEN** 文本 Captain 与本地 ASR/TTS 已配置
- **WHEN** 用户以语音发起任务
- **THEN** 本地 ASR 先将语音转为文本并交给 Captain
- **AND** Captain 以文本推理与工具编排，不要求 realtime 模型

#### Scenario: 语音输出

- **WHEN** Captain 生成最终文本回复且 TTS 可用
- **THEN** 本地 TTS 播放该回复
- **AND** 播放/合成失败时返回文本回复与可读错误，不伪造播放成功

### Requirement: Realtime 模型可选且不改变 Captain 契约

Realtime 模型 MAY 作为可选 Provider 启用，但 MUST NOT 成为语音或 Captain 的强制依赖；启用时仍 MUST 遵守 Captain 的编排/工具/停止契约。未启用 realtime 时，文本 Captain + 本地 ASR/TTS 路径 MUST 完整可用。

#### Scenario: 未配置 realtime

- **GIVEN** 系统未配置 realtime Provider
- **WHEN** 使用文本 Captain + 本地 ASR/TTS
- **THEN** 语音/文本任务正常执行
- **AND** 不因 realtime 未配置而拒绝启动

#### Scenario: Realtime 可选启用

- **GIVEN** 系统配置了 realtime Provider
- **WHEN** 用户选择 realtime 入口
- **THEN** 它使用同一 Captain 工具契约并可被停止
