// The session list — the *content* of the workspace's WorkNavigation column
// (change keel-harness-shell, tasks L1–L3; S2-C #528 removed the old Sidebar
// chrome).
//
// The workspace content page owns the column this screen fills: its default and
// minimum width, container-relative ceiling, keyboard step and persisted width
// key live in `web/src/screens/workspace-columns.tsx` + the kept
// `resizable.tsx`/`resizable-pane.tsx` utilities. This file draws no width, no
// breakpoint and no other shell number of its own (`scripts/kit-imports.mjs`
// gates that), and it never mounts a Sidebar — the content page does.
//
// What the panel holds, top to bottom:
//   · the header row — h-12 (`WORKSPACE_SHELL_HEADER_HEIGHT_PX`, the height the
//     shell gives its own header): the logo tile (12px-rounded, the reference's
//     titlebar mark), the wordmark and the single primary new-session button.
//     The settings entry is the shell's (the desktop rail's bottom row, the
//     phone's bottom-bar gear), so the list does not repeat it (A4.4f).
//   · the search field — the kit's `Input` (the hand-drawn glass pill is gone).
//   · the rows — `Each` over the store's own order, so a refresh that only
//     changes state updates rows in place (the polish change's C5). A row is a
//     clickable composition in the kit's vocabulary: a `View` that takes the
//     press (`role="button"`, one `accessibilityLabel`,
//     `accessibilityState.selected`), flat like the reference's
//     (`TaskListItem.tsx:570-577`: no fill, no outline, `radius.md`) with the
//     theme's washes for the pointer and for the selection, and the title /
//     preview / relative time and the one run-state Badge. Its actions are a
//     `DropdownMenu` that shows while the pointer is on the row (or the row is
//     the open one — a terminal has no hover), and the right click — or a
//     held finger — is the kit's `ContextMenu`; the row is that menu's
//     *content*, never its anchored element, so its own name stays its own.
//     An untitled session
//     reads「新会话 · <相对时间>」(`src/ui/session-title.ts` is the title's single
//     source — the rows, the workspace header and the conversation read one
//     name), and a raw session id is never rendered.
//   · no footer: the connection status moved to the settings page's account
//     card (A4.4f), together with the token-level switch. The product surface
//     carries no mode wording at all (task X1).
//
// Registered deviations from the zcode reference:
//   · v2 selection is deliberately narrower than a full-row face: a 3px jade
//     rail plus a 3% jade tint, using the product's selection tokens.
//   · the rows are flat like the reference's (`TaskListItem.tsx:570-577`): no
//     fill, no outline, `radius.md`, and their actions appear on the pointer
//     (or on the open row in a terminal). The washes are the only faces: a
//     card face made the selected row the darkest one on the column (round-2
//     review), and an outline around every row turned the column into eleven
//     competing cards that starved the titles.
//   · the panel header names the list only (会话 / AI 员工会话): the product
//     brand lives in the global system bar, not twice on one screen.
import { Clipboard, cleanup, effect, Text, type TextStyle, untracked, View } from "nsh";
import type { SessionSummary } from "../data/contract";
import { store } from "../data/store";
import { formatTime, plainPreview } from "../data/wire";
import {
  Badge,
  Button,
  ContextMenu,
  DropdownMenu,
  type MenuAction,
  Empty,
  Input,
  Tabs,
  touchTargetStyle,
  ScrollArea,
  Skeleton,
  WORKSPACE_SHELL_HEADER_HEIGHT_PX,
  alpha,
  box,
  color,
  focusRing,
  radius,
  rowHeight,
  space,
  typeScale,
  useMotion,
  weight,
  type BadgeVariant,
  corners,
} from "../ui/kit";
import {
  conversationState,
  queueDetail,
  runStateLabel,
  sessionState,
  type QueueFacts,
  type RunState,
} from "../ui/run-state";
import { sessionTitle } from "../ui/session-title";
import { exportSummary, searchAvailable, sessionQueryAccess } from "../data/session-query";
import { PluginSidebarSlot } from "../plugins/slots";
import { canDeleteSession, requestDelete } from "./delete-dialog";
import { canFreezeSession, openSessionFreeze } from "./session-freeze";
import { isMobile } from "./books/common";
import { createWeightController } from "../weights/runtime";
import { machine as sessionListMachine, sessionListStateOf, type SessionListState } from "../weights/workspace-nav/session-list.machine";
import { machine as sessionSourceMachine, type SessionSourceState } from "../weights/workspace-nav/session-source.machine";
import { machine as rowInteractionMachine, type RowInteractionState } from "../weights/workspace-nav/row-interaction.machine";
import type { WeightPort } from "../weights/types";
import {
  rowInteractionFactOf,
  rowFocusIn,
  rowFocusOut,
  rowHoverEnter,
  rowHoverLeave,
  sessionListQuery,
  sessionListRefreshing,
  sessionListSource,
} from "../data/work-navigation-view";

// The list's query / source filter / refreshing live in the view seam
// (`data/work-navigation-view.ts`); the SessionListMachine derives the visible
// phase and the SessionSourceMachine owns the source filter (#717, Keel-Weight).
const query = () => sessionListQuery();
const refreshing = () => sessionListRefreshing();
/** The list's source filter: every visible session, only mine, or the ones
 * shared with me (direct, group or team — the server's `sharedWithMe` already
 * folds those into one caller relative fact). */
const source = () => sessionListSource() as SessionSourceState;
// The server-backed message search stays debounced in the screen effect below
// (its timer is an effect, not state); the controller's effects carry the
// intent and land through this port when the host wires a transport.
const sessionListPort: WeightPort = {
  search: () => {},
  "clear-search": () => {},
};
const sessionListController = createWeightController<SessionListState, Parameters<typeof sessionListMachine.transition>[1]>(sessionListMachine, sessionListPort);
const sessionSourceController = createWeightController<SessionSourceState, Parameters<typeof sessionSourceMachine.transition>[1]>(sessionSourceMachine);

/** A row is 「我的」 when I own it OR I created it (a human-created Bot
 * session is owned by the Bot's Profile Account while its creator stays
 * createdByAccountId; #715). An unrelated true share is neither. */
export const isMine = (row: SessionSummary): boolean => {
  const me = store.identity()?.accountId;
  if (!me) return false;
  return row.ownerAccountId === me || row.createdByAccountId === me;
};

/** The row's preview line: the last message, or the fact that there is none.
 * A session shared with this reader says who shared it first — that is the one
 * fact the reader needs before opening it. The title is not derived here:
 * `../ui/session-title` is its single source (the list rows, the workspace
 * header and the conversation read one name). */
const summaryOf = (row: SessionSummary): string => {
  const preview = plainPreview(row.lastMessage) || "还没有消息";
  if (row.sharedWithMe && row.ownerDisplayName) return `由 ${row.ownerDisplayName} 共享 · ${preview}`;
  return preview;
};

/** The one-word state of a row: the server's queued status wins (the
 * conversation view has no queue fact), then the active row projects the open
 * conversation (which knows about stopping), every other row projects
 * runStatus. A client-side queue fact never speaks for the server: only a row
 * whose runStatus is still queued may render 排队中. */
const rowStateOf = (row: SessionSummary, active: boolean): RunState => {
  const state = sessionState(row.runStatus);
  if (state === "queued") return "queued";
  if (active && store.conversation()) return conversationState(store.conversation());
  return state;
};

/** The single status word a row shows, or none at all.
 *
 * A parked question is not a run: `waiting` gets the badge and never motion
 * (the polish change's C2). A queued admission always gets its badge — even on
 * the active row — with the FIFO position/ETA the server reported; otherwise
 * the active row stays quiet about its own run because the conversation's
 * header already says what it is doing. A failure is never hidden. */
const rowBadgeOf = (
  state: RunState,
  waiting: boolean,
  active: boolean,
  queue?: QueueFacts,
): { variant: BadgeVariant; label: string; icon?: "clock" | "alert" } | null => {
  if (waiting) return { variant: "warning", label: runStateLabel.waiting, icon: "clock" };
  if (state === "queued") return { variant: "info", label: queueDetail(queue), icon: "clock" };
  if (active) return null;
  if (state === "failed") return { variant: "destructive", label: runStateLabel.failed, icon: "alert" };
  if (state === "running") return { variant: "info", label: runStateLabel.running };
  if (state === "stopping" || state === "reconnecting") return { variant: "warning", label: runStateLabel[state] };
  return null;
};

/** The search's own emphasis: the matched run of a title/preview, in the theme's
 * mark pair (the kit has no highlight primitive; this is one `Text` span). */
function Highlighted(props: { text: string; style: TextStyle }) {
  const parts = () => {
    const needle = query().trim().toLowerCase();
    if (!needle) return [{ text: props.text, match: false }];
    const haystack = props.text.toLowerCase();
    const out: Array<{ text: string; match: boolean }> = [];
    let index = 0;
    while (index < props.text.length) {
      const at = haystack.indexOf(needle, index);
      if (at < 0) {
        out.push({ text: props.text.slice(index), match: false });
        break;
      }
      if (at > index) out.push({ text: props.text.slice(index, at), match: false });
      out.push({ text: props.text.slice(at, at + needle.length), match: true });
      index = at + needle.length;
    }
    return out;
  };
  return (
    <Text style={props.style}>
      {parts().map((part) =>
        part.match ? (
          <Text style={{ backgroundColor: color.mark, color: color.markForeground }}>{part.text}</Text>
        ) : (
          part.text
        ),
      )}
    </Text>
  );
}

/** One row of the list: pressable, selectable, and the subject of two menus —
 * the trailing `DropdownMenu` (a pointer, the wide layout) and the
 * `ContextMenu` a right click (or a held finger) opens over it. */
function SessionRow(props: { row: () => SessionSummary; active: boolean; wide: boolean; onSelect: () => void }) {
  const row = () => props.row();
  const title = () => sessionTitle(row());
  const preview = () => summaryOf(row());
  const time = () => formatTime(row().lastMessageAt);
  const waiting = () => store.waiting(row().sessionId);
  const badge = () => rowBadgeOf(rowStateOf(row(), props.active), waiting(), props.active, row().queue);
  const openDelete = () => requestDelete(row().sessionId, title());
  /** Export the session's transcript (one bounded page) to the clipboard. The
   * read is the server's export; this only delivers the exact lines it
   * returned, so no second export shape exists in the client. */
  const openExport = async () => {
    try {
      const { view, jsonl } = await sessionQueryAccess.exportSession(row().sessionId);
      if (jsonl) await Clipboard.writeText(jsonl);
      store.flash({ tone: view.messages?.length ? "success" : "info", text: exportSummary(view) });
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      store.flash({ tone: "danger", text: `导出失败：${message}` });
    }
  };
  /** The pointer is on the row: the wide layout's overflow action only shows
   * then (or while the row is the open one — a terminal has no hover). */
  const rowKey = `list:${row().sessionId}`;
  const rowFacts = () => rowInteractionFactOf(rowKey);
  const hovered = () => rowFacts().hovered;
  /** The keyboard focus is on (or inside) the row. The overflow action is
   * pointer-only unless this is tracked too: a row is `focusable`, so Tab
   * lands on it, and without this the one control that reaches 「删除会话」
   * would stay unmounted for every keyboard user (2.1.1: a pointer path with
   * no keyboard path). */
  const focused = () => rowFacts().focused;
  /** The row menu's rows, shared by the wide overflow button and the narrow
   * context menu (design §3.1: one data source, sg renders the rows). */
  const rowMenuItems = (): MenuAction[] => [
    { id: "session:export", label: "导出会话", icon: "download", onSelect: () => void openExport() },
    ...(canFreezeSession(row())
      ? [
          {
            id: "session:freeze",
            label: row().frozen ? "解除冻结" : "冻结会话",
            icon: "lock" as const,
            onSelect: () => openSessionFreeze(row()),
          },
        ]
      : []),
    ...(canDeleteSession(row())
      ? [{ id: "session:delete", label: "删除会话", icon: "trash" as const, destructive: true, onSelect: openDelete }]
      : []),
  ];
  const feedback = useMotion();

  const trigger = (
    // The row is the trigger's *content*, never the trigger's element: the
    // `ContextMenu` gives its slot's accessibility, focus and press props to
    // the one element it is anchored to (and takes them back as the slot
    // reconciles), so the row keeps its own name (`打开会话 <标题>`), role and
    // press handler on a node of its own.
    <View style={{ flexDirection: "column" }}>
      <View
        testID={`session-row-${row().sessionId}`}
        role="button"
        focusable
        onPress={props.onSelect}
        accessibilityLabel={`打开会话 ${title()}`}
        accessibilityState={{ selected: props.active }}
        onMouseEnter={() => rowHoverEnter(rowKey)}
        onMouseLeave={() => rowHoverLeave(rowKey)}
        // Tabbing onto the row reveals the same action the pointer does.
        onFocus={() => rowFocusIn(rowKey)}
        onBlur={() => rowFocusOut(rowKey)}
        // The selected state is a restrained jade wash plus a 3px rail. The
        // row stays flat: no outline, card face or shadow competes with titles.
        selectedStyle={{ backgroundColor: alpha(color.primary, 0.03) }}
        hoverStyle={{ backgroundColor: props.active ? alpha(color.primary, 0.03) : color.hover }}
        activeStyle={feedback.active(0.996, 0.92)}
        focusStyle={focusRing()}
        style={[
          {
            minHeight: rowHeight.sessionTall,
            flexDirection: "row",
            alignItems: "stretch",
            gap: space.md,
            paddingLeft: space.none,
            paddingRight: space.md,
            borderRadius: radius.md,
            ...corners(),
          },
          feedback.transition(),
        ]}
      >
        <View
          testID={`session-row-rail-${row().sessionId}`}
          accessibilityElementsHidden
          style={{
            width: box.selectionRail,
            flexShrink: 0,
            marginVertical: space.sm,
            borderRadius: radius.pill,
            backgroundColor: props.active ? color.primary : "transparent",
          }}
        />
        <View style={{ flexDirection: "column", flex: 1, minWidth: 0, gap: space.xxs, paddingVertical: space.sm }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Highlighted
              text={title()}
              style={{
                flex: 1,
                numberOfLines: 1,
                textOverflow: "ellipsis",
                fontSize: typeScale.base,
                fontWeight: weight.semibold,
                color: color.sidebarForeground,
              }}
            />
            <If when={row().frozen === true}>
              <Badge
                testID={`session-frozen-${row().sessionId}`}
                variant="secondary"
                icon="lock"
                label="只读"
                accessibilityLabel="会话已冻结，只读"
              />
            </If>
            <If when={badge()}>
              {(current) => <Badge variant={current().variant} label={current().label} icon={current().icon} />}
            </If>
          </View>
          {/* The second line is the row's metadata line: the last message, and
              when it was — the title's line keeps the room the timestamp would
              take (a 264px column: a CJK title needs two cells a character, and
              the status word alone eats ten). */}
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Highlighted
              text={preview()}
              style={{
                flex: 1,
                numberOfLines: 1,
                textOverflow: "ellipsis",
                fontSize: typeScale.caption,
                color: color.mutedForeground,
              }}
            />
            <If when={time() !== ""}>
              {/* 12px, not 10: UI text below 12px stops being readable at 1×,
                  and a CJK timestamp at 10px is a smear. `flexShrink: 0` keeps
                  the time whole — the preview next to it is the value allowed
                  to truncate (truncation with no way back is the worse
                  failure). */}
              <Text
                style={{
                  flexShrink: 0,
                  fontSize: typeScale.key,
                  color: color.mutedForeground,
                  fontVariant: ["tabular-nums"],
                }}
              >
                {time()}
              </Text>
            </If>
          </View>
        </View>
        {/* The row's actions are a pointer's — or the keyboard's, once the row
            holds the focus (a terminal has no hover, so the open row keeps
            them too). The title keeps the room they would take. */}
        <If when={props.wide && (hovered() || focused() || props.active)}>
          <DropdownMenu
            accessibilityLabel={`会话操作 ${title()}`}
            trigger={
              <Button
                icon="dots"
                size="icon"
                variant="ghost"
                accessibilityLabel="会话操作"
                tooltip="会话操作"
              />
            }
            items={rowMenuItems()}
          />
        </If>
      </View>
    </View>
  );

  return (
    <ContextMenu
      accessibilityLabel={`会话操作 ${title()}`}
      trigger={trigger}
      items={rowMenuItems()}
    />
  );
}

/** The list while the first load runs: the kit's pulsing blocks, one per row. */
function SessionListSkeleton() {
  return (
    <View style={{ flexDirection: "column", gap: space.lg, padding: space.md }}>
      <Skeleton lines={2} accessibilityLabel="正在加载会话" />
      <Skeleton lines={2} />
      <Skeleton lines={2} />
      <Skeleton lines={2} />
    </View>
  );
}

/** A list that could not be read: the reason the store kept, and one retry. */
function SessionListError(props: { message: string; retrying: boolean; onRetry: () => void }) {
  return (
    <View style={{ padding: space.md }}>
      <Empty accessibilityLabel="会话列表加载失败" testID="session-list-error" icon="alert" title="会话列表加载失败" description={props.message} action={<><Button
            variant="outline"
            icon="refresh"
            label="重试"
            loading={props.retrying}
            onPress={props.onRetry}
            testID="session-list-retry"
          /></>} />
    </View>
  );
}

/** No rows at all, or none left after the search: the kit's empty state, with
 * the one action that makes sense in each case. */
function SessionListEmpty(props: { searching: boolean; onNew: () => void }) {
  return (
    <Empty accessibilityLabel={props.searching ? "没有匹配的会话" : "还没有会话"}
      testID="session-list-empty" icon="message" title={props.searching ? "没有匹配的会话" : "还没有会话"} description={props.searching ? "换个关键词，或者清除搜索看看全部会话。" : "新建一个会话，Keel 会从第一条消息开始。"} action={<><If
          when={props.searching}
          else={<Button icon="plus" label="新建会话" onPress={props.onNew} />}
        >
          <Button variant="outline" icon="x" label="清除搜索" onPress={() => {
            sessionListQuery.set("");
            sessionListController.dispatch({ type: "query-clear" });
          }} />
        </If></>} />
  );
}

/** The server-backed message hits for the search box. It sits above the
 * session rows because it can reach sessions the first list page does not
 * hold; a deployment without the read renders nothing here and the local
 * filter still works. */
function MessageHits(props: { onSelect: (id: string) => void }) {
  const hits = () => sessionQueryAccess.hits();
  const searching = () => sessionQueryAccess.searched() && !sessionQueryAccess.loading();
  return (
    <View testID="session-message-hits" style={{ flexDirection: "column", gap: space.xs, paddingHorizontal: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>
          消息结果{hits().length > 0 ? ` · ${hits().length} 条` : ""}
        </Text>
        <If when={sessionQueryAccess.loading()}>
          <Text testID="session-message-search-loading" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            搜索中…
          </Text>
        </If>
      </View>
      <If when={sessionQueryAccess.error() !== null}>
        <Text testID="session-message-search-error" style={{ fontSize: typeScale.sm, color: color.danger }}>
          {sessionQueryAccess.error() ?? ""}
        </Text>
      </If>
      <If when={searching() && hits().length === 0 && sessionQueryAccess.error() === null}>
        <Text testID="session-message-search-empty" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          没有匹配的历史消息。
        </Text>
      </If>
      <Each of={hits()} key={(hit) => `${hit.sessionId}:${hit.seq}`}>
        {(hit) => (
          <View
            testID={`session-message-hit-${hit().sessionId}-${hit().seq}`}
            role="button"
            focusable
            onPress={() => props.onSelect(hit().sessionId)}
            accessibilityLabel={`打开消息 ${hit().sessionTitle}`}
            hoverStyle={{ backgroundColor: color.hover }}
            style={{
              flexDirection: "column",
              gap: space.xxs,
              paddingVertical: space.xs,
              borderBottomWidth: 1,
              borderBottomColor: color.border,
            }}
          >
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
              {hit().sessionTitle || "未命名会话"}
            </Text>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 2 }}>
              {hit().snippet}
            </Text>
          </View>
        )}
      </Each>
      <If when={sessionQueryAccess.hasMore()}>
        <Button
          testID="session-message-search-more"
          variant="ghost"
          size="sm"
          label="继续搜索"
          onPress={() => void sessionQueryAccess.more()}
        />
      </If>
    </View>
  );
}

export function SessionList(props: { onSelect: (id: string) => void; activeId: string | null; wide: boolean }) {
  // A Session belongs to a Bot's draft: the retired global 「新建」 must never
  // create a bot-less Session. This screen now only points at Work's roster.
  const newSession = () => store.flash({ tone: "info", text: "在工作名单里选择一位员工，用「新会话」开始。" });
  // The list machine's phase is derived from live facts; every face below
  // reads it (loading / error / denied / empty / search-empty / refreshing / ready).
  const rows = () => {
    const needle = query().trim().toLowerCase();
    const filter = source();
    const all = store.sessions().filter((row) =>
      filter === "mine" ? isMine(row) : filter === "shared" ? row.sharedWithMe === true : true,
    );
    if (!needle) return all;
    return all.filter((row) => `${sessionTitle(row)} ${summaryOf(row)}`.toLowerCase().includes(needle));
  };
  const facts = () => ({
    loading: store.sessionsLoading(),
    error: store.sessionsError() !== null,
    denied: store.sessionsError() !== null && /无权限|缺少 session\.read/.test(store.sessionsError() ?? ""),
    count: rows().length,
    query: query(),
    refreshing: refreshing(),
  });
  effect(() => {
    untracked(() => sessionListController.dispatch({ type: "facts", facts: facts() }));
  });
  const phase = () => sessionListStateOf(facts());
  // The store's order, filtered only by the search box (never re-sorted, never
  // re-created): a refresh that changes state must not move a row (C5). The
  // search reads what the rows show — title and preview, never the id — so a
  // match is always visible in the row it keeps.
  // The local filter is instant; the server read is debounced so typing does
  // not scan the transcript for every keystroke. It is the one entry into
  // bounded message search.
  effect(() => {
    const text = query().trim();
    if (!searchAvailable() || text.length < 2) {
      sessionQueryAccess.clear();
      return;
    }
    const timer = setTimeout(() => void sessionQueryAccess.search(text), 250);
    cleanup(() => clearTimeout(timer));
  });
  const refresh = async () => {
    sessionListController.dispatch({ type: "refresh-start" });
    sessionListRefreshing.set(true);
    await store.refreshSessions();
    sessionListRefreshing.set(false);
    sessionListController.dispatch({ type: "refresh-end" });
  };
  return (
    <View testID="session-list" style={{ flexDirection: "column", flex: 1, minWidth: 0 }}>
      {/* #228 · 2026-12-12：可发现的新会话入口；正常列表只走实时流。 */}
      <View style={{
        height: WORKSPACE_SHELL_HEADER_HEIGHT_PX, flexShrink: 0,
        flexDirection: "row", alignItems: "center", gap: space.md,
        paddingHorizontal: space.xl, borderBottomWidth: 1, borderColor: color.sidebarBorder,
      }}>
        <Text style={{ flex: 1, fontSize: typeScale.xl, fontWeight: weight.semibold, color: color.sidebarForeground }}>
          会话
        </Text>
        <Button testID="session-new" variant="default" icon="plus" label="新建"
          accessibilityLabel="新建会话" style={touchTargetStyle(isMobile())}
          onPress={newSession} />
      </View>
      {/* L1 · the search: the kit's sg Input, its own field frame and focus ring. */}
      <View style={{ paddingHorizontal: space.md, paddingVertical: space.md }}>
        <Input
          value={query()}
          onChange={(value) => {
            sessionListQuery.set(value);
            sessionListController.dispatch({ type: "query-change", query: value });
          }}
          placeholder={searchAvailable() ? "搜索会话或消息" : "搜索会话"}
          accessibilityLabel="搜索会话"
          testID="session-search"
          icon="search"
          size="md"
        />
      </View>
      {/* The source filter: the server already decided visibility and computed
          `sharedWithMe` against this account, so these are projections of one
          list, never three reads. */}
      <View style={{ paddingHorizontal: space.xl, paddingBottom: space.lg }}>
        <Tabs
          testID="session-source-filter"
          accessibilityLabel="会话来源"
          value={source()}
          onChange={(id) => {
            const next = id as SessionSourceState;
            sessionListSource.set(next);
            sessionSourceController.dispatch({ type: "select", source: next });
          }}
          items={[
            { id: "all", label: "全部", testID: "session-filter-all" },
            { id: "mine", label: "我的", testID: "session-filter-mine" },
            { id: "shared", label: "共享给我", testID: "session-filter-shared" },
          ]}
        />
      </View>
      <ScrollArea
        testID="session-list-scroll"
        accessibilityLabel="会话列表"
        style={{ flex: 1, minHeight: 0 }}
      >
        {/* The branches are separate `If`s, never one ternary over `rows()`:
            a ternary whose condition reads `rows().length` is one computation,
            so every refresh — a new array of the same sessions — re-ran it and
            replaced the rows (a new element each run), deleting and re-creating
            every row's native view. A press that landed in that window found a
            row's label with no native view. Each `If` mounts once for its
            boolean, and the rows below it stay the same nodes. */}
        <If when={searchAvailable() && query().trim().length >= 2}>
          <MessageHits onSelect={props.onSelect} />
        </If>
        <If when={phase() === "loading"}>
          <SessionListSkeleton />
        </If>
        <If when={phase() === "error" || phase() === "denied"}>
          <SessionListError
            message={store.sessionsError() ?? ""}
            retrying={refreshing()}
            onRetry={() => void refresh()}
          />
        </If>
        <If when={phase() === "empty" || phase() === "search-empty"}>
          <SessionListEmpty searching={query().trim().length > 0} onNew={newSession} />
        </If>
        <If when={phase() === "ready" || phase() === "refreshing"}>
          <View style={{ flexDirection: "column", gap: space.none, padding: space.md }}>
            <Each of={rows()} key={(row) => row.sessionId}>
              {(row) => (
                <SessionRow
                  row={row}
                  active={props.activeId === row().sessionId}
                  wide={props.wide}
                  onSelect={() => props.onSelect(row().sessionId)}
                />
              )}
            </Each>
          </View>
        </If>
      </ScrollArea>
      {/* The sidebar slot: plugin contributions that belong beside the session
          list. It renders nothing at all when no plugin contributes (no empty
          strip, no fake row) — the same rule as the top band. */}
      <PluginSidebarSlot />
    </View>
  );
}

