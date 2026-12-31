# WEBUI — NSH 客户端（web + TUI）

`web/` 是 keel 的第一方客户端：**同一份 TSX** 经 NSH 打包成 web 静态站点，也在 NSH 的
TUI target 里运行（`keel tui`）。它只消费两样东西：`@keel/chat-surface` 的冻结契约
（`packages/chat-surface/src/types.ts`）与 Harness API（`docs/HARNESS.md`）；不直连内核。
细节（目录/主题/屏幕/QA 产物）见 `web/README.md`。

## 1. 构建与托管

```bash
cd web
nsh check                                   # 类型检查
env -u KEEL_AGENT_URL nsh test --target tui  # 同一份代码在 TUI 宿主上跑全量行为测试
cd ..
scripts/package-web.sh                      # 静态站点 → web/dist/web/keel/Keel/（含 theme.json）
```

`scripts/package-web.sh [out-dir]` 包一层 `nsh package --target web`：nsh 只产出静态站点，
而 `keel serve` 需要 `theme.json` 与 `index.html` 同目录（`loadHostTheme` 把它交给插件 UI，
插件才能继承宿主令牌），所以脚本把 `web/theme.solid-glass.json`（stock sg 主题）复制为
`theme.json` 一并放进去：发布契约文件名仍是 `theme.json`，`web/theme.json` 仅作回滚。脚本还在打包后用
`scripts/inject-web-version.mjs` 写 `keel-build-info.js`（并在 `index.html` 引用）：
产品版本取 `cmd/keel/main.go`（与 `web/nsh.json` 不一致即构建失败），构建标签取实际
`nsh --version`，关于页因此不再回退 0.1.0 /「NSH nightly」。外部脚本而不是 inline
script，第三方部署的 CSP 只要允许同源脚本（`script-src 'self'`）即可。发布流水线
（`.github/workflows/release.yml`）走同一个脚本；`node scripts/inject-web-version.test.mjs`
在 CI 里覆盖注入契约。

同一个脚本的 `--check` 模式是 PR 门禁（CI 的 `keel version drift gate` step）：不打包、
不建站点，只用打包时的同一组读取/比对函数校验 `cmd/keel/main.go` 与 `web/nsh.json` 的
`version` 一致、`build` 为正整数。漂移在评审阶段就红，而不是等到 tag 已推送、只能删 tag
或跳版本的 release 阶段。错误信息点名两个文件与两个值：
`version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0`。

`keel serve` 同源托管该产物（`web/dist` 下的嵌套根会被自动识别）；未构建时 `/` 返回 JSON 404
并给出构建指引。TUI 由 `keel tui` 启动（`KEEL_TUI_BIN` 或 `nsh run --target tui` 开发宿主）。
NSH 0.9 起 `nsh package --target tui` 已可打包终端产物，但 keel 的发布流水线仍不构建它——这是
本仓缺口，不是 NSH 限制（见 `web/README.md:293`）。

## 2. 两种数据模式

| 模式 | 数据源 | 用途 |
| --- | --- | --- |
| 实时 | Harness API + SSE（`fetch` 流式解析，`after`/`Last-Event-ID` 续传） | 真实服务 |
| 演示 | `src/data/fixture.ts` 本地 scripted 服务（覆盖聊天/3 并行工具/审批/引导/压缩/失败/空会话/断线） | 视觉走查、无后端演示 |

启动时探测 `/v1/capabilities`：失败自动回退演示模式，侧栏可手动切换「演示/实时」。

## 3. 与核心的接法

- 投影与状态机在 `@keel/chat-surface`（零 DOM、61 个单测）；`web/src/data/core.ts` 只是宿主
  适配层（附件索引、partial 访问），`UiEngine` 是 UI 面向的窄接口。
- 聊天列表用 NSH `List alignment="bottom"`：新内容从底部出现，贴底才跟随流式。
- queue/guide：composer 切换投递模式；运行中发送显示「等待引导当前任务…」；服务端把 guide
  降级为 queue 时，事件里 `delivery=queue`，UI 回到队列并保序；停止走 stop barrier
  （`run.finished` 才解除）。
- 审批：decision 卡一键作答，重复提交幂等；超时/取消可见。多题决策按 `questionId` 逐题锁定、
  `remaining` 计数、末题结算；`skip` 用 `decision.skip` 能力门显示；单题线协议不变。
- 可嵌入：单个会话的聊天面由 `KeelHarnessChatView`（`web/src/embed/`）提供；Keel 工作区与
  下游原生宿主渲染同一个组件。嵌入方式、props/events 与宿主职责见
  [`docs/EMBEDDING-CHAT-VIEW.md`](EMBEDDING-CHAT-VIEW.md)。

## 4. NSH 版本策略

**pin release `v0.11.0`**（`nsh 0.11.0 (02c8f4f)`，2026-12-23 由 0.10.1 (b799cb0) 升级；
不再跟随 nightly，理由见 `web/README.md`）：0.11 是带 breaking change 的 minor。
`Speech` 在官方 `nsh-extra` 0.11 模块
（`nsh add nsh-extra --features speech`，`app.fake("nsh-extra/speech", ...)`）；web 打包需要
rustup 的 `wasm32-unknown-unknown`、`llvm-tools` 与 `wasm-bindgen-cli 0.2.132`；macOS 原生包
固定 Rust 1.100.1。0.11 对本仓的 breaking 面已逐项核对：`Picker.pickFolder`/`pickSavePath` 改为
`nsh/desktop` `FileDialog`（本仓只用仍保留的 `Picker.pickFiles`）、`NavPage` 桌面端默认立即切页
（本仓路由按 `store.route()` 条件渲染，不依赖 NavPage 动画）、`nsh-extra`/`nsh-icon` 不再内建在
macOS dev host/app runner（首次 `nsh run` 从源码构建，web 打包仍走 Rust/wasm 工具链）、
`DataTable` 跟随 `columns` 顺序（本仓未用 nsh DataTable 作为产品表格）、shared elements 默认 morph
（本仓未用 `sharedElement`）、Android target API 36（本仓无 Android 构建）。0.10 的适配继续有效：
`nsh package --target macos` 只在 `--sign` 时签名（脚本用 `--sign -` 保留 ad-hoc）、`Combobox`/`Slider`
的 ref 变成组件 ref（本仓未用其 `focus()`）、主题 `radius-*`/`text-*` 步骤令牌驱动 Tailwind
（本仓 `web/theme.solid-glass.json` 未定义这些步骤令牌）。`nsh-testing` 的 wasm32 cfg 缺陷随 0.10.0 修复，
临时 patch 已删除。需要新特性直接向作者提。

## 5. 内置 Open Intelligent 组件库

`web/src/open-intelligent/` 以 vendored 源码（上游 `bd86b38`，MIT，出处见
`UPSTREAM.md`）携带 open-intelligent-nsh 的 52 个已移植组件、15 个布局原语与 6 个内容部件。
它作为客户端 builtin UI 插件 `keel.open-intelligent` 默认启用（不经过服务端 inventory，也不起
外部进程），在 Plugins 页有默认可见入口；路由是 `keel.ui.route` chunk，web/native/tui 同源渲染，
终端显示完整清单、五态词汇与关键组件示例。组件只读宿主 `theme.json` 令牌（由
`scripts/package-web.sh` 从 `web/theme.solid-glass.json` 复制；`web/theme.json` 仅回滚），不引入第二套
主题。`web/src/open-intelligent/components.ts` 导出 IUI 名称到 NSH 组件的 `components` map；
prop/事件翻译留给未来的 IUI 渲染器。视觉与五态证据见 change
`openspec/changes/keel-open-intelligent-plugin/evidence/`。

## 6. Native 会话凭据

人类登录返回 `keel_sess_...` bearer（响应体 `token`），Web 与原生壳统一在
`Authorization: Bearer` 里发送；服务端每次按 token 指向的会话行校验。没有 API
cookie，也没有 `X-Keel-CSRF`：跨站页面无法设置 Authorization 头，不需要双提交。
`KeelHttp` 在登录/改密时捕获 token，所有 `/v1`、媒体、附件和 SSE 都带同一头；
非终端宿主用 NSH `Storage` 跨启动保存，登出/401 清除。CLI 同样登录后使用 bearer。

`keel_plugin_session` cookie 只保留给 `/plugins/<id>/` 的 WebView 静态资源（模块图无法加
header），Path 限定 `/plugins/`，在 `/v1` 上不被接受。`requestCredentials` 仍服务于
这类资源请求，不是 API 认证。

浏览器子资源（MCP App iframe 文档、`<Image>` 缩略图、外部下载、插件 WebView 的
bridge fetch、实时语音 WebSocket 握手）无法加 header：客户端先用会话 bearer 调
`POST /v1/auth/webticket` 换一枚短时、按受众绑定的 `keel_wvt_...` ticket
（`mcpapp:<id>` / `file:<id>` / `plugin:<id>` / `realtime:<session>`），再放进 URL
（或 `X-Keel-Ticket`）。ticket 只对那一个受众和路由族有效，过期、换受众、换路由都
401；服务端仍按会话行校验，所以登出/吊销立即生效。

## 7. 视觉证据

- `web/qa/screens/*.png`：21 个 web 关键状态（深/浅色、移动端、审批、引导、停止、partial、
  重连、搜索、删除确认…）。
- `web/qa/tui/*.png|txt`：6 个 TUI 终端状态（cell dump 渲染）。
- `web/qa/tui-test.log`：TUI 测试 5/5。

## 8. Native 证据与测试目标

`native-shell.test.tsx` 与 `native-settings.test.tsx` 断言的是**打包原生壳**的行为：
启动契约命中、store 自动 claim 本机管理员会话、没有登录门/退出控件、设置页显示本机
管理员卡。它们只在真实 AppKit 宿主 + launcher 环境变量下执行；TUI/headless 未导出
`KEEL_AGENT_URL` 时没有 native 信号，runner 把 native 套件显示为 `skipped`（不是
`✓ ... (0ms)`）。即使 TUI 下误导出 `KEEL_AGENT_URL`，target 探针也会让 native 套件
保持 skipped；`--target macos` 漏掉 `KEEL_AGENT_URL` 则会明确失败，不允许 `0 passed`
的 native 证据命令以 exit 0 收场。

```bash
cd web

# TUI：显式撤掉 launcher 变量；native 套件 skipped，仅 Web 回退用例执行
env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-shell.test.tsx
env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-settings.test.tsx

# Native：两个文件分别执行（nsh test 一次只接受一个 PATH），launcher 变量内联
KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-shell.test.tsx
KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-settings.test.tsx
```

native 证据必须看到 `1 passed`；`0 passed` 不算 native 证据。`nsh test --target macos`
若漏掉 `KEEL_AGENT_URL`，native 用例会失败并给出 export 提示（exit 非 0）。

- `native-shell.test.tsx`：启动契约判定为 native → store 自动 claim 本地管理员会话，
  不渲染登录门/退出控件。TUI 下只验证 Web 回退（登录门在、设置卡不在），用例名写明
  「Web 回退」，不声称 native 覆盖。
- `native-settings.test.tsx`：完整 `SettingsScreen` 在 native 壳里的「通用 › 当前账号」
  卡，无 `退出 / 切换账号`；该用例同时把截图写到
  `openspec/changes/archive/2026-12-11-keel-native-admin/evidence/native-settings-after.png`。
  注意：native 运行会重写这条已归档的截图路径（弄脏 archive）；TUI 运行由
  `writeNativeEvidence` 守卫，不会写它。
- `store.local-admin.test.ts` / `auth-gate.test.tsx`：claim 500 / 网络错误落到 native
  重试面，不回退密码登录、不无限重试，服务恢复后重试可进入。它们是 TUI 用例，用 test
  seam 显式播放 native 启动，不依赖 macOS 宿主。

**CI 的 web/TUI 门禁（issue #199 已接线；#212 扩为三片）**：`.github/workflows/ci.yml` 的
`web-tests` 在**每个 PR 与 main push** 上跑全量 web/TUI 套件，三个并行分片 job
（`web-tests (a)`、`web-tests (b)`、`web-tests (c)`）。它们跑在 `ubuntu-latest`、
`timeout-minutes: 40`，NSH 由 `native-shell/setup-nsh@v1` 固定在 `v0.11.0`，并断言 action
的 resolved `version` 恰为 `0.11.0`。三个 job 与 `web-extras`（#434：browser/headless 附加门）、
Go 的 `gates`（#434 起含 site path:line 锁、英文源零 CJK 扫描、这两道门的自测与
`keel:ci` image build；只构建、不推送）/ `race (a)` / `race (b)` / `race (c)` /
`test-windows` 并行，不是彼此的 `needs`。`citations` 与 `image` 不再是独立 job/检查名
（#434 并入 `gates`；当前没有分支保护依赖它们）。`chaos-nightly` 在
`.github/workflows/chaos.yml` 的 schedule / workflow_dispatch
运行，不占 CI 的 concurrency group。没有
quarantine/allowed-failure 清单、没有重试、没有 `continue-on-error`，任何用例失败即红。

2026-12-16 的 CI 排队与关键路径决策记录见 `docs/ci-speed.md`（#424）：15:44Z 前
排队主因是 Windows self-hosted runner 组不可达；Owner 已删除 `WIN_POOL`/`MACOS_POOL`，
Release 已回到 hosted，旧 queued runs 需 cancel/rerun。web shard a 的 one-file gate 串行
已由 #434 移到并行的 `web-extras`；重新启用 self-hosted 需 `all_external_contributors` +
workflow-diff review + ephemeral/JIT，`runs-on` expression 不是安全边界。

**race lane 按包分三组**（#376，Owner 计划 P2）：`-p 1` 不能放宽——集成用例共用一个
PostgreSQL，迁移套件不能交错——所以单个 `go test -race ./...` 只能串行跑完 25.9 分钟的
用例（run `49585655706` 的 race 步 30m52s，其中 119/145 个包报告耗时、合计 25.9m）。
现在三组各自一个 job、各自一个 PostgreSQL 服务（service 按 job 创建，所以每组的 `runtime`
库都是新的、互不可见），
`node scripts/race-shards.mjs run <group>` 用与原来完全相同的
`go test -race -p 1 -timeout 30m <packages>`。分组清单
`scripts/race-shards.json` 由 `--generate` 从 `scripts/race-shards-weights.json` 生成
（实测每包耗时 + LPT 贪心 + 每包 1s 余量；当前 `a=48`/`b=49`/`c=50` 个包，权重
575.8s/575.8s/576.8s ≈ 9.6m 各片），`--check` 证明三组不重不漏且并集等于
`go list ./...`（147 个包，含 `internal/webpush` 与 `internal/fetchurl`）。等价性用 36 个
DSN 相关包实测：一个库 vs 分三个库，逐包 `ok`/`FAIL` 结果完全相同（0 差异）。

**新增 Go 包不再挡住 PR（#400）**：清单（`scripts/race-shards.json`）没声明的包，由
`scripts/shard-autogroup.mjs` 按「路径 + 已声明基线」的纯函数落地——digest = 路径 UTF-8 的
sha256 十六进制；只看已声明基线算权重：`cap = 最重组负载 + 1`、
`weight_g = cap - 负载`（负载 = 已声明包的 `-race` 实测耗时 + 1s 余量，十分之一秒取整后除以
gcd，等负载时各为 1）；`x = digest mod sum(weight)`，按排序后的组名累加，第一个累计权重
超过 `x` 的组接收该包（等负载时就是 `digest mod 组数`）。落组只依赖该包自身和已声明清单，
与同批其他未声明包、输入顺序无关，所以加入一个未声明包不会移动另一个；已声明的成员绝不
移动，清单不会 churn。`--check`、`--diff`、`run` 都验证/执行同一份「声明 + 自动」有效分组；
`--generate` 只是把它写回清单。多会话并行下（#392 红在 `internal/webpush`、#399 红在
`internal/fetchurl`）不再需要先重生成：`--check` 会打印 `<包> -> <组> (sha256 <digest>)`
并继续跑同一个 `-race -p 1` lane。真正不可修的情形（清单里声明了已不存在的包、同一包进两组、
组集不对、组为空）仍然红，且失败信息最后一行固定为
`node scripts/race-shards.mjs --generate && node scripts/web-tests-shards.mjs --generate`。
权重来自 `scripts/race-shards-weights.json`（一次实测的每包 `-race` 耗时），`--generate`
输出字节稳定（同样的输入不会产生假 diff）。
实测三轮，必须分开写：**分片前**（run `49618415013`，head `1e52c71f`）`race (a)`
13.4m、`race (b)` 13.7m、`race (c)` 13.7m，整轮 **23.1m**；**最终交付 head**（run
`49643782327`，head `05ad827e`，含 rebase 来的 `internal/webpush`、`--generate` 清单与
P1 修复）整轮 **23.1m**，`web-tests (a)` 22.7m、(b) 22.3m、(c) 20.4m；更早的绿 head
`aa3c877b`（run `49631692828`）整轮 **26m46s**、`web-tests (a)` 26.4m——同清单下分片耗时
有 ~3.7m 波动，曾超过 25 分钟触发线，因此 25 分钟只作单 job 拆分触发线、分片墙钟逐轮记录。
关键路径从 `race` 换成了 `web-tests (a)`。四组的权重实测 7.08m，但 3 组时 race 已在
14.2–16.3m 结束、低于 web 分片，再加一组只多占一个 runner，不缩短墙钟，所以停在 3 组；
要把整轮稳定压到 25m 以下，下一步是那个每片 10m09s 的 NSH 宿主构建（P1-4，见下）。

runner 归属：`gh api .../actions/runners` 返回 `total_count: 0`，本仓没有注册自托管
runner；上表每个 job 的 label 都是 `ubuntu-latest`/`windows-latest` 且 `runner_name`
各不相同，即 GitHub 托管容量。因此本工作流里 Linux web 分片与 macOS 发布腿不共享机器，
排队等待是托管容量调度，不是本机 CPU 争用。

分片是实测后的决定，不是预设：单 job 首次 PR run（`e8d7afef`，run `48948528550`）耗时
**33m27s**（suite step 33m09s；runner totals 29m35s），超过 25 分钟预算。`nsh test` 一次只接受一个 PATH，且
目录 PATH 必须是 app 根（否则报 `no App.tsx in <dir>`），而 `web/kit` 本身是一个独立 app
根（逐文件调用会为它单独安装 TUI 组件）。所以每个分片不逐文件调用：它按签入的
`scripts/web-tests-shards.json` 清单把**其他片**的测试文件移到 `web/` 外，再跑与原门禁
完全相同的无 PATH `nsh test --target tui`，在 `finally` 里恢复（正常失败、SIGINT/SIGTERM；
SIGKILL 会把文件留在 `.shard-hold-*`，按 evidence/README 恢复）。suite 的发现顺序与
app 根都不变，每个文件只在本片出现一次。

```bash
node scripts/shard-autogroup.test.mjs        # 自动落组的规则 fixtures（两条清单共用）
node scripts/web-tests-shards.test.mjs      # 清单校验器的失败关闭 fixtures
node scripts/web-tests-shards.mjs --check   # 有效分片并集 == git ls-files
node scripts/web-tests-shards.mjs --generate  # 把有效分片写回清单（已声明成员不动）
node scripts/web-tests-shards.mjs run a     # 分片 a（本机等价于 CI 的一个 job）
node scripts/web-tests-shards.mjs run b
node scripts/web-tests-shards.mjs run c
```

`--check` 在每个 job 里都先跑。**新测试文件不再挡住 PR（#400）**：没被声明的文件按
`sha256(web/ 相对路径)` 与已声明分片基线落组——只看已声明分片的文件数：`cap = 最大分片 + 1`、
`weight = cap - 文件数`（除以 gcd，等数量时各为 1），`x = digest mod sum(weight)`，按排序后
分片名累加，第一个累计权重超过 `x` 的分片接收该文件（等数量时即 `digest mod 分片数`）；
与同批其他未声明文件无关。已声明的文件不动，所以实测的时长均衡切分不会 churn。`--check`
与 `run` 共用同一份有效分片（声明 + 自动），会打印
`<文件> -> <分片> (sha256 <digest>)`。真正不可修的（同一文件进两片、清单里是已删除/改名
的路径、盘上有未跟踪的测试文件、或 CI matrix 与分片数不一致）仍在跑任何用例前失败
（不静默丢文件），且失败块最后一行是
`node scripts/race-shards.mjs --generate && node scripts/web-tests-shards.mjs --generate`。
三个 TUI 分片与 `web-extras`（浏览器/headless 附加门）都带 NSH 的 Cargo
构建缓存（`~/.cargo/{registry,git}` + `~/.nsh/{target,nshms,builds}`）；自托管 runner
命中时改为原地复用这些持久目录（`if: runner.environment == 'self-hosted'`），不再
解压/上传缓存归档。`~/.nsh/target` 是 nsh 0.10 为 `~/.nsh/builds/<fingerprint>` 生成的
workspace 实际写入的 Cargo target；#376 时期写的 `~/.cargo/targets` 从未出现，导致
`produced=false`，由 #434 修正。

**缓存只有一个身份，且只有 main 写**（#376，Owner 计划 P0）：key 是
`nsh-web-tests-<os>-0.11.0-ps4-<sha256(web/nsh.lock, web/nsh.json)>`，**不带分片后缀**——三片跑
的是同一个 `nsh-extra` crate 与 TUI 宿主编译，输入相同。`ps2` 是显式的 path-set 版本：
#434 把缓存载荷从从未出现的 `~/.cargo/targets` 改为 `~/.nsh/target`，actions/cache
本身也会因 path set 变化而失效，key 里再写一段让旧的 0.9 分片缓存不可能被 0.10 恢复；`ps4` 同时作废了 `~/.nsh/target`/`~/.nsh/builds` 里冻结旧 wasm-bindgen 的缓存，该 key 需随 wasm-bindgen-cli pin 一起 bump（#637；wasm-bindgen-cli pin 0.2.131→0.2.132 时缓存段 `ps3`→`ps4`，同 #637 规则）。
旧 key 以 `-a/-b/-c` 结尾，三个
分片各存了一份字节相同的 132 MB（合计 396 MB 只对应一个内容）；`web/nsh.json` 进 key 是
因为它的 `dependencies`/`features` 决定 crate 编什么。PR 只 `actions/cache/restore`，
不 save：PR 的缓存条目作用域挂在该 ref 上，之后的运行读不到，白占配额。只有
`refs/heads/main` 的 `web-tests (a)` 在未命中时 `actions/cache/save`
（`matrix.shard == 'a' && github.ref == 'refs/heads/main' && cache-hit != 'true'`），
所以三个分片不会抢写同一个 key，命中时也不会重复上传。

**每片有一笔固定成本，分片数不能无限加**：缓存命中后，每个 job 仍要先建 NSH 的 Rust
`nsh-extra` 模块与 TUI 宿主，实测 run `48976643418` 的 `web-tests (a)` 为 20m22.0s suite /
23m52.8s 墙钟，`web-tests (b)` 为 19m15.0s / 22m39.7s——两片相同的构建各约 **14 分钟**
（23m52.8s 墙钟减去 9m28s 的逐文件测试执行；suite 行里的 20m22.0s 是 runner 的 totals，
不是墙钟）。两片时并行测试工作约 10 分钟，三片把它降到约 6.3 分钟，墙钟因此只降到
**约 21 分钟**（14m 固定 + 6.3m 测试 + 约 0.7m 交接），而不是线性减半。四片只再省
~2.4 分钟，所以要再降必须先消除这笔固定构建（例如复用同一 job 的构建产物），而不是
继续切分。实测 run `49585655706` 的分工：`web-tests (a)` 墙钟 22.8m，其中 suite 步
18.07m（`✓ built the Rust crate nsh-extra (3m 20s)` 与 `✓ built the development host for
the terminal (10m 9s)` 合计约 13.5m，其余才是用例），`web-tests (b)` 21.27m、
`web-tests (c)` 19.85m——三片都是同一个固定构建在前、测试在后。

固定构建能否缓存/分发（#376 的 P1-4）已实测但**未启用**：把
`~/.nsh/target/debug/{tui-host,describe}` 两个二进制（77 MB）放进一个干净 NSH_HOME，宿主
构建从 10m09s 变成 426ms；改 `web/nsh.json` 的 `nsh-extra` `features`
（`speech`→`speech,camera`）会重新编译，改 `version` 不会——说明判据不是「文件存在」这么
简单。但 nsh 判定「built already」的依据无法在本仓引用为按输入哈希，而一个过期的宿主会
让 TUI 门禁假绿，比多等 10 分钟更糟，所以在拿到可引用的判据前不分发该二进制。证据见
`openspec/changes/keel-ci-parallel/evidence/ci-speed-376.md` §5。

全量基线与计数：`9b80c9ec`（#217 之后）是 **986 tests / 984 passed / 0 failed / 2
native-only skips**；#218 归零时是 962/960/0/2，差的 24 条是 #217 的看板 locale 用例。
两条 skip 就是上面两个 native-only 用例，runner 以 `○ ... skipped` 和 totals 里的
skipped 展示，属于可见的跳过，不是伪造的通过。TUI 绿色仍不能当作 native 验收；native
证据必须来自上面 `--target macos` 的原始输出。

运行时预算：**每个 shard job 目标 ≤25 分钟**。首次分片 PR run（`6db1d01c`，run
`48954626640`）实测 `web-tests (a)` 18m50s、`web-tests (b)` 23m37s（冷构建缓存），
两片合计 986/984/0/2；实测 run、分片并集证明、本地 dry run totals 与 red/revert 记录都在
`openspec/changes/keel-ci-web-tests/evidence/`；超过预算时不得靠减少文件或加过滤来“变绿”。

`#212` 的切分依据是 run `48976643418`（两片、缓存命中）的**每文件**耗时：按
longest-processing-time 贪心 + 每文件 1s 余量重排成三片，`a=42` / `b=44` / `c=43` 个文件，
各片测试工作量约 6.3 分钟（`scripts/web-tests-shards.json` 的 `basis` 记录了数据来源）。
预期墙钟约 **21 分钟**（14 分钟固定构建 + 6.3 分钟并行测试，串行相加，不重叠），相对两片
实测的 22m40s/23m53s 只省 2-3 分钟。**固定构建是收益上限**：分片再多也压不到 14 分钟以下，
所以真正的下一步是让各片共享一次构建（同一 job 里跑完所有分片的测试，或把构建产物做成
artifact 交给测试 job），而不是继续加片。下一次 PR run 的 `web-tests (c)` 时长是该估算的
实测复核。
