# keel.memory — 扩展面

`keel.memory` 是一个 `kind: sidecar`、`layer: provider` 插件。它提供两个模型工具
`memory` / `recall`（宿主发布名 `keel_memory_memory` / `keel_memory_recall`），不声明槽位、
不投 UI 贡献、不订阅 hook。

## 我能被怎么扩展

| 扩展点 | 形式 | 说明 |
|---|---|---|
| 数据目录 | `KEEL_MEMORY_DIR` | 显式覆盖；否则 `<plugins root>/.data/keel.memory`，再退到 `<cwd>/.data`。 |
| 记忆额度 | `KEEL_MEMORY_MAX_CHARS` | `memory`（agent 笔记）的字符预算，默认 2200；>65536 被夹到 65536。 |
| 用户额度 | `KEEL_MEMORY_USER_MAX_CHARS` | `user`（用户画像）的字符预算，默认 1375；同上。 |
| 存储后端 | `providers[].port: memory.store` | 同端口可换实现（例如未来的向量检索），工具名与参数形状不变。 |

槽位与贡献：

```json
"slots": [],
"contributes": []
```

## 调用示例

```json
{ "target": "memory", "action": "add", "content": "The release train leaves on Thursday", "tags": ["release"] }
{ "target": "memory", "action": "patch", "old_text": "staging-east", "content": "prod-west" }
{ "target": "memory", "operations": [{ "action": "remove", "old_text": "obsolete fact" }, { "action": "add", "content": "the replacement fact", "tags": ["current"] }] }
{ "query": "release", "tags": ["release"], "target": "all", "limit": 5 }
```

## 两个库的分工

- `target: memory` — agent 自己的笔记（环境事实、决定、约定的做法），默认 2200 字符；
- `target: user` — 用户是谁（偏好、背景、沟通习惯），默认 1375 字符。

两者各有独立日志文件与独立额度；`memory` 的 patch/remove 永远碰不到 `user` 的条目，反之亦然。

## 边界与限制

- 权限：`permissions.fs: ["plugin-data"]`，只写自己的两个日志；无 `net`、无 `secrets`。
- 存储格式是本插件自己的 NDJSON；坏行隔离并计数，不影响其余条目。
- 单条 content ≤65536 字符；一次批量 ≤32 个操作；召回上限 50 条。
- 批量的额度检查在**最终结果**上做：先 remove 再 add 的清理式调用不会被中间状态误拒。
- 不做向量/语义检索、不注入系统提示、不加密、不跨插件共享记忆（登记为后续能力）。
