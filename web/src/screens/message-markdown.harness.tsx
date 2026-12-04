// Evidence/test harness for the chat Markdown surface (change
// keel-chat-markdown-streaming). It renders the production components, not a
// copy: `response` = MessageResponse, `reasoning` = two ReasoningBlocks,
// `turn` = the real TurnRow with a scripted partial.
//
// Launch parameters (`host.params`):
//   scenario  response | legacy | reasoning | turn | transition
//   chars     how many characters of the fixture have arrived
//   streaming true while the partial is still arriving
import { host, mount, signal, View } from "nsh";
import { TextView } from "nsh/base";
import type { TurnView } from "../data/contract";
import { MessageResponse } from "./message-markdown";
import { ReasoningBlock, TurnRow } from "./messages";
import { RICH } from "./chat-markdown-fixture";
import { Button, space } from "../ui/kit";

const params = (host.params ?? {}) as {
  scenario?: string;
  chars?: number | string;
  streaming?: boolean | string;
  text?: string;
};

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

function Harness() {
  if (scenario() === "reasoning") return <ReasoningHarness />;
  if (scenario() === "turn") return <TurnHarness />;
  if (scenario() === "transition") return <TransitionHarness />;
  if (scenario() === "legacy") return <LegacyResponseHarness />;
  return <ResponseHarness />;
}

mount(Harness);
