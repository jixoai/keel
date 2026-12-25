# keel.memory

官方记忆插件（`kind: sidecar`）。侧车是一个零依赖 Node 进程，按 Keel 外部 provider
协议（`internal/gateway`，stdio 行 JSON-RPC 2.0）提供**两个**模型工具：按 HarnessAgent 的
语义维护两份持久事实（agent 笔记 / 用户画像），并按关键词、标签、时间窗检索。

与 `keel.context-memory` 的分工：那个插件是"一条条追加的便签日志 + 召回"；本插件是
**有额度的两条事实库**，一次调用可以原子地增删改，`patch`/`remove` 用 `old_text` 精确锁定
一个条目，超额时返回 `current_entries` 让模型改正调用而不是盲目重试。

## 装了这个插件，模型能用什么

| 侧车工具名（协议面） | 宿主发布名（模型/桥调用） | 作用 |
|---|---|---|
| `memory` | `keel_memory_memory` | 对 `memory`/`user` 两条事实库做 add/patch/remove 或原子批量 |
| `recall` | `keel_memory_recall` | 按关键词/标签/时间窗检索（标签命中权重高于正文） |

> 命名规则（`internal/pluginpkg/manifest.go` 的 `PublishedTools`）：本地名 `memory` 发布为
> `keel_memory_memory`（插件 id `keel.memory` 的 `.` 变 `_`）。

### `memory`

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `target` | `memory` \| `user` | 是 | `memory` = agent 自己的笔记；`user` = 用户是谁 |
| `action` | `add` \| `patch` \| `remove` | 单操作时是 | 与 `operations` 二选一 |
| `content` | string | add/patch 是 | 新正文（非空，≤65536 字符） |
| `old_text` | string | patch/remove 是 | 在**一条**条目内出现**恰好一次**的原文片段；0 次 → `old_text_not_found`，多次/多条 → `ambiguous_old_text` |
| `tags` | string[] | 否 | ≤32 个，trim + 小写去重；patch 时替换标签 |
| `operations` | `[{action, content?, old_text?, tags?}]` | 否 | ≤32 个操作的批量；按数组顺序原子应用，额度按**最终结果**检查 |

成功返回 `{success, target, applied, entries, usage:{chars,limit,percent}, total, store}`。
失败（可修复）返回 `isError: true` + `{success:false, error:{code,message}, current_entries, usage, ...}`，
**不写入任何东西**：

| `error.code` | 触发 |
|---|---|
| `old_text_not_found` | `old_text` 在任何条目里都不出现 |
| `ambiguous_old_text` | `old_text` 命中多条条目，或在一条条目里出现多次（附 `matches`） |
| `budget_exceeded` | 最终结果超出该 target 的字符额度（附 `projected_usage`） |
| `store_full` | 最终结果的 NDJSON 字节数超过 64 KiB 硬上限（附 `projected_bytes`） |
| `storage_busy` | 5s 内拿不到跨进程写锁（附当前库内容） |

### `recall`

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `query` | string | 否 | 关键词；空表示不过滤（配 `mode=recent` 取最新） |
| `tags` | string[] | 否 | 必须**同时**含有的标签 |
| `since` / `until` | string \| number | 否 | 时间下/上界，ISO 8601 或 epoch 毫秒（闭区间） |
| `mode` | `keyword` \| `recent` | 否 | 默认 `keyword`：标签命中 ×3、正文命中 ×1；`recent`：按创建时间倒序 |
| `limit` | integer | 否 | 1–50，默认 10 |
| `target` | `memory` \| `user` \| `all` | 否 | 默认 `all`（两份库都搜） |

返回 `{query, mode, tokens, filters, count, totalMatches, totalEntries, entries[], stores}`；
每条结果带 `target` 与 `score`。**没有命中不是错误**（`count: 0`，无 `isError`）。

## 存储与权限

- 日志文件：`<datadir>/memory.ndjson`（agent 笔记）与 `<datadir>/user.ndjson`（用户画像），
  append-only NDJSON，一行一条记录；`add` 追加一行并 `fsync`，`patch`/`remove` 用
  temp 文件 + `rename` 原子重写。
- 数据目录解析顺序：
  1. `KEEL_MEMORY_DIR`（显式覆盖）；
  2. `<plugins root>/.data/keel.memory`（由宿主注入的 `KEEL_PLUGIN_DIR` 推导：与受管包目录
     同级但不在包内，升级/卸载不会删除事实）；
  3. `<cwd>/.data`（手工运行 sidecar 时）。
- 额度：`memory` 默认 **2200** 字符、`user` 默认 **1375** 字符（HarnessAgent 默认值），
  可用 `KEEL_MEMORY_MAX_CHARS` / `KEEL_MEMORY_USER_MAX_CHARS` 覆盖；单库配置额度与单条
  `content` 的硬上限都是 **64 KiB**，env 超出会被夹到 64 KiB 并在 stderr 说明。
- 权限：`permissions.fs: ["plugin-data"]`（声明本地数据目录）。**不读**宿主配置、**不碰**
  宿主密钥、**不出网**、无 `secrets`。

## 并发安全

三层防护（都在 `sidecar.mjs` 里，可审计）：

1. **进程内**：请求按到达顺序串行（`requestChain`），写入再经 `writeChain` 串成一条链，
   所以同一进程的"写完立刻读"顺序成立；
2. **跨进程**：写入用 `mkdir` 原子锁（`write.lock`，获取超时 5s；>10s 的陈旧锁才会被回收，
   新锁绝不提前打破）。拿锁后先按 `mtime+size` 签名刷新日志，因此两个侧车同时写同一数据目录
   不会丢记录、不会互相覆盖；
3. **落盘**：追加走 `O_APPEND` + 单次 `write` 写整行 + `fsync`；重写走 temp + `rename` +
   目录 `fsync`。重放时半边行/坏行被忽略并计数（`stores.<target>.corruptLines`），
   不会拖垮整个库。

## 手工验证（不装宿主也能跑）

```bash
cd plugins/keel.memory
rm -rf /tmp/km-demo
KEEL_MEMORY_DIR=/tmp/km-demo node sidecar.mjs <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-11-29"}}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"memory","arguments":{"target":"user","action":"add","content":"The user is a staff engineer who prefers terse, evidence-first answers.","tags":["profile"]}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","action":"add","content":"Keel sidecars speak stdio line JSON-RPC and hold no session state.","tags":["keel","architecture"]}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","action":"patch","old_text":"holds no session state","content":"keep no session state"}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"recall","arguments":{"query":"keel","limit":5}}}
EOF
```

实测输出（2026-12-03，节选；`#5` 故意用仓库里的旧措辞 `holds`，因此是一次**被拒绝**的 patch）：

- `#1 initialize` → `"protocolVersion":"2026-11-29"`、`"provider":{"type":"tool_provider"}`、
  `"capabilities":{"tools":{"listChanged":false}}`
- `#2 tools/list` → 恰好两个工具 `memory` / `recall`
- `#3 add (user)` → `{"success":true,"target":"user","applied":[{"action":"add","id":"usr_mx7aof7a_dcd9db"}],"usage":{"chars":71,"limit":1375,"percent":5.2}}`
- `#4 add (memory)` → `mem_mx7aof7p_22appw`，`usage {"chars":66,"limit":2200,"percent":3}`
- `#5 patch` → `isError:true`，`error.code:"old_text_not_found"`，带 `current_entries`（未写入）
- `#6 recall` → `count: 1`（`score=4`：标签 `keel` ×3 + 正文 ×1），并回报两份库的 `usage`/`corruptLines`

stderr（协议流之外，只有诊断）：

```
[keel.memory] memory ready: memory 0 entries (0/2200 chars, 0 corrupt line(s)); user 0 entries (0/1375 chars, 0 corrupt line(s)); dir=/tmp/km-demo
```

### 批量 / 额度 / 重启（实测）

```bash
KEEL_MEMORY_DIR=/tmp/km-batch KEEL_MEMORY_MAX_CHARS=120 node sidecar.mjs <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","action":"add","content":"Daily build runs at 09:00 UTC.","tags":["ci","schedule"]}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","action":"add","content":"The obsolete mirror is mirror-a.example.","tags":["legacy"]}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","action":"patch","old_text":"09:00 UTC","content":"08:30 UTC"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","operations":[{"action":"remove","old_text":"obsolete mirror"},{"action":"add","content":"The mirror is mirror-c.example.","tags":["infra"]}]}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","action":"add","content":"A note that cannot fit because the budget is already almost full."}}}
EOF
```

- `#3 patch` → `{"applied":[{"action":"patch","id":"mem_mx7aomo6_04scps"}],...}`，正文变成
  `Daily build runs at 08:30 UTC.`，`createdAt` 保留、`updatedAt` 前进
- `#4 批量` → 一次调用 `remove mem_mx7aomog_xt2ke8, add mem_mx7aomox_70fr2n`，最终 61/120 字符
  （先删后加，额度按最终结果通过）
- `#5 超额` → `isError:true`、`error.code:"budget_exceeded"`、`projected_usage {"chars":126,"limit":120,"percent":105}`，
  并附 `current_entries`；日志行数不变
- 追加一行坏数据 `{"broken": true` 后重启：stderr 变成
  `memory 2 entries (61/120 chars, 1 corrupt line(s))`，两条正常事实仍可 recall

并发写入验证（20 个 add + 1 个 recall，一次进程）：

```bash
{ echo '{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2026-11-29"}}'
  for i in $(seq 1 20); do printf '{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"memory","arguments":{"target":"memory","action":"add","content":"concurrent write %d about plugin memory","tags":["concurrency"]}}}\n' "$i" "$i"; done
  echo '{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"recall","arguments":{"tags":["concurrency"],"limit":50}}}'
} | KEEL_MEMORY_DIR=/tmp/km-conc KEEL_MEMORY_MAX_CHARS=4000 node sidecar.mjs
```

实测：20 个 `add` 全部 `success:true`，`recall` 返回 `count: 20`，`memory.ndjson` 恰好 20 行、
`corruptLines: 0`。

### 测试套件

```bash
node --test plugins/keel.memory/test/*.test.mjs
```

62 例覆盖：`add`/`patch`/`remove`/批量、歧义（跨条目与条目内多次）、缺省 `old_text`、
超额与最终结果额度、坏行隔离、重复 id、重启延续、`SIGKILL` 后事实不丢、单进程 20 并发写、
双进程同目录写、陈旧锁回收、活锁等待、64 KiB 硬上限、数据目录三级解析、协议面
（initialize 协商/stdio 纯净/`close`/EOF/取消）、`recall` 的打分/过滤/时间窗/零命中/码点计数。

实测（2026-12-03，macOS arm64 / Node 26.14.0）：`tests 62 / pass 62 / fail 0`。

## 已知边界（诚实边界）

- **无向量/语义检索**：召回是词面子串匹配（标签 ×3、正文 ×1），中文按连续字串 token 处理，
  没有分词、没有 embedding、没有 ANN。
- **无自动 prompt 注入**：侧车不会把记忆塞进系统提示；模型必须自己调 `memory`/`recall`。
  宿主侧的提示注入是另一个契约，不在本插件里。
- **无加密**：数据在宿主文件系统上明文 NDJSON，文件权限 0600（目录随 umask）；不做 at-rest
  加密、不做 KMS 集成。
- **权限声明是声明式的**：运行时不代理 sidecar 的文件访问（见
  `internal/harnessext/plugin_permissions.go` 的诚实边界注释）；`permissions.fs: ["plugin-data"]`
  只表达意图，隔离靠本插件自己只写数据目录。
- **单机、单用户**：两份库不按租户/会话分区；两个 `keel.memory` 侧车共享同一数据目录时
  靠 `mkdir` 锁互斥。跨插件不可见。
- **删除即重写**：`patch`/`remove` 会重写整个日志文件（≤64 KiB，一次 IO）；没有压缩/轮转
  策略，库的大小由额度本身约束。
