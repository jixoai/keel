# Tasks: keel-site-citation-semantic-gate

## 1. 刷新漂移 citation

- [x] 1.1 用当前 `main` 重扫 1487 条 citation，定位 #49 重构后漂移的 44 个目标 / 111 处引用
  （en/zh 成对）。
- [x] 1.2 逐条以 claim 上下文 + `git blame` / 旧行内容定位当前支撑行；不静默选择候选。
- [x] 1.3 更新 46 个页面中的 109 处 citation 行号（含 `api.go:53/:556` 的 issue 验收对表）。

## 2. 语义 gate

- [x] 2.1 `site/scripts/check-citations.mjs` 改为锁文件校验：页面 citation 多重集一致 +
  目标行 sha256 一致 + 缺失/越界/空行失败。
- [x] 2.2 生成并提交 `site/citations.lock.json`（排序稳定、无时间戳/绝对路径）。
- [x] 2.3 提供 `--update` / `citations:update`，刷新前拒绝不可写锚点。
- [x] 2.4 最小 Node 单测覆盖锁通过、源码行改动失败、错误重指向失败、空行拒绝、缺锁失败。

## 3. 文档与验收

- [x] 3.1 新增 `site/CONTRIBUTING.md`：刷新流程、失败语义、锁 diff review。
- [x] 3.2 `pnpm --dir site build` 绿（citation 1487、parity 38 对、links 3466、EN CJK 0）。
- [x] 3.3 负向验证：把 citation 改到非空无关行 → gate 失败；编辑被引源码行 → gate 失败。
- [x] 3.4 `rg 'internal/harnessapi/api.go:53|api.go:556' site/` 无结果。
- [x] 3.5 `openspec validate keel-site-citation-semantic-gate` 通过。
