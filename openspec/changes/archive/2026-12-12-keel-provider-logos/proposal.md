# Proposal: keel-provider-logos

> Issue #144（UI 轨 #161）：「厂商 logo 使用真实素材（复用 zcode 实现）」。
> 与布局轨 #147 并行，本 change 不触碰 `web/src/ui/kit/layout/**` 或任何布局文件。

## Why

Provider 列表、模型卡片与 Bot 模型选择器今天只有文字和通用 lucide 图标：读者无法
一眼认出 OpenAI、Anthropic、DeepSeek、Kimi 或通义。Owner 要求在 Provider 列表、
模型卡片、Bot 模型选择器三处使用厂商真实 logo，并给出素材来源与许可。

zcode 的实现已定位：`config/provider/zcode-builtin.json` 用
`logo: { type: "builtin", key }` 声明 18 个 key，渲染层把 key 映射到
`{light, dark}` 的 data-URI SVG（少量 PNG），例如
`openai:{light:xcn}`、`openrouter:{light:Dcn,dark:Ocn}`、
`model-provider-volcengine-*.png`。这套映射形状（按 provider 的 builtin key、
明暗双资产、单色/品牌色）是本 change 的参考。但资产本体位于 ZCode 的专有
`app.asar`，`THIRD-PARTY-NOTICES.md` 没有为这些品牌 mark 给出再分发许可；
按「许可不明不复制」的约束，本 change **不复制 zcode 的任何 SVG/PNG**，改用
许可明确的官方来源重新取得图形。

## What Changes

### 1. 本地 SVG 资产与单一映射

新增 `web/assets/provider-logos/*.svg` 与 `web/src/data/provider-logos.ts`：
`providerId → { light, dark, kind, name, source, license }`。12 个预设厂商有真实
mark（openai、anthropic、google、deepseek、moonshot、zhipu、dashscope、
volcengine、openrouter、siliconflow、ollama、lmstudio），另接受
`gemini`/`kimi`/`bigmodel`/`siliconcloud` 等别名；`apikeyfan`、`wandapi`
（第三方中转，无公开品牌资产）显式列入 `PROVIDER_LOGOS_UNBRANDED`。任何未知 id
解析为 `undefined`，只画一个中性占位，绝不借用别家品牌。

- 品牌色资产保留厂商配色（Gemini、DeepSeek、GLM、阿里云、火山、OpenRouter、
  SiliconCloud）。
- 源只提供单色 mark 的厂商（OpenAI、Anthropic、Moonshot、Ollama、LM Studio）按
  `theme.json` 的 `foreground` 生成明/暗两种 ink（`#404040` / `#d4d4d4`）。
- 来源固定为 `@lobehub/icons-static-svg@1.107.0`（MIT，Copyright © LobeHub），
  逐文件来源与许可见 `docs/PROVIDER-LOGOS.md`；品牌 mark 仍是各厂商的商标，
  仅用于标识读者正在配置的服务商，不构成背书。

### 2. 一个组件，三处使用

新增 `web/src/ui/provider-logo.tsx` 的 `ProviderLogo`：
- `web/src/screens/settings.tsx`：Provider 卡片头（`CardHeader` 新增 `leading` 槽）、
  当前默认模型卡、Add Provider 浏览网格。
- `web/src/screens/model-picker.tsx`：模型选择器的 provider 分组头与每张模型卡。
- `web/src/screens/books/bots.tsx`：Bot 默认模型选择器的 trigger 与每个选项行
  （kit `Select` 新增 `triggerLeading` / `renderItemLeading`），以及 Bot 列表的
  模型列。

尺寸只取 kit 令牌：`sm` = `iconSize.md`、`md` = `iconSize.xl`、`lg` = `box.mark`；
页面不写数字。资产是 SVG（矢量，任意 DPI 清晰），不是内联 path / 图标字形，因此
`kit-icon-lint` 无需豁免；`kit-size-lint`、`kit-imports` 同样保持零豁免。

### 3. 失败与主题

- 固定方盒 + 占位 glyph 先行：图片加载完成前、加载失败时、未知 provider 时都占
  同一个盒子，不产生布局位移。
- 加载失败进入会话级失败集合，渲染中性占位（不会出现破图图标）。
- `colorScheme()` 选择明/暗资产；TUI 目标不绘制图片：有命名 `terminalFallback`
  的面继续画原 lucide 图标，未命名的面返回 `null`，不留下空格。
- 中性占位统一为一个 `color.muted` 圆角方块 + `layers` 线性 glyph，绝不伪造品牌。

### 4. 证据与文档

- `docs/PROVIDER-LOGOS.md`：`providerId → asset file → source URL → license` 表、
  zcode 资产不复用的原因、别名/占位策略、增补新厂商的步骤。
- `scripts/provider-logos-evidence.mjs`：自起静态服务器 + playwright-core，抓取
  三处表面（Provider 列表、模型卡片、Bot 模型选择器）在 1280/390 的 before/after，
  断言 logo 盒尺寸、加载中/失败占位和横向溢出，生成脚本化 HTML 报告。
- 纯测试 `web/src/data/provider-logos.test.ts`：覆盖所有预设、别名、未知 id、
  明暗资产、加载失败占位与「同盒」不变量。

## Capabilities

### New Capabilities

- `provider-logos`: one providerId→asset mapping with source/licence metadata,
  a single `ProviderLogo` component on the provider list, model cards and the
  bot model picker, token-only sizes, scheme-aware assets, and a neutral
  fallback for unknown providers and load errors.

## Impact

- new `web/assets/provider-logos/*.svg` (17 files), `web/src/data/provider-logos.ts`,
  `web/src/ui/provider-logo.tsx`, `web/src/data/provider-logos.test.ts`.
- `web/src/ui/kit/components/card.tsx` (`CardHeader.leading`),
  `web/src/ui/kit/components/select.tsx` (`triggerLeading`, `renderItemLeading`).
- `web/src/screens/settings.tsx`, `web/src/screens/model-picker.tsx`,
  `web/src/screens/books/bots.tsx` call sites.
- `docs/PROVIDER-LOGOS.md`, `docs/UI-ALIGNMENT.md` pointer, this change,
  `scripts/provider-logos-evidence.mjs`.
- No server, wire payload, permission or document-schema change. No layout file
  (`web/src/ui/kit/layout/**`, shells) is touched, so #147 can run in parallel.

## Reference and attribution

- zcode mapping: `/Applications/ZCode.app/Contents/Resources/config/provider/zcode-builtin.json`
  (`logo.type: "builtin"`, 18 keys) and the renderer bundle's `{light, dark}`
  logo table (read only; no asset copied).
- Assets: `@lobehub/icons-static-svg@1.107.0`, MIT, Copyright © 2023 LobeHub.
  Brand marks remain trademarks of their owners; used nominatively.
