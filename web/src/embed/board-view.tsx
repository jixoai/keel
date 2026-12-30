// KeelHarnessBoardView — the embeddable board surface for one queue + task
// thread — change keel-embeddable-board-view, slice B1.
//
// The host-owned entry that renders the app's existing board (BoardSurface →
// BoardQueue / BoardTaskPage / TaskDialogs) against an injected Keel origin.
// It mirrors KeelHarnessChatView's shape: props/state getters through
// createBoardViewRuntime, a dedicated transport installed by
// store.installBoardTransport (never ChatView's transport or store.auth), a
// bootstrap gate (no-transport / loading / error+retry), and prop-driven
// boardStore effects. It reads no route and writes no route: task open/back/
// workspace and query changes go to the host through the runtime callbacks.
import { cleanup, effect, setColorScheme, View } from "nsh";
import { t } from "nsh/i18n";
import type { KeelHarnessBoardViewProps, BoardViewFace } from "./board-contract";
import {
  boardViewMobile,
  boardViewResetMeasuredWidth,
  boardViewRuntime,
  createBoardViewRuntime,
  setBoardViewRuntime,
} from "./board-runtime";
import { BoardSurface } from "../weights/board/surface-weight";
import { resetBoardUi } from "../weights/board/ui-state";
import { createDerivedWeightController } from "../weights/board/runtime";
import { WeightRoot } from "../weights/board/faces";
import { machine as embedMachine, boardEmbedStateOf, type BoardEmbedEvent, type BoardEmbedFacts, type BoardEmbedState } from "../weights/board/embed.machine";
import { defaultBoardQuery, boardStore, type BoardQuery } from "../data/board";
import { store } from "../data/store";
import { Empty, space } from "../ui/kit";
import { PageError, PageLoading } from "../screens/books/common";

const sameQuery = (left: BoardQuery, right: BoardQuery): boolean =>
  left.state === right.state &&
  left.channel === right.channel &&
  left.labelKey === right.labelKey &&
  left.labelValue === right.labelValue &&
  left.owner === right.owner &&
  left.for === right.for &&
  left.archived === right.archived &&
  left.project === right.project;

/** The effective query for one mount: defaults + initialQuery's filter fields,
 * the pinned `channel` wins, and `project` is forced empty (not an embed
 * filter). `initialQuery.channel` and `initialQuery.project` never apply. */
const effectiveQuery = (channel: string, initial: Partial<BoardQuery> | undefined): BoardQuery => {
  const base = defaultBoardQuery();
  const init = initial ?? {};
  return {
    state: init.state ?? base.state,
    channel,
    labelKey: init.labelKey ?? base.labelKey,
    labelValue: init.labelValue ?? base.labelValue,
    owner: init.owner ?? base.owner,
    for: init.for ?? base.for,
    archived: init.archived ?? base.archived,
    project: "",
  };
};

/** The embed face: `view="task"` (or omitted with a taskId) is the task
 * thread; `view="queue"` ignores a taskId. */
export function boardViewFace(props: Pick<KeelHarnessBoardViewProps, "view" | "taskId">): BoardViewFace {
  if (props.view === "queue") return "queue";
  if (props.view === "task") return "task";
  return props.taskId ? "task" : "queue";
}

/** The task view without a taskId: a designed empty face and no thread read. */
function TaskMissingFace() {
  return (
    <View style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <Empty
        testID="board-view-task-missing"
        accessibilityLabel={t("board.embed.taskMissing.title")}
        icon="inbox"
        title={t("board.embed.taskMissing.title")}
        description={t("board.embed.taskMissing.description")}
      />
    </View>
  );
}

function NoTransportFace() {
  return (
    <View style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <Empty
        testID="board-view-no-transport"
        accessibilityLabel={t("board.embed.noTransport.title")}
        icon="layers"
        title={t("board.embed.noTransport.title")}
        description={t("board.embed.noTransport.description")}
      />
    </View>
  );
}

function LoadingFace() {
  return (
    <View style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <View testID="board-view-loading" style={{ width: "100%", maxWidth: 640 }}>
        <PageLoading rows={4} label={t("board.embed.loading")} testID="board-view-loading-skeleton" mobile={boardViewMobile()} />
      </View>
    </View>
  );
}

/** One bootstrap gate: only a ready transport renders the shared surface. */
function BoardViewGate(props: {
  face: () => BoardViewFace;
  taskId: () => string | null;
  state: () => BoardEmbedState;
  dispatch: (event: BoardEmbedEvent) => void;
}) {
  return (
    <WeightRoot testID="board-embed" title="BoardEmbed" state={props.state()}>
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <If when={props.state() === "loading"} else={<NotLoadingGate {...props} />}>
        <LoadingFace />
      </If>
    </View>
    </WeightRoot>
  );
}

function NotLoadingGate(props: {
  face: () => BoardViewFace;
  taskId: () => string | null;
  state: () => BoardEmbedState;
  dispatch: (event: BoardEmbedEvent) => void;
}) {
  return (
    <If
      when={props.state() === "ready-queue" || props.state() === "ready-task"}
      else={
        <If when={props.state() === "error"} else={<NoTransportFace />}>
          <View style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
            <PageError
              testID="board-view-error"
              title={t("board.embed.error.title")}
              message={t("board.embed.error.description")}
              onRetry={() => props.dispatch({ type: "retry" })}
              retryLabel={t("board.common.retry")}
              retryA11y={t("board.embed.error.retryA11y")}
              buttonSize="field"
              mobile={boardViewMobile()}
            />
          </View>
        </If>
      }
    >
      <BoardSurface
        view="queue"
        taskId={props.face() === "task" ? props.taskId() : null}
      />
    </If>
  );
}

/**
 * One board surface for a host that compiles Keel source. See `board-contract.ts`
 * for every prop and default. The host owns navigation; the view emits intents
 * and never navigates itself.
 */
export function KeelHarnessBoardView(props: KeelHarnessBoardViewProps) {
  const runtime = createBoardViewRuntime(props);
  // The one seam the shared board screens read (readOnly, visibility, slots,
  // layout, channel, navigation). Separate from chatViewRuntime.
  setBoardViewRuntime(runtime);
  cleanup(() => {
    if (boardViewRuntime() === runtime) setBoardViewRuntime(null);
    boardViewResetMeasuredWidth();
  });

  const face = () => boardViewFace(props);
  const missingTask = () => face() === "task" && !(props.taskId ?? "").trim();

  // ---- the host's transport ------------------------------------------------
  // The view's bootstrap face comes from its pure embed machine. Retrying the
  // failed install is an effect of the machine's `retry` event: the port runs
  // the install again directly, so no local retry counter signal is needed.
  let installed = false;
  let installedBase: string | undefined;
  let installedFetch: unknown;
  const installTransport = (forced = false): void => {
    const transport = props.data?.transport;
    if (!transport) {
      // A host that removes the transport mid-mount goes back to the
      // no-transport face: never a stale ready or a host-origin fallback.
      if (installed) {
        installed = false;
        installedBase = undefined;
        installedFetch = undefined;
        store.uninstallBoardTransport();
      }
      return;
    }
    if (!forced && installed && installedBase === transport.baseUrl && installedFetch === transport.fetch) return;
    installed = true;
    installedBase = transport.baseUrl;
    installedFetch = transport.fetch;
    void store.installBoardTransport({ baseUrl: transport.baseUrl, fetch: transport.fetch });
  };
  const embedFacts = (): BoardEmbedFacts => ({
    phase: store.boardTransportPhase(),
    face: face() === "task" ? "task" : "queue",
    taskId: (props.taskId ?? "").trim(),
    hasTransport: !!props.data?.transport,
  });
  const embedController = createDerivedWeightController<BoardEmbedState, BoardEmbedEvent>(
    embedMachine,
    () => boardEmbedStateOf(embedFacts()),
    {
      retry: () => installTransport(true),
      "open-task": () => {},
      back: () => {},
    },
  );
  const embedState = (): BoardEmbedState => embedController.state();
  const embedDispatch = (event: BoardEmbedEvent) => {
    embedController.dispatch(event);
  };
  effect(() => {
    void store.boardTransportPhase();
    installTransport();
  });
  cleanup(() => {
    if (installed) {
      installed = false;
      store.uninstallBoardTransport();
    }
  });

  // ---- prop-driven board store effects -------------------------------------
  let queryKeyApplied = "";
  let lastThread = "";
  let openGeneration = 0;
  effect(() => {
    if (store.boardTransportPhase() !== "ready") {
      queryKeyApplied = "";
      lastThread = "";
      return;
    }
    if (missingTask()) {
      queryKeyApplied = "";
      lastThread = "";
      return;
    }
    const faceNow = face();
    const taskId = faceNow === "task" && (props.taskId ?? "").trim() ? props.taskId! : null;
    const channel = props.channel ?? "";
    const initial = props.initialQuery;
    const propKey = `${channel}|${JSON.stringify(initial ?? null)}`;
    const generation = ++openGeneration;
    let cancelled = false;
    cleanup(() => {
      cancelled = true;
    });
    void boardStore.open().then(() => {
      if (cancelled || generation !== openGeneration) return;
      if (queryKeyApplied !== propKey) {
        queryKeyApplied = propKey;
        const want = effectiveQuery(channel, initial);
        if (!sameQuery(want, boardStore.query())) void boardStore.setQuery(want);
      }
      // The view's own open() already connected once; an idempotent open alone
      // would not resume after a prop-change rerun.
      boardStore.resumeLive();
    });
    if (taskId) {
      if (boardStore.threadId() !== taskId && lastThread !== taskId) {
        lastThread = taskId;
        void boardStore.openThread(taskId);
      }
    } else {
      if (boardStore.threadId() !== null) boardStore.closeThread();
      lastThread = "";
    }
  });
  cleanup(() => {
    boardStore.stopLive();
    boardStore.closeThread();
    resetBoardUi();
  });

  // ---- the theme -----------------------------------------------------------
  effect(() => {
    if (!props.theme) return;
    setColorScheme(props.theme);
  });

  return (
    <View testID="keel-board-view" style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
      <If when={embedState() === "task-missing"} else={<BoardViewGate face={face} taskId={() => props.taskId ?? null} state={embedState} dispatch={embedDispatch} />}>
        <WeightRoot testID="board-embed-missing" title="BoardEmbed" state={embedState()}>
          <TaskMissingFace />
        </WeightRoot>
      </If>
    </View>
  );
}
