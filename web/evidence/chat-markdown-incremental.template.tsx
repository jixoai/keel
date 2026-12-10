// Evidence capture template for change keel-chat-markdown-incremental (issue
// #117). It is NOT a discovered test (its name ends `.template.tsx`): the
// evidence run copies it to `web/chat-markdown-incremental.test.tsx`, replaces
// __REPORT_DIR__, and runs
//
//   cd web && nsh test --target web chat-markdown-incremental.test.tsx
//
// Every shot renders the production `TurnRow` (via the existing harness, which
// mounts the real `messages.tsx` / `message-markdown.tsx`) on the canonical
// fixture (`src/screens/chat-markdown-fixture.ts`), at 390 and 1280.
//
// `before` is the frame text the v0.12.0 transport handed the renderer: the
// newest SSE delta alone (`目`, `sh` — the exact fragments captured from the
// old build at 390). `after` is the frame text the fixed transport hands it:
// the whole reply so far. Same component, same fixture, same prefix position;
// only the transport's frame content differs.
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

const TABLE_PREFIX = RICH.indexOf("| 签名") + "| 签名".length;
const FENCE_PREFIX = RICH.indexOf("console.log") + "console".length;

const harness = (params: Record<string, unknown>, width: number) =>
  open("./src/screens/message-markdown.harness.tsx", {
    width,
    platform: "web",
    colorScheme: "dark",
    host: { params },
  });

const shot = async (app: { screenshot: (path?: string | null) => Promise<Uint8Array> }, name: string) => {
  const probe = await app.screenshot();
  const png = probe[0] === 0x89 && probe[1] === 0x50;
  await app.screenshot(`${OUT}/${png ? "web" : "tui"}/${name}.${png ? "png" : "json"}`);
};

test("markdown incremental frames at 390 and 1280", async () => {
  for (const width of [390, 1280]) {
    // The old transport's frame: only the newest delta is the document.
    const before = await harness({ scenario: "turn", text: "目", chars: 1, streaming: true }, width);
    await before.waitFor("text:/工作中/");
    await shot(before, `${width}-before-delta`);
    const beforeLong = await harness({ scenario: "turn", text: "sh", chars: 2, streaming: true }, width);
    await beforeLong.waitFor("text:/工作中/");
    await shot(beforeLong, `${width}-before-delta-2`);

    // The fixed transport's frame at the same position: the reply so far.
    const after = await harness(
      { scenario: "turn", text: RICH.slice(0, TABLE_PREFIX), chars: TABLE_PREFIX, streaming: true },
      width,
    );
    await after.waitFor("text:/签名/");
    await shot(after, `${width}-after-accumulated-table`);

    // An open fence: earlier blocks stay above the code block being typed.
    const fence = await harness(
      { scenario: "turn", text: RICH.slice(0, FENCE_PREFIX), chars: FENCE_PREFIX, streaming: true },
      width,
    );
    await fence.waitFor("text:/const ready/");
    await shot(fence, `${width}-after-open-fence`);

    // Completed: the same component with the committed text.
    const done = await harness({ scenario: "turn", chars: RICH.length, streaming: false }, width);
    await done.waitFor("text:/嵌套列表/");
    await shot(done, `${width}-after-complete`);
  }
}, 240_000);
