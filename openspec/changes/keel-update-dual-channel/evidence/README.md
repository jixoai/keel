# 证据：keel-update-dual-channel（issue #784）

Owner 2027-01-01：「应用升级 应该支持 双 channel：stable channel 和 alpha channel」。

本目录是**脚本生成**的 before/after 证据：`capture.mjs` 用两份真实的
`nsh package --target web` 构建，在 Chromium（playwright-core）里以
`?fixture=1` 打开 设置 › 部署与诊断 › 关于 页面，逐视口/主题测量 DOM 矩形并截图，
写入 `shots/`、`report.json`、`report.html`。

## 绑定

- after（本分支）：HEAD **`bd33f70416d4858ec6e35fbaa93ca28996025d1a`**
  （代码提交 `aa77824ac` 之后、测试提交 `bd33f7041` 的干净树；after 打包在测试提交后
  重新执行，报告里的 `after.head` 与 `index.html` sha256 一一对应）。
  - `index.html` sha256：`d1d3773d30dfdfe64961ab4be22ba35453f46a74945657ac9096fadadba8e32f`
- before（基线）：`origin/main` @ **`718dc3771`**（临时 worktree
  `/private/tmp/keel-update-dual-before`，detached）。
  - `index.html` sha256：`aaf727ec4e8be07683c67463b3e4ad1d7275900a3048fe057a3ff27a1159e15e`
- 报告：`report.json` 的 `provenance` / `servers` / `runs` / `checks` 为脚本实测值；
  `report.html` 是同一份数据的图文版（`shots/*.png` 内嵌引用）。

## 复现命令

```bash
# 1) before 构建（origin/main 基线）
git worktree add --detach /private/tmp/keel-update-dual-before 718dc3771
git -C /private/tmp/keel-update-dual-before submodule update --init third_party/nsh-solid-glass
(cd /private/tmp/keel-update-dual-before/web && nsh package --target web -o /private/tmp/keel-update-dual-before-build)

# 2) after 构建（本分支干净树）
(cd /private/tmp/keel-update-dual-channel/web && nsh package --target web -o /private/tmp/keel-update-dual-after)

# 3) 截图 + 断言（两个静态 server 监听 13711/13712，关闭后验证端口释放）
node openspec/changes/keel-update-dual-channel/evidence/capture.mjs \
  --before /private/tmp/keel-update-dual-before-build/Keel \
  --after  /private/tmp/keel-update-dual-after/Keel \
  --after-head "$(git rev-parse HEAD)"
```

> `nsh package`/`nsh check` 在本机 nsh 0.11.1 下会改写 `web/nsh.lock`，每次跑完执行
> `git checkout -- web/nsh.lock web/kit/nsh.lock`，未提交任何 lock 变更。

## 矩阵与截图（24 张，全部入库）

视口 1280×900 与 390×844 × 主题 dark/light × zh-CN，每格三种状态：

| 状态 | after | before |
|---|---|---|
| `first-screen`（折叠区收起） | `after-<vp>-<theme>-first-screen.png` | `before-<vp>-<theme>-first-screen.png` |
| `alpha-selected`（点 Alpha 预发布后） | `after-<vp>-<theme>-alpha-selected.png` | —（旧实现首屏没有入口） |
| `disclosure-open`（展开「镜像与自定义清单」） | `after-<vp>-<theme>-disclosure-open.png` | `before-<vp>-<theme>-disclosure-open.png` |

共 24 次运行、72 条断言，**72 pass / 0 fail**。

## 断言与观察（脚本实测，`report.json`）

after（每个视口×主题）：
- 首屏可见 `settings-update-channel`（`channelVisible=true`），折叠区
  `aria-expanded="false"` 且 `settings-update-mirror` 不可见（`mirrorVisible=false`）；
- `settings-update-channel-current` 可见，文本含「当前通道」与 `Stable`；
- 通道控件矩形完全落在 `settings-update` 卡片矩形内（1px 容差）；
- 分段控件文本含 `Stable` 与 `Alpha`（`Stable 稳定版 Alpha 预发布`）；
- 点击 radio「Alpha 预发布」后：徽标变为「当前通道：Alpha 预发布」，Alpha radio 为
  checked；
- 展开折叠区后：`channelCount=1`（无重复通道控件），`settings-update-mirror` 可见，
  折叠区 `aria-expanded="true"`；
- 无横向溢出（`bodyScrollWidth <= pageWidth + 1`）；无 pageerror。

before（缺陷复现，每个视口×主题）：
- 首屏 `channelVisible=false`、`channelCount=0`、折叠区收起、无「当前通道」文案；
- 展开折叠区后 `channelVisible=true`、`channelCount=1` 与 `mirrorVisible=true`：
  通道选择器（旧 `Select`）只在折叠区展开后才出现。

**已知观察（诚实标注）**：
1. **prerelease 徽标**：`?fixture=1` 演示 transport 在两条通道上都没有待更新版本
   （`updateAvailable=false`、`prerelease=false`），所以切到 Alpha 后不会显示
   `Alpha 预发布` 徽标；alpha 状态由「当前通道：Alpha 预发布」徽标与选中的 Alpha 分段
   证明。原生适配器的 `prerelease` 由版本推导（含 `-`），已由
   `web/src/data/update.test.ts` 的 `nshStatusForCheck` 用例覆盖
   （`0.42.0-alpha.3` → `prerelease=true`）。
2. **只读账号面**：打包浏览器构建里没有剥离 `update.manage` 的开关（需要在 fixture
   whoami 上删 key；`store.ts` 的 `deny*` dev 标志不在本 change 改动文件范围内，
   未改）。只读面由 TUI harness
   `web/src/weights/settings/update-panel.harness.tsx`（`scenario=readonly`，实际
   `setEffectivePermissions({ "update.read": "tenant" })`）在
   `web/src/weights/settings/update-panel.tui.test.tsx` 覆盖并断言：
   当前通道徽标 + `只读账号：需要 update.manage 权限才能切换通道。`，且
   `settings-update-channel` 节点完全不存在（`hasNode=false`）。

## 常驻进程回收

`capture.mjs` 在 `finally` 里 `browser.close()` 并 `server.close()` 两个静态 server，
随后用 net 探针确认端口空闲；结果写入 `report.json` 的 `servers`：

- before：pid `85381`，端口 `13711`，`stopped=true`，`portFreeAfter=true`
- after：pid `85381`（同一 capture 进程内的两个 server），端口 `13712`，
  `stopped=true`，`portFreeAfter=true`

（before/after worktree 是普通 git worktree，不产生常驻进程；收尾 `git worktree remove`。）
