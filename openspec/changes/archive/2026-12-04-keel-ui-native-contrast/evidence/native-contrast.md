# 原生登录页对比度证据

- 平台：macOS 27.2，`nsh package --target macos` 打包的 Keel.app（ad hoc），深色外观。
- 服务：`127.0.0.1:13766`，`/tmp/keel-mac-auth`，临时测试租户；登录页为未登录态。
- 前：main `c96dedd2` 打包；后：本 change worktree 打包（同一台机器、同一窗口尺寸 1200×820）。
- 截图：`before.png` / `after.png`（原生），`web.png`（同一份 bundle 的 web 登录页）。

## 根因

原生渲染器把 `backdropFilter` 的采样对象取成窗口外的浅色材质，而不是应用自身的
深色背景：卡片 `rgba(72,72,72,0.46)` 被洗成 `#717171`，顶栏 `panel` 被洗成
`#9d9e9d`，而墨色仍是深色主题的 `#d4d4d4` / `#b5b5b5`。Web 没有这个问题
（`web.png` 卡片 `#2d2d2d`、背景 `#161616`）。

## 修复

`glassBlur()` 只在 `platform.os === "web"` 时返回模糊；原生返回 `undefined`。
半透明填充、rim 和阴影保留，直接叠在应用背景上。所有 kit 玻璃 helper 与
`system-bar`、`settings-shell`、`sidebar`、`workspace-shell`、`books/shell`、
dialog backdrop 都走同一个门。

## 实测对比度（WCAG 2.1 相对亮度）

| 元素 | 前 | 后 |
|---|---|---|
| 卡片底色 | `#717171` | `#2d2d2d` |
| 标题 ink / 对比度 | `#d4d4d4` / **3.26:1** | `#d4d4d4` / **9.29:1** |
| 说明文字 / 对比度 | `#b5b5b5` / **2.36:1** | `#b5b5b5` / **6.72:1** |
| 错误标签 / 对比度 | `#ff5c5c` / **1.60:1** | 普通标签 `#d4d4d4` / **9.29:1**（本轮未复现错误态） |
| 顶栏底色 | `#999a99` | `#202020` |

前：标题、说明文字和错误标签都低于 WCAG AA 4.5:1。后：标题/说明文字均高于 4.5:1；
错误标签只在“前”截图里复现（错误态），修复后截图是普通登录态，未重复该状态；
按同一颜色计算，`#ff5c5c` 在 `#2d2d2d` 上约 4.55:1，也高于 4.5:1。

## 复现命令

```bash
cd web
nsh check
nsh package --target macos -o /tmp/keel-contrast/pkg
KEEL_AGENT_URL=http://127.0.0.1:13766 \
  /tmp/keel-contrast/pkg/Keel.app/Contents/MacOS/Keel
screencapture -x /tmp/keel-contrast/screen-after.png
```
