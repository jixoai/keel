// Session list refresh harness (issue #744): mounts the real WorkNavigation
// against a memory transport that records every `/v1/sessions` read and every
// `sessions` signal write, and lets the test click a session row.
//
// Diagnostic Text lines are the only test surface beyond the product UI:
//   state=… — list reads, tail reads, sessions writes, active id, row identity.
//
// A click calls `store.openSession(id)` exactly like App.tsx's `selectSession`.
import { host, mount, signal, Text, View } from "nsh";
import {
  resetCapabilitiesForTest,
  setClientCapabilities,
  setDeploymentCapabilities,
} from "../data/capabilities";
import { KeelHttp, type FetchLike } from "../data/http";
import type { IdentityApi } from "../data/identity-api";
import { setEffectivePermissions } from "../data/permissions";
import { store } from "../data/store";
import { workNavigation } from "../data/work-navigation";
import type { PinSnapshot, WorkApi, WorkProject } from "../data/work-contract";
import { WorkNavigation } from "./work-navigation";

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

/** Server listing reads (`GET /v1/sessions`), tail enrichment reads
 * (`/events?limit=8`), and snapshot range/list reads. */
let listReads = 0;
let tailReads = 0;
/** The live stream's frame sink of the currently open session (if any). */
let streamPush: ((frame: string) => void) | null = null;
/** The sessions the stub's listing answers (the same shape each refresh). */
const serverSessions = () => [
  { sessionId: "s-refresh-work", title: "发布准备", updatedAt: "2026-12-14T08:00:00Z", lastMessageAt: "2026-12-14T08:00:00Z", lastSeq: 3, runStatus: "idle", ownerAccountId: "owner", bot: { id: "bot-a", name: "运营助手", title: "运营" } },
  { sessionId: "s-refresh-other", title: "旧会话", updatedAt: "2026-12-14T07:00:00Z", lastMessageAt: "2026-12-14T07:00:00Z", lastSeq: 2, runStatus: "idle", ownerAccountId: "owner", bot: { id: "bot-a", name: "运营助手", title: "运营" } },
];

const eventsOf = (sessionId: string) =>
  sessionId === "s-refresh-work"
    ? [
        { seq: 1, kind: "user.message", payload: { text: "准备发布", requestId: "r1" } },
        { seq: 2, kind: "assistant.message", payload: { content: [{ type: "text", text: "好了" }], stopReason: "end_turn", inputSeqs: [1] } },
        { seq: 3, kind: "decision", payload: { decisionId: "d-1", status: "open", question: "确认?" } },
      ]
    : [
        { seq: 1, kind: "user.message", payload: { text: "旧消息", requestId: "r2" } },
        { seq: 2, kind: "assistant.message", payload: { content: [{ type: "text", text: "收到" }], stopReason: "end_turn", inputSeqs: [1] } },
      ];

const fetchStub: FetchLike = async (input, init) => {
  const url = new URL(String(input), "http://stub");
  const path = url.pathname;
  const method = (init?.method ?? "GET").toUpperCase();
  if (method === "GET" && path === "/v1/sessions") {
    listReads += 1;
    return json(200, { sessions: serverSessions() });
  }
  if (method === "GET" && path === "/v1/identity/events") {
    // No identity stream in this harness: a 404 ends it (non-retryable).
    return json(404, { error: "not found" });
  }
  const eventsMatch = /^\/v1\/sessions\/([^/]+)\/events$/.exec(path);
  if (method === "GET" && eventsMatch) {
    const after = Number(url.searchParams.get("after") ?? 0);
    if (url.searchParams.get("limit") === "8") tailReads += 1;
    const sessionId = decodeURIComponent(eventsMatch[1]!);
    return json(200, { events: eventsOf(sessionId).filter((event) => event.seq > after) });
  }
  if (method === "GET" && path.endsWith("/events/range")) {
    // No server-side range route in this stub: 404 makes HttpEventSource.range
    // fall back to one bounded list page (the real fallback path).
    return json(404, { error: "not found" });
  }
  if (method === "GET" && path.endsWith("/events/stream")) {
    // An open, silent stream: the live flush below pushes a partial (and an
    // `assistant.message`) through it on demand.
    return new Response(
      new ReadableStream<Uint8Array>({
        start(controller) {
          streamPush = (frame: string) => controller.enqueue(new TextEncoder().encode(frame));
          init?.signal?.addEventListener("abort", () => {
            try {
              controller.close();
            } catch {
              /* already closed */
            }
          });
        },
      }),
      { status: 200, headers: { "content-type": "text/event-stream" } },
    );
  }
  if (method === "GET" && /^\/v1\/sessions\/[^/]+\/decisions$/.test(path)) return json(200, { decisions: [] });
  if (method === "GET" && /^\/v1\/sessions\/[^/]+$/.test(path)) {
    return json(200, { sessionId: "s-refresh-work", pendingInputs: [], frozenRequestIds: [], runStatus: "idle" });
  }
  return json(404, { error: "not found", path });
};

const project: WorkProject = {
  projectId: "project-refresh-harness",
  name: "发布项目",
  description: "",
  logo: {},
  createdAt: "2026-12-14T09:00:00Z",
  updatedAt: "2026-12-14T09:00:00Z",
};
const workApi: WorkApi = {
  async listProjects() { return [project]; },
  async getProjectDetail() { return { project, members: [], sessionIds: [] }; },
  async createProject(input) { return { ...project, name: input.name }; },
  async addProjectMember() {},
  async removeProjectMember() {},
  async listSessionPins(): Promise<PinSnapshot> { return { pins: [], sortVersion: 0 }; },
  async pinSession() {},
  async unpinSession() {},
  async reorderSessionPins(): Promise<PinSnapshot> { return { pins: [], sortVersion: 0 }; },
};
const identityApi = {
  async listAccounts() { return { items: [], limit: 100, hasMore: false }; },
  ...workApi,
} as unknown as IdentityApi;

resetCapabilitiesForTest();
setClientCapabilities({});
setDeploymentCapabilities({ features: {} });
store.skipBootForTest();
store.identity.set({
  tenantId: "t-refresh",
  accountId: "owner",
  username: "owner",
  displayName: "Owner",
  disabled: false,
  isSuperAdmin: false,
  permissions: {},
});
setEffectivePermissions(
  { "session.read": "own", "bot.read": "own", "project.read": "own", "session.pin": "own", "team_bot.read": "own" },
  false,
);

// Load the visible rows through the real listing path (the parsed server
// shape + tail enrichment: the work row's open decision, both rows' preview),
// so a later refresh with the identical listing is a true no-op.
store.setIdentityTransport(identityApi);
store.useHTTPForTest(new KeelHttp("", fetchStub));
workNavigation.setApiForTest(workApi);
workNavigation.selectMode("sessions");

const ready = signal(false);
/** Bumped when the diagnostics (counters, captured row refs) change, so the
 * state line reads them reactively. */
const diagnosticsTick = signal(0);
void store.refreshSessions().then(() => {
  // Enrichment is fire-and-forget after the merge; give its tail reads a
  // beat so the captured rows already carry their preview/badge.
  setTimeout(() => {
    ready.set(true);
    diagnosticsTick.update((n) => n + 1);
  }, 60);
});

const activeId = signal<string | null>(null);
const select = (id: string) => {
  activeId.set(id);
  void store.openSession(id);
};

/** A captured row-object identity map for the tests: the harness prints the
 * ids whose object reference survived since the capture. */
let captured: Array<{ sessionId: string; row: object }> = [];
const capture = () => {
  captured = store.sessions().map((row) => ({ sessionId: row.sessionId, row }));
};
capture();
const keptIds = (): string[] =>
  captured.filter((entry) => store.sessions().find((row) => row.sessionId === entry.sessionId) === entry.row).map((entry) => entry.sessionId);

const stateLine = (): string => `state=${JSON.stringify({
  ready: ready(),
  tick: diagnosticsTick(),
  listReads,
  tailReads,
  sessionsWrites: store.sessionsWritesForTest(),
  activeId: store.activeId(),
  rows: store.sessions().map((row) => row.sessionId),
  kept: keptIds(),
  loading: store.sessionsLoading(),
})}`;

host.on("session-refresh:capture", () => {
  capture();
  diagnosticsTick.update((n) => n + 1);
});
host.on("session-refresh:refresh", () => {
  void store.refreshSessions().then(() => {
    // Enrichment runs after the merge; wait one beat for it to settle too.
    setTimeout(() => diagnosticsTick.update((n) => n + 1), 80);
  });
});
/** Push a live assistant.message (seq 4) through the open session's stream:
 * the store's live path patches the active row and schedules the 600ms list
 * refresh, which must merge the identical listing without writing the list. */
host.on("session-refresh:live-message", () => {
  streamPush?.(`id: 4\nevent: assistant.message\ndata: ${JSON.stringify({ content: [{ type: "text", text: "好了" }], stopReason: "end_turn" })}\n\n`);
});
/** Bump the diagnostics after the test's own delay (rows/counters read). */
host.on("session-refresh:tick", () => diagnosticsTick.update((n) => n + 1));

mount(() => (
  <View style={{ flex: 1 }}>
    <Text testID="harness-refresh-state">{stateLine()}</Text>
    <WorkNavigation onSelect={select} activeId={activeId()} wide={true} />
  </View>
));
