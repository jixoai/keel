# Proposal: keel-test-windows-ci-timeout

> Issue `jixoai/keel#292`（test-windows CI 超时/取消）。基线 `origin/main` @
> `718dc3771`。分支 `fix/test-windows-timeout-292`，worktree
> `/private/tmp/keel-292-ci-timeout`。

## Why

2027-01-01 起 hosted Windows runner 明显变慢：实测 `test-windows` job 墙钟耗时
26m09s（`go test -p 1 ./...` step 23m23s，run `53127315992`，05af1cc4b）与 24m25s
（`go test` step 21m24s，run `53147338079`，718dc3771），紧贴 `ci.yml` 的
`timeout-minutes: 30`。此前连续多次
run 在 30 分钟边界被取消（#780 attempts 1–3、main `ba78ce154` attempts 1–2 等，
日志结尾 `exit status 0xc000013a` / `The operation was canceled.`），其余 9 项 job
全绿——这不是测试失败，而是 job 预算没有余量（issue #292 观测评论 8278702653）。

## What changes

- `.github/workflows/ci.yml`：`test-windows` job 的 `timeout-minutes: 30` → **45**，
  并写入测量与理由注释；suite 命令（`gofmt`/`vet`/`go test -p 1 ./...`/`go build`）与
  各测试预算不变；真挂起仍会被 45 分钟取消。
- OpenSpec change `keel-test-windows-ci-timeout`（proposal + tasks + `ci` spec delta：
  Windows 门禁 job 的 timeout 45 分钟）。

## Non-goals

- 不拆分 `internal/store` / `internal/sqliteadapter` 重包、不改测试预算、不改
  `WIN_POOL` / 自托管 runner 策略、不改 web-tests/race 的 timeout。
- 不改 `Web/TUI suite` 的 `timeout-minutes: 40` 与相关 spec 文案（那是 web-tests，
  不是 test-windows）。

## Impact

- test-windows 在慢 runner 上有 ~20 分钟余量，不再在 30 分钟边界取消；CI 检查名
  与矩阵不变。
- Specs touched: `ci`（Windows compile and unit gate 的 timeout 预算）。
