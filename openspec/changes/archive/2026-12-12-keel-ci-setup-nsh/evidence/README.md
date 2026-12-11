# Evidence: keel-ci-setup-nsh

> 本目录记录本 change 的依据。**实现归 PR #182**（`task/keel-setup-nsh`）；本 change 只补
> OpenSpec 记录。因此证据分两类：**(a) 上游事实**（用 `<PIN>` 前缀定位，可复现）、
> **(b) 真实 CI 运行**（贴日志摘录与 run URL）。

## 1. 上游事实（可复现命令，不 vendoring 上游代码）

`setup-nsh` 的 ref 与 commit（2026-12-11 实测）：

```
$ gh api repos/native-shell/setup-nsh/commits/v1 --jq .sha
1c198b17b9d7af36855917cf8c1934652c70e54c
$ gh api repos/native-shell/setup-nsh/commits/v1.0.0 --jq .sha   # 同上
$ gh api repos/native-shell/setup-nsh/commits/main --jq .sha     # 同上
```

Owner 在 #183 选择 **A（保持 `@v1`）**。CI 不依赖 ref 不可变性来保证版本：`test` job 在
`generate NSH typings` 里执行 `test "${{ steps.nsh.outputs.version }}" = "0.9.0"`，run
`48756587347` 的展开日志为 `test "0.9.0" = "0.9.0"`。

三方对比（`<PIN>` = `native-shell/setup-nsh@1c198b17b9d7af36855917cf8c1934652c70e54c`）：

| 事实 | 命令 | 结果 |
|---|---|---|
| shell 安装器**无重试** | `curl -fsSL https://nsh.dev/install.sh \| grep -c retry` | `0` |
| shell 安装器的下载命令 | 同上，看 `curl -fsSL "$url" -o ...` | 只有 `-fsSL`，无 `--retry` |
| shell 安装器**有** sha256 校验（不是缺口） | 同上 `grep -c "sha256\|shasum\|checksum"` | `5`；下载 `.sha256` 后 `shasum -a 256 -c` / `sha256sum -c`，日志打 `Verifying checksum` |
| action 下载**有重试** | `curl -fsSL https://raw.githubusercontent.com/native-shell/setup-nsh/<PIN>/scripts/install.sh \| grep -n -- --retry` | `--retry 5` / `--retry-delay 2` / `--retry-connrefused`（+ `--connect-timeout 15`） |
| exact 版本零解析 | 同上 `scripts/resolve.sh`：`^v?[0-9]+\.[0-9]+\.[0-9]+$` 分支直接 `tag="$raw_version"` | `stable` 走 `releases/latest`（5 次重试），`nightly` 走 `nsh-release.json` |
| 组件拼进缓存键 | 同上：`cache_key="setup-nsh-${platform}@${cachekey}@c:${components_key}"` | `setup-nsh-linux-x86_64@v0.9.0@c:web` |
| 命中缓存跳过组件安装 | 同上 `install.sh`：`[ "$local_hit" != "true" ] && [ "$cache_hit" != "true" ]` 才 `component add` | 二次运行只打印 `nsh 0.9.0`，不装组件 |
| action 自己写 PATH | 同上：`printf '%s\n' "${install_dir}/bin" >> "$GITHUB_PATH"` | `install_dir` = `$RUNNER_TOOL_CACHE/nsh/<cachekey>/<platform>` |
| nsh 自动补组件**无重试** | `curl -fsSL https://raw.githubusercontent.com/longbridge/nsh/v0.9.0/crates/nsh-cli/src/component.rs \| grep -c retry` | `0`（`self_update.rs` 同样 `0`） |

## 2. 真实 CI 运行（实现侧，#182）

- PR: https://github.com/jixoai/keel/pull/182
- Run: https://github.com/jixoai/keel/actions/runs/48740792010 （`pull_request`，head `8d0127e6`）
- 结论：`citations` / `test` / `test-windows` / `image` = success，`chaos-nightly` = skipped。

关键日志（`gh run view 48740792010 --log`）：

```
Download action repository 'native-shell/setup-nsh@v1' (SHA:1c198b17b9d7af36855917cf8c1934652c70e54c)
Resolved NSH v0.9.0 (stable, linux-x86_64, cachekey=v0.9.0)
Cache not found for input keys: setup-nsh-linux-x86_64@v0.9.0@base
Downloading https://github.com/longbridge/nsh/releases/download/v0.9.0/nsh-linux-x86_64.tar.gz
nsh 0.9.0 (24aaed6)
setup-nsh resolved: nsh 0.9.0 (24aaed6)          # generate NSH typings
   Installed nsh-extra v0.9.0
✓ built the Rust crate nsh-extra (55.4s)
```

**这条 run 是 cold miss→download**：日志是 `Cache not found for input keys:
setup-nsh-linux-x86_64@v0.9.0@base`，post-job 是
`Failed to save: Unable to reserve cache with key …, another job may be creating this cache.`。
它证明的是「action + exact v0.9.0 + **cache step 已配置、miss→download 跑通** + 无手写 PATH」。

跨 run 命中由同一 PR 的后续 run `48756587347`（`pull_request`，head `8e080c34`，
conclusion success）证明；`test` job 日志（摘录归档在
`evidence/ci-pr182-cache-hit-test-job.txt`）：

```
Cache hit for: setup-nsh-linux-x86_64@v0.9.0@base
Cache restored from key: setup-nsh-linux-x86_64@v0.9.0@base
NSH_CACHE_HIT: true
Using cached NSH at /opt/hostedtoolcache/nsh/v0.9.0/linux-x86_64
nsh 0.9.0 (24aaed6)
...
test "0.9.0" = "0.9.0"        # generate NSH typings: setup-nsh version output
```

post-job 为 `Cache hit occurred on the primary key setup-nsh-linux-x86_64@v0.9.0@base, not
saving cache.`。因此 Actions cache 的 miss（`48740792010`）与 hit（`48756587347`）两条路径
都有真实 CI 证据。本 change 自己的 dispatch run `48747570479` 只改文档、仍走旧 `curl | sh`，
不构成 setup-nsh 的 cache 证据；第 3 节本地演练的第二次 `local-hit=true` 是本地 toolcache，
同样不是 Actions cache。

那次运行 `NSH_INPUT_COMPONENTS` 为空（#182 未设 `components`），所以它也**不证明**
`components: web`；后者见第 3 节。

## 3. 本地演练（`components: web` 的脚本语义；该输入属 follow-up，不在本 change 契约内）

用被 pin 的 action 自己的 `resolve.sh` / `install.sh`，在模拟 runner 环境里跑
（`RUNNER_TOOL_CACHE` / `RUNNER_TEMP` / `GITHUB_OUTPUT` / `GITHUB_PATH` 均按 composite 的约定）：

```
### resolve.sh (NSH_INPUT_VERSION=v0.9.0 NSH_INPUT_COMPONENTS=web)
Resolved NSH v0.9.0 (stable, macos-arm64, cachekey=v0.9.0, components=web)
components=web
cache-key=setup-nsh-macos-arm64@v0.9.0@c:web
local-hit=false

### install.sh 第一次（缓存未命中，装组件）
Downloading https://github.com/longbridge/nsh/releases/download/v0.9.0/nsh-macos-arm64.tar.gz
Installing NSH components: web
✓ installed `web` (308ms)
nsh 0.9.0 (24aaed6)
version=0.9.0
nsh-version=nsh 0.9.0 (24aaed6)

### GITHUB_PATH
/tmp/nshaction-rehearsal/toolcache/nsh/v0.9.0/macos-arm64/bin

### 第二次（local-hit=true，命中则跳过 component add）
Using cached NSH at /tmp/nshaction-rehearsal/toolcache/nsh/v0.9.0/macos-arm64
nsh 0.9.0 (24aaed6)
```

这是 **macOS arm64 + 本地代理**的演练：它证明脚本语义（组件进缓存键、命中即跳过、
PATH 由 action 写），**不**等于 runner 上的 linux-x86_64 真跑，也**不**证明之后
`nsh package --target web` 会成功（本机缺 rustc，见第 4 节）。

## 3b. 本 PR（#184）自己的 CI 运行（纯文档改动）

run `48747570479`（`workflow_dispatch`，head `ea3d4136`）——**整 run conclusion = success**：

| job | 结论 |
|---|---|
| `citations` | success |
| `test` | **success** |
| `test-windows` | success |
| `chaos-nightly` | success（dispatch 会跑这个 10 分钟 SIGKILL soak） |
| `image` | success |

`test` job 内部步子全部 success，包括 `install NSH and generate typings`。该步的真实日志
（`evidence/ci-pr184-dispatch-test-job.txt`）值得单独看：

```
curl -fsSL https://nsh.dev/install.sh | NSH_VERSION=v0.9.0 sh -s --
Installing NSH v0.9.0 for linux-x86_64
Downloading .../nsh-linux-x86_64.tar.gz
Verifying checksum
Installing to /home/runner/.nsh
Installed nsh 0.9.0 (24aaed6) to /home/runner/.nsh
   Installed nsh-extra v0.9.0
✓ built the Rust crate nsh-extra (1m 7s)
```

**这条日志正好证明「间歇性」而非「每次失败」**：旧 `curl | sh` 在这次 hosted run 上顺利
通过。所以本 change 的动机不能用「旧方案必失败」来叙述，只能说「旧方案无重试，抖动时
一次失败即整个 job 失败」。

**必须说清这条 run 证明了什么、没证明什么**：本 PR 不改 `.github/`（
`git diff --name-only origin/main...HEAD -- .github` 为空），所以这一步跑的是 main 上
**未改的** `curl -fsSL https://nsh.dev/install.sh | ...`。它证明的是「纯文档改动不破坏
既有门禁」，**不是** setup-nsh 的证据。setup-nsh 的真实运行证据只有第 2 节的 #182 与
第 3 节的本地演练。

## 4. 明确未验证（不得声称已验证）

| 项 | 原因 |
|---|---|
| `release.yml` 的 `native-macos` leg | 只能由 `v*` tag 触发；`workflow_dispatch` 也走同一 job，成功即 `gh release create/upload`（真发布），没有 dry run |
| `release.yml` 的 `web-client` leg | 同上（`release` job `needs: [native-macos, web-client]` 且要求两者 success） |
| macOS / Windows runner 上的 action 分支 | 装 NSH 的 `test` job 是 `ubuntu-latest`；`test-windows` 存在但不装 NSH，所以 **Windows 分支不会运行**。macOS 分支可能在 `v*` tag 由 `release.yml` 的 `native-macos`（`macos-15`）首次执行。 |
| `v*` tag 之后的产物字节是否与 v0.15.0 一致 | 未打包，未比对 |
| **本机跑 `nsh package --target web`** | 本机无可用 Rust 工具链：`~/.cargo/bin/cargo` 存在（huacnlee fork 1.102.0），但 `~/.cargo/bin/rustc` 是悬空 symlink → `rustup` 不存在，`rustc --version` 报 `command not found`。`nsh package --target web` 因 `error run cargo: No such file or directory` 在 Rust 步骤失败（编译 `nsh.json` 的 Rust/wasm nshm 前置）。**因此「web 打包能过」这一条本机无法证明，只能引用 #182 的 CI 与 v0.15.0 的既有发布。** |
| `components: web` 对 `nsh package --target web` 的正面作用 | 只证明了脚本语义（组件进缓存键、命中即跳过、组件被装上）；**没有**证明「有 web 组件时打包必然成功」，因为本机缺 rustc。`nsh package` 的 Rust 前置失败与 web 运行时组件无关，两者不可混为一谈。 |

cross-run `actions/cache` 命中**不再**是未验证项：run `48756587347` 已命中
（`Cache hit for: setup-nsh-linux-x86_64@v0.9.0@base` / `NSH_CACHE_HIT: true`），见第 2 节。

## 5. 对照：v0.15.0 发布健康度（说明改 CI 前基线）

```
$ gh release view v0.15.0 --repo jixoai/keel
published 2026-12-11T08:26:29Z
assets: keel-0.15.0-{darwin-amd64,darwin-arm64,linux-amd64,linux-arm64}.tar.gz,
        keel-0.15.0-windows-amd64.zip, keel-web-0.15.0.zip (16,194,550 bytes),
        SHA256SUMS.txt (572 bytes)
```

`release` workflow run `48738805580`：`native-macos` / `web-client` / `release` 三者 success。
即当前 `curl | sh` 版本在这一次 tag 上没抖。**所以不能声称「旧脚本反复失败」**——正确表述
是「旧脚本没有重试，任一次抖动即整个 job 失败」，见 `proposal.md` 的 Why。
