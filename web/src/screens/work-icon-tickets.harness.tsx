// Live-ticket stored icons in the work list (issue #329).
//
// The scripted transport answers `POST /v1/auth/webticket` with a recorded
// audience. The `deferred` scenario holds every answer until the test sends
// `tickets:release`, which is the old window: in a live session the row used to
// render its fallback first and receive the image source on a later render.
// The TUI host reports `platform.idiom` "terminal", and `open`'s platform
// option does not change that fact, so this harness flips the product's one
// test seam and runs the real desktop <Image> path there. The same option pins
// the headless run to the desktop facts.
import { host, mount, platform, signal, Text, View } from "nsh";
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
import { resetFileTickets } from "../data/attachments";
import { setStoredIconImagesForTest } from "../ui/stored-icon";
import { WorkNavigation } from "./work-navigation";

const deferred = () => String(host.params.defer ?? "") === "1";
const audiences = signal<string[]>([]);
const selected = signal("");
const releases: Array<() => void> = [];

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const audienceOf = (init: RequestInit | undefined): string => {
  try {
    return String((JSON.parse(String(init?.body ?? "{}")) as { audience?: unknown }).audience ?? "");
  } catch {
    return "";
  }
};

/** Every live ticket answer is recorded; the deferred scenario resolves none
 * until the test says so. */
const fetchStub: FetchLike = async (input, init) => {
  const path = String(input).split("?")[0];
  if (path === "/v1/auth/webticket") {
    const audience = audienceOf(init);
    audiences.update((list) => [...list, audience]);
    if (deferred()) await new Promise<void>((resolve) => releases.push(resolve));
    return json(200, { ticket: `ticket-${audience}` });
  }
  if (path === "/v1/sessions") return json(200, { sessions: [] });
  return json(404, { error: "not found" });
};

const project: WorkProject = {
  projectId: "project-icon",
  name: "图标项目",
  description: "",
  logo: { fileId: "file-project-shared" },
  createdAt: "2026-12-15T09:00:00Z",
  updatedAt: "2026-12-15T09:00:00Z",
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

const sharedAvatar = { kind: "image" as const, fileId: "file-bot-shared" };
const sharedLogo = { fileId: "file-project-shared" };

// The TUI host reports platform.idiom "terminal", where StoredIcon honestly
// draws no image bytes. This harness plays a live desktop row under that host;
// flip the product's one test seam so the real <Image> path runs.
setStoredIconImagesForTest(true);
resetFileTickets();
store.skipBootForTest();
store.identity.set({
  tenantId: "t-icon-tickets",
  accountId: "owner",
  username: "owner",
  displayName: "Owner",
  disabled: false,
  isSuperAdmin: false,
  permissions: {},
});
setEffectivePermissions({ "session.read": "own", "project.read": "own" }, false);
const sessionRow = (sessionId: string, title: string, minute: number) => ({
  sessionId,
  title,
  updatedAt: `2026-12-15T08:${String(minute).padStart(2, "0")}:00Z`,
  lastMessageAt: `2026-12-15T08:${String(minute).padStart(2, "0")}:00Z`,
  bot: { id: "bot-shared", name: "运营助手", title: "运营", avatar: sharedAvatar },
  projectChips: [{ projectId: project.projectId, name: project.name, logo: sharedLogo }],
});
const iconSessions = () => [
  sessionRow("s-icon-a", "图标会话 A", 15),
  sessionRow("s-icon-b", "图标会话 B", 14),
  ...Array.from({ length: 14 }, (_, index) => sessionRow(`s-icon-c${String(index).padStart(2, "0")}`, `图标会话 C${index}`, 13 - index)),
];
store.mergeSessionsForTest(iconSessions());

resetCapabilitiesForTest();
setClientCapabilities({});
setDeploymentCapabilities({ features: {} });
store.setIdentityTransport(identityApi);
store.useHTTPForTest(new KeelHttp("", fetchStub));
workNavigation.selectMode("sessions");
void workNavigation.ensureLoaded();

host.on("tickets:release", () => {
  for (const release of releases.splice(0)) release();
});

/** A normal live-list update (SSE or a refresh): the pending icon set is the
 * same, so the list's absolute ticket deadline must not move. */
let sessionTick = 0;
host.on("session:tick", () => {
  sessionTick += 1;
  store.mergeSessionsForTest(iconSessions().map((row) => ({ ...row, title: `${row.title} ·${sessionTick}` })));
});

mount(() => (
  <View style={{ flex: 1 }}>
    <Text testID="ticket-target">{`target=${platform.idiom}:${platform.os}`}</Text>
    <Text testID="ticket-audiences">{`audiences=${JSON.stringify(audiences())}`}</Text>
    <Text testID="ticket-selected">{`selected=${selected()}`}</Text>
    <WorkNavigation activeId={null} wide={true} onSelect={(id) => selected.set(id)} />
  </View>
));
