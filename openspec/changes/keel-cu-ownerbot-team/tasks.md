# Tasks

## 0. 记录与定稿

- [x] 0.1 在 `jixoai/keel#483` 记录 Owner 2026-12-18 决策、证据与范围；与 `jixoai/desk#5` 互链
- [x] 0.2 建立 OpenSpec change `keel-cu-ownerbot-team`（proposal/design/specs/tasks）并通过 `validate --strict`
- [x] 0.3 独立子代理复核 change 文档；修复 P0/P1 后再次独立复核（PASS）
- [x] 0.4 Owner 2026-12-18 在 ZCode 会话回复 A，批准按当前 change 定稿并进入实现拆分；`await-owner` 已摘除
- [x] 0.5 与 Desk 冻结共享 CU contract（端点/schema/配对 token/错误码/事件/版本/幂等键/截图传输）；Depends on Desk tasks 0.5；验收：契约测试通过；证据：Desk PR #8（squash `f7c0c3c`，head `f3eadad`），独立复核 2 轮后 `MERGE`（P0=0/P1=0），`docs/cu-contract.md` 1262 行；`openspec validate --strict`；契约测试由 4.x / Desk 2.x 实现
## 1. Owner Bot 扩展与自动配置初始化

- [x] 1.1 复核并扩展现有 seeded Owner Bot（不重复 seed、不覆盖 operator-created、保留无模型/占位模型语义）：默认模型为文本模型，CU 配置初始化需要真实文本模型 reconcile；OwnerBot Harness 默认排除 `computer_use` 等 CU 执行工具；验收：单测/回归现有 owner-bot/identity-access 场景；证据：PR #494（squash `3397b7e`，head `e90e681`），窗口清理、`update_bot` 自授权拦截、worker 可配置 CU 工具、文本基线/reconcile 单测通过；`go test ./cmd/keel -run 'Owner|ConfigureCU' -count=1`、`go vet`、CI 10 jobs 绿
- [x] 1.2 新增 `owner.configure_cu` 闭合动作与 permission registry key `cu.configure`：扩展 `internal/toolsurface/owner.go` 与 `cmd/keel/owner_tool.go`，校验/权限检查先于写入；验收：schema/hint/permission 测试；证据：PR #494（squash `3397b7e`，head `e90e681`），schema enum/描述、权限目录/UI locale、权限先于解码、Owner Bot 限定/模型基线校验/可读 hint 测试通过；1.3/1.4 接线前返回明确 `not_implemented`（不伪成功）
- [x] 1.3 `configure_cu` 自动初始化 Keel 配置：模型 Provider/模型工具、TeamBot/Roster/Captain、本地 ASR/TTS；保留现有 create/update 动作规则；验收：幂等/重复执行/无变化测试；证据：PR #500（squash `89cef4b`，head `d5df39d`），plan-then-apply 预检全先于写入、team_bot.manage/资源授权/Owner baseline 守卫对齐既有规则、默认 team 只首建不覆盖用户自定义、幂等/重复/no-op 测试通过；边界：Provider 校验而非新建、ASR/TTS readiness 标 unverified、默认 team 声明 cuCapable=false；P2 见 jixoai/keel#501
- [x] 1.4 通过 Desk API 初始化/更新 App Profile 默认项：每步幂等键/期望版本（乐观并发）；Desk 不可用返回可读状态；失败补偿顺序（Desk Profile 恢复 previous revision 内容并作为新 revision/version 写入（逐条补偿，不覆盖并发修改） → Keel 配置回滚）；审计 before/after/actor；验收：Desk 中途不可用/版本冲突/回滚/重复执行测试；证据：PR #500（squash `89cef4b`，head `d5df39d`），deskcu 回环客户端/token 缺失 fail-closed、deterministic key 含 revision/retry、409 重读、逐条补偿与 drift 不覆盖、可重试 DeleteTeamBot、residual/incomplete 如实上报、审计脱敏与中途断线测试通过；P2 见 jixoai/keel#501
- [ ] 1.5 Web/TUI/CLI 初始化入口与失败可读提示；未配置项可补跑；验收：UI/CLI 测试 + 文档更新
- [x] 1.6 测试：首次初始化、重复幂等、冲突回滚、未授权/缺失凭据、日志脱敏、OwnerBot 不暴露 CU 工具；证据：PR #494/#500，SQLite fixture + fake/httptest Desk 覆盖首次/重复/冲突回滚/权限/缺凭据/脱敏/CU 工具排除；不依赖外部 DSN

## 2. 自由 Team 与成员 Bot 工具化

- [x] 2.1 TeamBot 保留至少一个 captain；非 captain Bot 成员支持自由增删/替换；Roster 仍只引用 Bot（裸模型先包装为 Bot）；多 captain 处理定为按 roster 顺序选择第一个作为活动 captain（其余作为普通成员工具），并测试；证据：PR #497（squash `c3aeb32`，head `05672b6`），`botteam.ActiveCaptainID/MemberSeats/HasMemberSeat` 单一来源、三处调用统一、自由 roster/多 captain 单测通过；P2 见 jixoai/keel#498
- [x] 2.2 非 captain Bot 成员统一暴露为 Captain 可调用工具（schema、结果、错误、用量、停止）；成员仍按自身 Account ∩ Harness 授权；验收：单测/权限隔离/取消测试；证据：PR #497，复用既有 `agent.spawn {botId,task}`/`agent.cancel`，结果带 botId/sessionId/usage/结构化 error，不新增第二套工具名；P2（fork/resume 补齐 roster seam 等）见 jixoai/keel#498
- [x] 2.3 工具调用会话/审计与权限隔离；禁止工具化绕过 Bot 权限；验收：负向权限测试；证据：PR #497，`TeamMemberCheck` 在 `bot.invoke` 后/child 创建前校验，拒绝写 `collab.subagent.spawn_refused` 审计并映射结构化 `permission_denied`，成员仍走 Account ∩ Harness；负向/审计测试通过；剩余 P2 见 jixoai/keel#498
- [x] 2.4 测试：自由编队增删、Captain 调用多个成员、权限不足、成员失败结构化返回、停止/取消；证据：PR #497，聚焦 Go 测试（botteam/servicehost/harnessapi/harnessext/toolsurface/cmd/keel）通过，复用既有 `agent.cancel`/取消传播测试；CI 10 jobs 绿；P2 测试缺口见 jixoai/keel#498

## 3. Captain 文本模型与 no-thinking 策略

- [x] 3.1 复用现有 `Bot.DefaultReasoning` 与输入 `reasoningLevel`（不改 `ModelRef`；不重复实现解析）：为 Captain 配置默认 `modelKind=text`、`defaultReasoning=off` 的策略/模板；验收：配置与解析测试（含输入覆盖/跨模型不继承回归）；证据：PR #492（squash `48d69fc`），Go 测试通过；P2 见 jixoai/keel#493
- [x] 3.2 启动前校验 Captain 默认模型支持 `off`，不支持时返回可读配置错误且不创建半启动会话；验收：负向测试；证据：PR #492（squash `48d69fc`），StartBotSession 调用 0 断言通过
- [x] 3.3 首期 Captain 必须为文本模型；realtime 模型不可作为 Captain（仅可选语音 surface）；验收：配置校验/负向测试（含实际默认模型 family/可执行性、owner tool/binding/session-aware gate）；证据：PR #492（squash `48d69fc`）
- [ ] 3.4 Captain 只做编排：工具路由、调用、验证、停止、汇总；支持调用 thinking 成员/工具；验收：Captain 调用链/停止/超时测试

## 4. Decision/Jev、Desk 工具桥与事件

- [x] 4.1 Decision 模型作为工具调用（bbox/分类），不经会话 picker、不作为 captain；验收：工具/端点测试；证据：PR #509（squash `c4bb254`，head `804ec3b`），复用现有 `decision_ask`/决策端点（picker 排除、Captain 仅文本、`decision.ask` 权限），修复 HTTP 大小写 modelKind 规范化与 invoke guard，`verifySessionOwnerTargets` 在 ownership 事务内拦截 decision Bot 作为任何 session 主体（generic create/trigger/spawn/inherit，无半写入），补齐 box/confidence 校验与端点/权限/负向测试、文档；聚焦 Go 测试/vet/gofmt/openspec/citation 门禁与 Keel CI 全绿，独立复核 `MERGE`（P0=0/P1=0）；剩余 P2 见 jixoai/keel#512
- [ ] 4.2 Desk `computer-adapter/0.1` 适配器接入现有 `keel.computer-use` sidecar（单一 CU 工具面；不新增第二条桥）；保留 `fde2e-cu` 切换/回滚说明；验收：sidecar 回归 + Desk adapter 集成测试（Depends on Desk 2.5）；每次 `observe.*`/`act.*` 的 command 携带稳定 `task_id` 与每逻辑动作稳定 `idempotency_key`（缺失 adapter fail-closed `INVALID_ARGS`；同动作重试复用；回滚旧核不得透传扩展字段，见共享契约 §11.7/§11.8）
- [ ] 4.2a 视觉 grounding 工具：输入 Desk 帧/图像引用，调用配置的视觉 Provider（视觉大模型/Jev/本地小视觉模型），输出归一化 bbox/动作；验收：Provider mock/实机框选测试，输出可被 Desk act 执行；进展：PR #514（squash `67f1340`，head `bb58b53`）落地 `vision_ground` 媒体扩展工具 + `vision.ground` 权限，支持 Desk `snapshot_id`（流式经现有 deskcu loopback Bearer 取帧）或 layerfs `sha256:`/data/https 引用，TypeSafe/Jev box 与 OpenAI 兼容 vision chat Provider，输出归一化 bbox + Desk `act.target` 兼容字段（仅 Desk snapshot 引用）与建议动作；流式图像写入（不整图 base64 入内存）、尺寸/响应/超时/取消/脱敏、Owner Bot 精确排除读屏工具、web/权限目录本地化；mock/fake Desk/provider 测试、vet/gofmt/openspec/citation 门禁与 Keel CI 全绿，独立复核 `MERGE`（P0=0/P1=0）；剩余 P2 见 jixoai/keel#515；真实 provider/Desk frame 实机框选与 E2E 留 4.5/6.1，完成后勾选
- [x] 4.2b Keel 配对 token 客户端：同机配对获取、安全存储、轮换/撤销，启动 adapter 时注入 endpoint/token 文件（及仅单任务部署可选的 `DESK_CU_TASK_ID`）；验收：token 缺失/轮换/撤销负向测试，token 不落日志/命令对象；证据：PR #504（squash `c53773d`，head `17c58a9`），`keel desk pair|status|rotate|revoke`、raw Bearer `keel-token` + 独立 metadata（格式与 Desk adapter 对齐）、私有临时目录/Windows DACL 先于 secret 写入、stale-temp 清理、回环 endpoint 身份验证/发现回退、XDG 转发、token 形状/文件类型/权限校验、日志与参数脱敏；聚焦 Go/Node/WSL 测试、site citations 门禁与 Keel CI 全绿，独立复核 `MERGE`（P0=0/P1=0）；剩余 P2/P3 见 jixoai/keel#510
- [ ] 4.3 Captain 通过现有 `computer_use` 调用 Desk observe/act/profile；保持流式/有界内存，不把整图 base64 进内存；错误映射/重试边界；验收：契约/大截图内存测试；Captain/工具层为每任务/应用段注入稳定 `task_id`，为每逻辑动作生成 `idempotency_key` 并在超时/断连重试中复用（不得用 session_id/run_id/request_id 代替 task_id；不使用 `DESK_CU_TASK_ID` 时放 `command.task_id`；adapter fail-closed 返回可读错误，不盲重放）；进展：PR #504 已落地 `computer_use` 身份注入/旧核剥离/token 文件注入与 wire 测试，但生产稳定 `task_id` 注入方与跨调用 `idempotency_key` 台账仍缺，4.3 保持未完成
- [ ] 4.4 订阅 Desk `user_takeover` / `stop` 事件：收到后取消当前 Captain/Team 动作、标记任务停止、返回可读结果；验收：接管/停止负向测试
- [ ] 4.5 Depends on Desk tasks 0.5、2.5 与 Desk 2.x/4.x 完成；Desk 不可用时 Captain 可读错误并停止

## 5. 本地 ASR/TTS 与可选 Realtime

- [ ] 5.1 在现有 `speech_tts`/`speech_stt` 与音频路由上增加本地小模型后端（不新增第二套语音工具）；文本 Captain 前置本地 ASR / 后置本地 TTS；验收：工具/路由/后端测试
- [ ] 5.2 未配置/不可用时返回可读错误并降级到文本路径，不伪造语音结果；验收：负向测试
- [ ] 5.3 Realtime 模型保持可选独立 surface，不担任 Captain；未启用时文本 Captain + 本地 ASR/TTS 完整可用；验收：realtime 未配置回归/可选启用测试
- [ ] 5.4 测试：文本输入、语音输入/输出路径、降级、音频不落日志敏感内容

## 6. Windows 11 联调验收

- [ ] 6.1 OwnerBot 自动初始化后启动 Team：文本 Captain 调用 Desk 工具与成员 Bot 完成一条真实任务（Depends on Desk E2E）
- [ ] 6.2 语音路径（本地 ASR→Captain→本地 TTS）实机走查；回收进程/端口
- [ ] 6.3 脚本生成证据/报告并绑定 commit；覆盖失败/权限/回滚负向断言；文档更新（`docs/realtime-provider-setup.md`、`plugins/keel.computer-use/README.md` 等）

## 7. 审查门禁

- [ ] 7.1 A 安全红队（独立子代理）：凭据/日志、OwnerBot 权限与 CU 工具排除、工具权限隔离、本地 API 配对 token/撤销
- [ ] 7.2 B 功能与链路红队（独立子代理）：OwnerBot 幂等与延展、自由 Team、成员工具化、Captain 编排、decision 工具、computer-use sidecar 单桥、事件接管
- [ ] 7.3 C 视觉与设备红队（独立子代理）：Windows 11 实机、语音链路、界面状态与证据
- [ ] 7.4 独立复核 P0/P1 清零并归档；P2 登记 follow-up issue；主仓/相关指针同步
