# Tasks: keel-version-drift-ci

> Issue: jixoai/keel#165。基线 `7512388a`（v0.14.0）。

## 1. Checker（共享读取，不复制解析）

- [x] 1.1 `scripts/inject-web-version.mjs` 导出 `checkVersionDrift({ root })`：`main.go` `var version`
      与 `web/nsh.json` `version` 必须相等；`build` 必须为正整数
- [x] 1.2 漂移消息点名两文件与两值：`version drift: cmd/keel/main.go=<a> web/nsh.json=<b>`
- [x] 1.3 `injectWebVersion` 改调 `checkVersionDrift`，去掉打包路径里的第二份比较
- [x] 1.4 新增 `--check [repo-root]` CLI 模式：只读比对，成功打印两值与 build，失败退出码 1

## 2. 单测（`node scripts/inject-web-version.test.mjs`）

- [x] 2.1 一致（version 相等 + build 正整数）→ 通过
- [x] 2.2 version 漂移 → 抛出精确消息（函数级 + CLI 退出码/输出）
- [x] 2.3 `main.go` 缺 `var version` → 失败并点名文件
- [x] 2.4 `nsh.json` 缺 version → 失败并点名文件
- [x] 2.5 `build` 为缺失 / 0 / 负数 / 小数 / 字符串 → 失败并打印实际值
- [x] 2.6 `--check` 在当前仓库树运行 → 退出码 0、打印 `0.14.0 build=17`

## 3. CI 接线

- [x] 3.1 `.github/workflows/ci.yml` 在 `inject-web-version test` 之前新增
      `keel version drift gate` step：`node scripts/inject-web-version.mjs --check`
- [x] 3.2 不新增 job、不装 NSH、不跑构建（两个文件读取）；不加 paths filter：两个各自干净的
      PR 合并后仍可能漂移，按路径跳过的门会正好漏掉这一例

## 4. 文档与验收

- [x] 4.1 `docs/WEBUI.md` 增加 `--check` PR 门禁段落
- [x] 4.2 `site/docs/harness/release.md` + `site/docs/zh/harness/release.md` 增加同义段落（EN/ZH 同步）
- [x] 4.3 `node site/scripts/check-citations.mjs` 通过（本批改动未新增 `path:line` 引用）
- [x] 4.4 `node scripts/inject-web-version.test.mjs`、`node scripts/inject-web-version.mjs --check` 本地通过
- [x] 4.5 PR CI `keel version drift gate` 已绿；漂移反例（改 `main.go` 不改 `nsh.json`）已红（证据见 PR）
- [x] 4.6 `openspec validate keel-version-drift-ci --strict` 通过；归档留待合并后执行
