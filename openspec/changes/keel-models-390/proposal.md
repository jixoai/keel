# Proposal: keel-models-390

> 立项：Owner 2026-12-09 的 Keel UI 核心指令（issue #103），批次 3 P0-2；
> 设计产物 `keel-design-batch3.md` §2。审计事实来自 `settings-models-390.json`。

## Why

Settings › 模型接入 在 390 宽下把四件事挤进一句会溢出的长句：

- 默认模型事实行 `128K 上下文 · 8,192 输出 · 输入 USD 0.27 · 输出 USD 1.10 / 1M tokens`
  实测叶子 `right=427`，视口 390、卡片内容宽 254；`overflow: clip` 把 `1M tokens`
  和右半句直接切掉。
- Provider 模型行把模型名（120px）与事实行（121px）并排，事实被压成三行碎列，
  `参数` 被挤到下一行。
- 事实字号 10px，中文说明低于可读下限；Provider 页脚的 `env:S2API_KEY` 只有 9px。
- 没有 `model.read` 权限时页面只落到通用错误，读者不知道缺什么、找谁。

读者打开这一页只想回答三件事：这个模型能不能用、上下文与输出上限多少、
输入/输出多少钱按什么单位计。事实必须首屏完整可见，不能靠裁切。

## What Changes

- `web/src/data/model-catalog.ts` 新增纯函数 `modelFactsOf` / `modelFactsLines`：
  统一产出四段事实与计价单位——`上下文 {X} · 输出上限 {Y}`、
  `输入价 {CUR} {IN} · 输出价 {CUR} {OUT}`、`每 1M tokens`，以及 `免费` /
  `未声明` 的显式状态。默认模型卡、Provider 模型行、模型参数对话框摘要共用它，
  不再各自拼字符串。
- 默认模型卡：事实改为两段式（能力行、价格行、计价单位），390 下逐行排布；
  `更换` 是唯一主操作，`重新读取` 只在读取失败后出现；事实字号 12px。
- Provider 卡：模型行改为「名称 + 执行状态（可执行/未验证/不可执行）+ 事实 + 参数」
  的事实块；390 纵向堆叠，≥640 单行以保住 §2.4 的信息密度；`参数` 在窄屏是
  44×44 图标按钮，`配置` 高度 ≥44。页脚在 390 让凭据独占一行、`复制`（<560 为
  44×44 图标）+ `配置` 组成不换行右对齐簇；宽屏保持单行。
  Provider 页脚 `env:` 凭据 chip 抬到 12px mono；不可用原因移到模型清单之前，
  并以 `不可用：{人话}` 呈现、原始信息降为次要行。
- 模型参数对话框：顶部加 `摘要` 标签与四段事实；上下文/最大输出与价格块留在
  首屏，模态/思考档/能力/家族收进默认折叠的 `高级`；`每 1M tokens` 独立成段，
  不在 `每` 与 `1M` 之间折行。
- 默认模型卡的 `更换` 在 390 移到标题下方，目的句保持整行宽度。
- 新增权限空态：`store.identity` 已知且 `!can("model.read")` 时整页 `Empty`，
  文案点名 `model.read` 与租户管理员；身份未知时保持原内容，不误判。
- 保存后重读模型注册表的事实保持不变（`saveModelsSettings` 已 `await loadModelsPanel`），
  本 change 只用测试钉住它，不把「手动刷新」当数据通路。

## Capabilities

### Modified Capabilities

- `model-catalog`：设置页模型事实行的统一词汇、两段式布局与可访问性下限；
  无 `model.read` 权限时的权限面。

## Impact

- 仅 `web/`：`src/screens/settings.tsx`、`src/data/model-catalog.ts`；
  `src/ui/kit/layout/settings-shell.tsx` 保持内容宽/断点不变（390 内容宽 288、
  卡片内容右缘 356 与设计断言一致，无需改壳）。
- 不改 store 契约、不改后端、不改 `turn-error.ts`（#96）与 Provider 探测（#91）。
- 观察：`windowSummary` / `priceSummary` 仍服务模型选择器等其它面，
  本 change 不删除它们；设置页不再使用旧歧义句。

## Out of scope

- P1-1 / P1-6 / P1-7（会话滚动、失败态、工具卡）与 P0-1（表格页）。
- 模型可用性 Badge 的新语义（`可用/未验证/不可执行`）只在本卡需要时复用现有数据，
  不新增探测请求、不改后端契约。
- 添加 Provider 流程的模型选择列表（复用两条事实行，但本轮只保证设置页主面）。
- 非阻断 follow-ups（记录在 `tasks.md` §5）：对话框标题文案、对话框页脚按钮的
  触摸高度、高级卡片里 JSON 解析器的英文原文、权限空态在高页面中的垂直居中。
