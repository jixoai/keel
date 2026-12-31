// Evidence/test harness for the chat Markdown surface (change
// keel-chat-markdown-streaming). It renders the production components, not a
// copy: `response` = MessageResponse, `reasoning` = two ReasoningBlocks,
// `turn` = the real TurnRow with a scripted partial.
//
// Launch parameters (`host.params`):
//   scenario  response | legacy | reasoning | turn | transition | running
//   chars     how many characters of the fixture have arrived
//   streaming true while the partial is still arriving
//   phase     running scenario: before|streaming|tools|waiting|completed|completed-two|interrupted|failed
//   elapsedMs running scenario clock offset (default 6400)
import { host, mount, signal, View } from "nsh";
import { TextView } from "nsh/base";
import { ConversationProjection } from "../../../packages/chat-surface/src/index";
import type { WireEvent } from "../../../packages/chat-surface/src/index";
import type { TurnView } from "../data/contract";
import { restoreAppearance } from "../ui/appearance";
import { restoreLocale } from "../ui/locale";
import { MessageResponse } from "./message-markdown";
import { ReasoningBlock, TurnRow } from "./messages";
import { RICH } from "./chat-markdown-fixture";
import { Button, color, space } from "../ui/kit";

const params = (host.params ?? {}) as {
  scenario?: string;
  chars?: number | string;
  streaming?: boolean | string;
  text?: string;
  /** `running` scenario phase: before-text|streaming|tools|waiting|completed|interrupted|failed. */
  phase?: string;
  /** `running` scenario's elapsed clock (ms after the segment's start). */
  elapsedMs?: number | string;
};

void restoreAppearance();
void restoreLocale();
const scenario = (): string => String(params.scenario ?? "response");
const streaming = (): boolean => params.streaming === true || params.streaming === "true";
const source = (): string => params.text ?? RICH;
const chars = (): number => {
  const value = Number(params.chars ?? source().length);
  return Number.isFinite(value) ? Math.max(0, Math.min(source().length, value)) : source().length;
};
const partial = (): string => source().slice(0, chars());

function ResponseHarness() {
  return (
    <View style={{ flex: 1, padding: space.xl }}>
      <MessageResponse text={partial()} streaming={streaming()} />
    </View>
  );
}

/** The pre-change renderer (main at b31015a3): raw `TextView` markdown, no
 * chat normalization, no code action. The evidence run screenshots this and
 * `ResponseHarness` at the same prefixes. */
function LegacyResponseHarness() {
  return (
    <View style={{ flex: 1, padding: space.xl }}>
      <TextView markdown={partial()} options={{ streaming: streaming() }} />
    </View>
  );
}

function ReasoningHarness() {
  return (
    <View style={{ flex: 1, padding: space.xl, gap: space.md }}>
      <ReasoningBlock
        turnId="harness-turn"
        segmentId="segment-a"
        text={"先检查发布清单。\n再确认验收与剩余项。"}
        running={streaming()}
        durationMs={6400}
      />
      <ReasoningBlock
        turnId="harness-turn"
        segmentId="segment-b"
        text={"第二段思考。\n只属于第二个工作段。"}
        running={false}
        durationMs={2400}
      />
    </View>
  );
}

function TurnHarness() {
  const live = streaming();
  const startedAt = Date.now() - 6400;
  const turn = signal<TurnView>({
    turnId: "harness-turn",
    ordinal: 1,
    origin: "user_prompt",
    status: live ? "running" : "completed",
    visibleInputs: [
      {
        seq: 1,
        requestId: "harness-input",
        text: "请给我一份发布检查清单",
        delivery: "queue",
        createdAt: startedAt,
      },
    ],
    workSegments: [
      {
        segmentId: "segment-a",
        startedAt,
        endedAt: live ? undefined : startedAt + 6400,
        toolCalls: [],
        assistantThinking: "先检查发布清单。\n再确认验收与剩余项。",
        assistantText: live ? undefined : RICH,
      },
    ],
    assistantOutput: live ? undefined : RICH,
    postTurnEvents: [],
  });
  const preview = signal<string | undefined>(live ? partial() : undefined);
  return (
    <View style={{ flex: 1 }}>
      <TurnRow
        turn={() => turn()}
        sessionId={() => "harness-session"}
        attachmentsFor={() => undefined}
        partialText={() => preview()}
        isLastRunning={() => live}
        waiting={() => false}
        isLast={() => true}
        now={() => startedAt + 6400}
      />
    </View>
  );
}

/** One app state that moves from a live partial to the committed answer, so a
 * test can assert the swap itself: the partial disappears, the committed text
 * appears in the same `TurnRow`, and no second answer row is added. */
function TransitionHarness() {
  const live = signal(true);
  const startedAt = Date.now() - 6400;
  const turn = (): TurnView => ({
    turnId: "harness-turn",
    ordinal: 1,
    origin: "user_prompt",
    status: live() ? "running" : "completed",
    visibleInputs: [
      {
        seq: 1,
        requestId: "harness-input",
        text: "请给我一份发布检查清单",
        delivery: "queue",
        createdAt: startedAt,
      },
    ],
    workSegments: [
      {
        segmentId: "segment-a",
        startedAt,
        endedAt: live() ? undefined : startedAt + 6400,
        toolCalls: [],
        assistantThinking: "先检查发布清单。\n再确认验收与剩余项。",
        assistantText: live() ? undefined : RICH,
      },
    ],
    assistantOutput: live() ? undefined : RICH,
    postTurnEvents: [],
  });
  return (
    <View style={{ flex: 1 }}>
      <TurnRow
        turn={turn}
        sessionId={() => "harness-session"}
        attachmentsFor={() => undefined}
        partialText={() => (live() ? partial() : undefined)}
        isLastRunning={() => live()}
        waiting={() => false}
        isLast={() => true}
        now={() => startedAt + 6400}
      />
      {/* The test's own commit trigger: the same app state flips the partial
          off and the committed text on, instead of opening two apps. */}
      <Button testID="commit-answer" label="提交回答" onPress={() => live.set(false)} />
    </View>
  );
}

/** The running-turn loading indicator states (§#601). One TurnRow moves
 * through the phases the bottom action row must cover:
 *
 *   before     running, no text/thinking/tool yet (等待第一个字)
 *   streaming  running, a streaming partial is on screen
 *   tools      running, with committed thinking and a tool call in flight
 *   waiting    running, but the conversation is parked on an approval
 *   completed / interrupted / failed  settled turns
 *
 * The fixture is the REAL ledger shape the producer emits: the user input is
 * stamped at commit (T0), the assistant message at its MessageEnd commit
 * (T0 + Δ, after the model thought), and a tool result at the end of its
 * measured execution (T0 + Δ + ε with durationMs ε). It is projected through
 * the production conversation projection, so the timeline labels are read
 * from the same `TurnView` a live shell renders, never invented here. */
function RunningHarness() {
  const phase = () => String(params.phase ?? "before");
  const elapsed = () => {
    const value = Number(params.elapsedMs ?? 6_400);
    return Number.isFinite(value) && value >= 0 ? value : 6_400;
  };
  const mountedAt = Date.now();
  const t0 = mountedAt - 12_000;
  const thinking = "先检查发布清单。\n再确认验收与剩余项。";
  /** The one paragraph the streaming-committed phase commits and replays. */
  const ANSWER_TEXT = "我来把这条视频交给 video-knowledge-miner，让它按 skill 中的 S1–S7 流程处理。";
  const userEvent = (seq: number, timestamp: number, delivery = "queue"): WireEvent => ({
    seq,
    kind: "user.message",
    payload: { text: "请给我一份发布检查清单", requestId: "harness-input", delivery, timestamp },
  });
  const assistantEvent = (
    seq: number,
    timestamp: number,
    opts: {
      text?: string;
      thinking?: string;
      toolCallId?: string;
      inputSeqs: number[];
      stopReason?: string;
      errorMessage?: string;
    },
  ): WireEvent => {
    const content: unknown[] = [];
    if (opts.thinking !== undefined) content.push({ type: "thinking", thinking: opts.thinking });
    if (opts.text !== undefined) content.push({ type: "text", text: opts.text });
    if (opts.toolCallId !== undefined) {
      content.push({ type: "toolCall", id: opts.toolCallId, name: "echo", arguments: {} });
    }
    const payload: Record<string, unknown> = {
      role: "assistant",
      content,
      inputSeqs: opts.inputSeqs,
      timestamp,
    };
    if (opts.stopReason !== undefined) payload.stopReason = opts.stopReason;
    if (opts.errorMessage !== undefined) payload.errorMessage = opts.errorMessage;
    return { seq, kind: "assistant.message", payload };
  };
  const toolResultEvent = (seq: number, timestamp: number, durationMs: number): WireEvent => ({
    seq,
    kind: "tool.result",
    payload: {
      role: "toolResult",
      toolCallId: "harness-call",
      toolName: "echo",
      content: [{ type: "text", text: "ok" }],
      isError: false,
      durationMs,
      timestamp,
    },
  });
  const runFinishedEvent = (seq: number, timestamp: number, stopReason: string, durationMs: number): WireEvent => ({
    seq,
    kind: "run.finished",
    payload: { stopReason, turns: 1, tokensIn: 10, tokensOut: 5, durationMs, timestamp },
  });
  const events = (): WireEvent[] => {
    switch (phase()) {
      case "before":
        return [userEvent(1, t0)];
      case "streaming":
        // The model already committed its thinking (T0+Δ); the answer text is
        // still arriving as the host's partial preview.
        return [userEvent(1, t0), assistantEvent(2, t0 + 2_000, { thinking, inputSeqs: [1] })];
      case "streaming-committed":
        // Owner #759: the server's resume snapshot replayed the text of an
        // already-committed assistant.message as the live partial preview.
        // The turn therefore carries BOTH the committed segment text and a
        // partial equal to it, with a tool card in the same step; the
        // transcript must render the paragraph once and one copy action.
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 2_000, { thinking, toolCallId: "harness-call", inputSeqs: [1] }),
          toolResultEvent(3, t0 + 2_600, 600),
          assistantEvent(4, t0 + 3_000, { text: ANSWER_TEXT, inputSeqs: [1] }),
        ];
      case "streaming-extend":
        // The live partial continues a committed segment's text on the same
        // turn (a live step following a committed step): only the streaming
        // preview renders; the committed prefix is not painted a second time.
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 2_000, { thinking, text: ANSWER_TEXT, inputSeqs: [1] }),
        ];
      case "streaming-prefix":
        // Review P1-1: a partial that is only a STRICT PREFIX of the committed
        // text (a new step's first tokens sharing the old prefix) must not
        // replace the longer committed paragraph: the committed body renders
        // and the partial is hidden.
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 2_000, { thinking, text: ANSWER_TEXT, inputSeqs: [1] }),
        ];
      case "tools":
        // Δ=2000ms of thinking/latency, then a 600ms tool execution: the tool
        // result lands at T0+Δ+ε and its measured start is T0+Δ.
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 2_000, { thinking, toolCallId: "harness-call", inputSeqs: [1] }),
          toolResultEvent(3, t0 + 2_600, 600),
        ];
      case "waiting":
        return [userEvent(1, t0), assistantEvent(2, t0 + 2_000, { thinking, inputSeqs: [1] })];
      case "completed":
        // One tool round: input T0, tool call assistant T0+2s, tool result
        // T0+2.6s (durationMs 600 -> start T0+2s), final answer T0+6.4s.
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 2_000, { thinking, toolCallId: "harness-call", inputSeqs: [1] }),
          toolResultEvent(3, t0 + 2_600, 600),
          assistantEvent(4, t0 + 6_400, { text: RICH, inputSeqs: [1], stopReason: "end_turn" }),
          runFinishedEvent(5, t0 + 6_400, "done", 6_400),
        ];
      case "completed-two": {
        // Two work segments (a guide opened the second one): the first runs a
        // 4.5s tool (result at T0+6s, so its segment spans 6s), then a guide
        // committed at T0+7s opens segment two, answered at T0+12s.
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 1_000, { thinking, toolCallId: "harness-call", inputSeqs: [1] }),
          toolResultEvent(3, t0 + 6_000, 4_500),
          userEvent(4, t0 + 7_000, "guide"),
          assistantEvent(5, t0 + 12_000, {
            thinking: "第二段思考。",
            text: "第二段回答。",
            inputSeqs: [1, 4],
            stopReason: "end_turn",
          }),
          runFinishedEvent(6, t0 + 12_000, "done", 12_000),
        ];
      }
      case "interrupted":
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 2_000, { thinking, inputSeqs: [1], stopReason: "aborted" }),
          runFinishedEvent(3, t0 + 2_000, "cancelled", 2_000),
        ];
      case "failed":
        return [
          userEvent(1, t0),
          assistantEvent(2, t0 + 2_000, { thinking, inputSeqs: [1], stopReason: "error", errorMessage: "provider failed" }),
          runFinishedEvent(3, t0 + 2_000, "error", 2_000),
        ];
      case "unstamped":
        // A ledger without commit stamps (the pre-fix shape, timestamp 0): the
        // projection has no segment start; the renderer falls back to a local
        // clock for the running turn.
        return [
          userEvent(1, 0),
          assistantEvent(2, 0, { thinking, inputSeqs: [1] }),
        ];
      default:
        return [userEvent(1, t0)];
    }
  };
  const mountedTurn = (() => {
    const projection = new ConversationProjection({ sessionId: "harness-session", windowTurns: 0 });
    projection.applyMany(events());
    return projection.view().turns[0]!;
  })();
  const turn = () => mountedTurn;
  return (
    <View style={{ flex: 1 }}>
      <TurnRow
        turn={turn}
        sessionId={() => "harness-session"}
        attachmentsFor={() => undefined}
        partialText={() =>
          phase() === "streaming"
            ? partial()
            : phase() === "streaming-committed"
              ? ANSWER_TEXT
              : phase() === "streaming-extend"
                ? ANSWER_TEXT + "继续"
                : phase() === "streaming-prefix"
                  ? ANSWER_TEXT.slice(0, 4)
                  : undefined
        }
        isLastRunning={() =>
          phase() !== "completed" &&
          phase() !== "completed-two" &&
          phase() !== "interrupted" &&
          phase() !== "failed"
        }
        waiting={() => phase() === "waiting"}
        isLast={() => true}
        now={() => (phase() === "unstamped" ? mountedAt + elapsed() : t0 + elapsed())}
      />
    </View>
  );
}

function Harness() {
  // The packaged web page paints `html/body` dark from nsh-page; the product
  // app paints its root with `color.background`, so the harness does too —
  // without it the light appearance would show light-mode ink on a black page.
  const body = () => {
    if (scenario() === "reasoning") return <ReasoningHarness />;
    if (scenario() === "turn") return <TurnHarness />;
    if (scenario() === "transition") return <TransitionHarness />;
    if (scenario() === "running") return <RunningHarness />;
    if (scenario() === "legacy") return <LegacyResponseHarness />;
    return <ResponseHarness />;
  };
  return <View style={{ flex: 1, backgroundColor: color.background }}>{body()}</View>;
}

mount(Harness);
