# Evidence: keel-board-mobile-reachability

本目录是 PR #97 的可审计证据：真实浏览器（`nsh test --target web`）下的 390×844
几何 JSON、关键截图，以及 1280 桌面的无回归对照。

## 会话与工具

- nsh 0.8.1 (98b97b1)，Chrome（本机安装），`--target web`。
- 每个 `open(..., { width })` 的真实浏览器视口；`layout()` 的 `x/y/width/height/
  clipped` 单位为 CSS px。
- 测试文件：`web/src/screens/board/board.web.test.tsx`。
- 采集 head：`9d8a28bd`（修复后）；base：`120820ac`（PR 的父提交，未修复）。
  产品代码在最终 head 未变：`9d8a28bd` 之后的收口提交只改测试断言顺序、TUI 注释、
  gate 与文档；`sync.tsx`/`queue.tsx`/`tabs.tsx` 的最后改动是 `12fdade9`。

## 文件

| 文件 | 含义 |
|---|---|
| `before-sync-390.json` | base `120820ac` 的 390 同步失败行：重试 `x=485,w=46,right=531,clipped=true`，说明 `right=479,clipped=true` |
| `after-sync-390.json` | head 的 390 同步失败行：重试 `x=332,right=378,clipped=false`，说明 `x=12,right=378,clipped=false` |
| `before-queue-390.json` | 只去掉 `Tabs wrap` 的 390 队列：strip 高 45，`已完成 right=400`，`已失败/已取消/全部` 无布局 |
| `after-queue-390.json` | head 的 390 队列：strip 高 91（5+4 两行），9/9 在 390 内，`全部 x=210..254`；选中下划线 `x=16,y=275,w=36,h=2` |
| `base-1280.json` / `after-1280.json` | 1280 桌面 base/head 几何：队列单行、tablist `x=248,w=572,h=37`；同步失败行 `h=37`，说明 `right=1188 ≤ 重试 x=1194`；滞后指标 `x=477,w=356,h=17` 单行 |
| `before-sync-390.png` | base 390 同步页（失败条右侧被裁，重试不可见） |
| `after-sync-390.png` | head 390 同步页（说明换行，重试在右下） |
| `after-queue-390.png` | head 390 队列页（两行页签，选中「打开」有托盘 + 下划线） |
| `after-queue-390-tabs.png` | 上图的 tab 区 2× 放大（选中下划线可见） |
| `base-sync-1280.png` / `after-sync-1280.png` | 1280 同步页 base/head 全页截图（用于文件 md5 对照） |
| `base-queue-1280-tabs.png` / `after-queue-1280-tabs.png` | 1280 tab 区同一裁剪（`x240..840,y178..232`），用于像素比对 |

## 采集命令

```bash
cd web
# 修复后几何/截图（写入 /tmp/keel-ui-audit2，复制到本目录）
nsh test --target web src/screens/board/board.web.test.tsx
```

before 的 390 同步用 PR base 的 `sync.tsx` 覆盖后采集：

```bash
git show 120820ac:web/src/screens/board/sync.tsx > web/src/screens/board/sync.tsx
cd web && nsh test --target web --filter "390 同步" src/screens/board/board.web.test.tsx
git checkout -- web/src/screens/board/sync.tsx
```

before 的 390 队列只去掉手机分支的 `wrap`：

```bash
sed -i '' 's|<Tabs wrap variant="line" accessibilityLabel="任务状态" testID="board-state-tablist">|<Tabs variant="line" accessibilityLabel="任务状态" testID="board-state-tablist">|' web/src/screens/board/queue.tsx
cd web && nsh test --target web --filter "390 队列" src/screens/board/board.web.test.tsx
git checkout -- web/src/screens/board/queue.tsx
```

1280 base 截图在 `120820ac` 的临时 worktree 中以同一 `open(..., { width: 1280 })`
采集；head 在 `9d8a28bd` 采集。

## 1280 tab 区 hash 口径（重要）

对 `base-queue-1280-tabs.png` 与 `after-queue-1280-tabs.png` 的 **RGB 原始像素字节**
计算 sha256，两者均为 `39c30b29e425e073`（前 16 位），`ImageChops.difference` 的
`bbox` 为 `None`（逐像素相同）。

这**不是** PNG 文件本身的 sha256：两份 PNG 的**文件** sha256 均为
`4e1ab5af84c61e3f2363af9521a8632b3572ef0d3cf1c947b068ecf77fa0e320`（这里刚好也相同，
但口径必须区分）。队列全页截图在 base/head 间会因「剩余 14:00」实时倒计时不同而
文件 hash 不同；tab 区裁剪的像素一致才是桌面无回归的证据。

## 其他 hash

- 1280 同步全页截图：`base-sync-1280.png` 与 `after-sync-1280.png` 的 PNG 文件
  md5 均为 `352fe0a5295cc59b1aeb75f2d98794c4`（无动态文字，可直接比文件 hash；
  两份文件均在本目录）。
