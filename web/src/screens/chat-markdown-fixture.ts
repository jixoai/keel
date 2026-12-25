// The streaming fixture for change keel-chat-markdown-streaming: one reply
// that exercises every structure the issue names (heading, single newlines,
// table, fence, nested list, quote, long link, mixed zh/en). The same string
// feeds the tests and the evidence harness, so its prefixes are the exact
// frames the screenshots use.
export const RICH = `## 发布检查

第一行说明。
second line

| 项目 | 状态 |
|---|---|
| 构建 | 通过 |
| 签名 | 待定 |

\`\`\`ts
const ready = true;
console.log(ready);
\`\`\`

- 中文与 English 混排
  - 嵌套列表
  - 第二项

> 引用一行

见 [文档](https://example.com/docs)。`;

/** The prefix that ends exactly on the opening fence line (no newline yet):
 * the frame where the pre-change renderer loses its whole document. */
export const OPEN_FENCE_PREFIX = RICH.indexOf("```ts") + "```ts".length;

/** A prefix length inside the open fence (before the closing fence). */
export const FENCE_PREFIX = RICH.indexOf("console.log") + "console".length;

/** A prefix length just after the table's first body row. */
export const TABLE_PREFIX = RICH.indexOf("| 签名") + "| 签名".length;

/** A prefix length at the completed reply. */
export const FULL_PREFIX = RICH.length;
