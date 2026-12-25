# Proposal: keel-site-citation-semantic-gate

> 立项：2026-12-07。基线：`main` @ `f67047c5`。Issue：jixoai/keel#51。

## Why

`site` 的 citation gate 只检查「目标文件存在、行号在范围内、目标行非空」。行号漂移后落在
非空但语义无关的行时，门仍然通过：存储重构（#49）之后审计确认 44 个目标锚点 / 111 处
citation（含 en/zh）已经错位，而构建保持绿色。仅靠「非空行」无法防止下一次重构静默错位。

## What Changes

- **刷新漂移锚点**：按当前源码逐条重定位 101 处 citation（en/zh 成对；复核后净 diff
  100 处：`docs/HARNESS.md` 锚点回退到 `:63`，另含 1 处 P2 `docs/ARCHITECTURE.md`
  `:142→:144` 修正），覆盖
  `internal/harnessapi/api.go`、`cmd/keel/serve.go`、`cmd/keel/main.go`、
  `internal/harnessapi/session_query_pg.go`、`internal/accessgate/matrix.go`、
  `docs/RUNBOOK.md`、`docs/HARNESS.md`、`web/README.md`、`web/src/screens/settings.tsx`。
  每条锚点以 claim 上下文 + blame/旧行内容核验，不按邻近非空行猜。
- **语义 gate**：`site/scripts/check-citations.mjs` 改为锁文件校验：
  - 提交 `site/citations.lock.json`，记录每个目标 `path + line + 规范化目标行 sha256`，
    以及每个页面按排序的 citation 多重集；
  - 页面 citation 集合与锁必须一致；任一目标行文本变化（移动/编辑）必须失败；
  - `--update` 显式刷新锁，拒绝缺失/越界/空行目标，锁文件无时间戳、无绝对路径、排序稳定；
  - 增加最小 Node 单测覆盖「锁通过 / 源码行改动失败 / citation 改到非空错误行失败 /
    刷新拒绝空行 / 缺锁失败」。
- **Contributor 文档**：新增 `site/CONTRIBUTING.md`，写清改源码行号后如何重定位、
  何时失败、如何 review 锁 diff，以及锁只保证目标行文本稳定、同文本移动/重复行/
  注释级目标不判失败的已知边界。
- **复核修复（REQUEST_CHANGES）**：citation 多重集改为排序后逐项严格比较（重复引用
  交换会失败）；锁完整性增加 `documents` ↔ `targets` 双向校验（缺失 target、非
  64 位小写 hex、孤儿 target 均失败）；复核锚点修正为 `cmd/keel/main.go:164`
  （`printVersion`）、`docs/HARNESS.md:63`（装配面进程级 / 多租户另立 change）、
  `docs/ARCHITECTURE.md:144`（pgxpool 24–32 连接）。
- **非目标**：不改站点正文语义；不改任何 Go/TS 源码；不阻塞 #49；不清理 #49 之前
  已存在的其他历史漂移（锁冻结当前锚点，之后的漂移会失败）。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `site`: 在「架构事实新鲜度 / 引用可验」之外增加可机检的语义锁要求；引用门从
  `path:line` 可解析升级为「页面集合 + 目标行哈希」双重校验。

## Impact

- 失败模式：源码行移动/编辑、页面新增/删除/改指 citation、锁未刷新。
- 构建入口不变：`pnpm --dir site build` 仍在 citation gate 处失败并保留上一版部署。
- 锁体积约 111 KiB（1487 条 citation / 561 个唯一目标 / 71 个页面），可 review。
