# Proposal: keel-model-availability

> 立项：issue #126（PR #114 合并 `0ded80e9` 后终审发现的两个 P1 与一个 P2）。
> 前序 change `keel-models-390` 的验收夹具把「凭据不可解析」写成了
> `executable:false`，掩盖了真实服务端的形状。

## Why

`internal/servicehost/models.go` 对「配置完整但凭据无法解析」的 Provider
保持 `Executable: true`，只在 `access.env` / `access.ref` / `access` 上追加
issue，并把该 Provider 与其模型的 `Selectable` 置为 false。设置页的
`modelAvailability()` 只读 `enabled`/`executable`，于是：

- 凭据缺失的模型行仍渲染 `可执行`——读者会以为现在就能用，实际请求会失败。
- `issueHumanMessage()` 只匹配 `/credential/i`，真实消息
  `access.env (NAME) is not set …`、`access.env (NAME) is set but empty`、
  `secret reference (…) …` 不命中，英文原文成为「不可用：」后的主行。
- 触摸宿主上 `高级` 折叠触发器沿用 kit 的固定 32px 高度，不满足 44px 触控下限。

夹具修正为服务端真实形状（`executable:true` + `selectable:false` +
`access.env` issue）后，前两条必须由代码规则而不是夹具兜底。

## What Changes

- 新增纯函数模块 `web/src/data/model-availability.ts`：
  - `credentialIssueOf(...lists)` 只按 issue 字段
    `/^access(\.(env|ref))?$/` 识别凭据问题，不按英文单词猜；
  - `credentialIssueCopy(issue)` 按字段与已知消息形态产出中文主行，
    未识别的消息原样返回，绝不编造翻译；
  - `issueCopy(issue)` 供 IssueLine 使用：凭据问题走中文，其它 issue
    保留服务端原句；
  - `modelAvailability(model, provider)` 的顺序：禁用/配置不完整 →
    `不可执行`；凭据 issue（Provider 或行级）→ `不可执行` 且带
    `缺少可用凭据：…` 原因；完整且启用 → `可执行`；未知 → `未验证`。
    `decision` 端点可执行但不可选，因此不拿 `selectable` 当执行判据；
  - `providerAvailability(provider)` 让 Provider 徽标同源判定
    `已配置` / `不可用`。
- `settings.tsx` 删除本地 `modelAvailability`，Provider 徽标、模型徽标、
  对话框摘要与 `IssueLine` 全部改用上述纯函数；`不可用：` 主行取中文，
  服务端原文保留在 `-raw` 次级 mono 行；`高级` / `诊断` 触发器在触摸宿主
  传入 `height=BOOK_TOUCH_PX`。
- kit `CollapsibleTrigger` 新增可选 `height`，让触发器按钮本身（而不是外层
  包装）获得真实命中区。
- 夹具改为服务端形状：完整配置的 Provider `executable:true`，凭据不可解析时
  `selectable:false` 并在 `access.*` 上追加 issue；`models()` 过滤掉凭据
  不可用的 Provider（与 `ModelViews` 一致），默认选择校验拒绝该类目标。

## Impact

- 能力：`model-catalog` 设置面（新增需求，不改既有契约）。
- 代码：`web/src/data/model-availability.ts`（新）、
  `web/src/data/model-availability.test.ts`（新）、`web/src/data/fixture.ts`、
  `web/src/screens/settings.tsx`、`web/src/ui/kit/components/collapsible.tsx`、
  `web/src/screens/settings-models.test.tsx`、
  `web/src/screens/settings-models.web.test.tsx`。
- 契约：不改 `@keel/chat-surface`，不改模型编辑器 store 契约，不改后端。
- 兼容：alpha 阶段零兼容；不保留旧的「只看 executable」规则。
