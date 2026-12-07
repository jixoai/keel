# Tasks: keel-site-citation-semantic-gate

## 1. 刷新漂移 citation

- [x] 1.1 用当前 `main` 重扫 1487 条 citation，定位 #49 重构后漂移的 44 个目标 / 111 处引用
  （en/zh 成对）。
- [x] 1.2 逐条以 claim 上下文 + `git blame` / 旧行内容定位当前支撑行；不静默选择候选。
- [x] 1.3 更新 46 个页面中的 101 处 citation 行号（复核后净 diff 100 处：HARNESS 锚点回退
  到 `:63`，另含 1 处 P2 `ARCHITECTURE.md:142→144`；含 `api.go:53/:556` 的 issue 验收对表）。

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

## 4. 独立复核修复（REQUEST_CHANGES）

- [x] 4.1 citation 多重集改为排序后逐项严格比较；回归测试覆盖 `[A,A,B]` ↔ `[A,B,B]`
  重复引用交换必须失败。
- [x] 4.2 锁完整性：`documents` 的每个 citation 必须有对应 target 且哈希为 64 位小写
  hex；孤儿 target 视为损坏；测试覆盖删除单 target、删除整个 `targets`、坏哈希、
  孤儿 target。
- [x] 4.3 复核锚点：`cmd/keel/main.go:164`（`printVersion`）、`docs/HARNESS.md:63`
  （装配面进程级 / 多租户另立 change）、`docs/ARCHITECTURE.md:144`（pgxpool 24–32）。
- [x] 4.4 `site/CONTRIBUTING.md` 记录锁只保证目标行文本稳定；同文本移动、重复行、
  标点/注释级目标（当前 23 个）不判失败，`--update` 不能判断语义。
- [x] 4.5 `pnpm --dir site test` 10/10 通过；三项复核负向测试均为 exit=1。
