# Evidence: keel-chat-markdown-streaming

## What was measured

The same fixture (`web/src/screens/chat-markdown-fixture.ts`) is rendered at
three streaming prefixes and once complete:

| prefix | what it is |
|---|---|
| `OPEN_FENCE_PREFIX` | the reply ends exactly on the opening fence line (`` ```ts ``, no newline) |
| `FENCE_PREFIX` | inside the open fence, after `const ready = true;` |
| `TABLE_PREFIX` | a half table, after the first body row |
| `FULL_PREFIX` | the completed reply (heading, hard-break paragraphs, table, fence, nested list, quote, long link, zh/en) |

`before` mounts the pre-change renderer (`web/src/screens/messages.tsx`
`AssistantText` at `b31015a3`: raw `TextView markdown` with only
`options.streaming`). `after` mounts the new `MessageResponse`. Both run on the
web test target with `platform: "web"`, `colorScheme: "dark"`.

The harness is `web/src/screens/message-markdown.harness.tsx`; the capture
template is `web/evidence/chat-markdown-streaming.template.tsx`. The run used:

```bash
sed 's#__REPORT_DIR__#<this directory>#g' \
  web/evidence/chat-markdown-streaming.template.tsx > \
  web/chat-markdown-evidence.test.tsx
cd web && nsh test --target web chat-markdown-evidence.test.tsx
cd web && nsh test --target tui chat-markdown-evidence.test.tsx
```

`shots/web/` are PNGs; `shots/tui/` are the terminal host's `nsh-tui-cells`
JSON (the same steps on the TUI target). The TUI directory keeps the four
frames that prove the text face: the first-fence frame before/after, the
completed reply and the streaming turn; the other frames are reproducible with
the command above.

## What the shots show

- `before-09-first-fence.png` / `after-09-first-fence.png`: before, the whole
  reply is an empty document at the first token of a fence; after, an empty
  code block and its streaming caret stay in place.
- `before-01-open-fence.png` / `after-01-open-fence.png`: the open fence's code
  stays byte-exact (no injected hard-break spaces); the caret sits at the end
  of the code.
- `before-02-half-table.png` / `after-02-half-table.png`: the recognized half
  table keeps its cells.
- `before-03-complete.png` / `after-03-complete.png`: single newlines stay two
  lines after the change (`第一行说明。` / `second line`); before they collapse
  into one paragraph. Tables, fence, nested list and quote render in both.
- `after-04-turn-streaming.png` / `after-05-turn-settled.png`: the production
  `TurnRow` path — reasoning folded to one live summary line while streaming,
  the answer in the same position, then the settled turn with its action line
  (the capture hovers the row, so `复制回答` is visible) and a full answer.
- `after-06-reasoning-folded.png` / `after-07-reasoning-expanded.png`: two
  reasoning segments; the first expands without opening the second.
- `after-08-code-copy.png`: hovering the fenced block shows the built-in
  `复制代码` action; the fixture test asserts the clipboard receives exactly
  `const ready = true;\nconsole.log(ready);`.

## Notes

- `nsh test` reports `Tokens(Tokens is not supported on this platform and is
  ignored` for the headless web host; the screenshots use the dark appearance
  and the TextView default typography, not the packaged app's theme file. The
  packaged `nsh run --target web` app is the place to check final token colors.
- macOS-native capture is a follow-up (`tasks.md` F5): this first slice ships
  web + TUI evidence so the PR can be reviewed without a signing/packaging
  round.
- No SSE/event or message-state assertion changes: the harness feeds the same
  `TurnView` / partial shape, and the existing conversation/realtime tests run
  unchanged.
