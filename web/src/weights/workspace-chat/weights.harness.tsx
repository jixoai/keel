// TUI harness for the workspace-chat Weights (issue #717, keel-ui-composition).
//
// Mounts one Weight in the machine state named by `host.params.state` with
// real fixture data (store projections + domain runtime view values), so the
// TUI tests exercise the PRODUCTION derivation path: the Weight's pure machine
// derives its state from facts; the harness never passes a bypassed `state`
// prop. Every branch renders the real Weight component; no screenshot or fake
// shell is produced here.
import { host, mount, View } from "nsh";
import { restoreAppearance } from "../../ui/appearance";
import { color, space } from "../../ui/kit";
import { createChatViewRuntime, setChatViewRuntime } from "../../embed/runtime";
import type { CommandCatalogView, ConversationView, DecisionView, ModelView, TurnView } from "../../data/contract";
import { store } from "../../data/store";
import { setEffectivePermissions } from "../../data/permissions";
import {
  composerAccessModeError,
  composerDraft,
  composerWidth,
  composerMode,
  composerSending,
  expandedThinking,
  expandedTurnErrors,
  modelPickerOpen,
  updateRecord,
} from "./runtime";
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
import { ComposerAccessModeControl, ComposerContextReadout, ComposerDockControls } from "./composer-dock-controls-weight";
import { CommandForm, CommandMenu } from "./composer-commands-weight";
import { CompletionMenu } from "./composer-completion-weight";
import { SessionModelPicker } from "./model-picker-weight";
import { AttachmentRow } from "./attachment-row-weight";
import { LlmConversation as ConversationWeight } from "./conversation-weight";

void restoreAppearance();
store.skipBootForTest();
store.route.set("workspace");
setChatViewRuntime(createChatViewRuntime({}));

const turnView = (status: TurnView["status"], overrides: Partial<TurnView> = {}): TurnView => ({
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
  ...overrides,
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
  const paused = state === "paused";
  return {
    decisionId: "d-1",
    seq: 1,
    question: "发布到生产环境？",
    options: [
      { optionId: "approve", label: "Approve" },
      { optionId: "hold", label: "Hold" },
    ],
    status: "open",
    ...(paused ? { paused: true, pausedAt: Date.now() } : {}),
    deadline: state === "expired" ? Date.now() - 1_000 : Date.now() + 120_000,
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

const conversation = (overrides: Partial<ConversationView> = {}): ConversationView => ({
  sessionId: "weights-session",
  turns: [turnView("completed")],
  decisions: [],
  queue: [],
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 1 },
  ...overrides,
});

/** Terminal chat-view options (the TUI host has no rich editor). */
const viewOptions = (state: string) => {
  if (state === "disabled") setChatViewRuntime(createChatViewRuntime({ composer: { enabled: false } }));
  else setChatViewRuntime(createChatViewRuntime({}));
};

function Body(props: { weight: string; state: string }) {
  const weight = () => props.weight;
  const state = () => props.state;
  store.activeId.set("weights-session");

  if (weight() === "message-markdown") {
    return <MessageResponse streaming={state() === "streaming"} text={"发布检查清单：\n- 构建\n- 签名"} />;
  }
  if (weight() === "reasoning-block") {
    const key = "weights-turn-thinking-weights-seg";
    const expanded = state().endsWith("expanded");
    expandedThinking.set(expanded ? { [key]: true } : {});
    return (
      <ReasoningBlock
        turnId="weights-turn"
        segmentId="weights-seg"
        text={"先检查发布清单。"}
        running={state().startsWith("streaming")}
        durationMs={2400}
      />
    );
  }
  if (weight() === "tool-row") {
    const call =
      state() === "waiting"
        ? { toolCallId: "tool-1", name: "health.check", args: { host: "local" } }
        : state() === "running"
          ? { toolCallId: "tool-1", name: "health.check", args: { host: "local" }, startedAt: 1 }
          : state() === "done"
            ? { toolCallId: "tool-1", name: "health.check", args: { host: "local" }, startedAt: 1, finishedAt: 2, result: "status=ok" }
            : { toolCallId: "tool-1", name: "health.check", args: { host: "local" }, startedAt: 1, finishedAt: 2, error: "boom" };
    return <ToolRow call={call} />;
  }
  if (weight() === "guide-waiting-row") {
    return <GuideWaitingRow item={{ requestId: "g1", text: "把发布窗口提前到 22:00", delivery: "guide" }} stopping={state() === "stopping"} />;
  }
  if (weight() === "empty-conversation") {
    return <EmptyConversation onSuggestion={() => {}} suggestions={state() !== "no-suggestions"} />;
  }
  if (weight() === "approval-card") {
    const decisionState = state();
    const deadline = decisionState === "expired" ? Date.now() - 1_000 : Date.now() + 120_000;
    return (
      <ApprovalCard
        decision={() => decision(decisionState)}
        active={() => false}
        timeoutAt={() => decision(decisionState).deadline ?? deadline}
        submitting={() => decisionState === "submitting"}
        readOnly={decisionState === "readonly"}
        sessionId="weights-session"
        onAnswer={() => {}}
        onAdjustDeadline={async () => true}
        conflict={() => (decisionState === "conflict" ? "该审批已在其他窗口处理" : undefined)}
        now={() => Date.now()}
      />
    );
  }
  if (weight() === "batch-question") {
    const locked = state() === "locked";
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
        readOnly={false}
        submitting={() => state() === "disabled"}
        canSkip={() => true}
        onAnswer={() => {}}
      />
    );
  }
  if (weight() === "composer") {
    const busy = state() === "busy-queue" || state() === "busy-guide" || state() === "stopping" || state() === "sending";
    viewOptions(state());
    composerDraft.set(state() === "idle-ready" ? "发布检查" : "");
    composerMode.set(state() === "busy-guide" ? "guide" : "queue");
    composerSending.set(state() === "sending");
    const view = conversation({
      busy: busy && state() !== "sending",
      stopping: state() === "stopping",
    });
    return <Composer view={state() === "disabled" || state() === "idle-empty" || state() === "idle-ready" ? null : view} />;
  }
  if (weight() === "composer-context") {
    store.registryLoaded.set(state() !== "loading");
    store.models.set(
      state() === "known"
        ? [
            {
              providerId: "s2api",
              modelId: "deepseek-v4.1-flash",
              properties: { contextWindow: 128000 },
              options: {},
            },
          ]
        : [],
    );
    store.sessionSelection.set({ providerId: "s2api", modelId: "deepseek-v4.1-flash" });
    store.connection.set({ status: state() === "loading" ? "connecting" : "open", lastSeq: 1 });
    store.conversation.set(
      state() === "loading"
        ? null
        : conversation({
            turns: [
              turnView("completed", {
                runSummary: {
                  turns: 1,
                  tokensIn: 1640,
                  tokensOut: 220,
                  stopReason: "done",
                  durationMs: 3800,
                  ...(state() === "known" ? { contextTokens: 1640 } : {}),
                },
              }),
            ],
          }),
    );
    return (
      <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
        <ComposerContextReadout />
      </View>
    );
  }
  if (weight() === "composer-access-mode") {
    const loadError = state() === "error" && host.params.loadError === "1";
    store.sessionAccessMode.set(state() === "editable" || (state() === "error" && !loadError) || state() === "saving" ? "ask" : null);
    store.sessionAccessModeLoaded.set(state() !== "loading");
    store.sessionAccessModeLoadError.set(loadError ? "会话读取失败（测试夹具）" : null);
    store.sessionAccessModeSaving.set(state() === "saving");
    composerAccessModeError.set(state() === "error" && !loadError ? "权限不足：需要 session.write" : undefined);
    if (state() === "readonly") setEffectivePermissions({ "session.read": "team" }, false);
    else if (state() === "editable" || state() === "error" || state() === "saving") setEffectivePermissions({ "session.read": "team", "session.write": "team" }, false);
    return <ComposerAccessModeControl />;
  }
  if (weight() === "composer-dock") {
    // Issue #781: two states of the same production dock.
    //   · pre-measure (composerWidth = 0): the face before the composer has
    //     been measured through onLayout, so the narrow first frame is the
    //     production one;
    //   · mid-long-model (composerWidth = 400): a mid-tier composer whose model
    //     name is far wider than the row can hold, with Full access chosen, so
    //     the model control must yield (and clip) before the access button is
    //     pushed out of the dock. Facts match the `composer-context` known
    //     state and an editable access mode.
    const longModel = () => state() === "mid-long-model";
    const modelId = () => (longModel() ? "deepseek-v4.1-flash-preview-experimental-2027" : "deepseek-v4.1-flash");
    store.registryLoaded.set(true);
    store.models.set([
      {
        providerId: "s2api",
        modelId: modelId(),
        properties: { contextWindow: 128000 },
        options: {},
      },
    ]);
    store.sessionSelection.set({ providerId: "s2api", modelId: modelId(), reasoningLevel: "high" });
    store.connection.set({ status: "open", lastSeq: 1 });
    store.conversation.set(
      conversation({
        turns: [
          turnView("completed", {
            runSummary: {
              turns: 1,
              tokensIn: 1640,
              tokensOut: 220,
              stopReason: "done",
              durationMs: 3800,
              contextTokens: 1640,
            },
          }),
        ],
      }),
    );
    store.sessionAccessMode.set(longModel() ? "full" : "ask");
    store.sessionAccessModeLoaded.set(true);
    store.sessionAccessModeLoadError.set(null);
    store.sessionAccessModeSaving.set(false);
    composerAccessModeError.set(undefined);
    setEffectivePermissions({ "session.read": "team", "session.write": "team" }, false);
    composerWidth.set(longModel() ? 400 : 0);
    return <ComposerDockControls />;
  }
  if (weight() === "queue-preview") {
    const queue = state() === "hidden" ? [] : [{ requestId: "q1", text: "稍后发送这条", delivery: "queue" as const, frozen: state() === "frozen" }];
    return <QueueCard queue={queue} />;
  }
  if (weight() === "composer-commands") {
    if (state() === "loading") {
      store.commandCatalog.set(null);
      store.commandCatalogLoading.set(true);
      store.commandCatalogError.set(null);
    } else if (state() === "error") {
      store.commandCatalog.set(null);
      store.commandCatalogLoading.set(false);
      store.commandCatalogError.set("命令目录读取失败（测试夹具）");
    } else if (state() === "empty") {
      store.commandCatalog.set(catalog([]));
      store.commandCatalogLoading.set(false);
      store.commandCatalogError.set(null);
    } else {
      store.commandCatalog.set(catalog([command]));
      store.commandCatalogLoading.set(false);
      store.commandCatalogError.set(null);
    }
    return <CommandMenu query={state() === "nomatch" ? "zzz" : ""} onPick={() => {}} />;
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
      />
    );
  }
  if (weight() === "composer-completion") {
    store.completionSession.set("weights-session");
    store.completionLoading.set(state() === "loading");
    store.completionError.set(state() === "error" ? "补全数据不可用" : null);
    store.completionSkills.set(state() === "ready" ? [{ name: "deploy-flow", description: "发布检查", trust: "local", currentHash: "a".repeat(64) }] : []);
    store.completionFiles.set([]);
    store.completionTasks.set([]);
    return <CompletionMenu query="" sessionId="weights-session" onPick={() => {}} />;
  }
  if (weight() === "model-picker") {
    modelPickerOpen.set(true);
    store.models.set(state() === "empty" || state() === "error" || state() === "loading" ? [] : [model]);
    store.providers.set([{ providerId: "s2api", name: "S2API", providerType: "llm" }]);
    store.registryLoaded.set(state() !== "loading");
    store.modelsError.set(state() === "error" ? "model registry not wired (test fixture)" : null);
    store.providersError.set(null);
    store.sessionSelection.set({ providerId: "s2api", modelId: "deepseek-v4.1-flash" });
    return <SessionModelPicker />;
  }
  if (weight() === "attachment-row") {
    const readyPart = {
      fileId: "weights-file",
      name: "shot.png",
      mime: "image/png",
      size: 39_037,
      kind: state() === "ready" ? ("file" as const) : ("image" as const),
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
        source={{ part: readyPart, status, ...(state() === "error" ? { reason: "投影读取失败（测试夹具）" } : {}), access: state() === "file-forbidden" ? "forbidden" : "ok" }}
      />
    );
  }
  if (weight() === "turn-row") {
    const status =
      state() === "failed"
        ? "failed"
        : state() === "interrupted"
          ? "interrupted"
          : state() === "completed"
            ? "completed"
            : "running";
    const turn = turnView(status as TurnView["status"], {
      workSegments: [
        {
          segmentId: "seg-1",
          assistantText: status === "completed" ? "发布检查通过。" : undefined,
          assistantThinking: "先检查发布清单。",
          toolCalls: [],
        },
      ],
    });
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
      />
    );
  }
  if (weight() === "turn-error-banner") {
    store.turnError.set(state() === "hidden" ? null : { sessionId: "weights-session", turnId: "t_1", text: "provider timeout: gateway 504", retryable: true });
    expandedTurnErrors.set(state() === "detail-open" ? { "turn-error-t_1": true } : {});
    return <TurnErrorBanner />;
  }
  if (weight() === "offline-banner") {
    store.mode.set(state() === "offline" ? "offline" : "http");
    return <OfflineBanner />;
  }
  if (weight() === "conversation") {
    store.conversation.set(state() === "loading" ? null : state() === "empty" ? conversation({ turns: [] }) : conversation());
    return <ConversationWeight wide={true} />;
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
