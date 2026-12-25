# voice-io

## ADDED Requirements

### Requirement: 复用现有 speech 工具的本地 ASR/TTS 基线

Keel 语音适配层 SHALL 在现有 `speech_tts` / `speech_stt` 工具与 `/v1/media/audio/*` 路由上增加本地小模型后端（部署配置选择 backend/model），MUST NOT 新增第二套语音工具名或并行音频路由。为文本 Captain 提供前置本地 ASR（音频→文本）与后置本地 TTS（文本→音频）：语音输入 MUST 转为 Captain 可处理的文本，Captain 输出 MUST 可交给本地 TTS 播放；未配置或模型不可用时 MUST 返回可读错误并保留文本路径，不伪造语音结果，不把原始音频写入日志。

#### Scenario: 语音输入走文本 Captain

- **GIVEN** 文本 Captain 与本地 ASR/TTS 后端已配置
- **WHEN** 用户以语音发起任务
- **THEN** 本地 ASR 先将语音转为文本并交给 Captain
- **AND** Captain 以文本推理与工具编排，不要求 realtime 模型

#### Scenario: 语音输出

- **WHEN** Captain 生成最终文本回复且本地 TTS 可用
- **THEN** 本地 TTS 合成并生成 audio artifact 交客户端播放
- **AND** 合成失败或客户端播放失败时返回文本回复与可读错误，不伪造播放成功

#### Scenario: 未新增第二套语音工具

- **WHEN** 检查模型可见工具与音频路由
- **THEN** 语音仅通过既有 `speech_tts`/`speech_stt` 与音频路由暴露
- **AND** 不存在新并行语音工具名

### Requirement: Realtime 模型可选且不担任 Captain

Realtime 模型 MAY 作为可选 Provider 通过现有独立 `/v1/realtime` surface 启用，但 MUST NOT 成为语音或 Captain 的强制依赖，MUST NOT 担任 Captain；Captain 首期必须为文本模型。未启用 realtime 时，文本 Captain + 本地 ASR/TTS 路径 MUST 完整可用。

#### Scenario: 未配置 realtime

- **GIVEN** 系统未配置 realtime Provider
- **WHEN** 使用文本 Captain + 本地 ASR/TTS
- **THEN** 语音/文本任务正常执行
- **AND** 不因 realtime 未配置而拒绝启动

#### Scenario: Realtime 可选启用

- **GIVEN** 系统配置了 realtime Provider
- **WHEN** 用户选择 realtime 语音入口
- **THEN** 它作为独立语音 surface 工作并可被停止
- **AND** 不改变 Captain 必须为文本模型的约束
