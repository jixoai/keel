# 证据：keel-update-dual-channel（issue #784）

Owner 2027-01-01：「应用升级 应该支持 双 channel：stable channel 和 alpha channel」。

本目录是**脚本生成**的 before/after 证据：`capture.mjs` 用两份真实的
`nsh package --target web` 构建，在 Chromium（playwright-core）里以
`?fixture=1` 打开 设置 › 部署与诊断 › 关于 页面，逐视口/主题测量 DOM 矩形并截图，
写入 `shots/`、`report.json`、`report.html`。

## 绑定

- after（本分支）：HEAD **`05ab535632b4c22b70479a669e098f6540e3019d`**
  （代码提交 `3adcb7b4d` 修复 + 测试提交 `05ab53563`；after 打包在 `05ab53563`
  干净树上执行，报告里的 `after.head` 与 `index.html` sha256 一一对应）。
  - `index.html` sha256：`d310c3bfd180ddb7d441079170f334fe957f087e088b0405cf290706291d29bc`
  - 相对上一轮证据 head `dd54f3141`（代码 `aa77824ac` + 测试 `bd33f7041`）：差异为
    复核 P2/P3 的修复（`3adcb7b4d` 产品代码 + `05ab53563` 测试 + 本证据重绑）；浏览器
    可见行为不变，重新打包 + 重跑 capture 让 `provenance` 与构建 sha 一致。
- before（基线）：`origin/main` @ **`718dc3771`**（临时 detached worktree
  `/private/tmp/keel-update-dual-before`，已移除；构建产物
  `/private/tmp/keel-update-dual-before-build/Keel` 复用自上一轮）。
  - `index.html` sha256：`aaf727ec4e8be07683c67463b3e4ad1d7275900a3048fe057a3ff27a1159e15e`
- **PR head 说明**：上一轮交付的 PR head `dd54f3141` 相对其时的代码 head `aa77824ac`
  只多了 docs/tests/evidence（`bd33f7041` 测试 + `7a6815bd7` 证据 + `dd54f3141`
  tasks）。复核修复后的提交序列：`3adcb7b4d`（产品代码）+ `05ab53563`（测试）+
  其后若干 evidence/文档提交（`d791e4d34` 起，见 `git log`；只改 `openspec/` 下的
  证据与 tasks/README 文字）；after 构建与 capture 绑定
  `05ab535632b4c22b70479a669e098f6540e3019d`，这些后续提交相对它 `web/` 树未变。
- 报告：`report.json` 的 `provenance` / `servers` / `runs` / `checks` 为脚本实测值；
  `report.html` 是同一份数据的图文版（`shots/*.png` 内嵌引用）。

## 复现命令

```bash
# 1) before 构建（origin/main 基线）
git worktree add --detach /private/tmp/keel-update-dual-before 718dc3771
git -C /private/tmp/keel-update-dual-before submodule update --init third_party/nsh-solid-glass
(cd /private/tmp/keel-update-dual-before/web && nsh package --target web -o /private/tmp/keel-update-dual-before-build)

# 2) after 构建（本分支干净树；先确认 git status -- web 为空）
(cd /private/tmp/keel-update-dual-channel/web && nsh package --target web -o /private/tmp/keel-update-dual-after)

# 3) 截图 + 断言（两个静态 server 监听 13711/13712，关闭后验证端口释放）
node openspec/changes/keel-update-dual-channel/evidence/capture.mjs \
  --before /private/tmp/keel-update-dual-before-build/Keel \
  --after  /private/tmp/keel-update-dual-after/Keel \
  --after-head "$(git rev-parse HEAD)"
```

> `nsh package`/`nsh check` 在本机 nsh 0.11.1 下会改写 `web/nsh.lock`，每次跑完执行
> `git checkout -- web/nsh.lock web/kit/nsh.lock`，未提交任何 lock 变更。

## 矩阵与截图（24 个独立截图文件，全部入库；其中 4 个 observation 与 alpha-selected 画面相同）

视口 1280×900 与 390×844 × 主题 dark/light × zh-CN：

| 状态 | after | before |
|---|---|---|
| `first-screen`（折叠区收起） | `after-<vp>-<theme>-first-screen.png` | `before-<vp>-<theme>-first-screen.png` |
| `alpha-selected`（点 Alpha 预发布后） | `after-<vp>-<theme>-alpha-selected.png` | —（旧实现首屏没有入口） |
| `alpha-prerelease-observation`（同一 alpha 态的 prerelease 观察） | `after-<vp>-<theme>-alpha-prerelease-observation.png` | — |
| `disclosure-open`（展开「镜像与自定义清单」） | `after-<vp>-<theme>-disclosure-open.png` | `before-<vp>-<theme>-disclosure-open.png` |

共 24 次 run、24 个独立截图文件（每 run 一张；4 个 `alpha-prerelease-observation` 与 `alpha-selected` 字节相同——同一画面，因为 fixture 两条通道都无待更新版本，prerelease badge 不出现）、72 条断言，**72 pass / 0 fail**。
`matrix.states` 与 `runs` 一致（4 个 state；before 只有 2 个 state）。

## 断言与观察（脚本实测，`report.json`）

after（每个视口×主题）：
- 首屏可见 `settings-update-channel`（`channelVisible=true`），折叠区
  `aria-expanded="false"` 且 `settings-update-mirror` 不可见（`mirrorVisible=false`）；
- `settings-update-channel-current` 可见，文本含「当前通道」与 `Stable`；
- 通道控件矩形完全落在 `settings-update` 卡片矩形内（1px 容差）；
- 分段控件文本含 `Stable` 与 `Alpha`（`Stable 稳定版 Alpha 预发布`）；
- 点击 radio「Alpha 预发布」后：徽标变为「当前通道：Alpha 预发布」，Alpha radio 为
  checked（`alpha-selected` 与 `alpha-prerelease-observation` 各一张截图）；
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
3. **端口 spy 断言**：`update-panel.harness.tsx` 的 `calls=` 诊断行记录
   `save:<channel>` / `check:<channel>`；TUI 用例
   「切到 Alpha 走 save-settings 端口」断言 `["save:alpha","check:alpha"]` 与
   `["save:alpha","check:alpha","save:stable","check:stable"]`。负向实测：删掉
   `update-panel.tsx` 的 `props.onSave()` 后该用例与「切到 Alpha 立即保存并重新检查」
   用例都会失败（`calls=` 为空 / 徽标停在 Stable）。

## 已知限制 / Not done

1. **native 通道跨重载不持久化**：`updateChannelDraft` 是内存 signal；`nsh/updater`
   没有持久化通道的 API，native 宿主重载后回到 `stable`（Keel API 路径把 `channel`
   持久化在 `update.json`，不受影响）。当前 `web/nsh.json` 没有 `updater` 块、
   Keel 无 native updater 宿主，故仅代码注释与本节记录，不实现存储。
2. **只读账号的打包浏览器截图**未做（见上「只读账号面」；TUI harness 覆盖）。
3. **fixture 两条通道都无待更新版本**，无法在演示里截到 `Alpha 预发布` prerelease
   徽标（见上「prerelease 徽标」；数据单测覆盖推导）。

## 常驻进程回收

`capture.mjs` 在 `finally` 里 `browser.close()` 并 `server.close()` 两个静态 server，
随后用 net 探针确认端口空闲；结果写入 `report.json` 的 `servers`（本轮）：

- before：pid `48286`，端口 `13711`，`stopped=true`，`portFreeAfter=true`
- after：pid `48286`（同一 capture 进程内的两个 server），端口 `13712`，
  `stopped=true`，`portFreeAfter=true`

（before/after 构建在 `/private/tmp` 的一次性目录，不产生常驻进程；本轮未新建 worktree，
上一轮的 `/private/tmp/keel-update-dual-before` 已 `git worktree remove --force` 清理。）
