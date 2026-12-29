// TUI harness for the workspace-chat Weights (issue #717, keel-ui-composition).
//
// Mounts one Weight in the machine state named by `host.params.state` with
// real fixture data, so the TUI tests prove the component renders the state the
// state machine declares. Every branch renders the real Weight component; no
// screenshot or fake shell is produced here.
import { host, mount, View } from "nsh";
import { restoreAppearance } from "../../ui/appearance";
import { color, space } from "../../ui/kit";
import type { CommandCatalogView, ConversationView, DecisionView, ModelView, TurnView } from "../../data/contract";
import { store } from "../../data/store";
import { MessageResponse } from "./message-markdown-weight";
import {
  ApprovalCard,
  BatchQuestionRow,
  EmptyConversation,
  GuideWaitingRow,
  OfflineBanner,
  ReasoningBlock,
  ToolRow,
  TurnErrorBanner,
  TurnRow,
} from "./messages-weight";
import { Composer, QueueCard } from "./composer-weight";
import { CommandForm, CommandMenu } from "./composer-commands-weight";
import { CompletionMenu } from "./composer-completion-weight";
import { SessionModelPicker } from "./model-picker-weight";
import { AttachmentRow } from "./attachment-row-weight";
import { LlmConversation as ConversationWeight } from "./conversation-weight";

void restoreAppearance();
store.skipBootForTest();
store.activeId.set("weights-session");
store.route.set("workspace");

const turnView = (status: TurnView["status"], withPartial: boolean): TurnView => ({
  turnId: "t_1",
  ordinal: 1,
  origin: "user_prompt",
  status,
  visibleInputs: [{ seq: 1, requestId: "m1", text: "请检查发布清单", delivery: "queue", consumed: true, createdAt: 1 }],
  workSegments: [
    {
      segmentId: "seg-1",
      assistantText: status === "completed" ? "发布检查通过。" : undefined,
      assistantThinking: "先检查发布清单。",
      toolCalls: [],
    },
  ],
  assistantOutput: status === "completed" ? "发布检查通过。" : undefined,
  postTurnEvents: [],
});

const decision = (state: string): DecisionView => {
  if (state === "answered") {
    return {
      decisionId: "d-1",
      seq: 1,
      question: "发布到生产环境？",
      options: [{ optionId: "approve", label: "Approve" }],
      status: "answered",
      answer: { optionId: "approve", answeredBy: "李娜", at: "2026-12-17T10:02:00Z" },
      answeredAt: Date.parse("2026-12-17T10:02:00Z"),
    };
  }
  if (state === "timeout") return { decisionId: "d-1", seq: 1, question: "发布到生产环境？", options: [], status: "timeout" };
  if (state === "cancelled") return { decisionId: "d-1", seq: 1, question: "发布到生产环境？", options: [], status: "cancelled" };
  return {
    decisionId: "d-1",
    seq: 1,
    question: "发布到生产环境？",
    options: [
      { optionId: "approve", label: "Approve" },
      { optionId: "hold", label: "Hold" },
    ],
    status: "open",
    deadline: Date.now() + 120_000,
  };
};

const catalog = (commands: CommandCatalogView["commands"]): CommandCatalogView => ({ commands, truncated: false, generation: 1 });
const command = {
  name: "compact",
  source: "builtin",
  summary: "压缩当前会话上下文",
  argsSchema: { type: "object", properties: { goal: { type: "string" } }, required: ["goal"] },
  danger: "write",
  idempotent: true,
  targets: ["web", "native", "tui"],
  requiredPermissions: ["session.write", "model.invoke"],
  available: true,
};

const model: ModelView = {
  providerId: "s2api",
  modelId: "deepseek-v4.1-flash",
  surfaceKind: "llm",
  selectable: true,
  enabled: true,
  executable: true,
};

const conversation = (): ConversationView => ({
  sessionId: "weights-session",
  turns: [turnView("completed", false)],
  decisions: [],
  queue: [],
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 1 },
});

function Body(props: { weight: string; state: string }) {
  const weight = () => props.weight;
  const state = () => props.state;
  if (weight() === "message-markdown") {
    return <MessageResponse state={state() === "streaming" ? "streaming" : "settled"} text={"发布检查清单：\n- 构建\n- 签名"} />;
  }
  if (weight() === "reasoning-block") {
    return (
      <ReasoningBlock
        turnId="weights-turn"
        segmentId="weights-seg"
        text={"先检查发布清单。"}
        running={false}
        durationMs={2400}
        state={state() as never}
      />
    );
  }
  if (weight() === "tool-row") {
    return (
      <ToolRow
        call={{ toolCallId: "tool-1", name: "health.check", args: { host: "local" }, startedAt: 1, finishedAt: 2 }}
        state={state() as never}
      />
    );
  }
  if (weight() === "guide-waiting-row") {
    return <GuideWaitingRow item={{ requestId: "g1", text: "把发布窗口提前到 22:00", delivery: "guide" }} stopping={state() === "stopping"} />;
  }
  if (weight() === "empty-conversation") {
    return <EmptyConversation onSuggestion={() => {}} state={state() as never} suggestions={state() !== "no-suggestions"} />;
  }
  if (weight() === "approval-card") {
    const decisionState = state();
    store.activeId.set("weights-session");
    return (
      <ApprovalCard
        decision={() => decision(decisionState)}
        active={() => false}
        timeoutAt={() => Date.now() + 120_000}
        submitting={() => decisionState === "submitting"}
        readOnly={decisionState === "readonly"}
        sessionId="weights-session"
        onAnswer={() => {}}
        onAdjustDeadline={async () => true}
        conflict={() => (decisionState === "conflict" ? "该审批已在其他窗口处理" : undefined)}
        now={() => Date.now()}
        state={state() as never}
      />
    );
  }
  if (weight() === "batch-question") {
    const locked = state() === "locked";
    const disabled = state() === "disabled";
    return (
      <BatchQuestionRow
        decision={() => ({
          decisionId: "b-1",
          seq: 1,
          question: "发布环境？",
          options: [{ optionId: "prod", label: "Prod" }],
          questions: [
            {
              questionId: "q1",
              prompt: "发布环境？",
              options: [{ optionId: "prod", label: "Prod" }],
              allowFreeText: true,
              skipAllowed: true,
            },
          ],
          answers: locked ? { q1: { optionId: "prod" } } : undefined,
          status: "open",
        })}
        questionId="q1"
        state={state() as never}
        readOnly={false}
        submitting={() => state() === "disabled"}
        canSkip={() => true}
        onAnswer={() => {}}
      />
    );
  }
  if (weight() === "composer") {
    return <Composer view={null} state={state() as never} />;
  }
  if (weight() === "queue-preview") {
    return <QueueCard queue={[{ requestId: "q1", text: "稍后发送这条", delivery: "queue", frozen: state() === "frozen" }]} state={state() as never} />;
  }
  if (weight() === "composer-commands") {
    store.commandCatalog.set(state() === "empty" ? catalog([]) : state() === "nomatch" ? catalog([command]) : catalog([command]));
    store.commandCatalogLoading.set(state() === "loading");
    store.commandCatalogError.set(state() === "error" ? "命令目录读取失败（测试夹具）" : null);
    return <CommandMenu query={state() === "nomatch" ? "zzz" : ""} onPick={() => {}} state={state() as never} />;
  }
  if (weight() === "command-form") {
    return (
      <CommandForm
        command={command as never}
        values={{ goal: "" }}
        errors={state() === "invalid" ? { goal: "必填" } : {}}
        error={state() === "error" ? "执行被拒绝" : undefined}
        executing={state() === "executing"}
        onChange={() => {}}
        onExecute={() => {}}
        onCancel={() => {}}
        state={state() as never}
      />
    );
  }
  if (weight() === "composer-completion") {
    store.completionSession.set("weights-session");
    store.completionLoading.set(state() === "loading");
    store.completionError.set(state() === "error" ? "补全数据不可用" : null);
    store.completionSkills.set(state() === "empty" ? [] : state() === "ready" ? [{ name: "deploy-flow", description: "发布检查", trust: "local", currentHash: "a".repeat(64) }] : []);
    store.completionFiles.set([]);
    store.completionTasks.set([]);
    return <CompletionMenu query="" sessionId="weights-session" onPick={() => {}} state={state() as never} />;
  }
  if (weight() === "model-picker") {
    store.models.set(state() === "empty" || state() === "error" ? [] : [model]);
    store.providers.set([{ providerId: "s2api", name: "S2API", providerType: "llm" }]);
    store.registryLoaded.set(state() !== "loading");
    store.modelsError.set(state() === "error" ? "model registry not wired (test fixture)" : null);
    store.providersError.set(null);
    store.sessionSelection.set({ providerId: "s2api", modelId: "deepseek-v4.1-flash" });
    return <SessionModelPicker state={state() as never} />;
  }
  if (weight() === "attachment-row") {
    const part = {
      fileId: "weights-file",
      name: "shot.png",
      mime: "image/png",
      size: 39_037,
      kind: "image" as const,
      thumbStatus: "ready" as const,
      thumbnailUrl: "/v1/files/weights-file/thumbnail",
      downloadUrl: "/v1/files/weights-file",
      delivery: { native: false, reason: "not stored" },
    };
    const status = state() === "loading" ? "loading" : state() === "forbidden" ? "forbidden" : state() === "error" ? "error" : "ready";
    return (
      <AttachmentRow
        item={{ fileId: "weights-file", name: "shot.png", mime: "image/png", size: 39_037 }}
        index={0}
        sessionId="weights-session"
        seq={1}
        source={{ part, status, ...(state() === "error" ? { reason: "投影读取失败（测试夹具）" } : {}), access: state() === "file-forbidden" ? "forbidden" : "ok" }}
        state={state() as never}
      />
    );
  }
  if (weight() === "turn-row") {
    const status = state() === "completed" ? "completed" : state() === "failed" ? "failed" : state() === "waiting" || state() === "running" || state() === "streaming" ? "running" : state() === "interrupted" ? "interrupted" : "completed";
    const turn = turnView(status, state() === "streaming");
    return (
      <TurnRow
        turn={() => turn}
        sessionId={() => "weights-session"}
        attachmentsFor={() => undefined}
        partialText={() => (state() === "streaming" ? "发布检查通过" : undefined)}
        isLastRunning={() => status === "running"}
        waiting={() => state() === "waiting"}
        isLast={() => true}
        now={() => 2400}
        state={state() as never}
      />
    );
  }
  if (weight() === "turn-error-banner") {
    store.activeId.set("weights-session");
    store.turnError.set(state() === "hidden" ? null : { sessionId: "weights-session", turnId: "t_1", text: "provider timeout: gateway 504", retryable: true });
    return <TurnErrorBanner state={state() as never} />;
  }
  if (weight() === "offline-banner") {
    store.mode.set(state() === "offline" ? "offline" : "http");
    return <OfflineBanner state={state() as never} />;
  }
  if (weight() === "conversation") {
    store.conversation.set(state() === "loading" ? null : state() === "empty" ? { ...conversation(), turns: [] } : conversation());
    return <ConversationWeight wide={true} state={state() as never} />;
  }
  return <View testID="weights-unknown" />;
}

function Harness() {
  return (
    <View testID="weights-harness" style={{ flex: 1, backgroundColor: color.background, padding: space.md }}>
      <Body weight={String(host.params.weight ?? "message-markdown")} state={String(host.params.state ?? "settled")} />
    </View>
  );
}

mount(Harness);
