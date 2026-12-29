# Proposal: keel-models-json-icons-raster

> 立项：2026-12-29。Issue：jixoai/keel#710。基线：`origin/main` @ `f73a6f49c`。
> 分支：`feat/models-json-icons-raster`。关联：#669（catalog 匹配与 creator mark）、
> #144/#161（provider logos）、#320（文字图标必须渲染成图片存储）。

## Why

Owner 2026-12-29 要求（#710 原文）：

> models-json 已经支持图标的下载了，请你把图标内置进去……基于这个匹配去选中 LOGO，
> 或者用户自己选 logo 或者自己上传 LOGO，都是可以的。不过不论是选中 LOGO 还是上传
> LOGO。本质上只是一个快捷动作：最终，我们都需要将这个 LOGO 进行光栅化成适当大小的
> LOGO，来作为渲染。

现状：

- 内嵌的 `internal/modelcfg/catalog/icons.manifest.json` 已含 41 个图标（16 brand +
  25 agent），但 `web/assets/provider-logos/` 只落盘了 21 个品牌 logo 的 27 个 SVG；
  25 个 agent mark（claudecode、codex、geminicli、cursor、opencode、githubcopilot、
  cline、devin、windsurf、amp、antigravity、kimi、kilocode、kiro、qoder、qwen、
  roocode、trae、junie、commandcode、codebuddy、hermesagent、pi、zai、grok）没有资产。
- `models.json` release `v2026.12.29` 的 `models-json-icons-svg.zip`（44 entries =
  41 `vector.svg` + LICENSE-lobe-icons + NOTICE + manifest.json）未被纳入同步脚本；
  zip manifest 用 8-hex `sourceHash`，内嵌 manifest 用 64-hex `sourceSha256`
  （实测 41/41 与 zip 内 SVG 字节 sha256 一致）。
- Provider 编辑器只有「上传」（原字节直接 `uploadIconBlob`）没有「从内置图标里选」；
  自动匹配仅体现在 `CatalogMatchCard` 的 `iconName` 展示，未用于 provider logo。
- 上传图片原样存 blob，没有统一光栅化到固定尺寸；内置 logo 直接渲染 SVG。

## What Changes

1. **内置完整图标包**：`scripts/sync-model-catalog.mjs` 支持从 models-json release 的
   `models-json-icons-svg.zip` 同步全部 41 个图标：校验 zip manifest（schemaVersion 1、
   MIT、`sourceHash` == sha256 前 8 位）、归一 SVG 落到 `web/assets/provider-logos/`
   （mono 图标生成明/暗两 ink）、写入 manifest 的 `icons` 记录（iconName/displayName/
   kind/vendorIds/ink/sourceSha256/落盘文件 sha256/bytes）与 NOTICE；`--check` 离线
   校验全量漂移。brand 映射（creator mark，`models-json-icons.ts` 既有导出）语义不变；
   agent mark 另表导出供选择器/自动匹配使用。
2. **自动匹配选 logo**：新增纯函数 logo 匹配解析（web data 层）：
   `providerId` 直接/别名命中优先（品牌 mark）；`providerId` 未命中时用已有 Provider/
   Model 自动识别匹配结果（`PROVIDER_LOGO_ALIASES` 扩展 agent id 别名，如
   `claude-code`→`claudecode`、`codex`→`codex`、`gemini-cli`→`geminicli`；catalog
   lookup 的 `iconName`）。Provider 编辑器/添加流程显示「自动匹配：<名称>」并按匹配
   预选；未知时仍是中性占位，不借别家 mark。
3. **内置图标选择器 + 上传**：Provider 编辑器提供内置 logo 选择器（列出全部内置
   mark，brand + agent，分组/搜索）与「上传图片」两个入口；二者与自动匹配一样只是
   选择来源的快捷动作。
4. **统一光栅化管线**：三种来源都产出同一产物——`OffscreenCanvas` 光栅化为
   128×128 透明 PNG（上传图按 contain 适配居中，内置 SVG 按盒缩放），经
   `uploadIconBlob` 上传后只持久化 `logo: {fileId}`；`ProviderLogo` 经 `StoredIcon`
   渲染该光栅图。无 canvas 宿主（TUI/headless）明确拒绝并保留原状态，不写假数据；
   未持久化 logo 的既有 provider 保留现有内置 SVG 回退（兼容旧文档）。

## Capabilities

### New Capabilities

（无新 capability；修改 `provider-logos` spec，增补 requirements。）

### Modified Capabilities

- `provider-logos`：新增内置图标包完整性、自动匹配选择、内置选择器、统一光栅化
  四个 requirements；既有「One mapping, one component」「Assets carry recorded
  provenance」「Sizes come from tokens」「Stable footprint / fallback / theme
  variants」保持成立。

## Impact

- `scripts/sync-model-catalog.mjs`（+测试）、`internal/modelcfg/catalog/icons.manifest.json`、
  `internal/modelcfg/catalog/models.csv.manifest.json`、`web/assets/provider-logos/`
  （新增 25+ 个 SVG）、`web/src/data/models-json-icons.ts`、`web/src/data/provider-logos.ts`、
  `web/src/data/provider-logo.ts`、`web/src/data/icon-image.ts`（光栅化助手）、
  `web/src/ui/provider-logo.tsx`、`web/src/screens/settings.tsx`、i18n、
  `docs/PROVIDER-LOGOS.md`、`docs/MODEL-CATALOG.md` §9.6、NOTICE。
- 不改服务端文档形状与校验：`logo` 仍只接受 `{"fileId":"<uuid>"}` 的已完成光栅图。
- 不改 #669 的 catalog lookup 语义（brand creator `iconName` 不变）。
