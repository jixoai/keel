// Evidence capture template for change keel-chat-markdown-streaming.
//
// It is NOT a discovered test (its name ends .template.tsx). The evidence run
// copies it to `web/chat-markdown-evidence.test.tsx`, replaces __REPORT_DIR__
// with the change's evidence directory, and runs:
//
//   cd web && nsh test --target web chat-markdown-evidence.test.tsx
//
// The same prefix lengths are captured for the pre-change renderer (`legacy`)
// and the new one (`response`): an open fence, a half table, and the completed
// reply. The last shots are the real TurnRow with a scripted partial.
//
// The fixture is inlined here (the harness reads the canonical copy in
// src/screens/chat-markdown-fixture.ts) so this template is a standalone file
// for `nsh check`; the strings must stay identical.
import { open, test } from "nsh/test";

const OUT = "__REPORT_DIR__/shots";

const RICH = `## 发布检查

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

const OPEN_FENCE_PREFIX = RICH.indexOf("```ts") + "```ts".length;
const FENCE_PREFIX = RICH.indexOf("console.log") + "console".length;
const TABLE_PREFIX = RICH.indexOf("| 签名") + "| 签名".length;
const FULL_PREFIX = RICH.length;

const harness = (params: Record<string, unknown>) =>
  open("./src/screens/message-markdown.harness.tsx", {
    width: 760,
    platform: "web",
    colorScheme: "dark",
    host: { params },
  });

const shot = async (app: { screenshot: (path?: string | null) => Promise<Uint8Array> }, name: string) => {
  const probe = await app.screenshot();
  const png = probe[0] === 0x89 && probe[1] === 0x50;
  await app.screenshot(`${OUT}/${png ? "web" : "tui"}/${name}.${png ? "png" : "json"}`);
};

test("chat markdown streaming evidence", async () => {  for (const [variant, scenario] of [
    ["before", "legacy"],
    ["after", "response"],
  ] as const) {
    const bare = await harness({ scenario, chars: OPEN_FENCE_PREFIX, streaming: true });
    // The pre-change renderer has no block here; the new one has an empty code
    // block and the caret. Wait for the paragraph before the fence either way.
    await bare.waitFor("text:/第一行说明/");
    await shot(bare, `${variant}-00-bare-fence`);

    // A message whose first token is the opening fence: the frame where the
    // pre-change document is empty as a whole.
    const firstFence = await harness({ scenario, text: "```ts", chars: 5, streaming: true });
    await firstFence.wait(120);
    await shot(firstFence, `${variant}-09-first-fence`);

    const fence = await harness({ scenario, chars: FENCE_PREFIX, streaming: true });
    await fence.waitFor("text:/const ready/");
    await shot(fence, `${variant}-01-open-fence`);

    const table = await harness({ scenario, chars: TABLE_PREFIX, streaming: true });
    await table.waitFor("text:/签名/");
    await shot(table, `${variant}-02-half-table`);

    const full = await harness({ scenario, chars: FULL_PREFIX, streaming: false });
    await full.waitFor("text:/嵌套列表/");
    await shot(full, `${variant}-03-complete`);
  }

  const copyable = await harness({ scenario: "response", chars: FULL_PREFIX, streaming: false });
  await copyable.hover("text:/const ready/");
  // The action row is pointer-only chrome: the terminal cells show the code
  // without it.
  if (copyable.shows("label:复制代码")) {
    await copyable.waitFor("label:复制代码");
    await shot(copyable, "after-08-code-copy");
  }

  const streamingTurn = await harness({ scenario: "turn", chars: FENCE_PREFIX, streaming: true });
  await streamingTurn.waitFor("text:/工作中/");
  await shot(streamingTurn, "after-04-turn-streaming");

  const settledTurn = await harness({ scenario: "turn", chars: FULL_PREFIX, streaming: false });
  await settledTurn.waitFor("text:/复制回答/");
  // The turn's action line is pointer-only chrome on the web: hover the row so
  // the settled shot actually shows `复制回答`, not just holds it at opacity 0.
  await settledTurn.hover("text:/嵌套列表/");
  await settledTurn.waitFor("label:复制回答");
  await shot(settledTurn, "after-05-turn-settled");

  const reasoning = await harness({ scenario: "reasoning", streaming: true });
  await reasoning.waitFor("text:/正在思考/");
  await shot(reasoning, "after-06-reasoning-folded");
  await reasoning.press("text:/正在思考/");
  await reasoning.waitFor("text:/先检查发布清单/");
  await shot(reasoning, "after-07-reasoning-expanded");
}, 180_000);
