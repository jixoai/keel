# Tasks: keel-composer-dock-row-layout (#775)

> #781 amendment: `DOCK_NARROW_MAX_PX` moved 379 → 399 and pre-measure
> `width = 0` now takes narrow (was wide); see `keel-composer-dock-en-evidence`.
> The historical task records below keep the #775 values.

## 1. 复现与根因

- [x] 1.1 打包 web 构建 + Playwright 11 档宽度（320..1440）before 截图与 DOM 几何
      （`/private/tmp/keel-comp-diagnose/before/`）；确认单行 + `flex:1` 空白在 1280 下 281 px，
      1100 下 101 px，1024 下 25 px。
- [x] 1.2 量出上下文 readout 固定宽 150/132 的两行结构把 `used/window`、`percent`、`meter`、
      `remaining` 拆到两条无关联行；meter 仅 93/30 px。
- [x] 1.3 量出访问模式「完全访问」89 px 在 320/480/768/1024 溢出壳外（旧布局只按 `询问` 64 px 计算）。
- [x] 1.4 记录首版 `Progress` 在 `flex:1` 无固定父宽时塌到 0（1280 meter w=0），修正为三点：
      Tooltip wrapper 外层承担 flex 布局盒、inline meter 在 `flex:1` 内伸缩、wide 下由 `flex:1` 中间区
      容纳固定基宽上下文块。

## 2. 实现

- [x] 2.1 `web/src/weights/workspace-chat/composer-dock-layout.ts`：纯函数 `composerDockLayout(width)`
      与 `DOCK_NARROW_MAX_PX=379`（#781 改为 399）/ `DOCK_WIDE_MIN_PX=640` 常量；tier、modelIconOnly、
      contextLayout、contextWidth。
- [x] 2.2 `composer-dock-controls-weight.tsx`：`ComposerContextReadout` 支持 `layout`/`width`，
      布局盒移到 `Tooltip` 外层；`ComposerDockControls` 三档渲染（narrow 单行 + stacked 填充；
      mid 两行 + row-top；wide 单行三区 + inline 填充），三档共用 `composer-dock-row*` testID。
- [x] 2.3 清理旧 `CONTEXT_READOUT_WIDTH_PX`/`NARROW_COMPOSER_MAX_WIDTH_PX`/`column.scope*3`
      阈值，不改任何契约、machine 或 locale key。

## 3. 测试

- [x] 3.1 `composer-dock-layout.test.ts`：纯函数三档边界（0、1、264、289、334、379、380、420、
      424、479、555、639、640、655、688、735、1200）。
- [x] 3.2 `composer-dock-layout-geometry.test.tsx`：390 / 768 / 480 / 1024 / 1280 五用例覆盖
      壳内、不裁切、不重叠、触控 44、完全访问不溢出、narrow 填充间隙 ≤8、mid 两行与 inline 同带、
      wide 单行 ≤32 与间隙 ≤12、meter 宽度下限。
- [x] 3.3 既有测试回归：`weights.tui.test.tsx`、`conversation.web.test.tsx --target web`
      （对话框控件 2 例 + 768 忙碌），`nsh check`，`check-test-practice`，`web-tests-shards --check`。

## 4. 证据与交付

- [x] 4.1 打包 web 构建 11 档宽度 after 截图与几何（`/private/tmp/keel-comp-diagnose/final/`）。
- [x] 4.2 `openspec validate keel-composer-dock-row-layout --strict`；提交、推分支、
      开 PR #780（Refs #775），不合并、不打 tag。
- [ ] 4.3 独立复核（子代理，禁 Codex）；P0/P1 清零后交付。

## 5. 不可在本机验证项

- 真实 Windows / macOS 原生窗口下的字体渲染与 DPI 缩放（本机只有 headless 桌面与打包 web）。
- 深色/浅色、英文 locale 下的长模型名/长访问标签在 320 宽的真机截图（几何断言已覆盖 390/480/
  768/1024/1280 中文；320 与英文需真机确认，见 PR 诚实清单）。
