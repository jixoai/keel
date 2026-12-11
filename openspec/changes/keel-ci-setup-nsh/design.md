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

- 把「官方 action + 精确 v0.9.0 + 显式 web 组件 + 无手写 PATH + 保留 version 日志」
  写成可验收要求，避免下一批改动漂回 `curl | sh` 或 nightly。
- 用已验证的失败模式（连接被重置 / TLS 中断）说明为什么 action 的 retry 与缓存是
  行为要求，而不是风格偏好。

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
3. **打包脚本已经硬拒非 0.9.x**。`scripts/package-web.sh:30`、`package-native.sh:27`、
   `package-native-windows.sh:25` 的 `case` 只接受 `0.9.*`。pin nightly 要么立刻撞门，
   要么被迫放宽门——两个都不可接受。
4. **exact 解析零网络调用**。action 的 `resolve.sh` 对 `^v?[0-9]+\.[0-9]+\.[0-9]+$`
   直接 `tag="$raw_version"`，不查 API；`stable` 要请求 `releases/latest`（5 次重试），
   `nightly` 要拉 `nsh-release.json` 才能算出 `cachekey`。self-hosted 抖动场景下，
   少一次网络解析就少一个失败点。

**为什么 exact 而不是 `stable`**：`stable` 会随时间指向不同 release，等于把工具链交给
上游的发布节奏；而 native 缓存键已含 `0.9.0`，`stable` 一旦解析到 0.10 就会出现
「缓存键说 0.9.0、实际装 0.10」的错配。

**为什么不是「`v1` 也行」**：action 的 `v1` / `v1.0.0` / `main` 目前指向同一 commit
`1c198b17b9d7af36855917cf8c1934652c70e54c`（已用 API 核对）。`@v1` 是可变 major tag，
与本仓其它 action（`actions/checkout@v7.0.1`、`docker/setup-buildx-action@v4.4.1`）的
精确 pin 惯例不一致。本 change 的要求只约束 **NSH 版本**，不约束 action ref；ref 是否
钉到 `v1.0.0` / commit SHA 留作 Open Question，因为改成两者都不会改变本 change 的
任何 scenario。

### D2：显式 `components: web`，不靠「首次用到时自动补」

`nsh` 在命令缺少运行时组件时会自己下载（`runtime.rs` 的 `add_component` →
`component::ensure` → `component::add`）。但 `component::add_from` 走
`self_update::download`，没有重试循环；对照组：action 的 `install.sh` 有
`--retry 5`。也就是说，「自动补组件」把一次无重试的 17.1 MB（`nsh-web.tar.gz` = 17,951,338 B）下载放在打包步骤里，
正好复现我们想消除的抖动失败。

`components: web` 让组件在**安装步骤内**、由 action 的重试与缓存覆盖：
`resolve.sh` 把 `components_key` 拼进缓存键
（`setup-nsh-linux-x86_64@v0.9.0@c:web`），`install.sh` 在**非命中缓存**时才执行
`nsh component add web`，命中缓存则跳过。缓存一旦热起来，web 运行时与 CLI 一起命中。

补充：`components: web` 只对**打包 web 的 job** 是必需的。
`ci.yml` 的 `test` job 只跑 `nsh check`（TypeScript 类型检查），实测不需要
`runtime/web`：把 `~/.nsh` 复制一份、删掉 `runtime/web` 与 `components/web.json` 后
`nsh check` 仍然通过（`web/.nsh/types` 照常生成）。所以 `ci.yml` 也用 `components: web`
是**冗余但无害**（多为一次 17.1 MB 的 `nsh-web.tar.gz` 下载，之后由缓存覆盖）；
把它写成「打包 web 的 job MUST 声明」而不是「所有 job MUST 声明」，是为了让要求对应
真实需要，同时允许 #182 的三处统一写法。

### D3：保留 version 日志步，不保留手写 PATH

- `nsh --version` 是发布证据的一部分：`docs/RELEASE.md` 与 `web/README.md` 都以
  `nsh 0.9.0 (24aaed6)` 作为「哪个工具链编出了这个包」的锚点。action 输出
  `nsh-version`，但把版本落在 job 日志里需要一步显式打印。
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

## Risks / Trade-offs

- **action 是第三方依赖**（`native-shell/setup-nsh`，Apache-2.0，9 stars，非 longbridge
  官方组织）。→ 缓解：Download 步骤日志记录解析到的 commit SHA
  （`Download action repository 'native-shell/setup-nsh@v1' (SHA:1c198b1...)`），
  可在事故复盘时对上具体代码；本 change 的 requirements 只约束「用什么装、装哪个版本、
  怎么验」，换 action 实现不需要改 spec。
- **`components: web` 让缓存键多一维**，第一次跑必然 miss（多一次 17.1 MB 下载）。
  → 缓解：`cache-hit` 输出现成可观测；#182 的 CI 日志已证明 miss→download→`nsh 0.9.0`
  的完整链路可用。
- **`ci.yml` 也声明 `components: web` 属冗余**（`nsh check` 不需要它）。
  → 取舍：宁可三处写法统一、少一条「这里为什么不一样」的隐式知识；代价被缓存吸收。
  若未来在意这 17.1 MB，删 `ci.yml` 的 `components` 不违反本 spec（D2 只强制打包 job）。
- **macOS / Windows leg 未被 CI 覆盖**。CI 只跑 Linux/x86_64；action 的 macOS 与 Windows
  分支（含其 `actions/cache` 行为）要到下一次 `v*` tag 才第一次真跑。
  → 已在 tasks 与报告里标明「未验证」，不得声称已验证。
- **release.yml 无法在分支上 dry run**。它只 accept `v*` tag 或会真正发布的
  `workflow_dispatch`；任何「release 已验证」的说法都超出证据。

## Migration Plan

无。这是 CI 内务，无数据、无 schema、无对外接口；回滚 = revert 一处 workflow 改动。

## Open Questions

- `setup-nsh@v1` 是否该钉到 `v1.0.0` 或 commit SHA `1c198b17b9d7af36855917cf8c1934652c70e54c`，
  以匹配本仓「action 精确 pin」的既有惯例？不影响本 change 的 requirements 与 scenarios，
  可在后续维护 change 或 dependabot 里处理。
