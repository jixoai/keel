import { restoreAppearance } from "../ui/appearance";

// Evidence harnesses mount without App.tsx's boot: apply the stored appearance
// (the app's own key) so a packaged harness can be captured in light or dark.
// Approval states through the production Conversation path: the store's
// conversation drives Conversation -> ApprovalCard, not a bare card mount.
// Scenarios (`host.params.scenario`):
//
//   timeout     a decision the server timed out
//   expired     an open decision whose durable deadline has passed
//   cancelled   a decision the server cancelled
//   readonly    an open decision in a frozen session
//   submitting  an open decision whose answer write never settles
//   conflict    an open decision whose answer write is refused with 409
import { host, mount, View } from "nsh";
import type { ConversationView, DecisionView } from "../data/contract";
import { KeelHttp } from "../data/http";
import { apiBase } from "../data/native-origin";
import { setEffectivePermissions } from "../data/permissions";
import { store } from "../data/store";
import { color } from "../ui/kit";
import { Conversation } from "./conversation";

const scenario = (): string => String(host.params.scenario ?? "timeout");
const SESSION = "s-approval-states";

const decision = (): DecisionView => {
  if (scenario() === "answered" || scenario() === "answered-no-facts") {
    const at = "2026-12-17T10:02:00Z";
    return {
      decisionId: "dec-answered",
      seq: 2,
      kind: "confirm",
      question: "Release Keel 0.1.0 to production?",
      options: [{ optionId: "approve", label: "Approve release" }],
      status: "answered",
      ...(scenario() === "answered"
        ? {
            answeredAt: Date.parse(at),
            answer: { optionId: "approve", at, answeredBy: "李娜" },
          }
        : { answer: { optionId: "approve" } }),
    };
  }
  if (scenario() === "timeout") {
    return {
      decisionId: "dec-timeout",
      seq: 1,
      kind: "confirm",
      question: "Release Keel 0.1.0 to production?",
      options: [{ optionId: "approve", label: "Approve release" }],
      status: "timeout",
    };
  }
  if (scenario() === "expired") {
    return {
      decisionId: "dec-expired",
      seq: 1,
      kind: "confirm",
      question: "Release Keel 0.1.0 to production?",
      options: [
        { optionId: "approve", label: "Approve release" },
        { optionId: "hold", label: "Hold" },
      ],
      status: "open",
      deadline: Date.now() - 60_000,
    };
  }
  if (scenario() === "cancelled") {
    return {
      decisionId: "dec-cancelled",
      seq: 1,
      kind: "confirm",
      question: "Release Keel 0.1.0 to production?",
      options: [{ optionId: "approve", label: "Approve release" }],
      status: "cancelled",
    };
  }
  return {
    decisionId: "dec-open",
    seq: 1,
    kind: "confirm",
    question: "Release Keel 0.1.0 to production?",
    options: [
      { optionId: "approve", label: "Approve release" },
      { optionId: "hold", label: "Hold" },
    ],
    status: "open",
    deadline: Date.now() + 120_000,
  };
};

const view = (): ConversationView => ({
  sessionId: SESSION,
  turns: [
    {
      turnId: "t_1",
      ordinal: 1,
      origin: "user_prompt",
      status: "completed",
      visibleInputs: [
        { seq: 1, requestId: "m1", text: "Ship it?", delivery: "queue", consumed: true, createdAt: 1 },
      ],
      workSegments: [{ segmentId: "seg1", assistantText: "Ready to ship.", toolCalls: [] }],
      assistantOutput: "Ready to ship.",
      postTurnEvents: [],
    },
  ],
  decisions: [decision()],
  queue: [],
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
  tenantId: "t-approval-states",
  disabled: false,
  isSuperAdmin: false,
  permissions: { "session.read": "own", "session.freeze": "own" },
});
setEffectivePermissions({ "session.read": "own", "session.freeze": "own" }, false);
store.mergeSessionsForTest([
  {
    sessionId: SESSION,
    title: "Approval states",
    ownerAccountId: "owner",
  },
]);
store.activeId.set(SESSION);
if (scenario() === "readonly") {
  store.sessionFreeze.set({
    frozen: true,
    frozenAt: "2026-12-17T10:00:00Z",
    frozenByDisplayName: "Owner",
    freezeReason: "review",
  });
}
store.conversation.set(view());
if (scenario() === "conflict") {
  // The answer write is refused by the server (another window answered it): a
  // real 409 through KeelHttp exercises the store's conflict path without a
  // card-only test seam.
  (globalThis as { fetch: typeof fetch }).fetch = (input: Parameters<typeof fetch>[0], init?: Parameters<typeof fetch>[1]) =>
    Promise.resolve(
      init?.method === "POST" && /\/decisions\//.test(String(input))
        ? new Response(JSON.stringify({ error: "decision is already terminal" }), {
            status: 409,
            headers: { "content-type": "application/json" },
          })
        : new Response(JSON.stringify({ decisions: [] }), {
            status: 200,
            headers: { "content-type": "application/json" },
          }),
    );
  store.useHTTPForTest(new KeelHttp(apiBase()));
}
if (scenario() === "submitting") {
  // The answer write never settles: the card stays on its submitting face. A
  // real client with its fetch held open exercises the same await the product
  // uses, without a card-only test seam.
  (globalThis as { fetch: typeof fetch }).fetch = () => new Promise(() => {});
  store.useHTTPForTest(new KeelHttp(apiBase()));
}

function Harness() {
  return (
    <View style={{ flex: 1, backgroundColor: color.background }}>
      <Conversation wide={true} />
    </View>
  );
}

void restoreAppearance();
mount(Harness);
