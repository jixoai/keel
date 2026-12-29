# Provider 品牌 Logo

> 单一映射：`web/src/data/provider-logos.ts`；单一组件：`web/src/ui/provider-logo.tsx`。
> 三处使用：Provider 列表（设置 · 模型接入）、模型卡片（本会话模型选择器 /
> 当前默认模型）、Bot 模型选择器（员工 · Bot 的默认模型与列表模型列）。
> 变更：`openspec/changes/archive/2026-12-12-keel-provider-logos`（issue #144，UI 轨 #161）。

## 1. 为什么不是 zcode 的素材

zcode 的实现已定位并核对：

- `/Applications/ZCode.app/Contents/Resources/config/provider/zcode-builtin.json`
  用 `logo: { type: "builtin", key: "..." }` 声明 18 个内置 key
  （`openai`、`anthropic`、`google`、`deepseek`、`moonshot-kimi`、`zai`、
  `bigmodel`、`alibaba-model-studio`、`volcengine`、`openrouter`、
  `siliconflow`、`xai`、`minimax`、`stepfun`、`tencent-cloud`、`xiaomi-mimo`、
  `opencode`、`start-plan`）。
- 渲染层把这些 key 映射成 `{light, dark}` 的内联 data-URI SVG，少量是 PNG
  （`model-provider-moonshot-kimi-*.png`、`model-provider-volcengine-*.png`、
  `model-provider-stepfun-*.png`、`model-provider-zai-app-*.png`）。
- 这些资产位于专有的 `app.asar`，`THIRD-PARTY-NOTICES.md` 没有为这些品牌 mark
  记录再分发许可。**许可不明 → 不复制**。本仓只沿用了映射形状（按 provider 的
  builtin key、明暗双资产），没有复制任何 zcode 文件。

## 2. 素材来源与许可

全部图形来自 **`@lobehub/icons-static-svg@1.107.0`**（npm，MIT，
Copyright © 2023 LobeHub，<https://github.com/lobehub/lobe-icons>）。
原有 12 个条目的 `source` 列是固定版本的 unpkg 地址（可取回上游原文件核对）；
models-json 创作者标记补入的 9 个条目（bytedance、cohere、meta、minimax、
mistral、perplexity、stepfun、tencent、xai）来自 models-json 图标服务稳定别名
`https://models.jixoai.com/icons/<iconName>/vector.svg`，并逐一校验
`icons.manifest.json` 的 `sourceSha256`——它们同样是 LobeHub Icons（MIT）图形，
manifest 记录其源哈希与许可，`internal/modelcfg/catalog/models.csv.manifest.json`
记录本仓归一后文件的 sha256 与出处。本地文件由上游文件 **归一生成**，不是逐字节
副本：品牌 mark 去掉内联 `style="flex:none;line-height:1"`、把 `1em` 盒改成
`24`；单色 mark 另把 `currentColor` 改成明/暗 ink；新增文件只做 24px 盒/title
归一与安全清理（去 XML/注释/script/foreignObject，拒绝 `on*`/`href`/`image`），
几何与配色不变。MIT 许可全文见 `third_party/lobe-icons-LICENSE`，`NOTICE` 有
对应条目。

**models-json 图标包（issue #710）**：release `v2026.12.29` 的
`models-json-icons-svg.zip`（44 条目 = 41 `vector.svg` + `LICENSE-lobe-icons`
+ `NOTICE` + `manifest.json`，sha256
`13e1ed74a3780ed9e607096cb75c1f009a6c7d0651eb8dad5f0ab3e44432b85f`，38,193 B；
zip manifest sha256 `0c27d296b3771286d4d96bbe5c41c1b76bf6d3a955b762f8adc44846867da153`）
由 `scripts/sync-model-catalog.mjs --icons-zip <path>` 内置：脚本自带最小 ZIP
读取器（中央目录 + deflate + CRC-32 校验，不新增依赖），校验 zip manifest
（schemaVersion 1、pack `icons-svg`、MIT、`sourceHash` == sha256(svg) 左 8 位、
iconName/vendorIds/kind/ink/files 与内嵌 `icons.manifest.json` 一致），并把每个
SVG 的完整 sha256 与内嵌 manifest 的 `sourceSha256` 比对（41/41 一致，否则 fail
closed）。41 个图标中 16 个 brand（其中既有 9 家资产不动，`alibaba` 作为独立
条目新落盘 `alibaba.svg`，不与 `dashscope` 混用；xai 等既有归一资产须与包内归一
字节完全一致，否则拒绝覆盖）与 25 个 agent（claudecode、codex、geminicli、
cursor、opencode、githubcopilot、cline、devin、windsurf、amp、antigravity、
kimi、kilocode、kiro、qoder、qwen、roocode、trae、junie、commandcode、
codebuddy、hermesagent、pi、zai、grok）由 `normalizedIconSvg` 归一到
`web/assets/provider-logos/`（mono 生成明/暗两 ink，color 单文件）。
`models.csv.manifest.json` 的 `icons.pack` 固定 release/zip sha256/manifest
sha256，`icons.agentIcons = 25`，`icons.bundledAssets` 记录 10 个 brand + 25 个
agent 的 sourceSha256 与落盘文件 sha256/bytes；`--check` 离线校验每个文件存在、
sha256/bytes 匹配与 pack provenance 一致，缺文件或漂移即失败。运行时绝不请求
models.jixoai.com。

| providerId | 本地文件 | 上游文件 | 许可 |
|---|---|---|---|
| `openai` | `web/assets/provider-logos/openai.svg` / `openai-dark.svg` | [`openai.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/openai.svg) | MIT；OpenAI 商标 |
| `anthropic` | `anthropic.svg` / `anthropic-dark.svg` | [`anthropic.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/anthropic.svg) | MIT；Anthropic 商标 |
| `google` | `google.svg` | [`gemini-color.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/gemini-color.svg) | MIT；Google Gemini 商标 |
| `deepseek` | `deepseek.svg` | [`deepseek-color.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/deepseek-color.svg) | MIT；DeepSeek 商标 |
| `moonshot` | `moonshot.svg` / `moonshot-dark.svg` | [`moonshot.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/moonshot.svg) | MIT；Moonshot / Kimi 商标 |
| `zhipu` | `zhipu.svg` | [`zhipu-color.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/zhipu-color.svg) | MIT；Zhipu / GLM 商标 |
| `dashscope` | `dashscope.svg` | [`alibabacloud-color.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/alibabacloud-color.svg) | MIT；Alibaba Cloud 商标 |
| `volcengine` | `volcengine.svg` | [`volcengine-color.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/volcengine-color.svg) | MIT；Volcengine 商标 |
| `openrouter` | `openrouter.svg` | [`openrouter-color.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/openrouter-color.svg) | MIT；OpenRouter 商标 |
| `siliconflow` | `siliconflow.svg` | [`siliconcloud-color.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/siliconcloud-color.svg) | MIT；SiliconFlow 商标 |
| `ollama` | `ollama.svg` / `ollama-dark.svg` | [`ollama.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/ollama.svg) | MIT；Ollama 商标 |
| `lmstudio` | `lmstudio.svg` / `lmstudio-dark.svg` | [`lmstudio.svg`](https://unpkg.com/@lobehub/icons-static-svg@1.107.0/icons/lmstudio.svg) | MIT；LM Studio 商标 |
| `bytedance`（models-json creator） | `bytedance.svg` | [`bytedance.svg`](https://models.jixoai.com/icons/bytedance/vector.svg)（sourceSha256 `5648e57f…`） | MIT；ByteDance 商标 |
| `cohere`（models-json creator） | `cohere.svg` | [`cohere.svg`](https://models.jixoai.com/icons/cohere/vector.svg)（`b9bc7e93…`） | MIT；Cohere 商标 |
| `meta`（models-json creator） | `meta.svg` | [`meta.svg`](https://models.jixoai.com/icons/meta/vector.svg)（`df44c87a…`） | MIT；Meta 商标 |
| `minimax`（models-json creator） | `minimax.svg` | [`minimax.svg`](https://models.jixoai.com/icons/minimax/vector.svg)（`4362e5af…`） | MIT；MiniMax 商标 |
| `mistral`（models-json creator） | `mistral.svg` | [`mistral.svg`](https://models.jixoai.com/icons/mistral/vector.svg)（`4ab21d14…`） | MIT；Mistral 商标 |
| `perplexity`（models-json creator） | `perplexity.svg` | [`perplexity.svg`](https://models.jixoai.com/icons/perplexity/vector.svg)（`30ee11d0…`） | MIT；Perplexity 商标 |
| `stepfun`（models-json creator） | `stepfun.svg` | [`stepfun.svg`](https://models.jixoai.com/icons/stepfun/vector.svg)（`e2596ba2…`） | MIT；StepFun 商标 |
| `tencent`（models-json creator） | `tencent.svg` | [`tencent.svg`](https://models.jixoai.com/icons/tencent/vector.svg)（`9b8c6acc…`） | MIT；Tencent 商标 |
| `xai`（models-json creator） | `xai.svg` / `xai-dark.svg` | [`xai.svg`](https://models.jixoai.com/icons/xai/vector.svg)（`f722e3c6…`） | MIT；xAI 商标 |
| `alibaba`（icons pack v2026.12.29） | `alibaba.svg` | `alibaba/vector.svg`（包内，`47d801c3…`） | MIT；Alibaba 商标 |
| `claudecode`（agent，icons pack） | `claudecode.svg` | `claudecode/vector.svg`（`9e12dd95…`，color #D97757） | MIT；Anthropic 商标 |
| `codex`（agent，icons pack） | `codex.svg` | `codex/vector.svg`（`b33b6c00…`，color） | MIT；OpenAI 商标 |
| `geminicli`（agent，icons pack） | `geminicli.svg` | `geminicli/vector.svg`（`5cf64ca3…`，color） | MIT；Google 商标 |
| `cursor`（agent，icons pack） | `cursor.svg` / `cursor-dark.svg` | `cursor/vector.svg`（`1122dfe5…`，mono） | MIT；Cursor 商标 |
| `opencode`（agent，icons pack） | `opencode.svg` / `opencode-dark.svg` | `opencode/vector.svg`（`85147dce…`，mono） | MIT |
| `githubcopilot`（agent，icons pack） | `githubcopilot.svg` / `githubcopilot-dark.svg` | `githubcopilot/vector.svg`（`ea0e7526…`，mono） | MIT；GitHub 商标 |
| `cline`（agent，icons pack） | `cline.svg` / `cline-dark.svg` | `cline/vector.svg`（`00e9ff82…`，mono） | MIT |
| `devin`（agent，icons pack） | `devin.svg` | `devin/vector.svg`（`1b605ca2…`，color） | MIT |
| `windsurf`（agent，icons pack） | `windsurf.svg` / `windsurf-dark.svg` | `windsurf/vector.svg`（`54ca9395…`，mono） | MIT |
| `amp`（agent，icons pack） | `amp.svg` | `amp/vector.svg`（`8d39eb14…`，color） | MIT |
| `antigravity`（agent，icons pack） | `antigravity.svg` / `antigravity-dark.svg` | `antigravity/vector.svg`（`5f36c424…`，mono） | MIT |
| `kimi`（agent，icons pack） | `kimi.svg` | `kimi/vector.svg`（`f342a642…`，color） | MIT；Moonshot / Kimi 商标 |
| `kilocode`（agent，icons pack） | `kilocode.svg` / `kilocode-dark.svg` | `kilocode/vector.svg`（`c98e7979…`，mono） | MIT |
| `kiro`（agent，icons pack） | `kiro.svg` | `kiro/vector.svg`（`f32f8b08…`，color） | MIT |
| `qoder`（agent，icons pack） | `qoder.svg` | `qoder/vector.svg`（`0a685096…`，color） | MIT |
| `qwen`（agent，icons pack） | `qwen.svg` | `qwen/vector.svg`（`85476841…`，color） | MIT；Alibaba 商标 |
| `roocode`（agent，icons pack） | `roocode.svg` / `roocode-dark.svg` | `roocode/vector.svg`（`6b286405…`，mono） | MIT |
| `trae`（agent，icons pack） | `trae.svg` | `trae/vector.svg`（`c34f6790…`，color） | MIT；ByteDance 商标 |
| `junie`（agent，icons pack） | `junie.svg` | `junie/vector.svg`（`8e777f71…`，color） | MIT |
| `commandcode`（agent，icons pack） | `commandcode.svg` / `commandcode-dark.svg` | `commandcode/vector.svg`（`9da8cdb4…`，mono） | MIT |
| `codebuddy`（agent，icons pack） | `codebuddy.svg` | `codebuddy/vector.svg`（`a07994a1…`，color） | MIT；Tencent 商标 |
| `hermesagent`（agent，icons pack） | `hermesagent.svg` / `hermesagent-dark.svg` | `hermesagent/vector.svg`（`4763287e…`，mono） | MIT |
| `pi`（agent，icons pack） | `pi.svg` / `pi-dark.svg` | `pi/vector.svg`（`e5d729b3…`，mono） | MIT |
| `zai`（agent，icons pack） | `zai.svg` / `zai-dark.svg` | `zai/vector.svg`（`bacaf894…`，mono） | MIT；Z.ai / ZCode 商标 |
| `grok`（agent，icons pack） | `grok.svg` / `grok-dark.svg` | `grok/vector.svg`（`322f7e76…`，mono） | MIT；xAI 商标 |

说明：

- **品牌色**：源文件本身就是厂商配色（Gemini、DeepSeek、Zhipu、阿里云、火山、
  OpenRouter、SiliconCloud）时保留原配色（只做第 2 节所述盒尺寸归一）。
- **单色厂商**（OpenAI、Anthropic、Moonshot、Ollama、LM Studio）源只提供一个
  单色 mark；本仓按 `web/theme.json` 的 `foreground` 生成两种 ink：
  明色主题 `#404040`、暗色主题 `#d4d4d4`，几何不变。暗色文件只在
  `colorScheme() === "dark"` 时使用。
- **商标**：MIT/CC0 这类许可覆盖的是图形文件的版权，不覆盖商标。此处把 mark
  用在「读者正在配置的服务商」这一指名用途上，不暗示厂商背书。若厂商要求撤下，
  按第 5 节替换该行文件即可，不改组件与映射形状。

### 未收录 / 中性占位

| providerId | 原因 | 表现 |
|---|---|---|
| `apikeyfan` | 第三方中转，无公开、可许可的品牌资产 | 中性占位 |
| `wandapi` | 同上 | 中性占位 |
| 任意未知 id | 不猜品牌 | 中性占位 |

集中列表在 `PROVIDER_LOGOS_UNBRANDED`；新增预设时，映射覆盖测试会要求它要么有
资产、要么显式进入该列表。

## 3. 别名

文档里的 provider id 由读者命名，常见同义写法在 `PROVIDER_LOGO_ALIASES` 中解析：

`google-gemini` / `gemini` → `google`；`moonshot-ai` / `moonshot-kimi` → `moonshot`
（`kimi` 自 #710 起是独立的 agent 图标条目 `kimi`，不再折叠到 `moonshot`）；
`zhipuai` / `zhipu-ai` / `bigmodel` / `glm` → `zhipu`；
`alibaba-cloud` / `alibabacloud` / `alibaba-model-studio` → `dashscope`
（`alibaba` 自 #710 起是自己的 brand mark 条目，见 §2 图标包）；
`volcengine-ark` / `ark` → `volcengine`；`open-router` → `openrouter`；
`silicon-cloud` / `siliconcloud` → `siliconflow`；`lm-studio` / `lm_studio` →
`lmstudio`。

models.csv 创作者拼写同义折叠：`x-ai` → `xai`、`mistralai` → `mistral`、
`stepfun-ai` → `stepfun`、`moonshotai` → `moonshot`、`alibaba-cn` → `dashscope`、
`tencent-tokenhub` → `tencent`（只在同一创作者内折叠拼写变体）。

图标包 agent 别名（#710）：`claude-code` / `claude` → `claudecode`、
`gemini-cli` → `geminicli`、`github-copilot` → `githubcopilot`、
`command-code` → `commandcode`、`hermes` → `hermesagent`、`zcode` → `zai`；
`grok` 直接命中。既有品牌键优先：`gemini` 仍是 `google`（无 `gemini` 目录键）、
`xai` 仍是 xAI brand（覆盖 agent `grok` 的 vendorId `xai`）。

**不做**的映射：`openai-compatible`（这是协议，不是 OpenAI）、`z-ai`（CSV 拼写
不是任何条目；`zcode` 才是 Z.ai agent 的别名）、`bytedance-seed`/`byteplus`
（manifest 只把 `bytedance` 归给 ByteDance 主品牌，这两个 CSV provider 没有
独立 vendorId，按未知 vendor 走中性占位，不借主品牌）。这些 id 一律走中性占位
（`qwen` 自 #710 起已是 agent mark 条目）。

### models-json 目录的创作者标记（issue #669）

- 映射：`web/src/data/models-json-icons.ts`（由 `scripts/sync-model-catalog.mjs`
  从内嵌 `icons.manifest.json` 生成）把 manifest 的 16 个品牌 `vendorIds` 映到
  `iconName`；查询结果 `GET /v1/models/catalog` 的 `iconName` 即来自它。
  `models.json` 图标服务只有 **creator mark**，没有每模型独立 LOGO；UI 与文档
  统一写「创作者品牌标记（creator mark）」。
- 覆盖（16 家 manifest brand）：`openai`、`anthropic`、`google`、`deepseek`、
  `moonshot`、`zhipu`、`alibaba`（→ `dashscope` 资产）、`xai`、`bytedance`、
  `cohere`、`meta`、`minimax`、`mistral`、`perplexity`、`stepfun`、`tencent`。
  其中 8 个为本次补入的新 SVG（bytedance、cohere、meta、minimax、mistral、
  perplexity、stepfun、tencent）+ xai（两文件，mono）；`alibaba` 经别名解析到
  既有 `dashscope` 资产，其余 7 家沿用原有资产。
- CSV provider 中 **回退中性占位** 的有：`qwen`、`bailing`、`inclusionai`、
  `bytedance-seed`、`byteplus`、`z-ai`、`alibaba-cn`（仅拼写映射到 dashscope
  资产）、`microsoft`、`nvidia`、`black-forest-labs`、`elevenlabs`、`assemblyai`、
  `deepgram`、`fish-audio`、`heygen`、`inworld-ai`、`krea`、`kwaivgi`、
  `recraft`、`runway`、`sourceful`、`speechify`、`volcengine` 等没有 manifest
  品牌条目的 creator。未知 vendor 永远回退占位，不借别家 mark。
- 归一层：`web/assets/provider-logos/` 下的新增 SVG 是 LobeHub MIT 图形经
  models-json 图标服务稳定别名取得并校验 sourceSha256 后的 24px 归一版；
  `models.csv.manifest.json` 的 `icons.bundledAssets` 记录每个文件的
  sha256/bytes/出处；`NOTICE` 已加入 models-json 图标 manifest 条目。
- 测试：`web/src/data/models-json-icons.test.ts`（manifest 校验、重复
  vendorIds 拒收、未知/变体 vendor 回退、映射→ProviderLogo 解析）、
  `provider-logos.test.ts`（16 个 manifest 标记都有资产/出处、预设或 creator
  mark 闭集、未知 id 占位）、`settings-models.test.tsx` /
  `settings-provider-add.test.tsx`（卡片展示创作者标记，终端不画图片）。

## 4. 尺寸、主题与失败

- 尺寸角色：`sm` = `iconSize.md`（16）、`md` = `iconSize.xl`（20）、
  `lg` = `box.mark`（26）。页面只传角色名，不写数字。
- 资产是 SVG（矢量），任意 DPI 清晰；固定方盒保证加载前后不位移。
- 安全边距（#713）：圆角盒与图形分两层；图形在盒内保留 `providerLogoPadding`
  令牌（sm=4 / md=4 / lg=5 px）的安全边距，盒保持原 footprint，图形角不被
  圆角裁切。上传图（`logo.fileId` → `StoredIcon`）走同一内层安全边距。
- 未知 id、加载失败：同一个中性占位（`color.muted` 圆角方块 + `layers` 线性
  glyph）。TUI 不绘制品牌图片：有命名 `terminalFallback` 的面（当前默认模型、
  添加 Provider 预设）在组件树里保留原 lucide 标记，未命名的面返回 `null`，
  不留空格。可观察性：TUI 测试视图树会丢弃仅含 Canvas 的方盒，cell 截图也不
  栅格化该图标，因此测试断言的是品牌图片盒缺席与纯决策
  （`providerLogoTerminalView`），不是终端上的图标像素。
- 加载失败按资产 URL 记入会话级集合：同一失败文件不会反复闪回破图。
- 光栅化 ink 决策（#710）：内置选择器/自动匹配/上传都存一张 128×128 透明 PNG；
  mono 图标（包括 `cursor`、`grok`、`zai` 等 agent mono 与 `openai`/`xai`/`moonshot`
  等）以 `source-in` 重着色到中性灰 `#8a8a8a`——对白底 `#ffffff` 对比度 ≈3.45:1、
  对暗底 `#0b0b0b` ≈5.7:1（`provider-logo-raster.test.ts` 独立 WCAG 断言 ≥3:1），
  因此一张持久化光栅在明暗两套主题下都清晰；brand-color 图标保留厂商配色。
  无画布宿主（终端/headless）拒绝并保留原状态，不写假 fileId；`ProviderLogo`
  的存储图与内置 SVG 回退不变（`StoredIcon` 读 `logo.fileId`）。

## 5. 新增一个厂商

1. 从 `@lobehub/icons-static-svg` 固定版本取 `<vendor>.svg`（品牌色）或
   `<vendor>.svg` + `-color.svg`；若只有单色 mark，生成明/暗两种 ink 文件。
2. 放到 `web/assets/provider-logos/<providerId>.svg`（必要时 `-dark.svg`）。
3. 在 `web/src/data/provider-logos.ts` 增加条目（`name`、`light`、`dark`、
   `kind`、`source`、`license`），并按需加别名。
4. 在本文件第 2 节表格增加一行（文件、上游 URL、许可/商标）。
5. 跑 `nsh test --target tui src/data/provider-logos.test.ts`：覆盖测试会检查
   每个预设都有资产或显式占位、每个条目都有来源。

## 6. 门禁

```bash
cd web && nsh check
node scripts/kit-size-lint.mjs --web web
node scripts/kit-icon-lint.mjs --web web
node scripts/kit-imports.mjs --web web
nsh test --target tui src/data/provider-logos.test.ts
node scripts/provider-logos-evidence.mjs before|after   # 证据
```

`kit-icon-lint` 的 `inline-svg-path` 只拦页面内联 path；本实现把 path 留在
`web/assets/` 的 SVG 文件里，由 `<Image>` 加载，因此不需要豁免。

## 7. 读者上传的自定义 logo（#145/#161）

内置厂商 mark 是默认值；读者可以在「设置 → 模型与 Provider → 配置 → Logo」
上传自己的图片。

- 素材：PNG / JPEG / WebP / GIF，≤ 2 MB；选取走 `Picker.pickFiles`，终端宿主
  明确说「不支持文件选择」，不画假按钮。
- 统一光栅化（#710）：内置图标、自动匹配与上传图片本质都是「选一个 logo 来源」
  的快捷动作；三者都经 `renderProviderLogoBlob`（`web/src/data/provider-logo-raster.ts`）
  用 NSH `OffscreenCanvas` 光栅化成 128×128 透明 PNG（`PROVIDER_LOGO_RASTER_SIZE`），
  内置 SVG 缩放进盒（mono 图标以 `source-in` 重着色到中性灰 `#8a8a8a`，对
  `#ffffff`/`#0b0b0b` 对比度 ≥3:1，color 保留厂商色），上传图按 contain 居中
  （`providerLogoContainBox`）。无 `OffscreenCanvas` 的宿主（终端/headless）
  抛出 `IconRenderUnavailableError` 并在编辑器明说，不写假 fileId。
  通道：与项目 logo、Bot 头像同一条身份图片管线（`uploadIconBlob` →
  `StoredIcon`）；Provider 文档只存 `logo: { fileId }`，不存字节、不建第二套
  头像存储。
- 预览：`ProviderLogo` 的 `logoFileId` 走 `StoredIcon`；加载失败或字段缺失
  都回退到内置厂商 mark（未知 id 仍是中性占位）。
- 服务端校验：`PUT /v1/settings/models` 对每个 provider 的 `logo.fileId`
  做与项目 logo / Bot 头像相同的检查（`BlobMetaOf` 租户归属 + complete +
  `identityRasterMime`）；foreign / incomplete / unknown / SVG 都是 400 字段错误，
  文档不落库、不 apply。
- 文档形状：`web/src/data/provider-logo.ts` 的 `parseProviderLogo` /
  `withProviderLogo` 是唯一读写入口；未带 `logo` 的旧文档不需要迁移。
- 内置选择器 + 自动匹配（#710）：编辑器 Logo 字段有「内置图标」（`provider-logo-builtin`
  打开可搜索网格 `provider-logo-picker`，列全部 47 个内置 mark：brand 22 + agent 25，
  含 41 个 models-json 图标，仅 kit 组件、无内联 SVG path）与「上传图片」
  （`provider-logo-upload`）。自动匹配由纯函数 `providerLogoMatchOf`（`web/src/data/provider-logo-match.ts`）
  决定：provider id/别名优先，否则用 editor 模型 ID 的已有 catalog lookup 中唯一
  `iconName`（歧义/未知 → 不显示）；状态行 `provider-logo-automatch-label` 显示
  「自动匹配：<名称>」并提供「使用这个图标」，与选择器/上传一样走
  `applyProviderLogoSource()` → 光栅化 → `uploadIconBlob` → `editorLogoFileId.set(fileId)`。
  添加流程的凭据步骤复用同一 `ProviderLogoField`（`provider-add-logo-*` 前缀：
  内置选择器、上传、自动匹配），保存时只写 `logo: { fileId }`。
- 证据与测试：`web/src/screens/settings-provider-logo.test.ts`（纯映射与
  拒收规则）、`settings-provider-logo.tui.test.tsx`（预览/回退/上传保存/选择器
  全量 47 图标/128×128 光栅化与上传/自动匹配）、`web/src/data/provider-logo-match.test.ts`、
  `web/src/data/provider-logo-raster.test.ts`（含上传 blob URL 必须活到
  `convertToBlob` 之后才 revoke）。
