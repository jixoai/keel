# Design: keel-ci-setup-nsh

> 基线：`origin/main` @ `7384f929`（v0.15.0）。动机见 `proposal.md`。
> 本文件只记录决策与取舍；实现由 PR #182 承载，本 change 不落 workflow 改动。

## Context

`main` 上的 NSH 使用点（2026-12-11 实测，`git grep -n "nsh.dev" origin/main`）：

| 文件 | 行 | job | 用途 |
|---|---|---|---|
| `.github/workflows/ci.yml` | 69 | `test` | 生成 typings → `nsh check`，供 `kit hygiene` 的 `--require-typings` 严格门 |
| `.github/workflows/release.yml` | 51 | `native-macos` | 打包 macOS arm64/x86_64 与 Windows 交叉构建的原生客户端 |
| `.github/workflows/release.yml` | 215 | `web-client` | `scripts/package-web.sh` 打包 web 客户端 |

`conformance.yml`、`site.yml` 不装 NSH（已 grep 确认）。

当前 pin 已从简报描述的 nightly 演进为**精确 `v0.9.0`**：`web/README.md:11` 记录
`nsh 0.9.0 (24aaed6)`，`release.yml` 的 native 缓存键是
`nsh-native-${{ runner.arch }}-0.9.0-rust-1.100.1-v1`。所以本 change 不需要在
nightly 与 exact 之间重新选择，只需把现状固化成契约。

## Goals / Non-Goals

**Goals**

- 把「官方 action + 同一精确 release + 无手写 PATH + 保留 version 日志 + 失败即 fail job」
  写成可验收要求，避免下一批改动漂回 `curl | sh` 或 nightly。
- 用已验证的失败模式（连接被重置 / TLS 中断）说明为什么 action 的 retry 是行为要求，
  而不是风格偏好。缓存是 action 的内建行为（`cache: true`），本 change 不为其单设 MUST；
  跨 run 命中已由 #182 的 run `48756587347` 观测到（见 D5）。

**Non-Goals**

- 不重写实现：`ci.yml` / `release.yml` / `web/README.md` 的改动由 #182 承载。
- 不改产品版本、`web/nsh.json`、`nsh.lock`、Rust 1.100.1 pin、打包脚本版本门。
- 不改 `windows-preview.yml`（不在 `main`，属他人分支，见残余风险）。

## Decisions

### D1：版本用精确 `v0.9.0`，不用 `stable`，不用 `nightly`

**为什么 exact 而不是 nightly**（简报曾要求在两者间评估）：

1. **nightly 会改产品字节**。web 打包要编译 `nsh-extra` 的 Rust/wasm（`scripts/package-web.sh`
   的注释与 `web/nsh.lock` 的 `nsh-extra 0.9.0` checksum）；nightly 目标一漂移，
   同一份 TSX 编出的 wasm 与 JS chunk 就不同，`keel-web-<version>.zip` 与内嵌
   `web.tar.gz` 的字节随之变化。对一个「已公布 SHA 绝不重跑构建」的发布纪律，这是
   直接冲突。
2. **nightly 有实际事故**。`web/README.md` 记录「不跟随 nightly：nightly 是滚动目标，
   0.6.x nightly 曾移除 `Speech` 导出导致 web 构建失败」。这不是理论风险。
3. **打包脚本只接受 0.9.x**。`scripts/package-web.sh:30`、`package-native.sh:27`、
   `package-native-windows.sh:25` 的 `case` 只接受 `0.9.*`。0.9.x 的 nightly 能过这道门，
   所以「pin nightly」不会当场失败，反而更危险：它每天换 build 却照样通过门，
   字节漂移只能靠肉眼比对产物发现。
4. **exact 解析零网络调用**。action 的 `resolve.sh` 对 `^v?[0-9]+\.[0-9]+\.[0-9]+$`
   直接 `tag="$raw_version"`，不查 API；`stable` 要请求 `releases/latest`（5 次重试），
   `nightly` 要拉 `nsh-release.json` 才能算出 `cachekey`。self-hosted 抖动场景下，
   少一次网络解析就少一个失败点。

**为什么 exact 而不是 `stable`**：`stable` 会随时间指向不同 release，等于把工具链交给
上游的发布节奏；而 native 缓存键已含 `0.9.0`，`stable` 一旦解析到 0.10 就会出现
「缓存键说 0.9.0、实际装 0.10」的错配。

**action ref 已定为 A（`@v1`）**：action 的 `v1` / `v1.0.0` / `main` 目前指向同一 commit
`1c198b17b9d7af36855917cf8c1934652c70e54c`（已用 API 核对）。本仓 pin 风格并不统一
（`actions/checkout@v7.0.1`、`docker/setup-buildx-action@v4.4.1` 是精确 patch，
`actions/cache@v4`、`upload/download-artifact@v4` 是 major-only），所以 A/B/C 是威胁模型
选择而不是惯例违规。Owner 在 #183 选定 **A：保持 `@v1`**，跟随上游安全修复；版本正确性
由 CI 的 `test "${{ steps.nsh.outputs.version }}" = "0.9.0"` 精确断言兜底，major tag
移动不会静默换掉运行时版本。本 change 的要求仍只约束 **NSH 版本**，不约束 action ref。

### D2（降级为 Future work）：`components: web` 不在本 change 的契约内

`native-shell/setup-nsh` 有 `components` 输入；声明 `components: web` 会把 web 运行时并进
缓存键（`setup-nsh-<platform>@v0.9.0@c:web`），命中缓存时连 `nsh component add web` 都跳过。
这有价值，因为 `nsh` 自己的按需补组件路径**没有重试**：`runtime.rs` 的
`add_component` → `component::ensure` → `component::add_from` → `self_update::download`
里没有 retry 循环，一次抖动就让打包失败；它下载的 `nsh-web.tar.gz` 是 17,951,338 B ≈ 17.1 MiB。

**但 #182 没有实现它**（只设了 `version`）。若把「MUST 声明 `components: web`」写进本 change
的 spec，main 上就会出现一条已冻结、却无实现对应的契约——那比不写更糟。因此：

- spec 里**不设**这条 requirement；本 change 的 MUST 只覆盖 #182 已实现的部分
  （官方 action、同一精确 release、删手写 PATH、version 日志、失败即 fail job）。
- `components: web` 作为**独立 follow-up**：需在 #182 合并后另开 PR。最小改动是只给
  **打包 web 的 job**（`release.yml` 的 `web-client`）加 `components: web`；若三处统一写法，
  另两处属冗余（见下条）。加了该输入后缓存键变成 `…@c:web`，首次必然 cache miss。
- 补充事实（供 follow-up 参考）：`ci.yml` 的 `test` job 只跑 `nsh check`，实测不需要
  `runtime/web`——把分布的 `runtime/web` 与 `components/` 记录删掉后 `nsh check` 仍 exit 0
  并生成 `web/.nsh/types`。所以 follow-up 里 `components: web` 只在**打包 web 的 job**
  有实际收益，对 `ci.yml` 是冗余（多为一次 17.1 MiB 下载）。

### D3：保留 version 日志步，不保留手写 PATH

- `nsh --version` 是发布证据的一部分：`web/README.md:11` 与 `docs/WEBUI.md:63` 都以
  `nsh 0.9.0 (24aaed6)` 作为「哪个工具链编出了这个包」的锚点（`docs/RELEASE.md` 里没有
  这条版本号）。action 输出 `nsh-version`，但把版本落在 job 日志里需要一步显式打印。
- 手写 PATH 必须删：action 的 `install.sh` 已经
  `printf '%s\n' "${install_dir}/bin" >> "$GITHUB_PATH"`，而
  `install_dir` 是 `$RUNNER_TOOL_CACHE/nsh/<cachekey>/<platform>`，**不是** `~/.nsh`。
  继续写 `$HOME/.nsh/bin` 会指向一个不存在的目录：`nsh` 能跑纯粹因为 action 加的那条
  PATH 在前面，属于「恰好还能用」的隐性依赖。`release.yml` 里 `export PATH` 的其余部分
  （`$HOME/.cargo/bin`、rustup 的 `llvm-ar` 目录）必须保留——那是 Rust 工具链，不是 NSH。

### D4：`continue-on-error` 不再存在，且不应恢复

简报要求评估 `continue-on-error: true` 是否保留。**现状已经没有这个字段**：
`release.yml` 的 `web-client` job 里，`build the web client` 步的注释写明
「A failed web build fails the release: v0.2.0 shipped without its zip because this
step was continue-on-error.」，并且 `release` job 的 `needs: [native-macos, web-client]`
+ `if: ... needs.web-client.result == 'success'` 把 web 成功变成发布的前置条件。

本 change 采取的行为：**维持现状（不恢复 `continue-on-error`）**，并把它上升为要求
「安装失败 / web 构建失败 MUST 失败该 job」。理由：`keel` 二进制内嵌 web 客户端
（`release-distribution` 的「Compressed embedded web payload」），一个没有 web 包的
release 不是「少一个附件」，而是「二进制不完整」；v0.2.0 就是这么漏发的。

### D5：缓存是 action 的内建行为，本 change 不为其单设 MUST

`setup-nsh` 默认 `cache: true`，把整个分布缓存在
`$RUNNER_TOOL_CACHE/nsh/<cachekey>/<platform>` 下。本 change **不**写「MUST hit cache」这类
requirement：命中取决于 runner 的 cache 状态，不是可稳定验收的行为；写成「MUST 配置
cache」也只是重复 action 的默认值。所以 spec 只要求「用官方 action」，缓存收益作为观测到的
行为记录在这里。

跨 run 命中已有实证：#182 的后续 run `48756587347`（`pull_request`，head `8e080c34`）的
`test` job 日志为 `Cache hit for: setup-nsh-linux-x86_64@v0.9.0@base`、
`Cache restored from key: setup-nsh-linux-x86_64@v0.9.0@base`、`NSH_CACHE_HIT: true`、
`Using cached NSH at /opt/hostedtoolcache/nsh/v0.9.0/linux-x86_64`，post-job 为
`Cache hit occurred on the primary key …, not saving cache.`；同一 run 的
`generate NSH typings` 仍执行 `test "0.9.0" = "0.9.0"`（setup-nsh 的 `version` 输出）。
更早的 run `48740792010`（head `8d0127e6`）是 cold `Cache not found` → download。两条
合起来覆盖 miss 与 hit 路径。

## Risks / Trade-offs

- **action 是第三方依赖**（`native-shell/setup-nsh`，Apache-2.0；2026-12-11 观测 10 stars）。它不是
  `longbridge` 组织下的仓库（`longbridge/setup-nsh` 为 404），但它操作的 `REPOSITORY`
  正是 `longbridge/nsh`——即它装的是官方发布物，只是安装器由社区组织维护。
  → 缓解：Download 步骤日志记录解析到的 commit SHA
  （`Download action repository 'native-shell/setup-nsh@v1' (SHA:1c198b1...)`），
  可在事故复盘时对上具体代码；本 change 的 requirements 只约束「用什么装、装哪个版本、
  怎么验」，换 action 实现不需要改 spec。
- **打包步骤仍有一次无重试的组件下载**（本 change 未解，属 D2 follow-up）。
  → 现状：`nsh package --target web` 若发现 `runtime/web` 缺失，会自己下载 17.1 MiB（17,951,338 B），
  该路径无重试。缓解有限：安装步骤的 action 有重试与缓存，但组件下载不在其内。
  这条必须在报告里如实写明，不得写成「抖动已消除」。
- **macOS / Windows leg 未被本分支的 CI 覆盖**。装 NSH 的 `test` job 是 `ubuntu-latest`；
  `test-windows` 虽在 CI 里存在，但不装 NSH，所以 action 的 **Windows 分支不会被任何 CI
  job 执行**。macOS 分支可能在下一次 `v*` tag 由 `release.yml` 的 `native-macos`
  （`runs-on: macos-15`）第一次真跑；即便跑，也不属于本分支已验证的范围。
  → Windows 明确记为未验证；macOS 记为「tag 时可能覆盖」，不得声称已验证。
- **release.yml 无法在分支上 dry run**。它只 accept `v*` tag 或会真正发布的
  `workflow_dispatch`；任何「release 已验证」的说法都超出证据。

## Migration Plan

无。这是 CI 内务，无数据、无 schema、无对外接口；本 change 本身不落 workflow 改动
（实现归 #182），回滚 = 撤销对应 workflow 提交或本 change 的文档。

## Resolved Questions

- action ref：Owner 在 #183 选择 **A（`@v1`）**；`v1`/`v1.0.0`/`main` 当时同指向 commit
  `1c198b17b9d7af36855917cf8c1934652c70e54c`。供应链风险（major tag 可被上游移动）保留在
  Risks；运行时版本由 CI 的 `0.9.0` 精确断言保证。无其它 open question。
