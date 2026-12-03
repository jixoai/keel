# CATALOG-NOTES — keel.memory 的 catalog / COVERAGE 建议

> 本文件只给建议，**不直接改** `plugins/keel.plugin-market/catalog.json` 与
> `plugins/COVERAGE.md`（并发代理会改，由主代理统一合入）。
> 现状：`node scripts/plugin-catalog.mjs --check` 因为「installed official plugin
> keel.memory has no catalog entry」而失败（`validateInstalledPackages`）；
> 补上下面的 entry + §E/§A 行后即可恢复绿色。

## 1. catalog.json 建议 entry

插入位置：`entries` 数组中 `keel.context-memory` 条目之后（保持同族相邻）。

```json
{
  "id": "keel.memory",
  "name": "记忆（keel.memory）",
  "summary": "官方记忆插件（sidecar）：HarnessAgent 式 memory/recall，两份有额度的 NDJSON 事实库（agent 笔记 + 用户画像），批量原子、按最终结果校验额度。",
  "capabilities": [
    "memory",
    "local-storage",
    "retrieval",
    "budgeted-write"
  ],
  "source": {
    "kind": "keel-official",
    "url": "https://github.com/jixoai/keel/tree/main/plugins/keel.memory",
    "path": "plugins/keel.memory"
  },
  "dshPackages": [],
  "coverage": {
    "covered": true,
    "status": "delivered",
    "keelPluginId": "keel.memory",
    "tools": [
      "keel_memory_memory",
      "keel_memory_recall"
    ],
    "note": "HarnessAgent 语义的 memory/recall：add/patch/remove 与批量原子、old_text 精确定位、按最终结果校验字符额度；无向量检索"
  },
  "wave": "W1",
  "dshGroups": [
    "dsh.context"
  ]
}
```

校验要点（`scripts/plugin-catalog.mjs`）：

- `id` 以 `keel.` 开头 ⇒ `coverage.keelPluginId` 必须等于自身（已满足 `keel.memory`）；
- `status: "delivered"` ⇒ `coverage.tools` 非空（已列两个宿主发布名）；
- `dshGroups: ["dsh.context"]` 必须指向一个已存在的 entry id（`dsh.context` 已在 catalog 中，
  当前映射 `keel.context-memory`，`partial`）。一个 DSH 组映射到两个 keel 插件是既有形态
  （如 `dsh.boot` → `keel.plugin-market` + `keel.boot`），不违反 `--check` 的规则；
- 若主代理不希望 `dsh.context` 出现第二个 delivered，可把本 entry 的 `dshGroups` 改成 `[]`
  （`coverage` 仍为 delivered，`--check` 同样通过）。

生成后跑：

```bash
node scripts/plugin-catalog.mjs --write   # 重写 COVERAGE.md §H
node scripts/plugin-catalog.mjs --check   # 应为 OK (104 entries, ...)
```

## 2. COVERAGE.md 建议改动

### §A context 行（第 59 行）

现状：

```
| context | 指令/时间/文件引用/harness 上下文 | `keel.context` + **`keel.context-memory`** | in-process / sidecar | W1 | `keel.context-memory` **delivered**；`keel.context` planned |
```

建议：

```
| context | 指令/时间/文件引用/harness 上下文 | `keel.context` + **`keel.context-memory`** + **`keel.memory`** | in-process / sidecar | W1 | `keel.context-memory` / `keel.memory` **delivered**；`keel.context` planned |
```

规则：`delivered` 行里加粗的 id 必须有 catalog entry 且状态是 delivered/partial
（`boldDeliveredIds`）；上面的 entry 已是 `delivered`，满足。

### §E 新增小节（放在 `keel.context-memory` 之后、`keel.plugin-market` 之前）

```markdown
### `keel.memory` — 记忆（HarnessAgent 语义）

- 工具：`keel_memory_memory` / `keel_memory_recall`（侧车本地名 `memory` / `recall`）
- 依赖：`node`（≥20）；本地磁盘（插件自己的数据目录，两份 NDJSON）
- 权限：`permissions.fs: ["plugin-data"]`；无 net / secrets
- 存储：`<datadir>/memory.ndjson`（agent 笔记，默认 2200 字符）与 `<datadir>/user.ndjson`
  （用户画像，默认 1375 字符）；数据目录 = `KEEL_MEMORY_DIR` ＞
  `<plugins root>/.data/keel.memory` ＞ `<cwd>/.data`
- 语义：一次 `memory` 调用 = add/patch/remove 或 ≤32 个操作的原子批量；`patch`/`remove`
  用 `old_text` 锁定唯一 span（0 次/多次 → 结构化错误 + `current_entries`，不写）；
  额度按**最终结果**校验，超额返回 `projected_usage` 与现库内容
- 安装：`POST /v1/plugins/install {"path":"<repo>/plugins/keel.memory"}`（与其它官方插件同一审批路径）
- 验证：README 的 initialize/list/add/patch/batch/recall 手测；`node --test
  plugins/keel.memory/test/*.test.mjs` 62 例（含歧义、超额、坏行、20 并发写、双进程写、
  重启延续、`SIGKILL` 后事实不丢）；`go run ./plugins/tools/verifypkg` 对该包 `OK`
```

（若主代理只想保留一句话，最短形态：`- 工具：`keel_memory_memory` / `keel_memory_recall`
（本地名 `memory`/`recall`）；fs=plugin-data；语义见 `plugins/keel.memory/README.md`。`）

### §E 开头引言（第 177-178 行）

现状说「三个插件都是 `kind: sidecar`…」；本包落地后应为**四个**（`keel.web-search`、
`keel.context-memory`、`keel.memory`、`keel.plugin-market`）。建议改为
「四个插件都是 `kind: sidecar`…」。

## 3. 不需要改的东西

- `plugins/keel.plugin-market/plugin.yaml`：不变（工具面仍是 search/info）。
- 包内静态索引 `plugins/keel.plugin-market/catalog.json` 是插件自身打包的副本：主代理若
  运行 `node scripts/plugin-catalog.mjs --write` 之外的同步脚本，才需要一并更新；
  `--check` 只校验 `plugins/keel.plugin-market/catalog.json`（根路径常量），不校验包内副本。
  本次未触碰这两处。
- `retiredIds`：无新增/退役 id。

## 4. 合入顺序建议

1. 先落 `plugins/keel.memory/`（本代理已完成，未提交）；
2. 再把上面 entry 合进 `plugins/keel.plugin-market/catalog.json`；
3. `node scripts/plugin-catalog.mjs --write` 生成 §H；
4. `node scripts/plugin-catalog.mjs --check` + `go run ./plugins/tools/verifypkg`；
5. 若同时合入 `keel-skills-official-plugin`，catalog 的 entry 数与 §H 一起重生成，
   避免两次 `--write` 互相覆盖。
