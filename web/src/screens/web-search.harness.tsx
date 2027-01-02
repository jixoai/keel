// Test/evidence harness for provider-native web search blocks and citations
// (issue #777 point 3). It mounts the production `TurnRow` over a `TurnView`
// produced by the production `ConversationProjection`, so the wire payload
// (`webSearch` content block + text-block citations, including `replay` and
// provider encrypted tokens that must never render) is read through the same
// parser and projection the app uses. `web-search-notice` mirrors the flash
// the renderer raises when opening a source fails.
//
// Launch parameters (`host.params`):
//   scenario  search | multi | error | plain | dropped | citations | nonopenable
import { host, mount, Text, View } from "nsh";
import { ConversationProjection } from "../../../packages/chat-surface/src/index";
import type { WireEvent } from "../../../packages/chat-surface/src/index";
import type { TurnView } from "../data/contract";
import { store } from "../data/store";
import { createChatViewRuntime, setChatViewRuntime } from "../embed/runtime";
import { restoreAppearance } from "../ui/appearance";
import { color, space } from "../ui/kit";
import { restoreLocale } from "../ui/locale";
import { TurnRow } from "./messages";

const params = (host.params ?? {}) as { scenario?: string };
void restoreAppearance();
void restoreLocale();
store.skipBootForTest();
store.route.set("workspace");
store.activeId.set("harness-session");
store.notice.set(null);
setChatViewRuntime(createChatViewRuntime({}));

const scenario = (): string => String(params.scenario ?? "search");

const T0 = 1_700_000_000_000;
const CITATIONS = [
  {
    type: "web_search_result_location",
    url: "https://example.test/keel",
    title: "Keel Runtime",
    citedText: "stateless runtime",
    encryptedIndex: "CITATION-ENCRYPTED-SENTINEL",
  },
  {
    type: "web_search_result_location",
    url: "https://example.test/search",
    title: "Keel Search",
    citedText: "search results",
  },
  {
    type: "web_search_result_location",
    url: "https://docs.example.test/guide",
    title: "Keel Guide",
    citedText: "guide",
  },
];
const SEARCH_BLOCK = {
  type: "webSearch",
  provider: "anthropic",
  queries: ["keel runtime", "keel web search"],
  results: [
    {
      url: "https://example.test/keel",
      title: "Keel Runtime",
      pageAge: "2 days",
      encryptedContent: "ENCRYPTED-CONTENT-SENTINEL",
      content: "Keel is a stateless runtime.",
    },
    {
      url: "https://example.test/search",
      title: "Keel Search",
      pageAge: "1 week",
    },
  ],
  replay: [
    { type: "server_tool_use", id: "REPLAY-TOOL-SENTINEL", name: "web_search", input: { query: "keel runtime" } },
    { type: "web_search_tool_result", content: "REPLAY-RESULT-SENTINEL" },
  ],
};

const userEvent = (seq: number): WireEvent => ({
  seq,
  kind: "user.message",
  payload: { text: "查一下 Keel 运行时", requestId: "harness-input", delivery: "queue", timestamp: T0 },
});
const assistantEvent = (seq: number, content: unknown[]): WireEvent => ({
  seq,
  kind: "assistant.message",
  payload: { role: "assistant", content, inputSeqs: [1], timestamp: T0 + 6_000, stopReason: "end_turn" },
});
const runFinished = (seq: number): WireEvent => ({
  seq,
  kind: "run.finished",
  payload: { stopReason: "done", turns: 1, tokensIn: 10, tokensOut: 5, durationMs: 6_000, timestamp: T0 + 6_000 },
});

function events(): WireEvent[] {
  switch (scenario()) {
    case "search":
      return [
        userEvent(1),
        assistantEvent(2, [{ type: "text", text: "Keel 是无状态运行时。", citations: CITATIONS }, SEARCH_BLOCK]),
        runFinished(3),
      ];
    case "multi":
      return [
        userEvent(1),
        assistantEvent(2, [
          { type: "text", text: "两次搜索的答案。", citations: [{ url: "https://example.test/keel", title: "Keel Runtime" }] },
          SEARCH_BLOCK,
          {
            type: "webSearch",
            provider: "openai",
            queries: ["second query"],
            results: [{ url: "https://second.example.test/page", title: "Second Source", pageAge: "3 hours" }],
          },
        ]),
        runFinished(3),
      ];
    case "error":
      return [
        userEvent(1),
        assistantEvent(2, [
          { type: "text", text: "搜索额度用完了，无法查证。" },
          { type: "webSearch", provider: "anthropic", queries: ["keel runtime"], error: "max_uses_exceeded" },
        ]),
        runFinished(3),
      ];
    case "dropped":
      return [
        userEvent(1),
        assistantEvent(2, [
          { type: "text", text: "答案仍然在。" },
          { type: "webSearch", provider: "openai", queries: ["dropped query"], results: [] },
        ]),
        runFinished(3),
      ];
    case "citations":
      return [
        userEvent(1),
        assistantEvent(2, [{ type: "text", text: "引用回答。", citations: CITATIONS }]),
        runFinished(3),
      ];
    case "nonopenable":
      return [
        userEvent(1),
        assistantEvent(2, [
          { type: "text", text: "协议检查。" },
          {
            type: "webSearch",
            queries: ["scheme"],
            results: [
              { url: "mailto:team@example.test", title: "邮件来源" },
              { url: "https://example.test/ok", title: "正常链接" },
            ],
          },
        ]),
        runFinished(3),
      ];
    case "plain":
    default:
      return [userEvent(1), assistantEvent(2, [{ type: "text", text: "普通回答，没有搜索。" }]), runFinished(3)];
  }
}

const mountedTurn = (() => {
  const projection = new ConversationProjection({ sessionId: "harness-session", windowTurns: 0 });
  projection.applyMany(events());
  return projection.view().turns[0]!;
})();

function Harness() {
  return (
    <View style={{ flex: 1, backgroundColor: color.background, padding: space.xl }}>
      <TurnRow
        turn={() => mountedTurn}
        sessionId={() => "harness-session"}
        attachmentsFor={() => undefined}
        partialText={() => undefined}
        isLastRunning={() => false}
        waiting={() => false}
        isLast={() => true}
        now={() => T0 + 6_000}
      />
      <Text testID="web-search-notice">{store.notice()?.text ?? ""}</Text>
    </View>
  );
}

mount(Harness);
