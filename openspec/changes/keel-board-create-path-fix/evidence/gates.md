# 门禁记录（issue #747，#747 lane）

环境：macOS arm64（16GB），worktree `/private/tmp/keel-747-board`（`task/owner-747-board`，base `0a3822eab`（PR #742 合并后；当前任务分支基于 `30438c88f`，见文末））。

| 门禁 | 命令 | 结果 |
|---|---|---|
| 类型 | `cd web && nsh check` | `No type errors in .` |
| TUI 板 | `nsh test --target tui src/screens/board/board.tui.test.tsx` | 49 tests: 49 passed |
| TUI 权重/数据 | `nsh test --target tui src/weights/board/weights.tui.test.tsx src/weights/board/machines.test.ts src/weights/board/manifest.test.ts src/data/board.test.ts src/data/board-sse.test.ts src/data/project-board.test.ts` | 85 tests: 85 passed |
| TUI embed/i18n | `nsh test --target tui src/embed/board-view.smoke.tui.test.tsx src/embed/board-view.tui.test.tsx src/screens/board/board.i18n.test.tsx` | 56 tests: 56 passed |
| WEB 板 | `nsh test --target web src/screens/board/board.web.test.tsx` | 17 tests: 17 passed（含新增 2 条 #747 用例） |
| Go fmt | `gofmt -l cmd/keel internal` | 空 |
| Go vet | `go vet ./cmd/keel/ ./internal/boardintegration/` | 空 |
| Go e2e | `go test ./cmd/keel/ -run 'TestLiteBoardFreshInstallCreatePath\|TestLiteBoardActionsHTTP' -count=1` | ok |
| Go boardintegration | `go test ./internal/boardintegration/... -count=1` | ok（PG 用例按 DSN 跳过） |
| composition lint | `node scripts/ui-composition-lint.mjs --self-test` + `--web web` | self-test PASS；0 新增（基线 213） |
| doctrine lint | `node scripts/ui-doctrine-lint.mjs` | 0 新增（基线 570） |
| kit lints | `kit-icon-lint` / `kit-imports` / `kit-size-lint` / `solid-glass-imports` / `kit-disposition` | 全 clean |
| alignment | `node scripts/ui-alignment.mjs` | clean |
| table columns | `node scripts/table-columns.mjs` | clean |
| i18n | `node scripts/i18n-lint.mjs --web web`；`node scripts/i18n-lint.test.mjs` | fresh 0；35 passed |
| weight registry | `node scripts/gen-weight-registry.mjs --check` | up to date (6 domains) |
| weight renderers | `node web/kit/gen-weight-renderers.mjs --check` | up to date (1 domain) |
| pages coverage | `node scripts/pages-coverage.mjs --check` | PASS（需外部 typescript 解析器，本机用 bunx 缓存） |
| citations | `node site/scripts/check-citations.mjs` | CITATIONS OK (1669) |
| diff hygiene | `git diff --check` | clean |
| openspec | `openspec validate keel-board-create-path-fix --strict` | Change is valid |

负对照（证明测试有牙）：
- 回退 `sheet.tsx` + `surface-weight.tsx`：`board.web.test.tsx`「键入首字符不重挂」失败 `expected "R" to be "Rep"`；「禁用原因」超时失败。
- 回退 `QueueEmpty`：`board.tui.test.tsx`「五态」超时失败（`board-queue-empty-channels` 不离开）。
- 回退 `newClaimToken()`：`board.test.ts`「claim token 43 字符」失败（32 字符不匹配 `{43}`）。

## Rebase 到 `origin/main` @ `0a3822eab`（PR #742 sg-v2.12.0）后的复跑

冲突：`web/src/ui/kit/components/sheet.tsx`（#742 加 `layer?: DialogLayer` + `layer={props.layer}`）。
解决：保留两者 —— `import { computed, type JSX } from "nsh";`、`import { Sheet as GlassSheet, type DialogLayer, type OverlayPlacement } from "../../solid-glass";`，同时保留 `openValue = computed(() => Boolean(props.open ?? true))` 与 `layer={props.layer}`；`layer` prop 与注释保持 #742 原样。

| 门禁 | 结果 |
|---|---|
| `cd web && nsh check` | No type errors |
| `nsh test --target tui src/screens/board/board.tui.test.tsx` | 49 passed |
| `nsh test --target tui src/ui/kit/components/overlay.test.tsx` | 10 passed（含 #742 新增 layer=container 用例） |
| `nsh test --target tui kit/preview/canvas/layer-specimens.test.tsx kit/preview/canvas/presentation-app.test.tsx kit/preview/canvas/world-app.test.tsx` | 4 passed |
| `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` | 3 passed |
| `nsh test --target web src/screens/board/board.web.test.tsx` | 17 passed（含 2 条 #747 用例） |
| `go test ./cmd/keel/ -run TestLiteBoardFreshInstallCreatePath` | ok |
| `gofmt -l` / `go vet ./cmd/keel ./internal/boardintegration` | 空 |
| `node scripts/web-tests-shards.mjs --check` | 246 files（a=84,b=84,c=78）union 匹配；新测试文件在既有 shard 内，无需改 manifest |
| `ui-composition-lint --web web` | 0 new（基线 213） |
| `ui-doctrine-lint` | 0 new（基线 570） |
| `i18n-lint --web web` | fresh 0 |
| `gen-weight-registry --check` / `web/kit/gen-weight-renderers.mjs --check` | up to date |
| `pages-coverage --check` | PASS |
| `site/scripts/check-citations.mjs` | 1669 OK |
| `git diff --check` | clean |
| 真实 serve BEFORE/AFTER 复采 | `evidence/before/matrix.txt`（仍 `emptyChannels:true`、`active:DIV`、值停在 `R`、claim 400）与 `evidence/after/matrix.txt`（`emptyChannels:false`、`active:TEXTAREA`、`Reply`、claim 201）——与新基线一致 |

## 第三轮 review 修复（P2/P3）与复跑

基线：`origin/main` = `30438c88f`（`keel-chat-markdown-font-alignment` 与 settings 重构；与本次 board 文件无重叠），
分支 `task/owner-747-board` 已 rebase 到 `30438c88f`（无冲突）。
证据 bindings：本次 `evidence/` 的 BEFORE/AFTER 复采在 `0a3822eab` 下完成（BEFORE/AFTER 结论不变）；
复采日志已重命名为 `evidence/{before,after}/matrix.txt` 提交（`.gitignore` 的 `*.log` 规则不再遮蔽）。

| 门禁 | 命令 | 结果 |
|---|---|---|
| 类型 | `cd web && nsh check` | No type errors |
| TUI 板 | `nsh test --target tui src/screens/board/board.tui.test.tsx` | 51 passed（新增 2 条：归档+Project 空态组合、禁用原因四分支） |
| TUI 权重/数据 | `nsh test --target tui src/weights/board/weights.tui.test.tsx src/weights/board/machines.test.ts src/weights/board/manifest.test.ts src/data/board.test.ts src/data/board-sse.test.ts src/data/project-board.test.ts` | 85 passed |
| WEB 板 | `nsh test --target web src/screens/board/board.web.test.tsx` | 17 passed |
| Go | `gofmt -l cmd/keel internal` 空；`go vet ./cmd/keel/ ./internal/boardintegration/` 空；`go test ./cmd/keel/ -run TestLiteBoardFreshInstallCreatePath -count=1` ok | 通过 |
| i18n | `node scripts/i18n-lint.mjs --web web`（fresh 0，移除 `board.newTask.blockedRecentError` 后仍对等）；`node scripts/i18n-lint.test.mjs` | 通过 |
| composition / doctrine | `ui-composition-lint --self-test` + `--web web`；`ui-doctrine-lint` | 0 新增 |
| registries | `gen-weight-registry --check`；`web/kit/gen-weight-renderers.mjs --check`；`pages-coverage --check`；`check-citations.mjs` | up to date / PASS / 1669 OK |
| shards | `node scripts/web-tests-shards.mjs --check` | 246 files（无新文件，未改 manifest） |
| hygiene | `git diff --check`；`openspec validate keel-board-create-path-fix --strict` | clean / valid |

负对照（本轮新增）：
- 回退 `queue-weight.tsx` 的 `!props.archived`：`归档 + Project 同时筛选的空队列只显示归档空态` 失败
  （`expected true to be false`，两空态同时出现）。
- `blockedReason` 去掉 `label-invalid` 分支后，label 非法由字段级 `board-new-task-label-error` 唯一显示，
  `board-new-task-reason` 不再重复同一句；`error` 面由 `board-new-task-error` 承载。
