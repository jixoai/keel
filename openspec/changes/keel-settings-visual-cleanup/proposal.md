# Proposal: keel-settings-visual-cleanup

> 立项：2026-12-29。Issue：jixoai/keel#713。
> 基线：`origin/main` @ `5a416cc54`（v0.38.0 之后）。
> 分支：`task/keel-713-settings-visual`；工作区 `/private/tmp/keel-713-settings-visual`。
> Owner 规则：UI/视觉改造（T2）委托 vision 子代理；MainAgent 只做 OpenSpec/issue/PR 编排。

## Why

Owner 2026-12-29 在聊天里贴了 3 张截图（设置 › 部署与诊断 › 关于、高级折叠栏、
Provider 预设瓦片），并要求（原文）：

> 这样式完全不符合我的要求，你自己分析分析，给出一份问题清单

> 还有，你看这个高级的折叠栏。也是问题

> Provider 的这个图标，你没做 safe-padding。就直接把图片放在一个圆角容器中，肯定是错误的。

MainAgent 已把逐条量化的问题清单（Q1–Q12，含代码行号）写入 #713 正文。核心问题：

- Q1/Q2/Q12 设置左栏树：`团队与权限` 分组与唯一子项同名同图标（`settings-nav.ts:57,138`），组/子项同字号 `caption` 靠 `weight.medium` 区分，选中态只有一个 11px 勾，栏顶重复「设置」标题。
- Q3 面包屑一行三返回入口（`< 返回工作区`、`设置 › … › 关于`、`panel` 图标）。
- Q4/Q5/Q6 「关于」页是 896px 窄列里的单列堆叠，品牌感缺失；空值显示 `—`/「构建信息未注入」「宿主未提供运行信息」；「更新」卡主操作弱、未展开就暴露镜像说明。
- Q7 「高级」折叠栏三层套娃边框：sg `Collapsible` 根是 `panel()+padding:6`，内层 42pt 行，外层再套 `Card`（根因在上游 `nsh-solid-glass` `src/sg/kit/navigation.tsx:1227`，sg pin `sg-v2.10.0` @ `33a7d74ce`）。
- Q8 折叠行文案/图标/描述缺失（「高级」、`icon="settings"`）。
- Q9 ProviderLogo 无 safe-padding：`provider-logo.tsx` 把 `objectFit: contain` 的资产直接铺满 26px（`box.mark`）`radius.sm` 盒，图形角被圆角裁掉；所有尺寸与界面共用这一路径（Owner 原话点名）。
- Q10 Provider 预设瓦片信息层级/截断（logo 在标题上方、长文案截断）。
- Q11 全局低对比灰蒙、11/12/13px 字号带过窄。

## What Changes

1. **设置导航树信息架构（Q1/Q2/Q12）**：单子项分组不重复列出（组行直接是目的地），
   分组/子项文案与图标各自唯一；组行与子项做字号/字重级差；当前项整行表面 + 左指示
   取代单个勾；去掉栏顶重复的「设置」标题。保持 §app-shell「设置面」既有硬约束：
   ≥1280 树列 + 阅读列、<1280 单列树/抽屉、深链展开、权限锁行、`keel:settings:nav-expanded-groups` 持久化、
   testID 契约（`settings-nav-tree`/`settings-nav-group-*`/`settings-nav-section-*`）。
2. **设置面包屑 chrome（Q3）**：同一面包屑一行只保留一个返回入口；`settings-home-button`
   若保留则用语义正确的 glyph；「设置」根可在面包屑内点回首页。
3. **关于页（Q4/Q5/Q6）**：加入品牌块（应用图标/Keel 字标 + 版本标题级）；
   信息改为 Key-Value 双列网格；空值状态诚实（本机开发构建/隐藏空行，不显示假徽章与「—」）；
   更新卡主操作提到状态行，折叠说明不提前泄露镜像细节。
4. **折叠栏（Q7/Q8）**：与上游 `jixoai/nsh-solid-glass` 协作，给 `Collapsible` 提供
   无外框（bare）形态或去掉 `panel()` 根，Keel 侧去掉外层 `Card` 只留一层；
   折叠行标题为具体动作名、传 `description`、图标语义匹配、整行 hover/press 态。
   上游 PR 合并并发布 sg tag 后在 Keel bump pin 并更新 5 处调用点
   （`settings.tsx:6051,6308,6406,6945,7931`）。
5. **ProviderLogo safe-padding（Q9）**：圆角盒与图形分两层，图形保留安全边距
   （按盒尺寸 token 化），图形角不被裁；所有尺寸（sm/md/lg）与所有界面共用。
   加一个可失败的量测断言（图形 bbox 到盒边距离 ≥ 阈值）。
6. **Provider 预设瓦片（Q10）**：logo + 文案左右两栏；长文案省略/换行；
   窄屏 1 列。
7. **主题/字号层级（Q11）**：按 vision 设计定稿做最小必要的层级修正（标题/正文/标签
   字号对比、卡片与背景明度差、边框不三套叠加），不破坏现有主题令牌与暗/亮两套。

## Capabilities

### Modified Capabilities

- `app-shell`: MODIFY 设置面（单子项分组、层级、chrome、关于页品牌与信息网格）。
- `provider-logos`: ADD 安全边距（safe padding）与分层的圆角盒/图形契约。

## Impact

- Affected code: `web/src/screens/settings-frame.tsx`, `settings-nav-tree.tsx`,
  `settings-nav.ts`, `settings.tsx`, `web/src/ui/provider-logo.tsx`,
  `web/locales/{zh-CN,en}.json`, `web/src/ui/kit/tokens.ts`（如必要）,
  `web/src/screens/settings-provider-logo*.test.*` 等测试。
- Upstream: `jixoai/nsh-solid-glass` `src/sg/kit/navigation.tsx`（`Collapsible`）。
  Q7 upstream landed via sg-v2.11.0 and Keel merged #726 (pin bump + `variant="bare"`
  on the 4 Card-hosted settings disclosures); this branch rebases onto `121365683`.
- 证据：脚本生成的 `report.json` + `report.html` + 1280 明/暗与 390 暗截图
  （`evidence/capture.mjs`；Q1–Q12 覆盖，Q7 由 bare 根面量测断言覆盖）；
  未覆盖项单列在 report 的 `uncovered`（当前为空）。
