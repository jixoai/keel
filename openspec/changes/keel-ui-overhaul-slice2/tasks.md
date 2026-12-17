# Tasks: keel-ui-overhaul-slice2（对话正文 / 审批板 / 忙碌输入条）

## 1. 方向与契约
- [x] 1.1 读 `design/UI-V3.md` §0/§1.3/§2 Slice 2 与 issue #228 的 P2 清单，确认本 slice 范围。
- [x] 1.2 新建本 change（proposal + tasks + specs delta），`openspec validate --strict` 通过；不改不归档 `keel-ui-overhaul-v2`。
- [x] 1.3 在 #228 评论列出如需主线程协调的 alpha/复核支持；本 slice 预期无 API/DB 变更。

## 2. 对话正文与工具活动
- [x] 2.1 `messages.tsx`：消息头/用户消息/助手正文/运行摘要层级与间距；回合状态、时间、复制动作、失败/离线横幅、压缩分隔走 locale（中文保持既有字面）。
- [x] 2.2 `messages.tsx`：工作段头与推理块（运行/已结算/未知时长）locale 化；工作段内容加左侧活动脊，推理/工具证据不与答案争主次。
- [x] 2.3 `tool-families.ts`：家族名、家族明细、总结行（数量/失败/未完成/全部完成/无结果）locale 化；中文测试字面保留。
- [x] 2.4 `command-invocation.tsx` 与 `data/commands.ts`：命令来源/状态/错误/破坏性审批问题 locale 化；中文 destructive 字面保留。
- [x] 2.5 队列/引导卡、外部运行行、回合失败横幅与离线横幅 locale 化，英文无硬编码中文。

## 3. 审批决策板
- [x] 3.1 `ApprovalCard`：有边界决策面板（圆角/边框/内边距/状态头/问题/倒计时/选项/备注/跳过/回执）统一层级。
- [x] 3.2 五态：提交中（loading）、批量题说明（empty）、超时（error）、只读/冻结（permission，含说明）、已确认（success）。
- [x] 3.3 选项行保持 ≥56px 与既有 testID；推荐位唯一实心主按钮，其余 outline；终端 ↑↓/Enter 行为不变。
- [x] 3.4 审批卡全部可见文案与 a11y 走 locale；中文既有断言（需要你的确认/已确认/已暂停/已超时等）不变。

## 4. 忙碌输入条
- [x] 4.1 Stop 降为次级 outline，Send 保持唯一实心主按钮；忙碌窄输入面两行布局保持 Send/Stop 完整在输入面内。
- [x] 4.2 附件/投递方式/提示/Stop/Send 的层级与间距按 4px 阶梯收口；390 触控目标 ≥44px。
- [x] 4.3 composer 命令路径的可见提示（目录不可用、命令不可用、附件选择器失败等）locale 化。

## 5. 模型选择器
- [x] 5.1 `model-picker.tsx`：chip、a11y（`本会话模型：…`）、空态（`选择模型`/`模型未设置`）、恢复默认、租户默认、跨 surface 确认 locale 化；中文保持既有字面。
- [x] 5.2 空/加载/错误/权限态具备标题、说明与下一步；模型行/提供方/价格/思考档事实使用 locale。
- [x] 5.3 `surfaces/registry.ts` 的 surface label/fact 与 `data/model-catalog.ts` 的价格/窗口事实 locale 化；未知参数保留原文。

## 6. #228 P2 与布局修正
- [x] 6.1 英文单复数：`status.tools.value`、`deliverable.count`、`work.bots.groupCount`、`composer.queueCount`（含 a11y）在 count=1 时用单数。
- [x] 6.2 503 用户前缀去重：服务器详情已含 service unavailable 时不再套第二层前缀（中英）。
- [x] 6.3 390 英文欢迎主句不出现孤行/孤词；欢迎态输入面底部 inset 与会话态一致（不贴底栏）。
- [x] 6.4 工作列与对话加载骨架改为与真实行同形（头像/标题/元信息/时间/消息行）。
- [x] 6.5 证据脚本记录真实 base commit / before 包提交 / sourceDirtyAtCapture，per-file audit 覆盖全部改动生产文件。
- [x] 6.6 1280 权限态双工作列保持 out-of-scope，不修、不声称修复。

## 7. 测试、证据与收口
- [x] 7.1 新增/更新测试：对话英文 locale、审批卡五态/几何、模型选择器英文、时间格式、工具家族、503 去重、单复数、骨架结构；既有中文断言不删。
- [x] 7.2 运行 `cd web && nsh check`、kit `nsh check`/`nsh test`、kit lints（ui-alignment/kit-size/kit-icon/kit-imports）、相关 TUI/web 测试、`git diff --check`。
- [x] 7.3 脚本生成 before/after 证据：1280/390 × dark/light、五态、zh/en；`UNCOVERED=0`、console 0、overflow 0；HTML 报告。
- [x] 7.4 提交（带 `🤖jixoai/keel@quarry49⌨️`）、push、开 PR（标题注明 Slice 2，不合并）：https://github.com/jixoai/keel/pull/471
- [x] 7.5 在 #228 写清证据路径、取舍、未覆盖项与需要主线程的 alpha/复核支持：https://github.com/jixoai/keel/issues/228#issuecomment-7806781181；#458 逐条勾对：https://github.com/jixoai/keel/issues/458#issuecomment-7806770426。

## 8. 结果记录（2026-12-17）

- 代码：对话正文/工具活动脊/审批决策板五态/忙碌输入条/模型选择器/命令面板双语；#228 P2（英文单复数、503 去重、390 英文欢迎主句、欢迎 composer 底部 inset、行形加载骨架、证据 base/before 元数据）；#457 窄 composer 占位不再被 Queue/Guide 遮挡；#458 残余中文（http 4xx/wire formatTime/App 删除与 a11y/命令面板）已覆盖。
- 测试（本地实跑）：`nsh check` 0；`web/kit nsh check` + 48/48；kit lints（ui-alignment/kit-size/kit-icon/kit-imports）clean；`conversation.tui` 18/18、`App.tui` 28/28、`conversation.web` 10/10、`conversation-i18n.tui` 5/5、`approval-batch.tui` 6/6、`approval-prompt.tui` 15/15、`message-markdown` 10/10、`approval-layout` 2/2、`approval-answered-layout` 2/2、`work-navigation` 12/12、`conversation-welcome.layout` 1/1、`command-palette.tui` 3/3、`settings-models` 29/29、tool-families/wire/commands/model-catalog/registry/turn-error/http/locale unit suites green。
- 证据：`evidence/20261217-conversation-approval/`，**66/66 checks、117 shots、UNCOVERED=0、console 0/0、overflow 0**（code `a66aed8b`，`sourceDirtyAtCapture=false`）；1280/390 × dark/light，审批开放/已答、工具展开、失败横幅、模型选择器、命令面板、work 五态、zh/en。审批 loading/permission/timeout 由 `approval-batch` harness 三态用例覆盖（截图不易稳定注入，报告已注明）。
- 基线豁免：1280 无 `session.read` 时双 WorkNavigation 是 `fbb9dc1a` 既有问题，本 slice 不修、不作为通过证据；permission 证据统一先展开侧栏并记录 `sidebarExpanded`。
- 未覆盖：真实后端/DB、原生窗口材质、真机触控；Board/Bots/Teams/Settings 内容页与 Projects 深层留待 Slice 3–5。

## 9. 复核轮修正（2026-12-17，head `55b71771` 起）

- [x] 9.1 CI locale 红：`commands-local-error`、`commands-states`、`oar-run`、`session-freeze` 统一 pin `locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }`；未回退本地化、未改产品行为。session-freeze 冻结态探针确认屏幕上无 Retry（`messages.tsx` 的 `retryable()` 已由 `sessionFreeze().frozen` 门控），失败仅是英文默认下 `Retry this turn` 与中文 label 不匹配。
- [x] 9.2 `conversation.web.test.tsx`：P11-01 去掉 `-1` 容差与恒真字段；只读截图改写到被忽略的 `.nsh/readonly-390.png`，干净 worktree 10/10（不再依赖未跟踪目录）。
- [x] 9.3 新增 `approval-conversation.harness.tsx` + `conversation-i18n.tui.test.tsx` 英文用例：timeout / read-only / submitting 走真实 `Conversation -> ApprovalCard` 路径（submitting 用真实 `KeelHttp` + 悬挂 fetch）。
- [x] 9.4 P1 窄板：暂停按钮与说明改纵向堆叠；证据 `approval-narrow-1280-*` + 位置断言。
- [x] 9.5 P1 失败态：删除自我指向的内联句；失败原因只留在失败卡（顶部仅 Failed 状态行 + 卡），证据 `conversation-failed-*` 断言 `inlineSelfReference=false`、原因出现 1 次。
- [x] 9.6 P1 权限证据：接受证据改为 390（单导航、人话原因、管理员下一步、无 `session.read`）；1280 双导航仅保留 `diagnostic-permission-1280-*`，不进 pair、不进 check、不声称修复。
- [x] 9.7 P2：已答态不可撤销说明；开放态风险说明；模型选择器高亮生效模型（session/tenant 徽标）、底部 fade/inset、390 事实行改为带 chevron 的按钮；390 忙碌条单行（Stop 图标化、模式标签在放得下时保留）；侧栏标题/状态间距 8px；顶部字透加强为 58px 强区；中文 tabs 智能体/项目/会话；附件状态/下载/投递原因与 a11y 全量双语；工作区/项目权限文案去掉裸 key 并给管理员下一步；Retry/关闭/重置/单选触控 44px。
- [ ] 9.8 已答态审批人/时间：`DecisionView` 无 actor/answeredAt 字段，需后端投影；本 PR 只显示“不可撤销”，不改 API。
- [ ] 9.9 `settings-checkpoints.tsx` 仍打印 `session.read/session.write`：设置分区不在本 slice 证据面，保持基线；已在 #458 登记。
- [x] 9.10 证据重跑：`evidence/20261217-review-r2/`，**94/94 checks、125 shots、UNCOVERED=0、console 0/0、overflow 0**，code `55b71771`、`sourceDirtyAtCapture=false`；README 写明 head↔codeCommit、权限证据取舍、对话面五态映射。
- [x] 9.11 规范/代码对齐：活动脊统一为 2px 装饰轨（无节点）；capture 宁缺勿滥：欢迎标题改为按 Range 行顶计数的真实几何断言，不再只查 `hasWelcome`。
- [ ] 9.12 CI/PR 正文：`gh pr checks` 全绿后把 run 链接/结论写入 PR 正文与 #228（report.json 的 testScope 指向 PR 正文）。
- [ ] 9.13 基线失败（`fbb9dc1a` 复现，非本 PR 引入）：`conversation.tui` 4 例（64/93 行高、键盘提示、approval 光标）与 `attachment-row.tui` 4 例需要 TUI target；`settings-models` 2 例（provider logo、scroll 0）；`App.tui` 1 例（项目图标提示）。CI 为最终判据。

## 10. 第二轮 B 复核修正（2026-12-18）

- [x] 10.1 `conversation.web.test.tsx` 失败横幅用例：删除对已删句子「这次运行没有完成；原因与重试见失败横幅。」的 `view.layout("text:…")` 查找，改为「该句不再出现」+ `turn-error-banner` 在 clip box 之下的位置断言；`--target web` 实跑失败横幅用例 1/1。
- [x] 10.2 CI 真跑浏览器目标：`.github/workflows/ci.yml` 的 `web-extras` 增加两条 `nsh test --target web src/screens/conversation.web.test.tsx`（`--filter "失败横幅"` 与 `--filter "1280"`），防止 TUI shard 的 early return 掩盖同类回归；390 长会话基线失败不修，按复核要求在 #471 记录。
- [x] 10.3 `conversation-i18n.tui.test.tsx` 补英文关键词命中：输入 `appearance` 命中 settings 行、`automation` 命中 task 行（两词只存在于 keywords，不在 label）。
- [x] 10.4 `--target web` 全文件实跑两次：9/10，唯一失败为既有 390 长会话 `压测消息 499` y=103 溢入表头；`fbb9dc1a` 同样失败，非本 PR 引入，不在本 PR 修。
