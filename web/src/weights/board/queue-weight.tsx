// BoardQueue — keel-board-v1 task 15.1.
//
// The one task list: state tabs, the channel/label/owner/for filters, oldest
// first (the server's order, never re-sorted), a row per task with its state,
// needs, owner and lease/outcome. The five states keep the tabs and filters
// visible, so a retry never loses the reader's place.
import { cleanup, effect, host, Text, View, keymap, platform, type ViewRef } from "nsh";
import { t } from "nsh/i18n";
import { Badge,
  Button,
  Empty,
  ScrollArea,
  Select,
  Sheet,
  Skeleton,
  Tabs,
  color,
  font,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  type BadgeVariant,
  corners,
  iconSize,
  rowHeight,
  column,
  touchTarget,
  touchTargetStyle, overlayHeight } from "../../ui/kit";
import { Icon } from "../../ui/icons";
import {
  BOARD_OPEN_SUB_TABS,
  BOARD_PRIMARY_STATE_TABS,
  boardOpenSubStateOf,
  boardPrimaryStateOf,
  boardStateSubLabel,
  boardStateTabLabel,
  activeFilterCount,
  boardActorName,
  boardChannelSwitcherItems,
  boardDeadlineText,
  boardFailureCopy,
  boardLabelFacets,
  boardLabelFilterTitle,
  boardNeedsText,
  boardQuerySummary,
  boardSearchOf,
  boardStateIcon,
  boardStateLabel,
  boardStateTone,
  boardStore,
  boardVisibleLabels,
  effectiveTaskState,
  emptyQuery,
  visibleQueue,
  type BoardQuery,
  type BoardQueueRow,
  type BoardStateTab,
  type BoardTone,
} from "../../data/board";
import { can } from "../../data/permissions";
import { workNavigation } from "../../data/work-navigation";
import {
  boardViewChannel,
  boardViewDensity,
  boardViewMobile,
  boardViewReadOnly,
  boardViewNavigate,
  boardViewProjectFilter,
  boardViewQueryChange,
  boardViewSlot,
  boardViewView,
  boardViewVisibility,
  boardViewWorkspace,
} from "../../embed/board-runtime";
import { copyText, PageEmpty, PressRow, StateNote, touchStyle } from "./atoms";
import { WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";
import type { WeightPort } from "../types";
import { machine as queueMachine, boardQueueStateOf, type BoardQueueFacts, type BoardQueueState, type BoardQueueEvent } from "./queue.machine";
import { boardDialog } from "./dialog-state";
import { channelManageSheet, filterSheet, newChannelSheet, newTaskSheet } from "./overlay-state";
import {
  filterCloseQuery,
  filterEscapeBindings,
  filterOpenQuery,
  boardQueryNotice,
  boardSurfaceFocused,
  setBoardSurfaceFocusEntry,
  focusBoardSurface,
  newChannelPath,
  projectFilterRetry,
  queueCursor,
  requestFilterSheetClose,
  setBoardQueryNotice,
  takeFilterCloseQuery,
  takeFilterOpenQuery,
  trackFilterEscape,
} from "./ui-state";

// The focus scope's signal + entries live in ui-state; the surface and the
// queue share one scope.
export { boardSurfaceFocused, setBoardSurfaceFocusEntry, focusBoardSurface };

const toneVariant = (tone: BoardTone): BadgeVariant =>
  tone === "destructive"
    ? "destructive"
    : tone === "warning"
      ? "warning"
      : tone === "success"
        ? "success"
        : tone === "info"
          ? "info"
          : tone === "outline"
            ? "outline"
            : tone === "default"
              ? "default"
              : "secondary";

/** Deliver one serialized search to the board runtime, deduped against the
 * last search delivered (shared with `BoardSurface`'s query observation). */
function notifyBoardQuery(search: string): void {
  if (search === boardQueryNotice()) return;
  setBoardQueryNotice(search);
  boardViewQueryChange(search);
}

/** Apply a query patch to the data layer and notify the runtime. Opening the
 * archive switches the state tab to all: archived rows are terminal history,
 * so an `open` state would hide the very rows the filter asks for. A pinned
 * channel (`boardViewChannel()`) is enforced through every patch, including
 * clear-all/reset, and the embed's Project filter stays off. */
export function applyBoardQuery(patch: Partial<BoardQuery>): void {
  const pinned = boardViewChannel();
  const projectFilter = boardViewProjectFilter();
  const merged = { ...boardStore.query(), ...patch };
  if (patch.archived === true && patch.state === undefined) merged.state = "all";
  if (pinned) merged.channel = pinned;
  if (!projectFilter) merged.project = "";
  const next = merged;
  void boardStore.setQuery({
    ...patch,
    ...(patch.archived === true && patch.state === undefined ? { state: "all" as BoardStateTab } : {}),
    ...(pinned ? { channel: pinned } : {}),
    ...(projectFilter ? {} : { project: "" }),
  });
  notifyBoardQuery(boardSearchOf(next));
}

function StateBadge(props: { state: string; testID?: string }) {
  return (
    <Badge
      testID={props.testID}
      variant={toneVariant(boardStateTone(props.state))}
      icon={boardStateIcon(props.state)}
      label={boardStateLabel(props.state)}
    />
  );
}

function StateTabs(props: {
  query: BoardQuery;
  onOpenFilters?: () => void;
  onSelectState?: (state: BoardStateTab) => void;
  filterCount?: number;
}) {
  // A primary tab is selected when the state belongs to it: waiting / ready /
  // claimed / blocked all sit under 打开. The URL keeps the concrete state, so
  // an old deep link still lands on the same list and shows which chip is on.
  const primary = () => boardPrimaryStateOf(props.query.state);
  const sub = () => boardOpenSubStateOf(props.query.state);
  const tabItems = () =>
    BOARD_PRIMARY_STATE_TABS.map((state) => ({
      id: state,
      label: boardStateTabLabel(state),
      testID: `board-state-tab-${state}`,
    }));
  const chips = () => (
    <View
      testID="board-state-chips"
      role="group"
      accessibilityLabel={t("board.queue.stateChipsA11y")}
      style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.xs, paddingTop: boardViewDensity() === "compact" ? 0 : space.xs }}
    >
      <Each of={BOARD_OPEN_SUB_TABS} key={(state) => state}>
        {(state) => {
          const selected = () => sub() === state();
          // Phones give each chip an explicit 44×44 floor: a short label plus
          // 4px padding can measure 42px under Linux font metrics.
          return (
            <Button
              testID={`board-state-chip-${state()}`}
              variant={selected() ? "secondary" : "ghost"}
              size="sm"
              label={boardStateSubLabel(state())}
              selected={selected()}
              accessibilityLabel={`${boardStateSubLabel(state())}${selected() ? t("board.view.currentSuffix") : ""}`}
              onPress={() => (props.onSelectState ? props.onSelectState(state()) : applyBoardQuery({ state: state() }))}
              style={[{ height: boardViewMobile() ? touchTarget : rowHeight.compact, paddingHorizontal: space.sm }, touchTargetStyle(boardViewMobile())]}
            />
          );
        }}
      </Each>
    </View>
  );
  // The Filters entry belongs to the toolbar itself, not to the open-state
  // chips: base kept the desktop filter controls on every tab, and a compact
  // entry that vanished on 已完成/全部 left those tabs with no visible way to
  // filter at all (only the `/` shortcut). It stays visible at every width and
  // on every primary tab; the five Selects still live in the sheet.
  const filterButton = () => (
    <If when={props.onOpenFilters !== undefined}>
      <View style={{ paddingTop: boardViewMobile() || boardViewDensity() === "compact" ? space.xs : 0 }}>
        <Button
          testID="board-filter-open"
          variant="outline"
          size="field"
          icon="filter"
          label={(props.filterCount ?? 0) > 0 ? t("board.filter.buttonWithCount", { count: props.filterCount ?? 0 }) : t("board.filter.button")}
          accessibilityLabel={t("board.filter.openA11y")}
          onPress={() => props.onOpenFilters?.()}
          style={[{ height: boardViewMobile() ? touchTarget : undefined, paddingHorizontal: space.sm }, touchTargetStyle(boardViewMobile())]}
        />
      </View>
    </If>
  );
  return (
    <View testID="board-state-tabs" style={{ width: "100%" }}>
      <If
        when={boardViewMobile()}
        else={
          // 1280: one toolbar row — the primary tabs, the one Filters entry on
          // every tab, and while 打开 is selected its sub-chips. The five
          // Select controls live behind that entry, not above the queue.
          <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.md }}>
            <Tabs
              variant="underline"
              accessibilityLabel={t("board.queue.stateTabsA11y")}
              testID="board-state-tablist"
              value={primary()}
              onChange={(id) => (props.onSelectState ? props.onSelectState(id as BoardStateTab) : applyBoardQuery({ state: id as BoardQuery["state"] }))}
              items={tabItems()}
            />
            <If when={primary() === "open"}>{chips()}</If>
            {filterButton()}
            <View style={{ flex: 1 }} />
          </View>
        }
      >
        {/* ≤767: one scrolling row of the five primary tabs (sg's
            `scrollable`; the old wrap/per-tab underline is gone), so 打开 stays
            reachable without a sideways drag. Filters stays below them on
            every tab. */}
        <Tabs
          scrollable
          variant="underline"
          accessibilityLabel={t("board.queue.stateTabsA11y")}
          testID="board-state-tablist"
          value={primary()}
          onChange={(id) => (props.onSelectState ? props.onSelectState(id as BoardStateTab) : applyBoardQuery({ state: id as BoardQuery["state"] }))}
          items={tabItems()}
        />
        <If when={primary() === "open"}>{chips()}</If>
        {filterButton()}
      </If>
    </View>
  );
}

/** The Filters sheet's channel control (issue #187, Slice 5). The active
 * channel is the queue's channel filter, so switching here changes the same
 * query the filter controls and the new-task sheet read. The old header
 * 「频道与视图」 disclosure repeated this control; the sheet is now the one
 * place. Readers can switch; only board.manage sees the management entry. */
function ChannelSwitcher() {
  const active = () => boardStore.activeChannel();
  const items = () =>
    boardChannelSwitcherItems(
      boardStore.channels(),
      boardStore.channelAdmin(),
      boardStore.canManageChannels() && boardStore.channelAdminPhase() === "ready",
      active(),
      (path: string) => boardStore.channelLabel(path),
    );
  const canCreate = () => (can("board.write") || can("board.manage")) && boardStore.canCreateChannel();
  return (
    <View testID="board-channel-switcher" style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: space.sm }}>
      <Icon name="layers" size={iconSize.md} tint={color.mutedForeground} />
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.channel.current")}</Text>
      <View style={{ minWidth: boardViewMobile() ? "100%" : column.node, flexGrow: 1, maxWidth: boardViewMobile() ? "100%" : column.nodemax }}>
        <Select
          testID="board-filter-channel"
          items={items()}
          value={active()}
          placeholder={t("board.channel.all")}
          size="field"
          accessibilityLabel={t("board.channel.switchA11y")}
          onChange={(value) => applyBoardQuery({ channel: value ?? "" })}
        />
      </View>
      <If when={(boardStore.canManageChannels() || canCreate()) && boardViewVisibility("channelAdmin")}>
        <Button
          testID="board-channel-manage"
          variant="outline"
          size="field"
          icon={boardStore.canManageChannels() ? "settings" : "plus"}
          label={boardStore.canManageChannels() ? t("board.channel.manage") : t("board.channel.create")}
          accessibilityLabel={boardStore.canManageChannels() ? t("board.channel.manage") : t("board.channel.create")}
          onPress={() => {
            if (boardStore.canManageChannels()) {
              // The route-entry preload already has the list; opening the
              // sheet must not fire a second read (review P3).
              void boardStore.ensureChannelAdmin();
              channelManageSheet.show();
            } else {
              newChannelPath.set("");
              newChannelSheet.show();
            }
          }}
          style={touchStyle(boardViewMobile())}
        />
      </If>
    </View>
  );
}

function FilterBar(props: { query: BoardQuery; disabled?: boolean }) {
  const facets = () => boardLabelFacets(boardStore.cache());
  const actors = () => boardStore.actors();
  const labelItems = () => {
    const items = [{ value: "", title: t("board.filter.allLabels") }];
    for (const facet of facets()) {
      for (const value of facet.values) {
        items.push({ value: `${facet.key}=${value}`, title: boardLabelFilterTitle(facet.key, value) });
      }
    }
    return items;
  };
  const ownerItems = () => [
    { value: "", title: t("board.filter.allCreators") },
    ...actors().map((actor) => ({ value: actor.id, title: actor.name || actor.handle || actor.id })),
  ];
  const forItems = () => [
    { value: "all", title: t("board.filter.allAssignees") },
    { value: "pool", title: t("board.filter.poolUnassigned") },
    ...actors().map((actor) => ({ value: actor.id, title: actor.name || actor.handle || actor.id })),
  ];
  const labelValue = () =>
    props.query.labelKey ? `${props.query.labelKey}${props.query.labelValue ? `=${props.query.labelValue}` : ""}` : "";
  // The Project filter is read-only composition: Board has no project column,
  // and both permissions are required (project.read to name the Project,
  // board.read for the page itself). A transport without the Project reads
  // hides the control instead of offering a dead filter.
  const projectFilterAvailable = () =>
    boardViewProjectFilter() && can("project.read") && workNavigation.projectsAvailable();
  const projectItems = () => {
    const items = [{ value: "", title: t("board.filter.allProjects") }];
    for (const project of workNavigation.projects()) items.push({ value: project.projectId, title: project.name });
    if (props.query.project && !items.some((item) => item.value === props.query.project)) {
      items.push({ value: props.query.project, title: props.query.project });
    }
    return items;
  };
  return (
    <View
      testID="board-filter-bar"
      style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: space.sm }}
    >
      <If when={projectFilterAvailable()}>
        <View style={{ minWidth: boardViewMobile() ? "100%" : column.filter, flexGrow: 1 }}>
          <Select
            testID="board-filter-project"
            items={projectItems()}
            value={props.query.project}
            placeholder={t("board.filter.allProjects")}
            disabled={props.disabled}
            size="field"
            accessibilityLabel={t("board.filter.projectA11y")}
            onChange={(value) => applyBoardQuery({ project: value ?? "" })}
          />
        </View>
      </If>
      <View style={{ minWidth: boardViewMobile() ? "100%" : column.filter, flexGrow: 1 }}>
        <Select
          testID="board-filter-label"
          items={labelItems()}
          value={labelValue()}
          placeholder={t("board.filter.allLabels")}
          disabled={props.disabled}
          size="field"
          accessibilityLabel={t("board.filter.labelA11y")}
          onChange={(value) => {
            const raw = value ?? "";
            const cut = raw.indexOf("=");
            applyBoardQuery(
              cut >= 0
                ? { labelKey: raw.slice(0, cut), labelValue: raw.slice(cut + 1) }
                : { labelKey: raw, labelValue: "" },
            );
          }}
        />
      </View>
      <View style={{ minWidth: boardViewMobile() ? "100%" : column.filter, flexGrow: 1 }}>
        <Select
          testID="board-filter-owner"
          items={ownerItems()}
          value={props.query.owner}
          placeholder={t("board.filter.allCreators")}
          disabled={props.disabled}
          size="field"
          accessibilityLabel={t("board.filter.ownerA11y")}
          onChange={(value) => applyBoardQuery({ owner: value ?? "" })}
        />
      </View>
      <View style={{ minWidth: boardViewMobile() ? "100%" : column.filter, flexGrow: 1 }}>
        <Select
          testID="board-filter-for"
          items={forItems()}
          value={props.query.for}
          placeholder={t("board.filter.allAssignees")}
          disabled={props.disabled}
          size="field"
          accessibilityLabel={t("board.filter.forA11y")}
          onChange={(value) => applyBoardQuery({ for: value ?? "all" })}
        />
      </View>
      <Button
        testID="board-filter-archive"
        variant={props.query.archived ? "default" : "outline"}
        size="field"
        icon="layers"
        label={t("board.filter.archive")}
        selected={props.query.archived}
        disabled={props.disabled}
        accessibilityLabel={props.query.archived ? t("board.filter.archiveOnA11y") : t("board.filter.archiveA11y")}
        onPress={() => applyBoardQuery({ archived: !props.query.archived })}
        style={[touchStyle(boardViewMobile()), boardViewMobile() ? { width: "100%" } : null]}
      />
      <If when={!emptyQuery(props.query) && !boardViewMobile()}>
        <Button
          testID="board-filter-clear"
          variant="ghost"
          size="default"
          label={t("board.filter.clear")}
          accessibilityLabel={t("board.filter.clearA11y")}
          onPress={() =>
            applyBoardQuery({ channel: "", labelKey: "", labelValue: "", owner: "", for: "all", archived: false, project: "" })
          }
          style={touchStyle(boardViewMobile())}
        />
      </If>
    </View>
  );
}

function projectDisplayName(projectId: string): string {
  return workNavigation.projects().find((project) => project.projectId === projectId)?.name || projectId;
}

function ActiveFilterChips(props: { query: BoardQuery }) {
  const chips = () => {
    const out: Array<{ id: string; label: string; clear: Partial<BoardQuery> }> = [];
    if (props.query.channel) out.push({ id: "channel", label: t("board.query.channel", { channel: props.query.channel }), clear: { channel: "" } });
    if (boardViewProjectFilter() && props.query.project) {
      out.push({
        id: "project",
        label: t("board.query.project", { name: projectDisplayName(props.query.project) }),
        clear: { project: "" },
      });
    }
    if (props.query.labelKey) {
      out.push({
        id: "label",
        label: t("board.query.label", { label: boardLabelFilterTitle(props.query.labelKey, props.query.labelValue) }),
        clear: { labelKey: "", labelValue: "" },
      });
    }
    if (props.query.owner) {
      out.push({
        id: "owner",
        label: t("board.query.owner", { name: boardActorName(boardStore.cache(), props.query.owner) }),
        clear: { owner: "" },
      });
    }
    if (props.query.for !== "all") {
      out.push({
        id: "for",
        label: props.query.for === "pool" ? t("board.actor.pool") : t("board.query.assignee", { name: boardActorName(boardStore.cache(), props.query.for) }),
        clear: { for: "all" },
      });
    }
    if (props.query.archived) out.push({ id: "archived", label: t("board.filter.onlyArchived"), clear: { archived: false } });
    return out;
  };
  return (
    <If when={chips().length > 0}>
      <View testID="board-filter-chips" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
        <Each of={chips()} key={(chip) => chip.id}>
          {(chip) => (
            <Badge
              testID={`board-filter-chip-${chip().id}`}
              variant="secondary"
              icon="x"
              label={chip().label}
              accessibilityLabel={t("board.filter.removeA11y", { label: chip().label })}
              onPress={() => applyBoardQuery(chip().clear)}
              style={{ minHeight: rowHeight.compact }}
            />
          )}
        </Each>
        <If when={boardViewProjectFilter() && !!props.query.project}>
          <Button
            testID="board-project-back"
            variant="ghost"
            size="default"
            icon="chevron-left"
            label={t("board.project.back")}
            accessibilityLabel={t("board.project.backA11y", { name: projectDisplayName(props.query.project) })}
            onPress={() => {
              workNavigation.focusProject(props.query.project);
              boardViewWorkspace();
            }}
            style={touchStyle(boardViewMobile())}
          />
        </If>
      </View>
    </If>
  );
}

function RowMeta(props: { row: BoardQueueRow }) {
  const cache = () => boardStore.cache();
  const labels = () => boardVisibleLabels(props.row.labels).slice(0, 2);
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", minWidth: 0 }}>
      <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>
        {props.row.channel}
      </Text>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("board.query.owner", { name: boardActorName(cache(), props.row.task.owner) })}
      </Text>
      <If when={props.row.task.for !== null && props.row.task.for !== undefined}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.query.assignee", { name: boardActorName(cache(), props.row.task.for) })}
        </Text>
      </If>
      <If when={props.row.task.needs.length > 0}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {boardNeedsText(cache(), props.row.task)}
        </Text>
      </If>
      <If when={labels().length > 0}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
          <Each of={labels()} key={(label) => label.key}>
            {(label) => <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{label().text}</Text>}
          </Each>
        </View>
      </If>
    </View>
  );
}

function QueueRow(props: { row: BoardQueueRow; selected: boolean; onPress: () => void }) {
  const now = () => boardStore.clock();
  const state = () => effectiveTaskState(props.row.task, now());
  const firstLine = () => (props.row.message.text.split("\n")[0] || t("board.queue.untitled")).trim();
  const deadline = () => boardDeadlineText(props.row.task, props.row.message, now(), props.row.last);
  const deadlineInk = () => {
    if (state() !== "claimed") return color.mutedForeground;
    const until = Date.parse(props.row.task.claim?.until ?? "");
    if (!Number.isFinite(until)) return color.mutedForeground;
    const remaining = until - now();
    return remaining <= 0 ? color.destructive : remaining < 60_000 ? color.warning : color.foreground;
  };
  const labels = () => boardVisibleLabels(props.row.labels).slice(0, 2);
  return (
    <PressRow
      testID={`board-row-${props.row.id}`}
      accessibilityLabel={t("board.queue.openA11y", { id: props.row.id, title: firstLine() })}
      selected={props.selected}
      onPress={props.onPress}
      style={
        boardViewMobile()
          ? { flexDirection: "column", alignItems: "stretch", minHeight: rowHeight.board, paddingVertical: space.sm, gap: space.xs }
          : { minHeight: rowHeight.task, paddingVertical: space.xs, gap: space.md }
      }
    >
      <If
        when={boardViewMobile()}
        else={
          <>
            <View style={{ width: column.boardId, flexShrink: 0, flexDirection: "column", gap: space.xxs }}>
              <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.foreground }}>
                {platform.idiom === "terminal" && props.selected ? "› " : ""}#{props.row.id}
              </Text>
              <StateBadge state={state()} testID={`board-row-state-${props.row.id}`} />
            </View>
            <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xs }}>
              <Text
                style={{
                  fontSize: typeScale.base,
                  lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
                  color: color.foreground,
                  numberOfLines: 1,
                  textOverflow: "ellipsis",
                }}
              >
                {firstLine()}
              </Text>
              <RowMeta row={props.row} />
            </View>
            <View style={{ width: column.wide, flexShrink: 0, alignItems: "flex-end", gap: space.xxs }}>
              <Text
                style={{
                  fontFamily: font.mono,
                  fontSize: typeScale.sm,
                  color: deadlineInk(),
                  numberOfLines: 1,
                  textOverflow: "ellipsis",
                }}
              >
                {deadline()}
              </Text>
              <If when={props.row.replies > 0}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{props.row.replies === 1 ? t("board.queue.replyOne") : t("board.queue.replies", { count: props.row.replies })}</Text>
              </If>
              <If when={(props.row.task.result ?? "") !== ""}>
                <Text
                  style={{
                    fontSize: typeScale.xs,
                    color: color.mutedForeground,
                    numberOfLines: 1,
                    textOverflow: "ellipsis",
                    maxWidth: "100%",
                  }}
                >
                  {props.row.task.result}
                </Text>
              </If>
            </View>
          </>
        }
      >
        {/* 390: title first, then one compact fact row. The id is a quiet
            prefix on the state line, not a left rail that squeezes the title
            into three lines. */}
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0 }}>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
            {platform.idiom === "terminal" && props.selected ? "› " : ""}#{props.row.id}
          </Text>
          <StateBadge state={state()} testID={`board-row-state-${props.row.id}`} />
          <View style={{ flex: 1 }} />
          <Text
            style={{
              fontFamily: font.mono,
              fontSize: typeScale.sm,
              color: deadlineInk(),
              numberOfLines: 1,
              textOverflow: "ellipsis",
            }}
          >
            {deadline()}
          </Text>
        </View>
        <Text
          style={{
            fontSize: typeScale.base,
            lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
            fontWeight: weight.medium,
            color: color.foreground,
            numberOfLines: 2,
            textOverflow: "ellipsis",
          }}
        >
          {firstLine()}
        </Text>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", columnGap: space.sm, rowGap: space.xxs, minWidth: 0 }}>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>{props.row.channel}</Text>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {t("board.query.owner", { name: boardActorName(boardStore.cache(), props.row.task.owner) })}
          </Text>
          <If when={props.row.task.for !== null && props.row.task.for !== undefined}>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {t("board.query.assignee", { name: boardActorName(boardStore.cache(), props.row.task.for) })}
            </Text>
          </If>
          <If when={props.row.task.needs.length > 0}>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {boardNeedsText(boardStore.cache(), props.row.task)}
            </Text>
          </If>
          <If when={props.row.replies > 0}>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {props.row.replies === 1 ? t("board.queue.replyOne") : t("board.queue.replies", { count: props.row.replies })}
            </Text>
          </If>
          <If when={labels().length > 0}>
            <Each of={labels()} key={(label) => label.key}>
              {(label) => (
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                  {label().text}
                </Text>
              )}
            </Each>
          </If>
        </View>
        <If when={(props.row.task.result ?? "") !== ""}>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
            {props.row.task.result}
          </Text>
        </If>
      </If>
      </PressRow>
    );
}

function QueueSkeleton() {
  const rows = () => (boardViewMobile() ? 3 : 6);
  return (
    <View testID="board-queue-skeleton" accessibilityLabel={t("board.common.loading")} style={{ flexDirection: "column" }}>
      <Each of={Array.from({ length: rows() }, (_, index) => index)} key={(index) => index}>
        {(index) => (
          <View
            testID={`board-skeleton-row-${index()}`}
            style={{
              flexDirection: boardViewMobile() ? "column" : "row",
              alignItems: boardViewMobile() ? "flex-start" : "center",
              gap: space.sm,
              minHeight: boardViewMobile() ? rowHeight.board : rowHeight.task,
              paddingVertical: space.xs,
              borderBottomWidth: 1,
              borderBottomColor: color.border,
            }}
          >
            <View style={{ flexDirection: "row", gap: space.sm, alignItems: "center" }}>
              <Skeleton width={48} height={12} accessibilityLabel={t("board.common.loading")} />
              <Skeleton width={72} height={20} radius={radius.pill} accessibilityLabel={t("board.common.loading")} />
            </View>
            <Skeleton width={boardViewMobile() ? "86%" : "40%"} height={12} accessibilityLabel={t("board.common.loading")} />
            <Skeleton width={boardViewMobile() ? "62%" : "22%"} height={10} accessibilityLabel={t("board.common.loading")} />
            <View style={{ flex: 1 }} />
            <Skeleton width={boardViewMobile() ? 90 : 140} height={10} accessibilityLabel={t("board.common.loading")} />
          </View>
        )}
      </Each>
    </View>
  );
}

function QueueError(props: { failure: NonNullable<ReturnType<typeof boardStore.queueError>> }) {
  // The server's own message is not the reader's copy: a 500 carries Chinese
  // infrastructure prose and would leak it into an English screen. The typed
  // failure maps to the queue's read sentence; known refusals keep their own.
  const reason = () => boardFailureCopy(props.failure, "read").description.replace(/[。.]$/, "");
  return (
    <Empty testID="board-queue-error" accessibilityLabel={reason()} icon="alert" title={t("board.queue.errorTitle")} description={
          boardStore.queueIds().length > 0
            ? t("board.queue.errorLoaded", { message: reason() })
            : t("board.queue.errorEmpty", { message: reason() })
        } action={<><Button
          testID="board-queue-retry"
          variant="outline"
          label={t("board.common.retry")}
          accessibilityLabel={t("board.queue.retryA11y")}
          size="field"
          onPress={() => void boardStore.refresh()}
          style={touchStyle(boardViewMobile())}
        /></>} children={<If when={props.failure.requestId !== undefined}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.common.requestId", { id: props.failure.requestId ?? "" })}
        </Text>
      </If>} />
  );
}

function QueueEmpty(props: {
  /** -1: the channel read did not answer (not proof of no channels). */
  channels: number;
  filtered: boolean;
  archived: boolean;
  query: BoardQuery;
  /** A writer on a board with no channel can create the first one; a reader
   * keeps the copy-request face (issue #146: a fresh install must not dead-end
   * at "no channel" with no way forward). */
  canCreateChannel: boolean;
  onNewTask: () => void;
  onCreateChannel: () => void;
  onClear: () => void;
  onShowAll: () => void;
  onBackProject: () => void;
}) {
  // Every face is an <If>/<Else> branch, never a body-level `return`: NSH
  // runs a component body once and reads props through getters only, so an
  // early `return` freezes the first answer and the zero-channel face stays
  // on screen after the reader creates the first channel (issue #747).
  const noChannels = () => props.channels === 0;
  const projectEmpty = () => boardViewProjectFilter() && !!props.query.project;
  const filteredEmpty = () => !noChannels() && !props.archived && !projectEmpty() && props.filtered;
  const defaultEmpty = () => !noChannels() && !props.archived && !projectEmpty() && !props.filtered;
  return (
    <>
      <If when={noChannels()}>
        <If
          when={props.canCreateChannel}
          else={
            <PageEmpty
              mobile={boardViewMobile()}
              testID="board-queue-empty-channels"
              icon="lock"
              title={t("board.queue.noAccessTitle")}
              description={t("board.queue.noAccessDescription")}
              primaryLabel={t("board.migration.copy")}
              buttonSize="field"
              onPrimary={() => void copyText(t("board.queue.noAccessRequest"))}
              secondaryLabel={t("board.queue.backWorkspace")}
              onSecondary={() => boardViewWorkspace()}
            />
          }
        >
          <PageEmpty
            mobile={boardViewMobile()}
            testID="board-queue-empty-channels"
            icon="inbox"
            title={t("board.queue.emptyChannelsTitle")}
            description={t("board.queue.emptyChannelsDescription")}
            primaryLabel={t("board.channel.create")}
            primaryTestID="board-empty-create-channel"
            buttonSize="field"
            onPrimary={props.onCreateChannel}
            secondaryLabel={t("board.queue.backWorkspace")}
            onSecondary={() => boardViewWorkspace()}
          />
        </If>
      </If>
      <If when={!noChannels() && props.archived}>
        <PageEmpty
          mobile={boardViewMobile()}
          testID="board-queue-empty-archived"
          icon="layers"
          title={t("board.queue.archivedTitle")}
          description={
            boardStore.archiveUnsupported()
              ? t("board.queue.archivedUnsupported")
              : t("board.queue.archivedLegacy")
          }
          primaryLabel={t("board.queue.backQueue")}
          buttonSize="field"
          onPrimary={props.onClear}
        />
      </If>
      <If when={!noChannels() && !props.archived && projectEmpty()}>
        {/* The Project filter is a client-side intersection over the loaded
            queue. The copy names that window instead of claiming the Project
            has no work at all; load-more stays reachable while the queue has
            more pages. */}
        <PageEmpty
          mobile={boardViewMobile()}
          testID="board-queue-empty-project"
          icon="inbox"
          title={t("board.project.emptyTitle")}
          description={t("board.project.emptyBody")}
          primaryLabel={boardStore.hasMore() ? t("board.queue.loadMore") : t("board.project.clear")}
          primaryTestID={boardStore.hasMore() ? "board-project-load-more" : "board-project-clear"}
          buttonSize="field"
          onPrimary={() => (boardStore.hasMore() ? void boardStore.loadMore() : props.onClear())}
          secondaryLabel={t("board.project.back")}
          secondaryTestID="board-project-empty-back"
          onSecondary={props.onBackProject}
        />
      </If>
      <If when={filteredEmpty()}>
        <PageEmpty
          mobile={boardViewMobile()}
          testID="board-queue-empty-filtered"
          icon="search"
          title={t("board.queue.filteredTitle")}
          description={
            boardQuerySummary(props.query, (id) => boardActorName(boardStore.cache(), id), projectDisplayName)
              ? t("board.queue.filteredSummary", {
                  summary: boardQuerySummary(props.query, (id) => boardActorName(boardStore.cache(), id), projectDisplayName),
                })
              : t("board.queue.filteredNone")
          }
          primaryLabel={t("board.filter.clearA11y")}
          buttonSize="field"
          onPrimary={props.onClear}
          secondaryLabel={boardViewReadOnly() || !boardViewVisibility("newTask") ? undefined : t("board.action.newTask")}
          secondaryTestID="board-queue-empty-new-task"
          onSecondary={boardViewReadOnly() || !boardViewVisibility("newTask") ? undefined : props.onNewTask}
        />
      </If>
      <If when={defaultEmpty()}>
        {/* Host-owned no-task guidance replaces only this default zero-row
            branch; the filtered/archived/no-channel/project faces keep their
            own copy. */}
        <If when={!!boardViewSlot("empty")} else={
          <PageEmpty
            mobile={boardViewMobile()}
            testID="board-queue-empty"
            icon="inbox"
            title={t("board.queue.emptyTitle")}
            description={t("board.queue.emptyDescription")}
            primaryLabel={boardViewReadOnly() || !boardViewVisibility("newTask") ? undefined : t("board.action.newTask")}
            primaryTestID="board-queue-empty-new-task"
            buttonSize="field"
            onPrimary={boardViewReadOnly() || !boardViewVisibility("newTask") ? undefined : props.onNewTask}
            secondaryLabel={t("board.queue.viewCompleted")}
            onSecondary={props.onShowAll}
          />
        }>
          {boardViewSlot("empty")}
        </If>
      </If>
    </>
  );
}

/** The Project filter's own read face. Resolving the Project (Work API + the
 * Bot actor join) is not a Board failure, so it gets a note instead of the
 * queue's error/permission pages; the queue itself is held back until the
 * filter is ready (fail closed). */
function ProjectFilterNote() {
  const project = () => boardStore.query().project;
  const phase = () => boardStore.projectPhase();
  const clear = () => applyBoardQuery({ project: "" });
  return (
    <If when={boardViewProjectFilter() && !!project() && phase() !== "ready"}>
      <View testID="board-project-state" style={{ paddingBottom: space.sm }}>
        <If when={phase() === "loading"}>
          <StateNote testID="board-project-loading" tone="info" icon="refresh" text={t("board.project.loading")} />
        </If>
        <If when={phase() === "permission"}>
          <StateNote testID="board-project-permission" tone="warning" icon="lock" text={t("board.project.permission")}>
            <Button
              testID="board-project-clear-permission"
              variant="outline"
              size="default"
              label={t("board.project.clear")}
              accessibilityLabel={t("board.project.clearA11y")}
              onPress={clear}
              style={touchStyle(boardViewMobile())}
            />
          </StateNote>
        </If>
        <If when={phase() === "error" || phase() === "disabled"}>
          <StateNote
            testID="board-project-error"
            tone="danger"
            icon="alert"
            text={boardStore.projectError() ?? t("board.project.error")}
          >
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
              <Button
                testID="board-project-retry"
                variant="outline"
                size="default"
                icon="refresh"
                label={t("board.common.retry")}
                accessibilityLabel={t("board.project.retryA11y")}
                onPress={() => projectFilterRetry.update((value) => value + 1)}
                style={touchStyle(boardViewMobile())}
              />
              <Button
                testID="board-project-clear-error"
                variant="ghost"
                size="default"
                label={t("board.project.clear")}
                accessibilityLabel={t("board.project.clearA11y")}
                onPress={clear}
                style={touchStyle(boardViewMobile())}
              />
            </View>
          </StateNote>
        </If>
      </View>
    </If>
  );
}

/** Timers of the pending Filters restore; a new close or leaving the queue
 * clears them so no late write lands after the sheet is gone. */
let filterRestoreTimers: ReturnType<typeof setTimeout>[] = [];
export const clearFilterRestoreTimers = (): void => {
  for (const timer of filterRestoreTimers) clearTimeout(timer);
  filterRestoreTimers = [];
};

/** The one end of a Filters close: close the signal, take the chosen query and
 * re-assert it across the overlay's history pop. Both the queue-level Escape
 * and the page-level Escape call this, so every close path restores the query.
 * A no-op after the first call (the taken query is null). */
export const finishFilterSheetClose = (): void => {
  filterSheet.hide();
  const taken = takeFilterCloseQuery();
  const opened = takeFilterOpenQuery();
  clearFilterRestoreTimers();
  if (taken === null) return;
  const pinned = boardViewChannel();
  const projectFilter = boardViewProjectFilter();
  const kept = {
    ...taken,
    ...(pinned ? { channel: pinned } : {}),
    ...(projectFilter ? {} : { project: "" }),
  };
  const want = boardSearchOf(kept);
  const reverted = opened === null ? null : boardSearchOf(opened);
  // The overlay's history pop lands at different times per host (it can arrive
  // after any single delay), so re-assert across the pop window. A re-assert
  // only lands while the address shows the reverted query, never over a filter
  // the user picked after closing. Writing twice is harmless: the store
  // compares the parsed query and the address before re-reading.
  const restore = () => {
    const now = boardSearchOf(boardStore.query());
    if (now === want) return;
    if (reverted !== null && now !== reverted) return;
    void boardStore.setQuery(kept);
    notifyBoardQuery(want);
  };
  queueMicrotask(restore);
  for (const delay of [60, 160, 320, 640]) filterRestoreTimers.push(setTimeout(restore, delay));
};

/** Escape in Sync/Automation returns to the queue. The page-level binding is
 * not reached while those views own focus, so BoardContent mounts this small
 * binding; unmounting it restores the page's own keys. */
export function BoardViewEscape() {
  // The management view's own Escape scope: bound only while a management
  // view is shown and no board dialog is open. On the queue or with a dialog
  // open it would be a newer binding that consumes Escape even when the guard
  // is false — and swallow an open dialog's own close. Leaving the management
  // view or opening/closing a dialog removes/re-arms it (design §7).
  effect(() => {
    if (boardViewView() === "queue" || boardDialog()) return;
    const unbind = keymap.bind(
      "escape",
      () => {
        if (!boardDialog()) boardViewNavigate({ kind: "view", view: "queue" });
      },
      { when: "notEditing" },
    );
    cleanup(() => unbind());
  });
  return null;
}

export function BoardQueue(props: {
  onOpenTask: (id: string) => void;
  onNewTask: () => void;
  onCreateChannel: () => void;
  /** Fixture/tests seam: facts are derived from the live store when omitted;
   * the state always comes from the pure machine. */
  facts?: BoardQueueFacts;
}) {
  const query = () => boardStore.query();
  const projectBlocked = () => !!query().project && boardStore.projectPhase() !== "ready";
  const rows = () =>
    projectBlocked() ? [] : visibleQueue(boardStore.cache(), boardStore.queueIds(), query(), boardStore.clock(), boardStore.projectActorSet());
  const loading = () => !projectBlocked() && (boardStore.queueLoading() || boardStore.phase() === "loading") && boardStore.queueIds().length === 0;
  const error = () => boardStore.queueError();
  const stale = () => boardStore.queueStale();
  // The queue's one visible state comes from its pure machine: project read
  // face -> loading -> first-read error -> rows -> zero-row faces.
  const facts = (): BoardQueueFacts => {
    const q = query();
    return {
      phase: boardStore.phase(),
      rowCount: rows().length,
      loading: loading(),
      error: error() !== null,
      stale: stale(),
      more: boardStore.queueMore(),
      hasMore: boardStore.hasMore(),
      channelsLoaded: boardStore.channelsLoaded(),
      channelCount: boardStore.channels().length,
      canCreateChannel: boardStore.canCreateChannel(),
      canWrite: can("board.write"),
      canManage: can("board.manage"),
      readOnly: boardViewReadOnly(),
      newTaskVisible: boardViewVisibility("newTask"),
      channelAdminVisible: boardViewVisibility("channelAdmin"),
      filtered: !emptyQuery(q),
      archived: q.archived,
      archivedUnsupported: boardStore.archiveUnsupported(),
      project: q.project,
      projectPhase: boardStore.projectPhase(),
    };
  };
  const port: WeightPort = {
    "open-task": (effect) => {
      if (effect.detail) props.onOpenTask(effect.detail);
    },
    "new-task": () => props.onNewTask(),
    "create-channel": () => props.onCreateChannel(),
    "clear-filters": () =>
      applyBoardQuery({ channel: "", labelKey: "", labelValue: "", owner: "", for: "all", archived: false, project: "" }),
    "show-all": () => applyBoardQuery({ state: "all" }),
    "back-project": () => {
      workNavigation.focusProject(query().project);
      boardViewWorkspace();
    },
    "load-more": () => void boardStore.loadMore(),
    retry: () => void boardStore.refresh(),
    "filter-state": (effect) => applyBoardQuery({ state: (effect.detail ?? "open") as BoardStateTab }),
    "open-filters": () => filterSheet.show(),
    "clear-filters-close": () => {
      requestFilterSheetClose(query());
      finishFilterSheetClose();
    },
  };
  // The queue Weight's one state comes from its pure machine through the
  // derived controller; every action dispatches an event and effects leave
  // through the injected port.
  const controller = createDerivedWeightController<BoardQueueState, BoardQueueEvent>(
    queueMachine,
    () => boardQueueStateOf(props.facts ?? facts()),
    port,
  );
  const state = () => controller.state();
  const dispatch = (event: BoardQueueEvent) => {
    controller.dispatch(event);
  };
  const cursor = () => {
    const current = queueCursor();
    return rows().length ? Math.min(current, rows().length - 1) : 0;
  };
  const openAt = (index: number) => {
    const row = rows()[index];
    if (row) props.onOpenTask(row.id);
  };
  const move = (delta: number) => {
    if (!rows().length) return;
    const next = (cursor() + delta + rows().length) % rows().length;
    queueCursor.set(next);
  };
  // Queue keys belong to the board surface's focus only: a sibling ChatView
  // (or any control outside it) keeps its keys and cursor untouched.
  const guard = () => boardSurfaceFocused() && !boardDialog() && !newTaskSheet.open() && !filterSheet.open();
  // The focused region's view ref (layout handoff, not state).
  let filterSheetFocusNode: ViewRef | null = null;
  // Track the chosen query while the sheet is open, and the address it had
  // when the sheet opened. Escape can arrive as the native Dialog layer's own
  // close without an `onOpenChange`, after the overlay's history pop already reverted
  // the address; the tracked values are what the close restores.
  let filtersWereOpen = false;
  effect(() => {
    const open = filterSheet.open();
    if (open && !filtersWereOpen) filterOpenQuery.set(query());
    filtersWereOpen = open;
    if (open) filterCloseQuery.set(query());
  });
  // One close path for Done, the page Escape, the native Escape and the
  // backdrop: the request records the chosen query, and the shared finish
  // re-applies it once the overlay's history pop has settled.
  const closeFilterSheet = () => {
    requestFilterSheetClose(query());
    finishFilterSheetClose();
  };
  // Leaving the queue drops any restore timers still in flight.
  cleanup(clearFilterRestoreTimers);
  // Escape while Filters is open lives at the queue level, not inside the
  // sheet's children: the sg Sheet (on the native Dialog layer since
  // sg-v2.9.10) re-creates its content on each opening, so an effect inside
  // it runs more than once and leaks its binding.
  // `filterSheet.open()` drives the bind/unbind. The native dialog's Escape, the
  // backdrop and the focused region below stay the close paths; both this
  // binding and `onOpenChange(false)` go through the same idempotent close so
  // the chosen query is restored whichever path fires first.
  effect(() => {
    if (!filterSheet.open()) return;
    const unbind = keymap.bind("escape", closeFilterSheet, { when: "notEditing" });
    trackFilterEscape(1);
    cleanup(() => {
      unbind();
      trackFilterEscape(-1);
    });
  });
  // The queue keys bind only while the board surface owns the keyboard focus:
  // a newer binding consumes its key even when its guard is false, so a
  // sibling ChatView in the same engine must not lose Enter/Escape to unbound
  // board keys. Leaving the surface unbinds them; entering binds them again.
  effect(() => {
    if (!boardSurfaceFocused()) return;
    const unbind = [
      keymap.bind("j", () => guard() && move(1), { when: "notEditing" }),
      keymap.bind("k", () => guard() && move(-1), { when: "notEditing" }),
      keymap.bind("down", () => guard() && move(1), { when: "notEditing" }),
      keymap.bind("up", () => guard() && move(-1), { when: "notEditing" }),
      keymap.bind("home", () => guard() && rows().length > 0 && queueCursor.set(0), { when: "notEditing" }),
      keymap.bind("end", () => guard() && rows().length > 0 && queueCursor.set(rows().length - 1), { when: "notEditing" }),
      keymap.bind("enter", () => guard() && openAt(cursor()), { when: "notEditing" }),
      keymap.bind(
        "[",
        () => {
          if (!guard()) return;
          const index = BOARD_PRIMARY_STATE_TABS.indexOf(boardPrimaryStateOf(query().state));
          dispatch({ type: "filter-state", state: BOARD_PRIMARY_STATE_TABS[(index - 1 + BOARD_PRIMARY_STATE_TABS.length) % BOARD_PRIMARY_STATE_TABS.length] });
        },
        { when: "notEditing" },
      ),
      keymap.bind(
        "]",
        () => {
          if (!guard()) return;
          const index = BOARD_PRIMARY_STATE_TABS.indexOf(boardPrimaryStateOf(query().state));
          dispatch({ type: "filter-state", state: BOARD_PRIMARY_STATE_TABS[(index + 1) % BOARD_PRIMARY_STATE_TABS.length] });
        },
        { when: "notEditing" },
      ),
      // DESIGN §10.1: 1–5 pick a sub-chip while 打开 is selected.
      ...BOARD_OPEN_SUB_TABS.map((state, index) =>
        keymap.bind(
          String(index + 1),
          () => {
            if (!guard() || boardPrimaryStateOf(query().state) !== "open") return;
            dispatch({ type: "filter-state", state });
          },
          { when: "notEditing" },
        ),
      ),
      keymap.bind("/", () => guard() && boardViewVisibility("filters") && filterSheet.show(), { when: "notEditing" }),
    ];
    cleanup(() => {
      for (const remove of unbind) remove();
    });
  });
  return (
    <WeightRoot testID="board-queue" title="BoardQueue" state={state()}>
    <View style={{ flexDirection: "column", flex: 1, minHeight: 0 }}>
      <If when={boardViewVisibility("filters")}>
        <StateTabs
          query={query()}
          onOpenFilters={() => filterSheet.show()}
          onSelectState={(state) => dispatch({ type: "filter-state", state })}
          filterCount={activeFilterCount(query())}
        />
      </If>
      <If when={platform.idiom === "terminal"}>
        {/* The terminal draws no hover and no background on a selected row:
            the hint is the focus entry and its text names the keys that work
            before a pointer ever touches the list. */}
        <View
          testID="board-keyboard-hint"
          role="button"
          focusable
          accessibilityLabel={t("board.keyboardHintA11y")}
          accessibilityDescription={host.params?.fixture === true ? `filters-escape:${filterEscapeBindings()}` : undefined}
          onPress={() => {
            focusBoardSurface();
            move(0);
          }}
          style={{ paddingTop: boardViewDensity() === "compact" ? 0 : space.xs }}
        >
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{t("board.keyboardHint")}</Text>
        </View>
      </If>
      <ProjectFilterNote />
      {/* Applied conditions stay visible as chips; the five Select controls
          themselves live behind Filters at every width. */}
      <View style={{ paddingTop: space.xs }}>
        <ActiveFilterChips query={query()} />
      </View>
      <Sheet
        // sg renders its own `${testID}-body`; the inner ScrollArea keeps the
        // long-standing `board-filter-sheet-body` id, so the sheet root is
        // named apart to avoid a duplicate testID.
        testID="board-filter-overlay"
        open={filterSheet.open()}
        side={boardViewMobile() ? "bottom" : "right"}
        // A phone bottom sheet sized by its content showed one Select and hid
        // the rest behind a 200px scroll window; 520px keeps the five
        // controls and the archive toggle in view on the 844px phone.

        title={t("board.filter.sheetTitle")}
        description={t("board.filter.sheetDescription")}
        // sg reports the close once (no separate onClose): both the close and
        // the query restore run here.
        onOpenChange={(open) => {
          if (open) return;
          closeFilterSheet();
        }}
        footer={
          <>
            <Button
              testID="board-filter-reset"
              variant="ghost"
              size="field"
              label={t("board.filter.reset")}
              accessibilityLabel={t("board.filter.resetA11y")}
              disabled={activeFilterCount(query()) === 0}
              onPress={() =>
                applyBoardQuery({ channel: "", labelKey: "", labelValue: "", owner: "", for: "all", archived: false, project: "" })
              }
              style={touchStyle(boardViewMobile())}
            />
            <Text
              testID="board-filter-selected-count"
              style={{ alignSelf: "center", fontSize: typeScale.sm, color: color.mutedForeground }}
            >
              {t("board.filter.selectedCount", { count: activeFilterCount(query()) })}
            </Text>
            <Button
              testID="board-filter-done"
              size="field"
              label={t("board.filter.done")}
              accessibilityLabel={t("board.filter.closeA11y")}
              onPress={closeFilterSheet}
              style={touchStyle(boardViewMobile())}
            />
          </>
        }
      >
        <ScrollArea testID="board-filter-sheet-body" maxHeight={overlayHeight.full}>
          {/* This focused region also hears Escape (bubbled from the Selects
              and inputs it contains) on hosts where the native dialog traps
              the key before the queue-level binding above. */}
          <View
            testID="board-filter-sheet-focus"
            focusable
            ref={(node) => {
              filterSheetFocusNode = node;
            }}
            onLayout={() => filterSheetFocusNode?.focus()}
            onKeyDown={(event) => {
              if (event.key === "Escape") closeFilterSheet();
            }}
            style={{ flexDirection: "column", gap: space.md }}
          >
            <If when={!boardViewChannel()}>
              <ChannelSwitcher />
            </If>
            <ActiveFilterChips query={query()} />
            <FilterBar query={query()} />
          </View>
        </ScrollArea>
      </Sheet>
      <If when={!projectBlocked()}>
      <If when={state() === "refresh"}>
        <View testID="board-queue-stale" style={{ paddingBottom: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.warning }}>
            {/* `BoardFailure.message` is localized by `boardFailureOf`, but a
                transport that rejects with a bare empty string produces an
                empty message; the `||` (not `??`) is what keeps the banner
                from going blank instead of naming the failed read. */}
            {t("board.queue.stale", { message: error()?.message || t("board.queue.refreshFailed") })}
          </Text>
        </View>
      </If>
      <If when={state() === "loading"}>
        <QueueSkeleton />
      </If>
      <If when={state() === "error"}>
        <QueueError failure={error() ?? { kind: "network", message: t("board.failure.message.readFailed") }} />
      </If>
      <If when={state() !== "loading" && state() !== "error"}>
        <If
          when={state() === "success" || state() === "refresh" || state() === "loading-more"}
          else={
            <QueueEmpty
              channels={boardStore.channelsLoaded() ? boardStore.channels().length : -1}
              filtered={!emptyQuery(query())}
              archived={query().archived}
              query={query()}
              canCreateChannel={boardViewVisibility("channelAdmin") && !boardViewReadOnly() && (can("board.write") || can("board.manage")) && boardStore.canCreateChannel()}
              onNewTask={() => dispatch({ type: "new-task" })}
              onCreateChannel={() => dispatch({ type: "create-channel" })}
              onClear={() => dispatch({ type: "clear-filters" })}
              onShowAll={() => dispatch({ type: "show-all" })}
              onBackProject={() => dispatch({ type: "back-project" })}
            />
          }
        >
          <ScrollArea testID="board-queue-scroll" style={{ flex: 1, minHeight: 0 }}>
            <View style={{ flexDirection: "column" }}>
              <Each of={rows()} key={(row) => row.id}>
                {(row) => (
                  <QueueRow
                    row={row()}
                    selected={rows()[cursor()]?.id === row().id}
                    onPress={() => dispatch({ type: "open-task", taskId: row().id })}
                  />
                )}
              </Each>
            </View>
          </ScrollArea>
        </If>
      </If>
      <If when={state() === "success" || state() === "refresh" || state() === "loading-more"}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingTop: space.md }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("board.queue.pageLine", { count: rows().length })}
          </Text>
          <View style={{ flex: 1 }} />
          <If when={boardStore.hasMore()}>
            <Button
              testID="board-load-more"
              variant="outline"
              size="default"
              label={boardStore.queueMore() ? t("board.queue.loadingMore") : t("board.queue.loadMore")}
              loading={boardStore.queueMore()}
              accessibilityLabel={t("board.queue.loadMoreA11y")}
              onPress={() => dispatch({ type: "load-more" })}
              style={touchStyle(boardViewMobile())}
            />
          </If>
        </View>
      </If>
      </If>
    </View>
    </WeightRoot>
  );
}
