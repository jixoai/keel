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
`source` 列是固定版本的 unpkg 地址，可取回上游原文件核对。本地文件由上游文件
**归一生成**，不是逐字节副本：品牌 mark 去掉内联 `style="flex:none;line-height:1"`、
把 `1em` 盒改成 `24`；单色 mark 另把 `currentColor` 改成明/暗 ink。几何与配色不变。
MIT 许可全文见 `third_party/lobe-icons-LICENSE`，`NOTICE` 有对应条目。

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

`google-gemini` / `gemini` → `google`；`moonshot-ai` / `moonshot-kimi` / `kimi` →
`moonshot`；`zhipuai` / `zhipu-ai` / `bigmodel` / `glm` → `zhipu`；
`alibaba` / `alibaba-cloud` / `alibabacloud` / `alibaba-model-studio` → `dashscope`；
`volcengine-ark` / `ark` → `volcengine`；`open-router` → `openrouter`；
`silicon-cloud` / `siliconcloud` → `siliconflow`；`lm-studio` / `lm_studio` →
`lmstudio`。

**不做**的映射：`openai-compatible`（这是协议，不是 OpenAI）、`bytedance`
（父公司 ≠ Volcengine Ark）、`zai`/`z.ai`（Z.ai 与 Zhipu GLM 是不同品牌）。
这些 id 一律走中性占位。

## 4. 尺寸、主题与失败

- 尺寸角色：`sm` = `iconSize.md`（16）、`md` = `iconSize.xl`（20）、
  `lg` = `box.mark`（26）。页面只传角色名，不写数字。
- 资产是 SVG（矢量），任意 DPI 清晰；固定方盒保证加载前后不位移。
- 未知 id、加载失败：同一个中性占位（`color.muted` 圆角方块 + `layers` 线性
  glyph）。TUI 不绘制品牌图片：有命名 `terminalFallback` 的面（当前默认模型、
  添加 Provider 预设）在组件树里保留原 lucide 标记，未命名的面返回 `null`，
  不留空格。可观察性：TUI 测试视图树会丢弃仅含 Canvas 的方盒，cell 截图也不
  栅格化该图标，因此测试断言的是品牌图片盒缺席与纯决策
  （`providerLogoTerminalView`），不是终端上的图标像素。
- 加载失败按资产 URL 记入会话级集合：同一失败文件不会反复闪回破图。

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
- 通道：与项目 logo、Bot 头像同一条身份图片管线（`uploadIconBlob` →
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
- 证据与测试：`web/src/screens/settings-provider-logo.test.ts`（纯映射与
  拒收规则）、`settings-provider-logo.tui.test.tsx`（预览/回退/上传保存）。
