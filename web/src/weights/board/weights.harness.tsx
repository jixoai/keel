// TUI harness for the board Weights' facts seam (issue #717, Keel-Weight).
//
// Mounts a production board Weight with facts supplied through the `facts`
// prop — the same derived resolver the live store drives — so tests can prove
// the machine derives the face from facts and that a forged/mismatched face
// cannot render. No `state` prop exists on any board Weight.
import { host, mount, View } from "nsh";
import { color, space } from "../../ui/kit";
import { BoardQueue } from "./queue-weight";
import { BoardSyncStatus } from "./sync-weight";
import type { BoardQueueFacts } from "./queue.machine";
import type { BoardSyncFacts } from "./sync.machine";

const QUEUE_BASE: BoardQueueFacts = {
  phase: "ready",
  rowCount: 3,
  loading: false,
  error: false,
  stale: false,
  more: false,
  hasMore: false,
  channelsLoaded: true,
  channelCount: 1,
  canCreateChannel: true,
  canWrite: true,
  canManage: true,
  readOnly: false,
  newTaskVisible: true,
  channelAdminVisible: true,
  filtered: false,
  archived: false,
  archivedUnsupported: false,
  project: "",
  projectPhase: "idle",
};

const SYNC_BASE: BoardSyncFacts = {
  canManage: true,
  phase: "ready",
  hasData: false,
  entryCount: 0,
  statusKeyCount: 0,
  stale: false,
  switchBusy: false,
  switchError: false,
};

function Body() {
  const kind = () => String(host.params.kind ?? "queue");
  const face = () => String(host.params.face ?? "success");
  if (kind() === "queue") {
    const facts = (): BoardQueueFacts => {
      switch (face()) {
        case "loading":
          return { ...QUEUE_BASE, loading: true, rowCount: 0, phase: "loading" };
        case "error":
          return { ...QUEUE_BASE, error: true, rowCount: 0, phase: "error" };
        case "filtered":
          return { ...QUEUE_BASE, rowCount: 0, filtered: true };
        case "empty":
          return { ...QUEUE_BASE, rowCount: 0 };
        default:
          return QUEUE_BASE;
      }
    };
    return (
      <BoardQueue
        facts={facts()}
        onOpenTask={() => {}}
        onNewTask={() => {}}
        onCreateChannel={() => {}}
      />
    );
  }
  if (kind() === "sync") {
    const facts = (): BoardSyncFacts => {
      switch (face()) {
        case "loading":
          return { ...SYNC_BASE, phase: "loading", hasData: false };
        case "error":
          return { ...SYNC_BASE, phase: "error", hasData: false };
        case "permission":
          return { ...SYNC_BASE, canManage: false };
        default:
          return SYNC_BASE;
      }
    };
    return <BoardSyncStatus facts={facts()} />;
  }
  return <View />;
}

function Harness() {
  return (
    <View testID="weight-board-harness" style={{ flex: 1, backgroundColor: color.background, padding: space.md }}>
      <Body />
    </View>
  );
}

mount(Harness);
