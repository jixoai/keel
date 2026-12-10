# Motion batch 1 · 组件级动效证据

> 批次：`feat(motion)` batch 1（组件级基线；页面级动效不在本批）。
> 生成：`web/scripts/motion-batch1-evidence.mjs`（脚本生成，禁手写）。
> 构建：**before = `origin/main`（`cd26376d`）独立 worktree；after = 本分支 `task/keel-animation`**（本目录所在的提交）。传输 `?fixture=1`，无真实密钥、无外网。两个构建各自的真实 bundle 文件名与来源提交都写在 `report.html` 与 `geometry.json`（`E2E_BEFORE_COMMIT` / `E2E_AFTER_COMMIT` 传入，避免用单一 worktree 的 HEAD 冒充两个构建）。after 的 `app.e0320872a5.js` 打包自本分支的应用源码；本目录与采集脚本不进入 bundle，所以在同一源码上复跑得到同一产物——提交哈希不写死在这里，正是为了改一句文档不会让证据失效。

## 内容

| 文件 | 用途 |
|---|---|
| `report.html` | 断言表、逐面测量、覆盖表、全部帧 |
| `geometry.json` | 机器可读：每次真实指针交互后的 computed `transition-property` / `transition-duration` / `transform`、布局盒、对话框几何与焦点、断言与错误 |
| `screens/` | 23 张 PNG：before / after / reduced-motion，1280 与 390 |

## 复算

```bash
# 1. 两个构建（after = 工作区；before = origin/main worktree）
cd web && PATH="<wasm-bindgen 0.2.129>:<rust llvm-ar>:$PATH" \
  nsh package --target web -o /tmp/keel-motion-after-app
(cd <origin/main-worktree>/web && PATH=… nsh package --target web -o /tmp/keel-motion-before-app)

# 2. 证据（脚本自己起静态服务、用系统 Chrome、跑完回收）
cd web && E2E_BEFORE_COMMIT=<before-sha> E2E_AFTER_COMMIT=<after-sha> \
  PLAYWRIGHT_CORE=/path/to/playwright-core node scripts/motion-batch1-evidence.mjs
```

## 读法（证据边界）

- 「过渡属性 / 时长 / 曲线」来自**打包产物渲染后的 computed style**，不是源码推断。
- 「按压 / 悬停 / 打开」帧是**真实指针交互**后的采样；单帧证明方向与存在性，**不证明缓动曲线**。小尺寸反馈（0.4% scale、1px lift）另给 3× 放大帧（浏览器像素最近邻放大，不重绘）。
- 布局盒用 `offsetWidth/offsetHeight`（**未受 transform 影响**）来断言「动效不移动/不改变布局」；`getBoundingClientRect` 会被 `scale()` 改变，不能作此判据。
- 减弱动态由浏览器 `prefers-reduced-motion: reduce` 驱动；NSH 把它报成 `reduceMotion()`。断言同一交互仍可完成，过渡时长 0、无变换。
- 单帧截图不能证明逐帧连续；本批的连续性是 TUI 行为测试（`web/src/ui/kit/components/motion.test.tsx` 与既有 overlay/basic 套件）与 computed style 数值共同支撑的。

## 本批结论

- before：会话行 / 任务卡的 computed `transition-property` 是 `all`、`duration` 是 `0s`；按压帧 `transform: none`（无过渡、无反馈）。
- after：`opacity, transform` · `0.12s` · `cubic-bezier(0.2, 0, 0, 1)`；按压帧出现 `scale(0.9967)`，悬停帧出现 `translateY(-1px)`，布局盒不变。
- 对话框：进入首帧透明度 < 1、稳定为 1，卡片盒在进入过程中完全不动；焦点在层内（`关闭`）；Esc 关闭回到列表。
- 减弱动态：`transition-property: none` / `0s`，按压无 `scale`，对话框首帧即全不透明，Esc 仍关闭。
