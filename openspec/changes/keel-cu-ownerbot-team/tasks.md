# Tasks

## 0. 记录与定稿

- [x] 0.1 在 `jixoai/keel#483` 记录 Owner 2026-12-18 决策、证据与范围；与 `jixoai/desk#5` 互链
- [x] 0.2 建立 OpenSpec change `keel-cu-ownerbot-team`（proposal/design/specs/tasks）并通过 `validate --strict`
- [ ] 0.3 独立子代理复核 change 文档并由 Owner 确认定稿；定稿前不开始实现

## 1. OwnerBot 文本模型基线与自动配置初始化

- [ ] 1.1 定义 OwnerBot 角色/Bot 类型与文本模型基线配置（可 no-thinking）；初始化前必须存在可用文本模型
- [ ] 1.2 OwnerBot 配置工具/API：自动初始化/更新模型 Provider 与模型工具、本地 ASR/TTS、TeamBot/Roster/Captain、Desk App Profile 默认项
- [ ] 1.3 幂等、版本/差异、回滚、审计；凭据仅引用安全存储，不打印/回显明文
- [ ] 1.4 Web/TUI/CLI 初始化入口与失败可读提示；未配置项可补跑
- [ ] 1.5 测试：首次初始化、重复初始化幂等、冲突回滚、未授权/缺失凭据错误、日志脱敏

## 2. 自由 Team 与成员/模型工具化

- [ ] 2.1 TeamBot 保留至少一个 captain；非 captain 成员/模型支持自由增删/替换
- [ ] 2.2 非 captain 成员/模型统一暴露为 Captain 可调用工具（schema、结果、错误、用量、停止）；成员仍按自身 Account ∩ Harness 授权
- [ ] 2.3 工具调用会话/审计与权限隔离；禁止工具化绕过 Bot 权限
- [ ] 2.4 测试：自由编队增删、Captain 调用多个成员/模型、权限不足、成员失败结构化返回、停止/取消

## 3. Captain 模型与 no-thinking 绑定

- [ ] 3.1 Bot/Team/Turn 配置支持绑定 `reasoningLevel`（不破坏既有 ModelRef/API）；默认 Captain 可配置为 no-thinking 文本
- [ ] 3.2 模型请求 patch 正确映射 `off`（如 thinking disabled）；模型不支持 off 时启动前可读错误
- [ ] 3.3 Captain 只做编排：工具路由、调用、验证、停止、汇总；支持调用 thinking 成员/工具
- [ ] 3.4 测试：no-thinking 固定生效、配置兼容、队长调用链、停止/超时

## 4. Decision/Jev 与 Desk 工具桥

- [ ] 4.1 Decision 模型作为工具调用（bbox/分类），不经会话 picker、不作为 captain
- [ ] 4.2 Desk 本地 CU observe/act/profile 工具接入；保持流式/有界内存，不把整图 base64 进内存
- [ ] 4.3 工具错误映射与重试边界；Desk 不可用时 Captain 可读错误并停止

## 5. 本地 ASR/TTS 与可选 Realtime

- [ ] 5.1 文本 Captain 前置本地 ASR（音频→文本）与后置本地 TTS（文本→音频）管线；小模型低延迟配置
- [ ] 5.2 未配置/不可用时可读错误与文本降级，不伪造语音结果
- [ ] 5.3 Realtime 模型保持可选 Provider，遵守同一 Captain/工具契约；不成为队长/语音依赖
- [ ] 5.4 测试：文本输入、语音输入/输出路径、降级、realtime 不启用仍可工作

## 6. Windows 11 联调验收

- [ ] 6.1 OwnerBot 自动初始化后启动 Team：文本 Captain 调用 Desk 工具与成员模型完成一条真实任务
- [ ] 6.2 语音路径（本地 ASR→Captain→本地 TTS）实机走查；回收进程/端口
- [ ] 6.3 脚本生成证据/报告并绑定 commit；覆盖失败/权限/回滚负向断言

## 7. 审查门禁

- [ ] 7.1 A 安全红队（独立子代理）：凭据/日志、OwnerBot 权限、工具权限隔离、本地 API 鉴权
- [ ] 7.2 B 功能与链路红队（独立子代理）：OwnerBot 幂等、自由 Team、工具化、Captain 编排、decision 工具、Desk 桥
- [ ] 7.3 C 视觉与设备红队（独立子代理）：Windows 11 实机、语音链路、界面状态与证据
- [ ] 7.4 独立复核 P0/P1 清零并归档；P2 登记 follow-up issue；主仓/相关指针同步
