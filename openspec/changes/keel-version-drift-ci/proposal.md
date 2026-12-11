# Proposal: keel-version-drift-ci

> 立项：2026-12-11。Issue：jixoai/keel#165。基线：`origin/main` @ `7512388a`（v0.14.0）。

## Why

`scripts/inject-web-version.mjs` 已有 `readProductVersion` / `readNshManifestVersion` 与一致性检查，
但只在 release 的 web-client job（`scripts/package-web.sh`）里执行。PR CI 只跑单测，不跑版本一致性：
一个版本号漂移的 PR 可以全绿合并；直到打 tag 后 release job 才硬失败，而 tag 已推送，只能删 tag
或放弃该版本号（release 的 `version gate (tag ↔ keel version)` 只比 tag 与二进制，不覆盖
`web/nsh.json`）。

同时，`web/nsh.json` 的 `build` 至今没有校验：它不是版本号一致性的一部分，却被 NSH 用来排序应用
更新，写成字符串、0 或小数都只会在更晚的阶段暴露。

## What Changes

- `scripts/inject-web-version.mjs` 增加共享的 `checkVersionDrift({ root })`：读
  `cmd/keel/main.go` 的 `var version` 与 `web/nsh.json` 的 `version`，两者必须相等；并要求
  `web/nsh.json` 的 `build` 为正整数。打包路径（`injectWebVersion`）改为调用同一函数，
  评审期与打包期不存在第二套解析。
- 新增 `--check [repo-root]` CLI 模式：只读、比对，不打包、不建站点；失败退出码 1 且输出点名
  两个文件与两个值，例如
  `inject-web-version: version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0`。
- `.github/workflows/ci.yml` 在既有 `inject-web-version test` step 之前新增 unrestricted
  `keel version drift gate` step（两个文件读取，无 NSH、无构建，不新开 job）。
- 单测覆盖：一致通过；version 漂移（含 CLI 精确消息与退出码）；main.go 缺常量；nsh.json 缺
  version；`build` 为 0 / 负数 / 小数 / 字符串 / 缺失；当前仓库自身通过。
- 文档同步：`docs/WEBUI.md` 与 `site/docs/harness/release.md`、`site/docs/zh/harness/release.md`
  各加一段「PR 门禁」。

## Capabilities

### New Capabilities

（无。版本漂移门是既有 CI 门禁面的扩展，不引入新的行为域。）

### Modified Capabilities

- `ci`: PR CI MUST 在任何 pull request 上校验
  `cmd/keel/main.go` 的 `version` 与 `web/nsh.json` 的 `version` 一致、`build` 为正整数；
  失败 MUST 点名两个文件与两个值。校验 MUST 复用 release 打包所用的同一读取函数。

## Impact

- `scripts/inject-web-version.mjs`、`scripts/inject-web-version.test.mjs`
- `.github/workflows/ci.yml`
- `docs/WEBUI.md`、`site/docs/harness/release.md`、`site/docs/zh/harness/release.md`
- 不改：`cmd/keel/main.go`、`web/nsh.json`（当前一致：`0.14.0` / `build` 17）、
  `.github/workflows/release.yml`（tag 阶段门禁保持）、Go 代码与依赖。
