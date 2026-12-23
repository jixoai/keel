// The embeddable board view's runtime seams, pinned without rendering —
// change keel-embeddable-board-view, slice B0.
//
// These are the rules a host relies on and a screen test cannot see directly:
// the embed defaults (read-only canvas, header/filters on, management faces
// off), alias callback semantics, measured-width layout derivation, channel
// pin, slot accessor, query notification without route writes, and the app
// defaults when no runtime is installed.
import { afterEach, beforeEach, expect, test } from "nsh/test";
import { windowSize, type JSX } from "nsh";
import { boardStore, defaultBoardQuery, type BoardQuery } from "../data/board";
import { store } from "../data/store";
import type { BoardViewNavigationIntent } from "./board-contract";
import {
  BOARD_VIEW_TWO_PANE_MIN_PX,
  boardViewBack,
  boardViewChannel,
  boardViewCompact,
  boardViewDensity,
  boardViewLayout,
  boardViewMeasuresView,
  boardViewMobile,
  boardViewNavigate,
  boardViewOpenTask,
  boardViewProjectFilter,
  boardViewQueryChange,
  boardViewReadOnly,
  boardViewResetMeasuredWidth,
  boardViewRuntime,
  boardViewSetMeasuredWidth,
  boardViewSlot,
  boardViewTwoPane,
  boardViewView,
  boardViewVisibility,
  boardViewWidth,
  boardViewWorkspace,
  createBoardViewRuntime,
  setBoardViewRuntime,
} from "./board-runtime";
import {
  chatViewReadOnly,
  chatViewRuntime,
  createChatViewRuntime,
  setChatViewRuntime,
} from "./runtime";

const resetRoute = () => {
  store.skipBootForTest();
  store.openChapter("workspace");
};

beforeEach(() => {
  boardViewResetMeasuredWidth();
  setBoardViewRuntime(null);
  setChatViewRuntime(null);
  boardStore.reset();
  resetRoute();
});

afterEach(() => {
  boardViewResetMeasuredWidth();
  setBoardViewRuntime(null);
  setChatViewRuntime(null);
  boardStore.reset();
  store.setBoardSearch("");
});

test("embed defaults: read-only canvas, header/filters on, management faces off", () => {
  const runtime = createBoardViewRuntime({});
  expect(runtime.readOnly()).toBe(true);
  expect(runtime.visibility("header")).toBe(true);
  expect(runtime.visibility("filters")).toBe(true);
  for (const key of ["newTask", "channelAdmin", "sync", "automation"] as const) {
    expect(runtime.visibility(key)).toBe(false);
  }
  expect(runtime.density()).toBe("comfortable");
  expect(runtime.layout()).toBe("auto");
  expect(runtime.projectFilter()).toBe(false);
  expect(runtime.measuresView()).toBe(true);
  expect(runtime.readOnly()).toBe(true);

  // Explicit switches: readOnly:false opts into task writes; visibility can
  // hide header/filters, but management faces never render in the embed.
  const explicit = createBoardViewRuntime({
    readOnly: false,
    visibility: { header: false, filters: false, newTask: true, channelAdmin: true, sync: true, automation: true },
  });
  expect(explicit.readOnly()).toBe(false);
  expect(explicit.visibility("header")).toBe(false);
  expect(explicit.visibility("filters")).toBe(false);
  for (const key of ["newTask", "channelAdmin", "sync", "automation"] as const) {
    expect(explicit.visibility(key)).toBe(false);
  }
});

test("props are read at call time: changing a reactive prop updates the runtime", () => {
  let readOnlyValue: boolean | undefined = undefined;
  let visibilityHeader = true;
  let channel = "tasks/777";
  const props = {
    get readOnly() {
      return readOnlyValue;
    },
    get visibility() {
      return { header: visibilityHeader };
    },
    get channel() {
      return channel;
    },
  };
  const runtime = createBoardViewRuntime(props);
  expect(runtime.readOnly()).toBe(true);
  expect(runtime.visibility("header")).toBe(true);
  expect(runtime.channel()).toBe("tasks/777");

  readOnlyValue = false;
  visibilityHeader = false;
  channel = "tasks/809";
  expect(runtime.readOnly()).toBe(false);
  expect(runtime.visibility("header")).toBe(false);
  expect(runtime.channel()).toBe("tasks/809");
});

test("channel pin: props.channel wins over initialQuery.channel; no pin stays empty", () => {
  const pinned = createBoardViewRuntime({
    channel: "tasks/777",
    initialQuery: { channel: "work", state: "all", project: "project-1" },
  });
  expect(pinned.channel()).toBe("tasks/777");
  // initialQuery.channel is never adopted as the pin on its own.
  const initialOnly = createBoardViewRuntime({ initialQuery: { channel: "work" } });
  expect(initialOnly.channel()).toBe("");
  const absent = createBoardViewRuntime({});
  expect(absent.channel()).toBe("");
});

test("view defaults: embed faces speak queue; the app default follows the route", () => {
  const embedTask = createBoardViewRuntime({ view: "task", taskId: "809" });
  expect(embedTask.view()).toBe("queue");
  expect(createBoardViewRuntime({ view: "queue", taskId: "809" }).view()).toBe("queue");
  expect(createBoardViewRuntime({}).view()).toBe("queue");

  // No runtime: the app's route view stands.
  expect(boardViewRuntime()).toBe(null);
  expect(boardViewView()).toBe("queue");
  store.openBoard("sync", null, "");
  expect(boardViewView()).toBe("sync");
  store.openBoard("automation", null, "");
  expect(boardViewView()).toBe("automation");
});

test("alias callbacks: openTask/back run both handlers; missing is no-op; throws are swallowed", () => {
  const calls: string[] = [];
  const runtime = createBoardViewRuntime({
    onOpenTask: (taskId) => calls.push(`open:${taskId}`),
    onBack: () => calls.push("back"),
    onNavigate: (intent) => calls.push(`nav:${intent.kind}${intent.kind === "task" ? `:${intent.taskId}` : ""}`),
  });
  runtime.openTask("809");
  runtime.back();
  expect(calls).toEqual(["open:809", "nav:task:809", "back", "nav:back"]);

  // navigate() touches only onNavigate; the aliases are for openTask/back.
  calls.length = 0;
  runtime.navigate({ kind: "workspace" });
  runtime.navigate({ kind: "view", view: "sync" });
  expect(calls).toEqual(["nav:workspace", "nav:view"]);

  // Both handlers supplied: the alias runs first, then onNavigate. A throwing
  // alias handler must not stop onNavigate; a throwing onNavigate must not
  // escape to the board.
  const events: string[] = [];
  const throwingAlias = createBoardViewRuntime({
    onOpenTask: () => {
      events.push("alias");
      throw new Error("host bug");
    },
    onBack: () => {
      events.push("back-alias");
      throw new Error("host bug");
    },
    onNavigate: (intent) => events.push(`nav:${intent.kind}`),
  });
  expect(() => throwingAlias.openTask("42")).not.toThrow();
  expect(() => throwingAlias.back()).not.toThrow();
  expect(events).toEqual(["alias", "nav:task", "back-alias", "nav:back"]);

  const throwingNav = createBoardViewRuntime({
    onNavigate: () => {
      throw new Error("host bug");
    },
  });
  expect(() => throwingNav.openTask("42")).not.toThrow();
  expect(() => throwingNav.back()).not.toThrow();
  expect(() => throwingNav.navigate({ kind: "workspace" })).not.toThrow();
  expect(() => throwingNav.workspace()).not.toThrow();

  // No handlers: every navigation is a no-op.
  const silent = createBoardViewRuntime({});
  expect(() => {
    silent.openTask("42");
    silent.back();
    silent.navigate({ kind: "queue" });
    silent.workspace();
  }).not.toThrow();
});

test("layout readers: auto derives from width; compact/wide force; measured width falls back to the window", () => {
  const win = windowSize().width;
  const auto = createBoardViewRuntime({});
  expect(auto.layout()).toBe("auto");
  expect(auto.width()).toBe(win);
  expect(auto.mobile()).toBe(win <= 767);
  expect(auto.twoPane()).toBe(win >= BOARD_VIEW_TWO_PANE_MIN_PX);
  expect(auto.compact()).toBe(auto.mobile());

  // Measured width replaces the window width until reset.
  boardViewSetMeasuredWidth(767);
  expect(auto.width()).toBe(767);
  expect(auto.mobile()).toBe(true);
  expect(auto.compact()).toBe(true);
  expect(auto.twoPane()).toBe(false);
  boardViewSetMeasuredWidth(768);
  expect(auto.mobile()).toBe(false);
  expect(auto.compact()).toBe(false);
  boardViewSetMeasuredWidth(900);
  expect(auto.mobile()).toBe(false);
  expect(auto.compact()).toBe(false);
  expect(auto.twoPane()).toBe(false);
  boardViewSetMeasuredWidth(1179);
  expect(auto.twoPane()).toBe(false);
  boardViewSetMeasuredWidth(1180);
  expect(auto.twoPane()).toBe(true);
  expect(auto.mobile()).toBe(false);
  boardViewSetMeasuredWidth(600);
  expect(auto.width()).toBe(600);
  boardViewSetMeasuredWidth(Number.NaN);
  expect(auto.width()).toBe(600);
  boardViewResetMeasuredWidth();
  expect(auto.width()).toBe(win);
  expect(auto.mobile()).toBe(win <= 767);
  expect(auto.twoPane()).toBe(win >= BOARD_VIEW_TWO_PANE_MIN_PX);
  expect(auto.compact()).toBe(auto.mobile());

  // layout=compact forces the compact single-column form even on a wide width.
  boardViewSetMeasuredWidth(1440);
  const compact = createBoardViewRuntime({ layout: "compact" });
  expect(compact.layout()).toBe("compact");
  expect(compact.mobile()).toBe(true);
  expect(compact.compact()).toBe(true);
  expect(compact.twoPane()).toBe(false);

  // layout=wide forces the wide form even on a narrow measured width.
  boardViewSetMeasuredWidth(600);
  const wide = createBoardViewRuntime({ layout: "wide" });
  expect(wide.layout()).toBe("wide");
  expect(wide.mobile()).toBe(false);
  expect(wide.compact()).toBe(false);
  expect(wide.twoPane()).toBe(true);
});

test("slot accessor returns the host element by key; projectFilter and measuresView are embed values", () => {
  const header = { tag: "header" } as unknown as JSX.Element;
  const footer = { tag: "footer" } as unknown as JSX.Element;
  const empty = { tag: "empty" } as unknown as JSX.Element;
  const runtime = createBoardViewRuntime({ slots: { header, footer, empty } });
  expect(runtime.slot("header")).toBe(header);
  expect(runtime.slot("footer")).toBe(footer);
  expect(runtime.slot("empty")).toBe(empty);
  expect(runtime.projectFilter()).toBe(false);
  expect(runtime.measuresView()).toBe(true);

  const bare = createBoardViewRuntime({});
  expect(bare.slot("header")).toBeUndefined();
  expect(bare.slot("footer")).toBeUndefined();
  expect(bare.slot("empty")).toBeUndefined();

  setBoardViewRuntime(runtime);
  expect(boardViewSlot("header")).toBe(header);
  expect(boardViewSlot("empty")).toBe(empty);
});

test("queryChange notifies only: parsed query delivered, no route or board-query writes", () => {
  const seen: BoardQuery[] = [];
  const runtime = createBoardViewRuntime({
    onQueryChange: (query) => seen.push(query),
  });
  setBoardViewRuntime(runtime);
  const routeBefore = store.route();
  const viewBefore = store.routeBoardView();
  const objectBefore = store.routeObjectId();
  const searchBefore = store.routeSearch();
  const queryBefore = boardStore.query();

  boardViewQueryChange("state=all&channel=work&label=bug%3Dyes&owner=me&for=pool&archived=1&project=p1");
  expect(seen).toEqual([
    {
      state: "all",
      channel: "work",
      labelKey: "bug",
      labelValue: "yes",
      owner: "me",
      for: "pool",
      archived: true,
      project: "p1",
    },
  ]);
  expect(store.route()).toBe(routeBefore);
  expect(store.routeBoardView()).toBe(viewBefore);
  expect(store.routeObjectId()).toBe(objectBefore);
  expect(store.routeSearch()).toBe(searchBefore);
  expect(boardStore.query()).toEqual(queryBefore);

  // A runtime without a handler is still notify-only: nothing is written.
  setBoardViewRuntime(createBoardViewRuntime({}));
  boardViewQueryChange("state=all");
  expect(store.routeSearch()).toBe(searchBefore);
  expect(boardStore.query()).toEqual(queryBefore);

  // A throwing host reporter is swallowed.
  const throwing = createBoardViewRuntime({
    onQueryChange: () => {
      throw new Error("host bug");
    },
  });
  setBoardViewRuntime(throwing);
  expect(() => boardViewQueryChange("state=all")).not.toThrow();
  expect(store.routeSearch()).toBe(searchBefore);
});

test("active runtime navigation delegates to host callbacks and writes no route", () => {
  const events: string[] = [];
  const runtime = createBoardViewRuntime({
    onOpenTask: (taskId) => events.push(`open:${taskId}`),
    onBack: () => events.push("back"),
    onNavigate: (intent: BoardViewNavigationIntent) =>
      events.push(intent.kind === "task" ? `nav:task:${intent.taskId}` : intent.kind === "view" ? `nav:view:${intent.view}` : `nav:${intent.kind}`),
    onQueryChange: (query) => events.push(`query:${query.state}`),
  });
  setBoardViewRuntime(runtime);
  const routeBefore = store.route();
  const viewBefore = store.routeBoardView();
  const objectBefore = store.routeObjectId();
  const searchBefore = store.routeSearch();
  const queryBefore = boardStore.query();

  boardViewOpenTask("809");
  boardViewBack();
  boardViewNavigate({ kind: "workspace" });
  boardViewWorkspace();
  boardViewNavigate({ kind: "view", view: "sync" });
  boardViewNavigate({ kind: "queue" });
  boardViewQueryChange("state=all");

  expect(events).toEqual([
    "open:809",
    "nav:task:809",
    "back",
    "nav:back",
    "nav:workspace",
    "nav:workspace",
    "nav:view:sync",
    "nav:queue",
    "query:all",
  ]);
  expect(store.route()).toBe(routeBefore);
  expect(store.routeBoardView()).toBe(viewBefore);
  expect(store.routeObjectId()).toBe(objectBefore);
  expect(store.routeSearch()).toBe(searchBefore);
  expect(boardStore.query()).toEqual(queryBefore);
});

test("app defaults without a runtime keep today's behavior", () => {
  expect(boardViewRuntime()).toBe(null);
  expect(boardViewReadOnly()).toBe(false);
  for (const key of ["header", "filters", "newTask", "channelAdmin", "sync", "automation"] as const) {
    expect(boardViewVisibility(key)).toBe(true);
  }
  expect(boardViewSlot("header")).toBeUndefined();
  expect(boardViewSlot("footer")).toBeUndefined();
  expect(boardViewSlot("empty")).toBeUndefined();
  expect(boardViewDensity()).toBe("comfortable");
  expect(boardViewLayout()).toBe("auto");
  expect(boardViewChannel()).toBe("");
  expect(boardViewProjectFilter()).toBe(true);
  expect(boardViewMeasuresView()).toBe(false);
  expect(boardViewWidth()).toBe(windowSize().width);
  expect(boardViewMobile()).toBe(windowSize().width <= 767);
  expect(boardViewTwoPane()).toBe(windowSize().width >= BOARD_VIEW_TWO_PANE_MIN_PX);
  expect(boardViewCompact()).toBe(false);

  // Ambient navigation maps intents to the app store.
  store.openChapter("workspace");
  boardViewOpenTask("809");
  expect(store.route()).toBe("board");
  expect(store.routeObjectId()).toBe("809");
  boardViewBack();
  expect(store.route()).toBe("board");
  expect(store.routeObjectId()).toBe(null);
  boardViewWorkspace();
  expect(store.route()).toBe("workspace");

  boardViewNavigate({ kind: "task", taskId: "42" });
  expect(store.routeObjectId()).toBe("42");
  boardViewNavigate({ kind: "back" });
  expect(store.routeObjectId()).toBe(null);
  boardViewNavigate({ kind: "workspace" });
  expect(store.route()).toBe("workspace");
  boardViewNavigate({ kind: "view", view: "sync" });
  expect(store.route()).toBe("board");
  expect(store.routeBoardView()).toBe("sync");
  boardViewNavigate({ kind: "view", view: "automation" });
  expect(store.routeBoardView()).toBe("automation");

  // The queue intent carries the board's current serialized search.
  boardStore.query.set({ ...defaultBoardQuery(), state: "all", channel: "work" });
  boardViewNavigate({ kind: "queue" });
  expect(store.route()).toBe("board");
  expect(store.routeBoardView()).toBe("queue");
  expect(store.routeSearch()).toBe("state=all&channel=work");
  boardViewNavigate({ kind: "view", view: "sync" });
  expect(store.routeSearch()).toBe("");
});

test("app queryChange writes the URL only when the serialized search differs", () => {
  resetRoute();
  expect(store.routeSearch()).toBe("");
  const original = store.setBoardSearch;
  const writes: string[] = [];
  store.setBoardSearch = (search: string) => {
    writes.push(search);
    original.call(store, search);
  };
  try {
    boardViewQueryChange("state=all");
    expect(writes).toEqual(["state=all"]);
    expect(store.routeSearch()).toBe("state=all");
    boardViewQueryChange("?state=all");
    expect(writes).toEqual(["state=all"]);
    boardViewQueryChange("state=all");
    expect(writes).toEqual(["state=all"]);
    boardViewQueryChange("state=open");
    expect(writes).toEqual(["state=all", "state=open"]);
    expect(store.routeSearch()).toBe("state=open");
  } finally {
    store.setBoardSearch = original;
  }
});

test("board and chat runtime slots are separate and never clear each other", () => {
  const chat = createChatViewRuntime({});
  setChatViewRuntime(chat);
  const board = createBoardViewRuntime({ channel: "tasks/777" });
  setBoardViewRuntime(board);

  expect(chatViewRuntime()).toBe(chat);
  expect(boardViewRuntime()).toBe(board);
  expect(chatViewReadOnly()).toBe(false);
  expect(boardViewChannel()).toBe("tasks/777");

  setBoardViewRuntime(null);
  expect(chatViewRuntime()).toBe(chat);
  expect(boardViewRuntime()).toBe(null);
  expect(boardViewChannel()).toBe("");

  setChatViewRuntime(null);
  expect(chatViewRuntime()).toBe(null);
});
