# Tasks: keel-ci-setup-nsh

> Issue：jixoai/keel#181。基线：`origin/main` @ `7384f929`（v0.15.0）。
> **实现归 PR #182（分支 `task/keel-setup-nsh`，另一条 agent 会话）。** 本 change 只补
> OpenSpec 记录：契约（`specs/ci/spec.md`）、决策（`design.md`）、证据索引（本文件）。
> 因此「实现类」条目**不勾选**，如实标注「由 #182 承载」，不把别人的成果记成本 change 的完成。

## 1. 事实核对（只读）

- [x] 1.1 `main` 上的 NSH 使用点清点：`git grep -n "nsh.dev" origin/main -- .github` →
      3 处（`ci.yml:69`、`release.yml:51`、`release.yml:215`）。验证：上述命令输出恰好 3 行。
- [x] 1.2 确认无其它使用点：`conformance.yml`、`site.yml` 无 NSH 安装。验证：
      `git grep -n "nsh\|NSH" origin/main -- .github/workflows/conformance.yml .github/workflows/site.yml`
      无命中。
- [x] 1.3 当前 pin 不是 nightly 而是精确 `v0.9.0`：`web/README.md:11` 为
      `nsh 0.9.0 (24aaed6)`；`release.yml` native 缓存键含 `0.9.0`。验证：两处 `grep`。
- [x] 1.4 `continue-on-error` 字段已从 `release.yml` 删除：`git grep -n "continue-on-error"
      origin/main -- .github` **只命中一处注释**（`release.yml:228`
      `# because this step was continue-on-error.`），没有任何 `continue-on-error:` 字段本身；
      该注释同时写明 v0.2.0 因此漏发 zip。验证：该 grep 的输出行号 + 读该步注释。
- [x] 1.5 官方 action 的输入/输出与实现核对（`native-shell/setup-nsh@v1` 的 `action.yml`、
      上游的 `scripts/resolve.sh`、`scripts/install.sh`）：`version` 接受
      `stable|nightly|partial|exact`；`v0.9.0` 这种 exact 形式**零网络解析**；
      下载用 `--retry 5 --retry-delay 2 --retry-connrefused --connect-timeout 15` 并校验
      `.sha256`；`components` 非空时把 `c:<components>` 拼进缓存键，命中缓存则跳过
      `nsh component add`。验证：读上游三份文件（记录见 `evidence/`）。
- [x] 1.6 上游 `nsh.dev/install.sh` 的下载**无重试**：`grep -n "retry" <install.sh>` 无命中，
      只有 `curl -fsSL`。这是「抖动即失败」的根因。验证：该 grep。
- [x] 1.7 `nsh` 自动补组件路径也**无重试**：`crates/nsh-cli/src/component.rs` 的
      `add_from` → `self_update::download` 里没有 retry 循环（对照 action 的 `--retry 5`）。
      验证：读上游 `component.rs` / `self_update.rs`。

## 2. 行为契约（本 change 的产出）

- [x] 2.1 `specs/ci/spec.md` 写定 **5 条 requirement**：官方 action、同一精确版本、
      版本证据与无手写 PATH、安装失败即 job 失败、文档与实际安装一致。
      验证：`openspec validate keel-ci-setup-nsh --strict` 通过。
- [x] 2.2 每条 requirement 至少 2 个 scenario（现 5 条 / 11 个 scenario），且 description
      ≤500 字符（strict 无 warning）。验证：`grep -c "### Requirement:"` = 5、
      `grep -c "#### Scenario:"` = 11；`openspec validate --strict` 无 warning。
- [x] 2.3 `design.md` 记录版本取舍（exact vs nightly vs stable）、`components: web` 的降级理由
      （D2 = Future work，不进 MUST）、`continue-on-error` 的结论（维持删除）、残余风险与
      action ref 的决定（#183 选 A：保持 `@v1`；CI 用 setup-nsh 的 `version` 输出断言
      精确 `0.9.0`）。
      验证：人工走查（本文件第 3 节给出现场证据索引）。
- [x] 2.4 proposal 写清「实现归 #182、本 change 只补记录」，避免把实现成果记到本 change。
      验证：阅读 `proposal.md` 开头与 `What Changes`。

## 3. 实现（由 PR #182 承载，本 change 不重复做）

- [ ] 3.1 `ci.yml` 的 `test` job 改用 `native-shell/setup-nsh@v1` + `version: v0.9.0`，
      删除 curl 管道与 `GITHUB_PATH` 追加。**状态：由 #182 完成**（首个 head `8d0127e6`，
      合并 head `8e080c34`），
      验证：`git show d4a06700:.github/workflows/ci.yml | grep -n setup-nsh`。
- [ ] 3.2 `release.yml` 的 `native-macos` job 同上。**状态：由 #182 完成**，验证同上。
- [ ] 3.3 `release.yml` 的 `web-client` job 同上，且 `build the web client` 的 `export PATH`
      只剩 `$HOME/.cargo/bin` 与 `RUSTBIN`。**状态：由 #182 完成**，验证同上。
- 3.4（**非本 change 任务，已降级为 follow-up**）三个安装点显式 `components: web`。
      **状态：#182 未实现**（只设了 `version`）。按编排侧裁决（2026-12-11），本 change 的
      spec **不设**这条 MUST，只记录已实现契约；`components: web` 需在 #182 之后另开 PR。
      依据与收益见 `design.md` D2。
- [ ] 3.5 `web/README.md` 的安装行改为官方 action。**状态：由 #182 完成**。
- [ ] 3.6 三处保留 `nsh --version`（或 `nsh-version` 输出）的日志步。**状态：由 #182 完成**
      （新增 `log the NSH version` / `generate NSH typings` 内的 echo）。

## 4. 证据（真实运行，非推断）

- [x] 4.1 #182 的首个 CI run `48740792010`（PR，head `8d0127e6`，`test` job success）日志含
      （**该 run 是 cold miss→download；跨 run hit 见 4.2b**）：
      `Download action repository 'native-shell/setup-nsh@v1' (SHA:1c198b17...)`、
      `Resolved NSH v0.9.0 (stable, linux-x86_64, cachekey=v0.9.0)`、
      `Cache not found for input keys: setup-nsh-linux-x86_64@v0.9.0@base`、
      `Downloading https://github.com/longbridge/nsh/releases/download/v0.9.0/nsh-linux-x86_64.tar.gz`、
      `nsh 0.9.0 (24aaed6)`，随后 `nsh check` 与 `kit hygiene lint` 全绿。
      验证：`gh run view 48740792010 --log`，摘录归档到 `evidence/ci-pr182-test-job.txt`。
- [x] 4.2 该 run 的 job 结论：`citations` / `test` / `test-windows` / `image` 全 success，
      `chaos-nightly` skipped。验证：`gh run view 48740792010 --json jobs`。
- [x] 4.2b 跨 run cache hit 已由 #182 的后续 run `48756587347` 证明（`pull_request`，
      head `8e080c34`，conclusion success；`test` job 日志）：
      `Cache hit for: setup-nsh-linux-x86_64@v0.9.0@base`、
      `Cache restored from key: setup-nsh-linux-x86_64@v0.9.0@base`、
      `NSH_CACHE_HIT: true`、
      `Using cached NSH at /opt/hostedtoolcache/nsh/v0.9.0/linux-x86_64`，
      post-job 为 `Cache hit occurred on the primary key …, not saving cache.`。
      同 run 的 `generate NSH typings` 执行了 `test "0.9.0" = "0.9.0"`（setup-nsh 的
      `version` 输出），即缓存命中路径上仍断言精确 `0.9.0`。更早的 run `48740792010`
      是 cold `Cache not found` → download；两条合起来覆盖 miss 与 hit 两条路径。
      验证：`gh run view 48756587347 --log`，摘录归档到
      `evidence/ci-pr182-cache-hit-test-job.txt`。
- [x] 4.3 v0.15.0 release 已发布（说明当前 release 链路健康，可作为「改 CI 后仍需一次
      真 tag 才能证明 release leg」的对照）：`gh release view v0.15.0`，2026-12-11T08:26:29Z，
      7 个资产（5 个平台 tar/zip + `keel-web-0.15.0.zip` + `SHA256SUMS.txt`）。
- [x] 4.4 本分支（**无 workflow 改动**）的 `workflow_dispatch` 真跑：run `48747570479`
      （head `ea3d4136`）。`citations` / `test` / `test-windows` / `chaos-nightly` 全 success；
      `test` 内步子全 success（含 `install NSH and generate typings`）。
      **作用有限、须如实标注**：本 change 不改 `.github/`，所以该步跑的是 main 上未改的
      `curl | sh`；它证明「纯文档改动不破坏既有门」，**不是** setup-nsh 的证据。
      setup-nsh 的真实证据只有 4.1/4.2/4.2b 的 #182 与 `evidence/README.md` 第 3 节的本地演练。
      验证：`gh run view 48747570479 --json jobs`。
- [ ] 4.5 `release.yml` 的 `native-macos` / `web-client` leg 尚未真跑（只能由 `v*` tag 触发，
      dispatch 也会真发布）。**明确记为未验证**，不得声称已验证。
- [ ] 4.6 macOS / Windows runner 上的 action 分支未验证。`ci.yml` 有 `test-windows`
      （windows-latest），但该 job **不装 NSH**；唯一装 NSH 的 `test` job 是
      `runs-on: ubuntu-latest`，所以 action 的 **Windows 分支不会运行**。macOS 分支可能在
      下一次 `v*` tag 由 `release.yml` 的 `native-macos`（`runs-on: macos-15`）首次执行；
      Windows 仍无执行路径。**两者都不得声称已验证。**
- [ ] 4.7 **setup-nsh 在 self-hosted runner 上的真实稳定性未验证**：原始动机是 self-hosted
      上的下载/SSL/代理抖动，但 #182 与本 change 的 CI 都跑在 GitHub hosted runner
      （`runs-on: ubuntu-latest`）。改后的抖动是否消除，只在真实 self-hosted 池上才能证明。
      **不得据此声称「已解决 self-hosted 抖动」。**

## 5. 残余风险（移交跟踪，本 change 不修）

- 5.1 `windows-preview.yml`（GitHub 上仍注册为 `Windows preview (not a release)`，
  工作流 id 443228775）**不在 `main`**，只在他人分支 `chore/win-preview-artifact`，
  且仍用 `curl | sh` + `NSH_VERSION=v0.8.1`。属他人工作，未改动；建议由该分支 owner
  在合并前统一到本契约。
- 5.2 `setup-nsh` 是第三方 action（Apache-2.0；2026-12-11 观测 10 stars，`native-shell` 组织而非
  `longbridge`；但它装的是 `longbridge/nsh` 的官方发布物）；
  `@v1` 是可变 major tag（`v1`/`v1.0.0`/`main` 当前同指向 commit
  `1c198b17b9d7af36855917cf8c1934652c70e54c`）。**已决（#183 选 A）：保持 `@v1`**，
  跟随上游安全修复；运行时版本由 CI 的
  `test "${{ steps.nsh.outputs.version }}" = "0.9.0"` 精确断言，major tag 移动不会静默
  换掉版本。
- 5.3 若将来做 `components: web` follow-up，`ci.yml` 声明它属冗余（`nsh check` 不需要
  `runtime/web`）；
  实测：把分布里的 `runtime/web` 与 `components/` 记录删掉后，`nsh check` 仍 exit 0 并生成
  `web/.nsh/types`（`fs`、`net.d.ts`、`nsh`、`nsh-extra.d.ts`）。
- 5.4 本机**无法**运行 `nsh package --target web`：`~/.cargo/bin/rustc` 是悬空 symlink
  （`rustup` 不存在），打包在 Rust/wasm 前置处报 `error run cargo: No such file or directory`。
  因此「web 打包通过」只能引用 #182 的 CI 与 v0.15.0 既有发布，不得声称本机已验证。

## Workflow follow-up

- 合并 #182（实现）后，本 change 归档前需确认 `ci` 主 spec 已并入本 delta。
- **本 change 只记录已实现的契约**（官方 action、同一精确 release、删手写 PATH、version
  日志、失败即 fail job）。`components: web` **已按裁决降级为独立 follow-up**，需在 #182
  之后另开 PR（三处 `with:` + 缓存键随 `c:web` 变化 + 首次必然 cache miss）；本 change 的
  spec 不含该 MUST，因此不存在「契约已定、实现未满足」。
- `components: web` follow-up 的落点：只对**打包 web 的 job**（`release.yml` 的
  `web-client`）有实际收益；`ci.yml` 属冗余（`nsh check` 不需要 `runtime/web`，
  见 5.3 实测）。
- 下一次 `v*` tag 发布后，回填 4.5 / 4.6 / 4.7 的真实证据。
