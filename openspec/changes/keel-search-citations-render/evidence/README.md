# 证据：keel-search-citations-render（issue #777 第 3 点）

前端渲染 provider-native `webSearch` 内容块与 `citations`（change
`keel-search-citations-render`）。本目录的两组证据都由 `nsh test` 的真实测试
夹具产出，断言读取同一份渲染树/单元格 dump，因此截图不可能展示测试未断言的画面。

## 绑定

- 代码提交（实现 + 测试）：**`2173d909a5c027eacc26a781b92f1b64cc60db4e`**
  （`feat(chat): render provider-native web search blocks and citations`）。
- 证据绑定树：**`8ae59b701adbb546276a92b936305cdf3d884520`**
  （上一提交 + `test(chat): declare web-search tests in shard manifests`，
  `web/` 与 `packages/` 源码树与 `2173d909a` 完全一致）。以下所有产物在
  `8ae59b701` 的干净工作树上实跑生成；本 README/tasks/evidence 提交只改
  `openspec/` 下的文件。
- 证据头 **`8da026274`**（`test(chat): tolerate a missing evidence dir in the
  web-search evidence test`）只改了 `web/src/screens/web-search.evidence.test.tsx`
  的文件写（`writeShot` 容忍缺失目录）与 evidence README/tasks 文档；
  该头下重跑证据测试产出的 `tui/*.json` + `web/*.png` 与本目录入库文件逐字节
  一致（复核实测；下文 sha256 不变）。
- P2 复核修复（搜索/引用内容去重限定在单个事件内）不改变上述单事件夹具的
  渲染结果：修复后的工作树上重跑 `--target tui` 证据测试，四个 `tui/*.json`
  的 sha256 仍与下文一致（本地实测）。
- 基线：`origin/main` @ `eabaec896`；OpenSpec 提案提交 `672f3dec9`。
- 夹具：`web/src/screens/web-search.harness.tsx` 挂载生产 `TurnRow`，输入由生产
  `ConversationProjection` 从真实 wire 事件（`webSearch` 块 + text 块
  `citations`）投影得到，未手写渲染数据。fixture 内含哨兵值
  `REPLAY-TOOL-SENTINEL`、`REPLAY-RESULT-SENTINEL`、`ENCRYPTED-CONTENT-SENTINEL`、
  `CITATION-ENCRYPTED-SENTINEL`，断言它们永不出现在渲染结果中。

## 复现命令

```bash
# 产物目录由 capture 侧创建；测试内的文件写是 best-effort（目录不存在/
# 不可写时不使测试失败，CI 的 TUI shard 因此在无该目录时也全绿），断言始终
# 读取内存里的 app.screenshot() dump。
mkdir -p /tmp/keel-search-citations-evidence
cd web

# 1) TUI 单元格 dump（真实终端宿主，写入 /tmp/keel-search-citations-evidence/*.json）
nsh test --target tui src/screens/web-search.evidence.test.tsx

# 2) 浏览器宿主 PNG（同一测试文件，--target web 下写 *.png）
nsh test --target web src/screens/web-search.evidence.test.tsx

# 3) 把 /tmp 产物投影为可读 .txt 并拷入本目录（tui/<name>.txt 为
#    tui/<name>.json 的单元格投影；web/<name>.png 原样拷贝）
node -e '
const fs=require("fs"), path=require("path");
const WIDE=/[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe4f\uff00-\uff60\uffe0-\uffe6]/u;
const src="/tmp/keel-search-citations-evidence";
const out="openspec/changes/keel-search-citations-render/evidence";
for (const name of ["search-zh","error-zh","plain-zh","search-en"]) {
  const dump=JSON.parse(fs.readFileSync(path.join(src, `${name}.json`),"utf8"));
  const text=dump.rows.map(row=>{let l="";for(let i=0;i<row.length;i++){const s=row[i].symbol;l+=s;if(WIDE.test(s)&&row[i+1]?.symbol===" ")i++;}return l.replace(/\s+$/u,"");}).join("\n");
  fs.writeFileSync(path.join(out,"tui",`${name}.txt`), text.replace(/\n+$/,"\n"));
  fs.copyFileSync(path.join(src, `${name}.json`), path.join(out,"tui",`${name}.json`));
  fs.copyFileSync(path.join(src, `${name}.png`), path.join(out,"web",`${name}.png`));
}
'

# 每次 nsh 调用后还原 lock（本机 nsh 0.11.1 会改写它们）
git checkout -- web/nsh.lock web/kit/nsh.lock
```

## 产物与实测断言

`nsh test --target tui src/screens/web-search.evidence.test.tsx` → **4 passed,
0 failed**（3.6s，1200 宽终端）。

`nsh test --target web src/screens/web-search.evidence.test.tsx` → **4 passed,
0 failed**（6.4s，1200×844 深色）。

| 文件 | 场景 | 实测断言（测试与文本/截图同源） |
|---|---|---|
| `tui/search-zh.json` / `.txt`、`web/search-zh.png` | 中文搜索回合 | `联网搜索`、`搜索：keel runtime`、`搜索：keel web search`、`Keel Runtime` / `Keel Search` / `Keel Guide`、`Keel 是无状态运行时。`；TUI 行：`来源：Keel Runtime（https://example.test/keel，2 days）`、`引用：Keel Guide（https://docs.example.test/guide）`；图卡：`搜索词`、`2 个来源`、host `example.test`、`2 days` badge、`引用`；四个哨兵（replay/encrypted）均不出现；同一 URL 的 citation 与 result 合并只列一次（`Keel Runtime` 出现 1 次） |
| `tui/error-zh.json` / `.txt`、`web/error-zh.png` | provider 错误、无结果 | `搜索失败：max_uses_exceeded` 出现；`来源：`/`https://` 不出现（不伪造来源）；答案文本 `搜索额度用完了，无法查证。` 保留 |
| `tui/plain-zh.json` / `.txt`、`web/plain-zh.png` | 无搜索/引用的普通回答 | `普通回答，没有搜索。` 正常渲染；`联网搜索`/`搜索：`/`来源：` 均不出现（普通回答无搜索块） |
| `tui/search-en.json` / `.txt`、`web/search-en.png` | 英文 locale | `Web search`、`Search: keel runtime`、`Source: Keel Runtime (https://example.test/keel, 2 days)`、`Citation: Keel Guide (https://docs.example.test/guide)`；图卡 `Queries` / `Sources` / `2 sources` / `Citations`；不出现 `联网搜索`、`来源`（按要求英文界面不回落中文） |

逐文件 sha256（入库文件）：

- `tui/search-zh.json` `a3a8528c41c4b1282a01cd6734bc2177490edaf487d5866de91bf2ff345e5a8d`
- `tui/search-zh.txt` `de4861fb13ba8dd93e57831d004cb00d9fd1389981c6d4a1354ce4e8da487b8c`
- `tui/error-zh.json` `4c4bedd99b54106720ac562a246365e1753cfb9ea680700fd744d95e314130cb`
- `tui/error-zh.txt` `c4a1e111700768adca3d0d2b0e0be046264cdf730313dd07e34ff8adca98fa35`
- `tui/plain-zh.json` `1ebd5a8c3b0b623d9af78998d14f5e7c83a7c3c60f447adf81f8de39d6da815d`
- `tui/plain-zh.txt` `cac26eac735e7fb88d3c0db638af4dfbf7e9b6ec75b0fc0db3403ae9bedddd04`
- `tui/search-en.json` `5c3651c24ff060ce79f2b115d6e27797886462bcae355848198b24262e6130bd`
- `tui/search-en.txt` `ccf69ba2c0a15c67cbc3ccdce4df60b0a822cbfadf1398b458ff686620e0f860`
- `web/search-zh.png` `a923251ed29ea22f8c48e33fbcbde995a4685ebff2c3f0e093839267610521c0`
- `web/error-zh.png` `33bc4dc679f802129e953e3e0a3168320b03cd8c1a4ffff78e47f12520114d90`
- `web/plain-zh.png` `af54fffcce968003f1f69cc533d54ba5346db61f1096be9e6e4894f3b1823eb3`
- `web/search-en.png` `abd1e91823030eb398ab2b32ea09407c76e8722e9383df16c6c784e346f08f55`

TUI 单元格 dump 的 `.txt` 是 `.json` 的宽字符投影（宽字形占用 1 个 symbol 单元格
+ 1 个续格空格，投影时跳过续格），与 `web/src/screens/web-search.evidence.test.tsx`
的 `dumpText` 算法一致。

## 行为测试（非证据文件，同样实跑）

- `web/src/screens/web-search.test.tsx`（9 tests）：headless **9 passed / 0
  failed**（2.4s），`--target tui` **9 passed / 0 failed**（7.3s），`--target
  web` **9 passed / 0 failed**（15.1s）。覆盖：queries / 结果标题+host+pageAge /
  citation-only 来源 / 同 URL 去重 / 多搜索合并 / 错误行且无伪造来源 / 普通回答
  不变 / citations 单独成块 / `openUrl` 恰好打开一次（`openedUrls()`）/ 仅
  http(s) 为 link（`mailto:` 为文本）/ `failOpenUrls` 触发 `store.flash`
  （headless 分支）/ 英文 locale。
- 负向控制：`dropped` 场景（results 为空）下，与真实结果相同的
  `waitFor("id:web-search-source-t_1:s0-0")` 在 200ms 内超时抛出；真实结果场景
  同一断言通过 → 去掉 results 必失败。另有 headless `id:web-search-source-t_1:s0-0`
  为 false 且显示「没有返回来源」。
- `web/src/weights/workspace-chat/search-sources.test.ts`（6 tests）+
  `per-weight.machine.test.ts`（28 tests）：headless 34 passed / 0 failed；
  `--target tui` 34 passed / 0 failed。
- `packages/chat-surface`：`bun test` **144 pass / 0 fail**（1461 expect calls，
  11 files），含新增 `test/web-search.test.ts`（13 tests：解析 / 宽容 / 丢弃
  replay 与 encrypted / 投影 / 重放幂等 / 同消息重复块去重 / 不同事件同搜索
  保留两条 / 多搜索按序合并 / 第二 segment 独立 / error-only / 普通回答不带字段 /
  AG-UI 忽略搜索块）。

## 已知限制 / Not done

1. **截图文件写是 best-effort（CI 修复 `f27644d16` 后）**：
   `web-search.evidence.test.tsx` 的 `writeShot` 捕获 `app.screenshot(path)`
   失败（目录缺失/不可写，PR #788 CI `web-tests (b)` 的 Linux runner 即此
   情况）；断言只读 `app.screenshot()` 的内存 dump，文件缺失由 capture 的
   `mkdir -p` + 复制步骤显式失败暴露。已实测：`rm -rf
   /tmp/keel-search-citations-evidence` 后 `--target tui` 与 `--target web`
   均 4 passed；负向探针（篡改断言文本）在该状态下失败，证明断言仍在跑；
   目录存在时四个 JSON 正常落盘。
2. **未做 `nsh package --target web` 的打包构建截图**：证据来自 `nsh test
   --target web` 的浏览器宿主（同一生产 `TurnRow` + `Messages` 模块，1200×844
   深色，zh-CN/en）。打包站点的整页截图（含真实 App 外壳/导航）未做；本轮证据只
   覆盖会话行内的搜索来源块，不宣称覆盖整页外壳。
3. **未跑 macOS native 目标**：没有 `--target macos` 构建；图形分支与 TUI 分支
   之外的原生宿主由 `messages-weight.tsx` 的同一 `platform.idiom === "terminal"`
   分支决定，原生未实测。
4. **`failOpenUrls` 仅 headless 可用**：`--target tui` / `--target web` 下该用例
   按 `ERR_NSH_TEST_UNSUPPORTED` 提前返回（不宣称覆盖）；`store.flash` 失败提示
   由 headless 用例实测（`web-search-notice` 读到 `没有应用能打开链接：...`）。
5. **TUI 下来源行的可点样式**：继承了 kit `Link` 的默认下划线/字号（13.5px），
   但终端里没有像素 caret/图标；内容与可访问名由 `open` 断言覆盖。
6. **未修改 `docs/CHAT-SURFACE.md`**（proposal 列为可选）；事件/契约的权威单源
   仍在 `packages/chat-surface/src/types.ts` 的注释与 OpenSpec delta。

## 常驻进程回收

本轮证据由 `nsh test` 自身管理宿主生命周期（测试结束即回收）；**没有**启动
静态 HTTP server、Chrome 或后台 daemon，也没有探针进程残留。每次 nsh 调用后执行
`git checkout -- web/nsh.lock web/kit/nsh.lock`，提交中无 lock 变更。
