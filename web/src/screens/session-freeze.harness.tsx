// Frozen chat surface harness (change keel-session-freeze). It drives the
// real store signals and the real Conversation/SessionList components without
// a network, so the read-only lock, the absent composer and the pending queue
// are exercised through the same render path as the product.
import { host, mount, View } from "nsh";
import type { ConversationView, QueueItemView } from "../data/contract";
import { setEffectivePermissions } from "../data/permissions";
import { store } from "../data/store";
import { color } from "../ui/kit";
import { Conversation } from "./conversation";
import { FreezeDialog } from "./session-freeze";
import { SessionList } from "./session-list";

const scenario = () => String(host.params.scenario ?? "frozen");
const SESSION = "s-frozen";
const ACTOR = "11111111-1111-1111-1111-111111111111";

const pending: QueueItemView[] = [
  {
    requestId: "p1",
    text: "冻结前排队的输入",
    delivery: "queue",
    editing: false,
    frozen: false,
  },
];

const view = (): ConversationView => ({
  sessionId: SESSION,
  turns:
    scenario() === "history" || scenario() === "history-unfrozen"
      ? [
          {
            turnId: "t_1",
            ordinal: 1,
            origin: "user_prompt",
            status: "completed",
            visibleInputs: [
              { seq: 1, requestId: "m1", text: "冻结前的历史问题", delivery: "queue", consumed: true, createdAt: 1 },
            ],
            workSegments: [{ segmentId: "seg1", assistantText: "冻结前的历史回答", toolCalls: [] }],
            assistantOutput: "冻结前的历史回答",
            postTurnEvents: [],
          },
        ]
      : [],
  decisions: [],
  queue: pending,
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 2 },
});

store.skipBootForTest();
store.identity.set({
  accountId: "owner",
  username: "owner",
  displayName: "Owner",
  tenantId: "t-freeze",
  disabled: false,
  isSuperAdmin: false,
  permissions: { "session.freeze": "own" },
});
setEffectivePermissions(
  scenario() === "no-permission" ? {} : { "session.freeze": "own", "session.read": "own" },
  false,
);
store.mergeSessionsForTest([
  {
    sessionId: SESSION,
    title: "冻结会话",
    ownerAccountId: "owner",
    frozen: true,
    frozenAt: "2026-12-13T10:00:00Z",
    frozenByAccountId: ACTOR,
    frozenByDisplayName: "冻结者",
    freezeReason: "等待安全复核",
  },
]);
store.activeId.set(SESSION);
store.sessionFreeze.set({
  frozen: true,
  frozenAt: "2026-12-13T10:00:00Z",
  frozenByAccountId: ACTOR,
  frozenByDisplayName: "冻结者",
  freezeReason: "等待安全复核",
});
store.conversation.set(view());

// `history-unfrozen` starts frozen, then clears the lock, so one test can
// assert both halves (control absent while frozen, present after unfreeze).
if (scenario() === "history-unfrozen") {
  setTimeout(() => store.sessionFreeze.set({ frozen: false }), 400);
}

function Harness() {
  if (scenario() === "list") {
    return (
      <View style={{ flex: 1, backgroundColor: color.background }}>
        <SessionList onSelect={() => {}} activeId={SESSION} wide={true} />
        <FreezeDialog />
      </View>
    );
  }
  return (
    <View style={{ flex: 1, backgroundColor: color.background }}>
      <Conversation wide={true} />
      <FreezeDialog />
    </View>
  );
}

mount(Harness);