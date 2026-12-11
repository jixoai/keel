# Proposal: keel-ci-setup-nsh

> 立项：2026-12-11。Issue：jixoai/keel#181。基线：`origin/main` @ `7384f929`（v0.15.0，已 tag 并发布）。
> 实现归 PR jixoai/keel#182（分支 `task/keel-setup-nsh`，另一条 agent 会话）；本 change 只补
> OpenSpec 的 behavior contract 与验收记录，不重复实现。

## Why

三处 CI 用 `curl -fsSL https://nsh.dev/install.sh | NSH_VERSION=v0.9.0 sh -s --` 装 NSH：
`ci.yml` 的 `test` job（生成 typings 后跑 `kit hygiene` 的严格门）与 `release.yml` 的
`native-macos`、`web-client` 两个 job（打包 macOS/Windows 原生客户端与 web 客户端）。

这套管道在抖动时会直接失败：它没有任何重试，所以单次连接重置或 TLS 中断就是整个 step
失败——不是「反复观测到失败」，而是「失败一次就没有第二次机会」。原因可逐条对上：

- `install.sh` 的下载命令只有 `curl -fsSL`，**没有** `--retry` / `--retry-connrefused` /
  `--connect-timeout`；一次连接被重置（`curl: (35) Recv failure: Connection reset by peer`）
  或 TLS 握手被中断（`SSL_ERROR_SYSCALL`）就整个 step 失败，没有第二次机会。
- 每个 job 每次都重新下载整个分布（`nsh-linux-x86_64.tar.gz` 122,315,744 B ≈ 116.6 MiB；
  `nsh-macos-arm64.tar.gz` 108,778,230 B ≈ 103.7 MiB），没有跨 run 缓存。抖动窗口随
  下载时长线性放大。
- 三个 job 各自复制同一段 PATH 维护（`echo "$HOME/.nsh/bin" >> "$GITHUB_PATH"`），
  与 nsh 自己的安装布局耦合，任一处漏写就是「nsh: command not found」。

官方 composite action `native-shell/setup-nsh`（Apache-2.0）装同一个发布物，并补上了
上述缺口里最要紧的一条——**重试**：下载用
`--retry 5 --retry-delay 2 --retry-connrefused --connect-timeout 15`，重试耗尽才失败。
它同时保留 SHA-256 校验（旧脚本也有：下载 `.sha256` 后 `shasum -a 256 -c` /
`sha256sum -c`，日志里的 `Verifying checksum` 就是它），按
`$RUNNER_TOOL_CACHE/nsh/<cachekey>/<platform>` 走 `actions/cache`，自己把
`<install-dir>/bin` 写进 `GITHUB_PATH`，并输出
`version` / `nsh-version` / `tag` / `channel` / `cachekey` / `cache-hit`。

## What Changes

**行为契约（本 change 定义的，实现见 #182）**

- `ci.yml` 的 `test` job 与 `release.yml` 的 `native-macos`、`web-client` 两个 job MUST 用
  `native-shell/setup-nsh@v1` 安装 NSH，MUST NOT 再出现 `nsh.dev/install.sh` 管道。
- 三处 MUST 显式声明同一个精确 release（今天 `v0.9.0`），MUST NOT 用 `stable` / `nightly` /
  partial。
- （`components: web` 不在本 change 的契约内：见「不做」与 `design.md` 的 Future work。）
- 三处 MUST 保留一条打印 `nsh --version`（或 action 的 `nsh-version` 输出）的 step，便于
  证据追溯；MUST NOT 手写 `export PATH` / `GITHUB_PATH` 追加。
- `release.yml` 的 web 打包步骤 MUST NOT 因安装失败而继续；安装失败 MUST 失败该 job。

**文档**

- `web/README.md` 的「安装」行 MUST 与 workflow 的实际安装方式一致。

**不做 / 后续跟进**

- **`components: web` 作为独立 follow-up**：`native-shell/setup-nsh` 支持 `components` 输入，
  可把 web 运行时并入缓存键、避免打包步骤里一次无重试的组件下载；但 #182 未实现它，本 change
  只记录已实现的契约，不写「已实现但未满足」的 MUST 要求。需在 #182 之后另开 PR。
- 不改产品版本号、不改 `web/nsh.json`、不改 `nsh.lock`、不改打包脚本的版本门。
- 不为 `windows-preview.yml` 做主修：该文件不在 `main`，只在他人分支
  `chore/win-preview-artifact`，属他人工作，记入残余风险移交。

## Capabilities

### New Capabilities

（无。这是一条 CI 门禁面的行为约定，`ci` 能力已存在且正是「CI 门禁」的归属。）

### Modified Capabilities

- `ci`: 新增「NSH 工具链由官方 action 安装、固定在同一精确版本、版本可追溯」的行为要求，
  并明确禁 nightly / 禁手写 PATH。（`components: web` 不在 delta 内，属 follow-up。）
  action 自带的缓存是内建行为，不是本 delta 的 MUST（见 `design.md` D5）。

## Impact

- 能力：`openspec/specs/ci/spec.md`（下个 change 归档时并入）。
- 代码（由 #182 承载，本 change 不落实现）：`.github/workflows/ci.yml`（1 处）、
  `.github/workflows/release.yml`（2 处）、`web/README.md`（1 行），以及
  `scripts/package-native.sh` / `scripts/package-native-windows.sh` 各一处——删除 stale 的
  `$HOME/.nsh/bin` PATH prepend，改为只从 `PATH` 找 `nsh`。
- `#216` 回填另删除 `scripts/keel-storage-e2e/run.sh` 中同样的 `$HOME/.nsh/bin` prepend
  （非 CI 安装点；本地仍要求 `nsh` 在 `PATH`）。
- 不改：`cmd/keel/**`、`internal/**`、`scripts/package-web.sh`、`web/nsh.json`、`web/nsh.lock`、
  `conformance.yml`、`site.yml`。
- 使用点清单（`main` @ `7384f929` 实测）：`ci.yml` 1 处 + `release.yml` 2 处，
  `conformance.yml` / `site.yml` 无 NSH 安装。
