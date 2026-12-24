# Slice A evidence — keel-ai-elements-adoption (#604)

Script-generated bundle for Slice A (transcript rows, reasoning, tool work,
dividers, running glyph). Owner 2026-12-23 direction: pinned sg AI Elements
(`sg-v2.3.0`, commit `eaa9a674`) consumed as-is, no Keel paint/style overrides.

- change: `keel-ai-elements-adoption` · issue #604 · Slice A
- before: base `8d1056988` packaged web (Keel Collapsible/Spinner/Separator/Card rows)
- after: code `328d591e4` packaged web (sg Message*/Bubble*/Reasoning/Tool/Trace/Marker/TurnStatus)
- generator: `capture.mjs` (re-run: `node openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-a/capture.mjs --before …/before/Keel --after …/after/Keel --base-commit 8d1056988 --code-commit 328d591e4 --diff-base 8d1056988 --out <dir>`; `--recompute <report.json>` recomputes assertions/coverage from existing captures)
- outputs: `report.json` (facts + assertions + coverage), `report.html`, `coverage.json`, `shots/{before,after}/matrix/*.png`
- numbers: 212 captures (106 before + 106 after) · 91 assertions · 0 failed · UNCOVERED=0 · 10 changed files · `sourceDirtyAtCapture=[]` · package hashes before `50bca09b638abaf6…` / after `d72157aa32845245…`
- `s3-evidence-template --check --base 8d1056988 --head 328d591e4 --coverage coverage.json --dir <this dir>`: PASS (10 changed files, UNCOVERED=0, clean capture)

## Post-rebase note (branch head)

The capture above was taken at code commit `328d591e4` on base `8d1056988`
(sg pin `sg-v2.3.0` `eaa9a674`); `report.json`'s `codeCommit` / `baseCommit`
fields record that captured pair. Before opening the PR the branch was rebased
onto `origin/main` `6c6506602` — which moved the sg pin to `sg-v2.4.1`
(`aa85fcd`) and added board-embed and right-pane shell changes; the transcript
code files (`web/src/screens/messages.tsx`, `web/src/surfaces/mcp-app/index.tsx`,
`web/src/ui/solid-glass.ts`, `web/src/screens/message-markdown.test.tsx`,
`web/src/screens/conversation-i18n.tui.test.tsx`,
`web/src/screens/transcript-ai-elements.tui.test.tsx`,
`openspec/changes/keel-ai-elements-adoption/tasks.md`) are byte-identical to
the captured code commit — `git diff 328d591e4 56d047f65 --name-only -- <those
files>` is empty (only main's `board.embed.*` locale keys and its new shard
entries differ around our additions in `web/locales/*.json` and
`scripts/web-tests-shards.json`).
`git diff eaa9a674 aa85fcd -- third_party/nsh-solid-glass/src/sg/kit/ai.tsx`
shows the pin bump touches only `MessageHeader`/`MessageFooter` (adds a
`testID` prop), `AttachmentMedia`, `ModelSelector` and `Suggestion` — the
transcript components consumed here (`Message*`, `Bubble*`, `Reasoning`,
`Tool`, `Trace`, `Marker`, `TurnStatus`, `CodeBlock`) are unchanged.
Re-run at the rebased head:
`s3-evidence-template --check --base origin/main --head HEAD --coverage coverage.json --dir <this dir>`
PASS (10 changed files, UNCOVERED=0, clean capture); `nsh check` (web + kit);
focused TUI 81 passed / 0 failed; web target 16 passed / 0 failed.

## Matrix and states

Viewports 1440×900, 1280×900, 1024×900, 768×900, 390×844 × light/dark × zh;
en chrome states (`chat-tools-open-en`) at 1280/768 × light/dark; remaining
states (failed, running/guide, running tools open, streaming, settled after
streaming, MCP child, plugin child, compaction) at 1280/768 × light/dark × zh.

Screens: `chat-tools-folded`, `chat-tools-open`, `chat-weekly` (发布准备周报),
`chat-approval` (发布审批), `chat-stress-bottom` / `chat-stress-top` (1000 条消息),
`chat-empty` (空会话), `chat-failed` (生成发布说明), `chat-running-guide`
(会议纪要整理), `chat-running-tools-open`, `chat-streaming` (send + partial),
`chat-sent-settled` (send settled), `chat-mcp-child` (天气面板), `chat-plugin-child`
(插件渲染, `?plugins=1`), `chat-compact` (仅压缩记录), `chat-tools-open-en`.

## Non-vacuous assertions (DOM/text/geometry — no visual PASS claimed)

1. **sg structure present in after** — `msg-user-*`, `bubble-user-*`,
   `msg-assistant-*`, `actions-*` roots on every transcript screen;
   `activity-group-<segment>` on the sg Trace trigger;
   `tool-family-<group>-<family>` on the sg Trace family trigger;
   `tool-<id>` on each sg Tool trigger; `reasoning-*` testID on the sg
   Reasoning trigger (role=button, 思考过程); before has none of these
   (`msg-user=0 bubble=0`, reasoning testID sat on the old Collapsible panel).
2. **Before/after press changes** — group folded default preserved (`探索`
   hidden in both); group → open shows family trace; family → open shows 3
   `Tool health.check` triggers; tool → open reveals localized `参数`/`结果`,
   the result text `status=ok version=0.1.0 p95=42ms` in sg CodeBlock, and 3
   copy buttons (before had 1 × 复制; after 3 = user copy + input/output).
3. **zh ≠ en** — after `chat-tools-open(-en)` at 1280/768 × light/dark:
   `lang=zh-CN` vs `en`; `完成/失败/参数/结果` vs `Done/Failed/Arguments/Result`;
   en contains no Chinese tool words; pixels differ.
4. **light ≠ dark** — 51/51 screen×viewport pairs differ in luminance and
   pixels in after; before/after pairs differ for all 14 transcript screens at
   1280 dark zh; `chat-empty` (welcome, Slice B untouched) is pixel-identical.
5. **#601 running indicator** — visible in before and after for running/guide
   and streaming; after the sg TurnStatus node carries `role=status` and
   `aria-label=运行中`; elapsed copy `工作中 N 秒` kept; hidden in waiting,
   failed, settled states; `chat-sent-settled` shows indicator=false.
6. **Tool running/done** — unfinished tool call prints `运行中`, finished
   `完成` (sg Tool `statusLabels` from new locale keys); `denied` is never
   emitted by ChatView.
7. **Plugin/MCP child** — plugin-rendered tool visible without a second press
   (group defaultOpen, `expanded=true`, `发布次数`/`128`); MCP tool open shows
   the app slot (`连接中`, `ui://weather/dashboard`) plus the text result.
8. **Compaction divider** — `上下文已压缩` + note kept in sg Marker.
9. **1000-message window** — mounted `msg-*` rows 30/30/27/24/21 at
   1440/1280/1024/768/390 (≤64); no horizontal overflow at any viewport, and
   none at 390 for every screen.
10. **Coverage** — `sourceDirtyAtCapture=[]`; 10 changed files, UNCOVERED=0;
    `s3-evidence-template --check` PASS.

## Owner as-is rule and decisions

- **No sg paint overrides**: `screens/messages.tsx` imports sg components from
  `../ui/solid-glass` and passes only data/layout-lean props. `sg-no-style-override`
  scans only kit modules; a screen-level review confirmed no `style`/`class` paint
  on sg elements (only layout-only wrappers at call sites, listed below).
  `kit-imports`, `solid-glass-imports`, `kit-disposition`, `ui-doctrine-lint`
  (baseline 587, 0 new) are green.
- **WorkActivityRail decision: dropped the rail, kept layout-only column.**
  The old 2px brand rail was a Keel decoration; pinned sg `Reasoning` carries
  its own 2px left-border body and sg `Trace`/`Tool` are quiet-surface panes,
  so a second rail would paint a Keel ornament over sg's visual. The component
  now only provides the row column (`gap`, `paddingLeft`, flex 1) — no paint.
- **Layout-only wrappers** at the call sites: `UserInputRow` outer
  `View paddingVertical`; `AttachmentRow` container above the bubble inside
  `MessageContent align="end"`; `ActionLine` outer `View` (width 100%, height
  32, opacity/pointerEvents reveal, testID); assistant `Message align="start"`
  + `MessageContent` (sg `MessageContent` takes `testID`); `MessageFooter ghost`
  row inside that wrapper; `WorkActivityRail` column.
- **Accepted deltas** (recorded in `report.json.residuals`):
  - `Tool` renders input then output then children (sg order; Keel was result-first).
  - `ToolRow` waiting text is a child after the MCP slot (sg Tool has no waiting face).
  - sg places `testID` on the disclosure trigger line: `activity-group-<seg>`,
    `tool-<id>` and new `tool-family-<group>-<family>` all sit on the sg line;
    tests press by accessible label or by `id` (the id is on the pressable line).
  - `Reasoning`: title is the short localized `推理`/`Reasoning` (streaming:
    `正在思考`/`Thinking`), the detail line is `durationLabel` =
    `思考 · 持续了 N 秒` / `Thought · Ns` from `conversation.thinking.*` (no sg
    English `formatDuration`), `duration` omitted; streaming description is the
    last thinking line.
  - Assistant header: sg `MessageAvatar icon="sparkles"` (sg maps `spark`→`sparkles`,
    identical glyph) + `MessageHeader name="Keel" detail="#N" icon="sparkles" ghost`
    (no height prop on sg header — layout lean).
  - User bubble: `BubbleContent variant="secondary"` (sg's clear-glass pane) with
    `nsh/base TextView` inside — no Keel paint.
  - sg `CodeBlock` has no syntax highlighting; tool input/output are plain mono
    CodeBlocks with sg copy (labels localized via `copyLabel`/`copiedLabel`).
  - A parked approval leaves an unfinished tool call at sg `running` (sg has no
    paused status); group/family Trace status is `pending` while waiting so no
    spinner shows on the fold line.
  - `McpAppSlot` `Unsupported` now reads catalogue title/documentUrl as reactive
    getters (sg Trace/Tool mount their body lazily; the catalogue fetch lands
    after mount) — same rendered text as before, pinned by App.tui.test.tsx
    "MCP app 结果".
  - A11y delta: the #601 running indicator moved from a `progressbar` labelled
    加载中 to sg `TurnStatus` `role=status` labelled 运行中 (elapsed/visibility
    assertions kept; only the a11y node selector in `message-markdown.test.tsx`
    changed).
  - Locale keys added: `conversation.tool.status.running/done/failed/denied` and
    `conversation.thinking.title` in zh-CN + en.

## Selector moves (PR list)

Kept ids: `conversation-list`, `conversation-viewport`, `composer-dock`, all
`composer-*`, `approval-*`, `conversation-welcome*`, `turn-error-*`,
`conversation-offline`, `session-frozen-*`, `frozen-queue`, `attachment-*`,
`turn-running-indicator`.
- `reasoning-<turn>-<segment>`: moved from the old `Collapsible` panel to the sg
  `Reasoning` trigger line (still `id:reasoning-…`; tests press the id).
- `activity-group-<segment>`: moved from a wrapping `View` to the sg `Trace`
  trigger line (still `id:activity-group-…`).
- New ids: `msg-user-<requestId>`, `bubble-user-<requestId>`,
  `actions-user-<requestId>`, `msg-assistant-<turnId>`,
  `msg-assistant-content-<turnId>`, `actions-<turnId>`,
  `tool-family-<segment>-<family>`, `tool-<toolCallId>` (on sg `Tool` trigger;
  sg `Tool` previously had no testID in Keel's row).
- `message-markdown.test.tsx`: reasoning press changed from `text:/正在思考/` to
  `id:reasoning-harness-turn-segment-a/b` (sg title is above the duration
  detail); assertions for `推理` + `思考 · 持续了 2 秒` added.
- `conversation-i18n.tui.test.tsx`: added sg Tool status words, localized
  CodeBlock copy labels, and `label:Tool health.check >> nth=0` press.
- New `transcript-ai-elements.tui.test.tsx` pins sg structure, copy behavior,
  compaction marker and footer copy.

## Residuals / unreachable

- **Vision limitation (honest)**: this environment's vision model receives only
  a text description of a screenshot (no pixels). No visual PASS is claimed;
  every assertion in this bundle is DOM/text/geometry/luminance based. The 212
  screenshots are in `shots/` for human/vision review.
- **`chat-offline` declared unreachable in this capture**: `OfflineBanner`
  renders only when `store.mode()==='offline'` inside an authenticated open
  conversation; the static packaged build has no service to go offline from,
  and a non-fixture boot lands on the login gate (无法连接 Keel 服务) with no
  conversation shell. Declared rather than faked.
- **Tool `denied`**: ChatView never emits it (per design); the word stays
  localized in `statusLabels`.
- Native macOS evidence not captured (TUI + packed web only; Slice D owns it if
  a target is available).
- Before/after uses the packaged web build served by a local static server; the
  `chat-streaming` state is captured from a real send (`Input.insertText` +
  click send) with wall clock frozen only for relative timestamps.
