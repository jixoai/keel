// The board page — keel-board-v1 tasks 14.1/15.6.
//
// One route, three views: the queue (the default), the task thread, and the
// two management faces. The page owns the five states, the header's live badge,
// the view tabs, the new-task sheet and the retired-address page. Every read
// and write goes through `data/board.ts`; the route is the only navigation
// state (the filters live in its search).
import { effect, keymap, Text, View } from "nsh";
import { t } from "nsh/i18n";
import {
  Badge,
  Button,
  Checkbox,
  Input,
  ScrollArea,
  Select,
  Sheet,
  Skeleton,
  Textarea,
  color,
  font,
  radius,
  space,
  typeScale,
  iconSize,
  column,
  corners,
  rowHeight,
  box,
} from "../../ui/kit";
import {
  activeFilterCount,
  boardChannelSwitcherItems,
  boardClock,
  boardFailureCopy,
  boardQueryFromSearch,
  boardSearchOf,
  boardStore,
  newTaskChannelSelectable,
  normalizeNewTaskChannel,
  type BoardQuery,
} from "../../data/board";
import { can } from "../../data/permissions";
import { projectBoardActorIds, projectWorkBotIds } from "../../data/project-board";
import { store } from "../../data/store";
import { workNavigation } from "../../data/work-navigation";
import {
  BOOK_PAPER_MAX_WIDTH_PX,
  PageEmpty,
  PageError,
  PageUnavailable,
  SheetHead,
  StateNote,
  copyText,
  fieldHeightProp,
  isMobile,
  navigateAfterDialogClose,
  touchStyle,
} from "../books/common";
import { Icon } from "../../ui/icons";
import { BoardPermission } from "./permission";
import { BoardQueue, applyBoardQuery } from "./queue";
import { BoardTaskPage, TaskDialogs, bindTaskKeys } from "./task";
import { BoardSyncStatus } from "./sync";
import { BoardAutomation } from "./automation";
import { BoardContextDisclosure } from "./layout";
import {
  boardDialog,
  closeDialog,
  filterSheetOpen,
  newTaskChannel,
  newTaskClaim,
  newTaskFor,
  newTaskLabelKey,
  newTaskLabelValue,
  newChannelOpen,
  newChannelPath,
  channelManageOpen,
  channelSwitchPending,
  channelRenamePath,
  channelRenameDraft,
  channelOwnersPath,
  channelOwnerDraft,
  newTaskLease,
  newTaskNeeds,
  newTaskOpen,
  newTaskText,
  projectFilterRetry,
  resetBoardUi,
  shortcutHelpOpen,
  openDialog,
} from "./state";

// DESIGN §4.1.8: the new-task sheet is a 480px right panel on a pointer
// layout; a phone renders it full-screen. The number is a named shell
// constant, not a value chosen at the call site (kit-size-lint rule).
const NEW_TASK_SHEET_WIDTH = 480;

// ---- route helpers --------------------------------------------------------

/** Normalize the new-task sheet's channel on every opening. The active
 * channel (or, when it is 全部频道, the first selectable channel) is the
 * default; a previous sheet's value is stale input and is not preferred over
 * it. `preferred` is only the explicit channel just created. */
function normalizeNewTaskChannelChoice(preferred = ""): void {
  newTaskChannel.set(
    normalizeNewTaskChannel(boardStore.activeChannel(), boardStore.channelChoices(), preferred),
  );
}

/** Open the new-task sheet from any entry point (header, queue empty state,
 * channel creation): the channel is normalized before it is shown. */
function openNewTaskSheet(preferred = ""): void {
  normalizeNewTaskChannelChoice(preferred);
  newTaskOpen.set(true);
}

const sameQuery = (left: BoardQuery, right: BoardQuery): boolean =>
  left.state === right.state &&
  left.channel === right.channel &&
  left.labelKey === right.labelKey &&
  left.labelValue === right.labelValue &&
  left.owner === right.owner &&
  left.for === right.for &&
  left.archived === right.archived &&
  left.project === right.project;

// ---- channel switcher -----------------------------------------------------

/** The header's channel control (issue #187). The active channel is the queue's
 * channel filter, so switching here changes the same query the filter bar and
 * the new-task sheet read. Readers can switch; only board.manage sees the
 * management entry. */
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
      <View style={{ minWidth: isMobile() ? "100%" : column.node, flexGrow: 1, maxWidth: isMobile() ? "100%" : column.nodemax }}>
        <Select
          testID="board-channel-select"
          items={items()}
          value={active()}
          placeholder={t("board.channel.all")}
          size="field"
          height={fieldHeightProp()}
          accessibilityLabel={t("board.channel.switchA11y")}
          onChange={(value) => applyBoardQuery({ channel: value ?? "" })}
        />
      </View>
      <If when={boardStore.canManageChannels() || canCreate()}>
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
              channelManageOpen.set(true);
            } else {
              newChannelPath.set("");
              newChannelOpen.set(true);
            }
          }}
          style={touchStyle()}
        />
      </If>
    </View>
  );
}

// ---- header ---------------------------------------------------------------

function LiveBadge() {
  const status = () => boardStore.liveStatus();
  const label = () =>
    status() === "live"
      ? t("board.live.live")
      : status() === "connecting"
        ? t("board.live.connecting")
        : status() === "reconnecting"
          ? t("board.live.reconnecting")
          : status() === "offline"
            ? t("board.live.offline")
            : t("board.live.disconnected");
  const variant = () =>
    status() === "live" ? "success" : status() === "offline" ? "destructive" : status() === "reconnecting" ? "warning" : "info";
  const icon = () => (status() === "offline" ? "wifi-off" : status() === "live" ? "wifi" : "refresh");
  return <Badge testID="board-live" variant={variant()} icon={icon()} label={label()} />;
}

function LastEventText() {
  const at = () => boardStore.lastEventAt();
  return (
    <Text testID="board-last-event" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
      {at()
        ? t("board.live.lastUpdate", { time: boardClock(at()) })
        : boardStore.liveStatus() === "live"
          ? t("board.live.waitingEvent")
          : boardStore.liveStatus() === "connecting"
            ? t("board.live.connectingUpdates")
            : t("board.live.staleData")}
    </Text>
  );
}

/** The realtime queue's own connection face. While the stream is offline or
 * retrying, the rows are explicitly pre-disconnect data and the only action is
 * reopening the stream — never a list refresh or a polling fallback. */
function BoardConnectionNotice() {
  const status = () => boardStore.liveStatus();
  const down = () => status() === "offline" || status() === "reconnecting";
  const copy = () =>
    status() === "offline"
      ? t("board.connection.offline")
      : t("board.connection.reconnecting");
  return (
    <If when={down()}>
      <View style={{ paddingBottom: space.sm }}>
        <StateNote
          testID="board-connection"
          tone={status() === "offline" ? "warning" : "info"}
          icon={status() === "offline" ? "wifi-off" : "refresh"}
          text={copy()}
        >
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm, paddingTop: space.xs }}>
            <Button
              testID="board-reconnect"
              variant="outline"
              size="field"
              icon="refresh"
              label={t("board.connection.reconnect")}
              accessibilityLabel={t("board.connection.reconnectA11y")}
              onPress={() => boardStore.reconnect()}
              style={touchStyle()}
            />
          </View>
        </StateNote>
      </View>
    </If>
  );
}

function IdentityBadge() {
  return (
    <If when={!boardStore.meLoaded() && boardStore.meFailure() !== null}>
      <Badge testID="board-identity-unknown" variant="warning" icon="alert" label={t("board.identity.unknown")} />
    </If>
  );
}

function MovesContractBadge() {
  const missing = () => {
    const ids = boardStore.queueIds();
    if (!ids.length) return false;
    const tasks = boardStore.cache().tasks;
    return ids.every((id) => tasks[id] !== undefined && tasks[id]?.moves === undefined);
  };
  return (
    <If when={missing()}>
      <Badge testID="board-moves-missing" variant="warning" icon="alert" label={t("board.moves.missing")} />
    </If>
  );
}

function HealthBadge() {
  const dead = () => {
    const sync = boardStore.sync();
    if (!sync) return 0;
    return sync.dead.length + sync.failures.length;
  };
  const watcherIssues = () => {
    const auto = boardStore.automation();
    if (!auto) return 0;
    return auto.watchers.filter((watcher) => (watcher.dead ?? 0) > 0 || watcher.lastError).length;
  };
  const total = () => dead() + watcherIssues();
  return (
    <If when={total() > 0}>
      <Badge
        testID="board-health"
        variant="destructive"
        icon="alert"
        label={t("board.health.failures", { count: total() })}
        onPress={() => store.openBoard("sync")}
      />
    </If>
  );
}

function ViewTabs(props: { view: string; manage: boolean }) {
  const tab = (id: "queue" | "sync" | "automation", label: string, icon: "inbox" | "refresh" | "clock") => (
    <Button
      testID={`board-view-${id}`}
      variant={props.view === id ? "default" : "ghost"}
      size="field"
      icon={icon}
      label={label}
      selected={props.view === id}
      accessibilityLabel={`${label}${props.view === id ? t("board.view.currentSuffix") : ""}`}
      onPress={() => store.openBoard(id, null, id === "queue" ? boardSearchOf(boardStore.query()) : "")}
      style={[{ height: rowHeight.line }, touchStyle()]}
    />
  );
  return (
    <View testID="board-view-tabs" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
      {tab("queue", t("board.view.queue"), "inbox")}
      <If when={props.manage}>
        {tab("sync", t("board.view.sync"), "refresh")}
        {tab("automation", t("board.view.automation"), "clock")}
      </If>
    </View>
  );
}

function BoardHeader(props: {
  view: "queue" | "sync" | "automation";
  taskId: string | null;
  title: string;
  purpose: string;
  kicker: string;
  onRefresh: () => void;
  refreshing: boolean;
}) {
  // board.manage implies write on the board surface (the server's authorizer
  // maps the same way), so the entry matches the zero-channel empty-state gate
  // instead of offering the board to a manage-only caller on one face only.
  const canWrite = () => can("board.write") || can("board.manage");
  const canManage = () => can("board.manage");
  const filtered = () => activeFilterCount(boardStore.query());
  // board v0.2.1's channel view carries no per-channel `can` block, so the
  // client filters nothing here: the channel list already contains only
  // readable channels, and the server re-checks write authority on every post.
  const writableChannels = () => boardStore.channelChoices();
  const startNewTask = () => {
    if (boardStore.channelsLoaded() && !writableChannels().length) {
      // A fresh board has no channel yet: go through the create entry instead
      // of opening a sheet whose channel select cannot be satisfied.
      if (boardStore.canCreateChannel()) {
        newChannelPath.set("");
        newChannelOpen.set(true);
      }
      return;
    }
    normalizeNewTaskChannelChoice();
    newTaskText.set("");
    newTaskLabelKey.set("");
    newTaskLabelValue.set("");
    newTaskFor.set(null);
    newTaskClaim.set(false);
    newTaskLease.set(900);
    newTaskNeeds.set([]);
    newTaskOpen.set(true);
  };
  return (
      <SheetHead
      testID="board-header"
      titleScale="title"
      kicker={{ icon: "inbox", text: props.kicker }}
      title={props.title}
      description={isMobile() ? "" : props.purpose}

      badges={
        <>
          <LiveBadge />
          <IdentityBadge />
          <MovesContractBadge />
          <If when={canManage()}>
            <HealthBadge />
          </If>
        </>
      }
      actions={
        <>
          <If when={!isMobile()}>
            <LastEventText />
          </If>
          <If when={props.view !== "queue"}>
            <Button
              testID="board-refresh"
              variant="ghost"
              size="field"
              icon="refresh"
              label={t("board.action.reread")}
              loading={props.refreshing}
              accessibilityLabel={t("board.action.rereadA11y")}
              onPress={props.onRefresh}
              style={touchStyle()}
            />
          </If>
          <If when={props.view === "queue" && !props.taskId && canWrite()}>
            <Button
              testID="board-new-task"
              size="field"
              icon="plus"
              label={t("board.action.newTask")}
              accessibilityLabel={t("board.action.newTask")}
              onPress={startNewTask}
              style={touchStyle()}
            />
          </If>
          <Button
            testID="board-shortcuts"
            variant="ghost"
            size="default"
            icon="keyboard"
            label={isMobile() ? undefined : t("board.action.shortcuts")}
            accessibilityLabel={t("board.action.shortcutsA11y")}
            onPress={() => openDialog("shortcuts")}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}>
        <ViewTabs view={props.view} manage={canManage()} />
        <If when={props.view === "queue" && filtered() > 0}>
          <Badge variant="outline" label={t("board.filter.count", { count: filtered() })} />
        </If>
      </View>
      <If when={!isMobile()}>
        <BoardContextDisclosure>
          <View style={{ flexDirection: "column", gap: space.sm }}>
            <ChannelSwitcher />
          </View>
        </BoardContextDisclosure>
      </If>
    </SheetHead>

  );
}

// ---- notice ---------------------------------------------------------------

function BoardNotice() {
  const notice = () => boardStore.notice();
  return (
    <If when={notice() !== null}>
      <View testID="board-notice" style={{ paddingBottom: space.sm }}>
        <StateNote
          tone={notice()?.tone === "warning" ? "warning" : notice()?.tone === "info" ? "info" : "success"}
          icon={notice()?.tone === "warning" ? "alert" : "check"}
          text={notice()?.text ?? ""}
        />
      </View>
    </If>
  );
}

// ---- the retired address --------------------------------------------------

export function GonePage() {
  return (
    <View testID="board-gone" style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <PageUnavailable
        icon="x"
        title={t("board.gone.title")}
        description={t("board.gone.description")}
      >
        <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.md }}>
          <Button
            testID="board-gone-queue"
            size="field"
            label={t("board.gone.openQueue")}
            accessibilityLabel={t("board.gone.openQueue")}
            onPress={() => store.openBoard("queue")}
            style={touchStyle()}
          />
          <Button
            variant="outline"
            size="field"
            label={t("board.gone.back")}
            accessibilityLabel={t("board.gone.back")}
            onPress={() => store.openChapter("workspace")}
            style={touchStyle()}
          />
        </View>
      </PageUnavailable>
    </View>
  );
}

// ---- new task -------------------------------------------------------------

function NewTaskSheet(props: { onCreated: (id: string) => void }) {
  // No per-channel `can` block in board v0.2.1: the select lists readable,
  // non-archived channels and the server re-checks write authority on submit.
  const channels = () => boardStore.channelChoices();
  const candidates = () =>
    boardStore
      .queueIds()
      .filter((id) => id !== "")
      .map((id) => ({ id, task: boardStore.cache().tasks[id], message: boardStore.cache().messages[id] }))
      .filter((entry) => entry.task && entry.message)
      .slice(0, 40);
  const labelError = () =>
    newTaskLabelKey().trim().startsWith("board.") ? t("board.newTask.labelError") : "";
  const valid = () =>
    // The board requires a channel for a new thread. A stale hidden value
    // that no longer appears in the select must not pass (residual P2).
    newTaskChannelSelectable(newTaskChannel(), channels()) &&
    !!newTaskText().trim() &&
    !labelError() &&
    !boardStore.actionInFlight();
  const submit = () => {
    if (!valid()) return;
    const labels = newTaskLabelKey().trim() ? { [newTaskLabelKey().trim()]: newTaskLabelValue().trim() } : {};
    void boardStore
      .createTask({
        channel: newTaskChannel(),
        text: newTaskText().trim(),
        labels,
        needs: newTaskNeeds(),
        for: newTaskFor(),
        claim: newTaskClaim(),
        lease: newTaskLease(),
      })
      .then((id) => {
        if (!id) return;
        newTaskOpen.set(false);
        props.onCreated(id);
      });
  };
  return (
    <Sheet
      testID="board-new-task-sheet"
      open={newTaskOpen()}
      side={isMobile() ? "bottom" : "right"}
      width={NEW_TASK_SHEET_WIDTH}
      fullscreen={isMobile()}
      title={t("board.newTask.title")}
      description={t("board.newTask.description")}
      onOpenChange={(event) => !event.open && newTaskOpen.set(false)}
      onClose={() => newTaskOpen.set(false)}
      footer={
        <>
          <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.newTask.cancelA11y")} onPress={() => newTaskOpen.set(false)} style={touchStyle()} />
          <Button
            testID="board-new-task-submit"
            size="field"
            label={boardStore.actionInFlight() ? t("board.newTask.creating") : t("board.newTask.create")}
            loading={boardStore.actionInFlight()?.move === "create"}
            disabled={!valid()}
            accessibilityLabel={t("board.newTask.create")}
            onPress={submit}
            style={touchStyle()}
          />
        </>
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <View style={{ flexDirection: "column", gap: space.md, paddingBottom: space.md }}>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.fact.channel")}</Text>
            <Select
              testID="board-new-task-channel"
              items={channels().map((channel) => ({ value: channel.path, title: boardStore.channelLabel(channel.path) }))}
              value={newTaskChannel()}
              placeholder={t("board.newTask.channelPlaceholder")}
              size="field"
              height={fieldHeightProp()}
              accessibilityLabel={t("board.newTask.channelA11y")}
              onChange={(value) => newTaskChannel.set(value ?? "")}
            />
          </View>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.newTask.textA11y")}</Text>
            <Textarea
              testID="board-new-task-text"
              value={newTaskText()}
              placeholder={t("board.newTask.textPlaceholder")}
              rows={4}
              maxLength={10000}
              accessibilityLabel={t("board.newTask.textA11y")}
              onChange={(value) => newTaskText.set(value)}
            />
          </View>
          <View style={{ flexDirection: "row", gap: space.sm }}>
            <Input
              testID="board-new-task-label-key"
              size="field"
              height={fieldHeightProp()}
              value={newTaskLabelKey()}
              placeholder={t("board.newTask.labelKeyPlaceholder")}
              invalid={!!labelError()}
              accessibilityLabel={t("board.newTask.labelKeyA11y")}
              onChange={(value) => newTaskLabelKey.set(value)}
              style={{ flex: 1 }}
            />
            <Input
              testID="board-new-task-label-value"
              size="field"
              height={fieldHeightProp()}
              value={newTaskLabelValue()}
              placeholder={t("board.newTask.labelValuePlaceholder")}
              accessibilityLabel={t("board.newTask.labelValueA11y")}
              onChange={(value) => newTaskLabelValue.set(value)}
              style={{ flex: 1 }}
            />
          </View>
          <If when={!!labelError()}>
            <Text testID="board-new-task-label-error" style={{ fontSize: typeScale.sm, color: color.destructive }}>
              {labelError()}
            </Text>
          </If>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.newTask.assignA11y")}</Text>
            <Select
              testID="board-new-task-for"
              items={[
                { value: "", title: t("board.newTask.forPool") },
                ...boardStore.actors().map((actor) => ({ value: actor.id, title: actor.name || actor.handle || actor.id })),
              ]}
              value={newTaskFor() ?? ""}
              placeholder={t("board.newTask.pool")}
              size="field"
              height={fieldHeightProp()}
              accessibilityLabel={t("board.newTask.assignA11y")}
              onChange={(value) => newTaskFor.set(value ? value : null)}
            />
          </View>
          <Checkbox
            testID="board-new-task-claim"
            checked={newTaskClaim()}
            label={t("board.newTask.claimNow")}
            accessibilityLabel={t("board.newTask.claimNow")}
            onChange={(checked) => newTaskClaim.set(checked)}
            style={{ minHeight: box.row }}
          />
          <If when={newTaskNeeds().length > 0}>
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
              <Each of={newTaskNeeds()} key={(id) => id}>
                {(id) => (
                  <Badge
                    variant="outline"
                    label={`#${id}`}
                    onPress={() => newTaskNeeds.update((list) => list.filter((value) => value !== id()))}
                  />
                )}
              </Each>
            </View>
          </If>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.section.needs")} (20)</Text>
            <ScrollArea maxHeight={column.wide} style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.md , ...corners()}}>
              <View style={{ flexDirection: "column", padding: space.sm, gap: space.xxs }}>
                <Each of={candidates().slice(0, 50)} key={(entry) => entry.id}>
                  {(entry) => (
                    <Checkbox
                      testID={`board-new-task-need-${entry().id}`}
                      checked={newTaskNeeds().includes(entry().id)}
                      disabled={!newTaskNeeds().includes(entry().id) && newTaskNeeds().length >= 20}
                      label={`#${entry().id} ${(entry().message?.text.split("\n")[0] ?? "").slice(0, 40)}`}
                      accessibilityLabel={t("board.newTask.needA11y", { id: entry().id })}
                      onChange={(checked) =>
                        newTaskNeeds.update((list) =>
                          checked ? [...list.filter((value) => value !== entry().id), entry().id] : list.filter((value) => value !== entry().id),
                        )
                      }
                      style={{ minHeight: box.row }}
                    />
                  )}
                </Each>
              </View>
            </ScrollArea>
          </View>
          <If when={newTaskClaim()}>
            <View style={{ flexDirection: "column", gap: space.xs }}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.newTask.lease")}</Text>
              <Select
                testID="board-new-task-lease"
                items={[
                  { value: "30", title: t("board.newTask.lease30") },
                  { value: "900", title: t("board.newTask.lease15m") },
                  { value: "3600", title: t("board.newTask.lease60m") },
                ]}
                value={String(newTaskLease())}
                size="field"
                height={fieldHeightProp()}
                accessibilityLabel={t("board.newTask.lease")}
                onChange={(value) => newTaskLease.set(Number(value ?? "900"))}
              />
            </View>
          </If>
          <If when={boardStore.actionError()?.move === "create"}>
            <StateNote
              testID="board-new-task-error"
              tone="danger"
              icon="alert"
              text={boardStore.actionError()?.failure.message ?? t("board.newTask.createFailed")}
            />
          </If>
        </View>
      </ScrollArea>
    </Sheet>
  );
}

// ---- new channel ----------------------------------------------------------

/** The fresh-install bootstrap: POST /v1/board/channels. Shown from the
 * zero-channel empty state and from the header when no writable channel
 * exists. The board authorizer lets board.write/board.manage create a channel
 * that does not exist yet and records the creator as owner, so the next step
 * (new task) needs no extra grant. */
function ChannelSheet() {
  const canSubmit = () => !!newChannelPath().trim() && !boardStore.actionInFlight();
  const error = () => {
    const failure = boardStore.actionError();
    return failure?.taskId === "channel" ? failure.failure.message : "";
  };
  const submit = () => {
    if (!canSubmit()) return;
    void boardStore.createChannel(newChannelPath()).then((path) => {
      if (!path) return;
      newChannelOpen.set(false);
      newTaskChannel.set(path);
      newTaskText.set("");
      newTaskLabelKey.set("");
      newTaskLabelValue.set("");
      newTaskFor.set(null);
      newTaskClaim.set(false);
      newTaskLease.set(900);
      newTaskNeeds.set([]);
      // The create answer proves the channel exists even if the follow-up
      // public-list read came back without it; keep the explicit path.
      boardStore.rememberChannel(path);
      openNewTaskSheet(path);
    });
  };
  return (
    <Sheet
      testID="board-new-channel-sheet"
      open={newChannelOpen()}
      side={isMobile() ? "bottom" : "right"}
      title={t("board.channel.create")}
      description={t("board.channel.createDescription")}
      onOpenChange={(event) => !event.open && newChannelOpen.set(false)}
      onClose={() => newChannelOpen.set(false)}
      footer={
        <>
          <Button
            variant="ghost"
            size="field"
            label={t("common.cancel")}
            accessibilityLabel={t("board.channel.cancelCreateA11y")}
            onPress={() => newChannelOpen.set(false)}
            style={touchStyle()}
          />
          <Button
            testID="board-new-channel-submit"
            size="field"
            label={boardStore.actionInFlight()?.taskId === "channel" ? t("board.channel.creating") : t("board.channel.create")}
            loading={boardStore.actionInFlight()?.taskId === "channel"}
            disabled={!canSubmit()}
            accessibilityLabel={t("board.channel.create")}
            onPress={submit}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.channel.pathA11y")}</Text>
        <Input
          testID="board-new-channel-path"
          size="field"
          height={fieldHeightProp()}
          value={newChannelPath()}
          placeholder={t("board.channel.pathPlaceholder")}
          accessibilityLabel={t("board.channel.pathA11y")}
          onChange={(value) => newChannelPath.set(value)}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.channel.pathHint")}
        </Text>
        <If when={!!error()}>
          <Text testID="board-new-channel-error" style={{ fontSize: typeScale.sm, color: color.destructive }}>
            {error()}
          </Text>
        </If>
      </View>
    </Sheet>
  );
}

// ---- channel management ---------------------------------------------------

function ChannelManageSkeleton() {
  return (
    <View testID="board-channel-manage-skeleton" style={{ flexDirection: "column", gap: space.sm }}>
      <Each of={[0, 1, 2]} key={(index) => index}>
        {(index) => (
          <View style={{ flexDirection: "column", gap: space.xs, paddingVertical: space.sm, borderBottomWidth: 1, borderBottomColor: color.border }}>
            <Skeleton width="38%" height={14} accessibilityLabel={t("board.common.loading")} />
            <Skeleton width="62%" height={10} accessibilityLabel={t("board.common.loading")} />
          </View>
        )}
      </Each>
    </View>
  );
}

function ChannelManageRow(props: { channel: ReturnType<typeof boardStore.channelAdmin>[number] }) {
  const busy = () => boardStore.channelAdminBusy()[`${props.channel.path}:update`] === true;
  const active = () => boardStore.activeChannel() === props.channel.path;
  const inherited = () => props.channel.owners.filter((owner) => !!owner.inheritedFrom).length;
  return (
    <View
      testID={`board-channel-manage-row-${props.channel.path}`}
      style={{ flexDirection: "column", gap: space.sm, paddingVertical: space.md, borderBottomWidth: 1, borderBottomColor: color.border }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: space.sm }}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.base, color: color.foreground }}>{props.channel.path}</Text>
        <Badge variant={active() ? "info" : "outline"} label={active() ? t("board.channelManage.current") : t("board.channelManage.switchable")} />
        <If when={props.channel.archived}>
          <Badge variant="warning" icon="layers" label={t("board.channelManage.archived")} />
        </If>
        <Badge
          testID={`board-channel-owner-count-${props.channel.path}`}
          variant="secondary"
          label={`${t("board.channelManage.owners", { count: props.channel.owners.length })}${inherited() > 0 ? t("board.channelManage.ownersInherited", { count: inherited() }) : ""}`}
        />
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {props.channel.displayName?.trim() ? t("board.channelManage.displayName", { name: props.channel.displayName }) : t("board.channelManage.displayNameUnset")}
        {t("board.channelManage.stats", { messages: props.channel.messages, threads: props.channel.threads })}
      </Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
        <Button
          testID={`board-channel-switch-${props.channel.path}`}
          variant={active() ? "default" : "outline"}
          size="default"
          icon="check"
          label={active() ? t("board.channelManage.inUse") : t("board.channelManage.switch")}
          disabled={active()}
          accessibilityLabel={t("board.channelManage.switchA11y", { path: props.channel.path })}
          onPress={() => {
            // Close the sheet first and let its close remove the sheet's
            // history entry; writing the address in the same turn made NSH's
            // `history.go(-2)` pop it too (review P1-B). `onClose` below
            // performs the queued switch once the sheet has settled.
            channelSwitchPending.set(props.channel.path);
            channelManageOpen.set(false);
          }}
          style={touchStyle()}
        />
        <Button
          testID={`board-channel-rename-${props.channel.path}`}
          variant="ghost"
          size="default"
          icon="message"
          label={t("board.channelManage.rename")}
          accessibilityLabel={t("board.channelManage.renameA11y", { path: props.channel.path })}
          onPress={() => {
            channelRenamePath.set(props.channel.path);
            channelRenameDraft.set(props.channel.displayName ?? "");
          }}
          style={touchStyle()}
        />
        <Button
          testID={`board-channel-archive-${props.channel.path}`}
          variant="ghost"
          size="default"
          icon="layers"
          label={props.channel.archived ? t("board.channelManage.restore") : t("board.channelManage.archive")}
          loading={busy()}
          accessibilityLabel={props.channel.archived ? t("board.channelManage.restoreA11y", { path: props.channel.path }) : t("board.channelManage.archiveA11y", { path: props.channel.path })}
          onPress={() => void boardStore.updateChannel({ path: props.channel.path, archived: !props.channel.archived })}
          style={touchStyle()}
        />
        <Button
          testID={`board-channel-owners-${props.channel.path}`}
          variant="ghost"
          size="default"
          icon="users"
          label={t("board.channelManage.ownersButton")}
          accessibilityLabel={t("board.channelManage.ownersA11y", { path: props.channel.path })}
          onPress={() => {
            channelOwnersPath.set(props.channel.path);
            channelOwnerDraft.set("");
          }}
          style={touchStyle()}
        />
      </View>
    </View>
  );
}

function ChannelManageSheet() {
  const rows = () => boardStore.channelAdmin();
  const phase = () => boardStore.channelAdminPhase();
  const error = () => boardStore.channelAdminError();
  return (
    <Sheet
      testID="board-channel-manage-sheet"
      open={channelManageOpen()}
      side={isMobile() ? "bottom" : "right"}
      title={t("board.channelManage.title")}
      description={t("board.channelManage.description")}
      onOpenChange={(event) => !event.open && channelManageOpen.set(false)}
      onClose={() => {
        channelManageOpen.set(false);
        const pending = channelSwitchPending();
        if (pending !== null) {
          channelSwitchPending.set(null);
          // The native close has run; give NSH's own history step a turn to
          // land before pushing the address (the Dialog-close pattern).
          navigateAfterDialogClose(() => void boardStore.setActiveChannel(pending));
        }
      }}
      footer={
        <>
          <If when={can("board.manage")}>
            <Button
              testID="board-channel-manage-create"
              variant="outline"
              size="field"
              icon="plus"
              label={t("board.channel.create")}
              accessibilityLabel={t("board.channel.create")}
              onPress={() => {
                channelManageOpen.set(false);
                newChannelPath.set("");
                newChannelOpen.set(true);
              }}
              style={touchStyle()}
            />
          </If>
          <Button size="field" label={t("common.close")} accessibilityLabel={t("board.channelManage.closeA11y")} onPress={() => channelManageOpen.set(false)} style={touchStyle()} />
        </>
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <If when={phase() === "permission"}>
          <View testID="board-channel-manage-permission" style={{ paddingVertical: space["2xl"] }}>
            <BoardPermission capability={t("board.permission.manageBoard")} capabilityKey="board.manage" />
          </View>
        </If>
        <If when={phase() === "loading" && rows().length === 0}>
          <ChannelManageSkeleton />
        </If>
        <If when={phase() === "error" && rows().length === 0}>
          <PageError
            testID="board-channel-manage-error"
            title={boardFailureCopy(error() ?? { kind: "network", message: t("board.failure.message.readFailed") }, "read").title}
            message={boardFailureCopy(error() ?? { kind: "network", message: t("board.failure.message.readFailed") }, "read").description}
            requestId={error()?.requestId}
            requestLabel={t("board.common.requestIdLabel")}
            retryLabel={t("board.common.retry")}
            retryA11y={t("board.channelManage.retryA11y")}
            buttonSize="field"
            onRetry={() => void boardStore.loadChannelAdmin()}
          />
        </If>
        <If when={phase() === "empty" && rows().length === 0}>
          <PageEmpty
            testID="board-channel-manage-empty"
            icon="inbox"
            title={t("board.channelManage.emptyTitle")}
            description={t("board.channelManage.emptyDescription")}
            primaryLabel={t("board.channel.create")}
            buttonSize="field"
            onPrimary={() => {
              channelManageOpen.set(false);
              newChannelPath.set("");
              newChannelOpen.set(true);
            }}
          />
        </If>
        <If when={rows().length > 0}>
          <If when={error() !== null && phase() === "ready"}>
            <StateNote testID="board-channel-manage-stale" tone="warning" icon="alert" text={error()?.message ?? t("board.channelManage.stale")} />
          </If>
          <View style={{ flexDirection: "column" }}>
            <Each of={rows()} key={(channel) => channel.path}>
              {(channel) => <ChannelManageRow channel={channel()} />}
            </Each>
          </View>
        </If>
      </ScrollArea>
    </Sheet>
  );
}

function ChannelRenameSheet() {
  const path = () => channelRenamePath();
  const valid = () => !!path() && !boardStore.channelAdminBusy()[`${path()}:update`];
  return (
    <Sheet
      testID="board-channel-rename-sheet"
      open={path() !== null}
      side={isMobile() ? "bottom" : "right"}
      title={t("board.channelRename.title")}
      description={t("board.channelRename.description")}
      onOpenChange={(event) => !event.open && channelRenamePath.set(null)}
      onClose={() => channelRenamePath.set(null)}
      footer={
        <>
          <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.channelRename.cancelA11y")} onPress={() => channelRenamePath.set(null)} style={touchStyle()} />
          <Button
            testID="board-channel-rename-submit"
            size="field"
            label={t("board.channelRename.save")}
            accessibilityLabel={t("board.channelRename.saveA11y")}
            disabled={!valid()}
            loading={!!path() && boardStore.channelAdminBusy()[`${path()}:update`] === true}
            onPress={() => {
              const target = path();
              if (!target) return;
              void boardStore.updateChannel({ path: target, displayName: channelRenameDraft() }).then((ok) => {
                if (ok) channelRenamePath.set(null);
              });
            }}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>{path()}</Text>
        <Input
          testID="board-channel-rename-input"
          size="field"
          height={fieldHeightProp()}
          value={channelRenameDraft()}
          placeholder={t("board.channelRename.placeholder")}
          maxLength={200}
          accessibilityLabel={t("board.channelRename.a11y")}
          onChange={(value) => channelRenameDraft.set(value)}
        />
        <If when={boardStore.channelAdminError() !== null}>
          <StateNote
            testID="board-channel-rename-error"
            tone="danger"
            icon="alert"
            text={boardStore.channelAdminError()?.message ?? t("board.channelRename.error")}
          />
        </If>
      </View>
    </Sheet>
  );
}

function ChannelOwnersSheet() {
  const path = () => channelOwnersPath();
  const channel = () => boardStore.channelAdmin().find((row) => row.path === path());
  const busy = () => !!path() && boardStore.channelAdminBusy()[`${path()}:owners`] === true;
  const ownerIds = () =>
    new Set(
      (channel()?.owners ?? []).flatMap((owner) =>
        owner.subjectType === "account" && owner.accountId ? [owner.accountId] : [],
      ),
    );
  const ownerTitle = (owner: {
    subjectType: string;
    subjectId: string;
    accountId?: string;
    username?: string;
    displayName?: string;
  }) => {
    const name = owner.displayName || owner.username || owner.accountId || owner.subjectId;
    if (owner.subjectType === "group") return t("board.channelOwners.groupLabel", { name });
    if (owner.subjectType === "team_bot") return t("board.channelOwners.teamBotLabel", { name });
    return name;
  };
  const candidates = () => {
    const owners = ownerIds();
    const seen = new Set<string>();
    const out: Array<{ id: string; label: string }> = [];
    for (const actor of boardStore.actors()) {
      if (actor.kind !== "person") continue;
      const id = actor.id.replace(/^account:/, "").split("+")[0];
      if (!id || owners.has(id) || seen.has(id)) continue;
      seen.add(id);
      out.push({ id, label: actor.name || actor.handle || id });
    }
    return out;
  };
  return (
    <Sheet
      testID="board-channel-owners-sheet"
      open={path() !== null}
      side={isMobile() ? "bottom" : "right"}
      title={t("board.channelOwners.title", { path: path() ?? "" })}
      description={t("board.channelOwners.description")}
      onOpenChange={(event) => !event.open && channelOwnersPath.set(null)}
      onClose={() => channelOwnersPath.set(null)}
      footer={<Button size="field" label={t("common.close")} accessibilityLabel={t("board.channelOwners.closeA11y")} onPress={() => channelOwnersPath.set(null)} style={touchStyle()} />}
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Each of={channel()?.owners ?? []} key={(owner) => `${owner.subjectType}:${owner.subjectId}`}>
          {(owner) => (
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.sm, borderBottomWidth: 1, borderBottomColor: color.border }}>
              <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xs }}>
                <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{ownerTitle(owner())}</Text>
                <If when={!!owner().inheritedFrom}>
                  <Badge
                    testID={`board-channel-owner-inherited-${owner().subjectId}`}
                    variant="outline"
                    icon="users"
                    label={t("board.channelOwners.inheritedFrom", { path: owner().inheritedFrom ?? "" })}
                  />
                </If>
              </View>
              <If when={owner().subjectType === "account"}>
                <Button
                  testID={`board-channel-owner-remove-${owner().subjectId}`}
                  variant="ghost"
                  size="default"
                  icon="trash"
                  label={t("board.channelOwners.remove")}
                  disabled={busy() || !owner().canRemove}
                  accessibilityLabel={
                    owner().inheritedFrom
                      ? t("board.channelOwners.inheritedReadOnly", { path: owner().inheritedFrom ?? "" })
                      : t("board.channelOwners.removeA11y", { id: owner().accountId || owner().subjectId })
                  }
                  onPress={() => void boardStore.updateChannelOwner(path()!, owner().accountId!, "remove")}
                  style={touchStyle()}
                />
              </If>
            </View>
          )}
        </Each>
        <View style={{ flexDirection: "column", gap: space.xs }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.channelOwners.add")}</Text>
          <If
            when={candidates().length > 0}
            else={
              <Input
                testID="board-channel-owner-input"
                size="field"
                height={fieldHeightProp()}
                value={channelOwnerDraft()}
                placeholder={t("board.channelOwners.accountIdPlaceholder")}
                accessibilityLabel={t("board.channelOwners.accountIdA11y")}
                onChange={(value) => channelOwnerDraft.set(value)}
              />
            }
          >
            <Select
              testID="board-channel-owner-select"
              items={[{ value: "", title: t("board.channelOwners.selectAccount") }, ...candidates().map((entry) => ({ value: entry.id, title: entry.label }))]}
              value={channelOwnerDraft()}
              placeholder={t("board.channelOwners.selectAccount")}
              size="field"
              height={fieldHeightProp()}
              accessibilityLabel={t("board.channelOwners.selectAccountA11y")}
              onChange={(value) => channelOwnerDraft.set(value ?? "")}
            />
          </If>
          <Button
            testID="board-channel-owner-add"
            variant="outline"
            size="default"
            icon="user-plus"
            label={busy() ? t("board.channelOwners.processing") : t("board.channelOwners.addButton")}
            loading={busy()}
            disabled={!channelOwnerDraft() || busy()}
            accessibilityLabel={t("board.channelOwners.addA11y")}
            onPress={() => {
              const target = path();
              if (!target || !channelOwnerDraft()) return;
              void boardStore.updateChannelOwner(target, channelOwnerDraft(), "add").then((ok) => {
                if (ok) channelOwnerDraft.set("");
              });
            }}
            style={touchStyle()}
          />
        </View>
        <If when={boardStore.channelAdminError() !== null}>
          <StateNote
            testID="board-channel-owner-error"
            tone="danger"
            icon="alert"
            text={boardStore.channelAdminError()?.message ?? t("board.channelOwners.error")}
          />
        </If>
      </View>
    </Sheet>
  );
}

// ---- the page -------------------------------------------------------------

export function BoardPage() {
  const view = () => store.routeBoardView();
  const taskId = () => store.routeObjectId();
  let lastView: string | undefined;
  let lastTaskId: string | null | undefined;
  let routeToken = 0;

  effect(() => {
    const route = store.route();
    if (route !== "board") {
      lastView = undefined;
      lastTaskId = undefined;
      boardStore.closeThread();
      boardStore.stopLive();
      return;
    }
    const nextView = store.routeBoardView();
    const nextTask = store.routeObjectId();
    const search = store.routeSearch();
    const reset = nextView !== lastView || (nextTask ?? null) !== (lastTaskId ?? null);
    lastView = nextView;
    lastTaskId = nextTask;
    if (reset) resetBoardUi();
    const parsed = boardQueryFromSearch(search);
    const token = ++routeToken;
    // Read the manager key inside the effect so a late whoami answer reruns
    // the preload; defer the store writes out of the effect body.
    const manage = can("board.manage");
    if (manage) {
      setTimeout(() => {
        if (boardStore.canManageChannels()) void boardStore.ensureChannelAdmin();
      }, 0);
    }
    void boardStore.open().then(() => {
      // A slow first boot must not overwrite a filter the reader set while it
      // was in flight.
      if (token !== routeToken) return;
      if (!sameQuery(parsed, boardStore.query())) void boardStore.setQuery(parsed);
      // Preload the manager metadata once per connection: the header must use
      // aliases and omit archived channels without opening 管理频道.
      if (manage && boardStore.canManageChannels()) void boardStore.ensureChannelAdmin();
      boardStore.resumeLive();
    });
    if (nextView === "queue" && nextTask) void boardStore.openThread(nextTask);
    else boardStore.closeThread();
    if (nextView === "sync") void boardStore.loadSync();
    if (nextView === "automation") void boardStore.loadAutomation();
  });

  // The Project filter has its own effect: its dependencies (Projects, Board
  // actors, sessions, the reader's retry) change without a route change, and
  // folding them into the route effect would restart the Board stream on every
  // resolution. Reads here are synchronous so a late actor/session load
  // re-derives instead of freezing an empty actor set. The Project list is
  // loaded on every Board mount when the key is held, so a cold `/board`
  // offers the filter without visiting Work first.
  effect(() => {
    if (store.route() !== "board") {
      if (boardStore.projectPhase() !== "idle") boardStore.setProjectFilter("idle");
      return;
    }
    const projectId = boardQueryFromSearch(store.routeSearch()).project;
    projectFilterRetry();
    const projectsReadable = can("project.read");
    if (projectsReadable) void workNavigation.ensureProjects();
    const projectsAvailable = workNavigation.projectsAvailable();
    const projectsResolved = workNavigation.projectsResolved();
    const projectDetails = workNavigation.projectDetails();
    const projectsError = workNavigation.projectsError();
    const sessions = store.sessions();
    const actors = boardStore.actors();
    if (!projectId) {
      if (boardStore.projectPhase() !== "idle") boardStore.setProjectFilter("idle");
      return;
    }
    if (!projectsReadable) {
      boardStore.setProjectFilter("permission");
      return;
    }
    if (!projectsAvailable) {
      // No API: the read is still in flight (loading) or this transport cannot
      // list Projects at all (disabled).
      boardStore.setProjectFilter(projectsResolved ? "disabled" : "loading");
      return;
    }
    if (!projectsResolved) {
      // `available` is set as soon as the API exists; `resolved` only after
      // the list + detail request settles. A cold `?project=` must show the
      // loading face, never a generic error for a detail that is still coming.
      boardStore.setProjectFilter("loading");
      return;
    }
    const detail = projectDetails[projectId];
    if (!detail) {
      boardStore.setProjectFilter("error", [], projectsError ?? null);
      return;
    }
    const botIds = projectWorkBotIds(
      { members: detail.members, sessionIds: detail.sessionIds },
      sessions,
    );
    boardStore.setProjectFilter("ready", projectBoardActorIds(actors, botIds));
  });

  keymap.bind(
    "shift+/",
    () => {
      if (boardDialog() || newTaskOpen() || newChannelOpen()) return;
      openDialog("shortcuts");
    },
    { when: "notEditing" },
  );
  keymap.bind(
    "escape",
    () => {
      if (boardDialog()) return;
      if (newChannelOpen()) {
        newChannelOpen.set(false);
        return;
      }
      if (newTaskOpen()) {
        newTaskOpen.set(false);
        return;
      }
      if (filterSheetOpen()) {
        filterSheetOpen.set(false);
        return;
      }
      if (view() !== "queue") store.openBoard("queue", null, boardSearchOf(boardStore.query()));
    },
    { when: "notEditing" },
  );
  // One binding set for the whole page; it reads the current route's task id
  // each time, so entering/leaving a task never duplicates or loses a key.
  bindTaskKeys(() => store.routeObjectId(), () => store.closeBoardTask(), (id) => store.openBoardTask(id));

  // The gates are an <If> chain, not a body-level return: NSH runs a component
  // body once, so a permission/phase read made in a body-level `if` would
  // freeze the first (often unknown) answer. The content below is a component
  // of its own with the same rule.
  return (
    <If when={!can("board.read")} else={<BoardPhaseGate />}>
      <DeniedGate />
    </If>
  );
}

function DeniedGate() {
  return (
    <If when={can("task.read")} else={<NotFoundPage />}>
      <MigrationPage />
    </If>
  );
}

function BoardPhaseGate() {
  return (
    <If
      when={boardStore.phase() === "disabled"}
      else={
        <If
          when={boardStore.phase() === "permission"}
          else={
            <If when={boardStore.phase() === "not_found"} else={<BoardContent />}>
              <NotFoundPage />
            </If>
          }
        >
          <View style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
            <BoardPermission capability={t("board.permission.viewBoard")} capabilityKey="board.read" testID="board-permission" />
          </View>
        </If>
      }
    >
      <DisabledPage />
    </If>
  );
}

/** The quiet 403 face (DESIGN §8.1): a permission page is not a page with a
 * disabled control. It renders only the card — no live badge, no refresh, no
 * view tabs — exactly like the top-level board.read face. */
function QuietBoardPermission(props: { testID: string }) {
  return (
    <View testID={props.testID} style={{ flex: 1, alignItems: "center", justifyContent: "center", paddingTop: space["2xl"] }}>
      <BoardPermission capability={t("board.permission.manageBoard")} capabilityKey="board.manage" />
    </View>
  );
}

function BoardContent() {
  const view = () => store.routeBoardView();
  const taskId = () => store.routeObjectId();
  // Sync/automation deep links answer 403 when board.manage is missing (the
  // key map or the server read). That 403 owns the whole frame: the queue's
  // header/tabs/filters are not rendered above it.
  const denied = () =>
    view() === "sync"
      ? !can("board.manage") || boardStore.syncPhase() === "permission"
      : view() === "automation"
        ? !can("board.manage") || boardStore.automationPhase() === "permission"
        : false;
  const refresh = () => {
    if (view() === "sync") void boardStore.loadSync();
    else if (view() === "automation") void boardStore.loadAutomation();
  };
  const refreshing = () =>
    boardStore.syncPhase() === "loading" || boardStore.automationPhase() === "loading";
  const title = () =>
    view() === "sync" ? t("board.title.sync") : view() === "automation" ? t("board.title.automation") : taskId() ? t("board.title.task", { id: taskId() ?? "" }) : t("board.title.queue");
  const purpose = () =>
    view() === "sync"
      ? t("board.purpose.sync")
      : view() === "automation"
        ? t("board.purpose.automation")
        : taskId()
          ? t("board.purpose.task")
          : t("board.purpose.queue");
  const kicker = () =>
    view() === "sync"
      ? t("board.kicker.sync")
      : view() === "automation"
        ? t("board.kicker.automation")
        : taskId()
          ? t("board.kicker.task")
          : t("board.kicker.queue");
  return (
    <View testID="board-page" style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <View
        style={{
          width: "100%",
          maxWidth: BOOK_PAPER_MAX_WIDTH_PX,
          alignSelf: "center",
          flex: 1,
          minHeight: 0,
          paddingHorizontal: isMobile() ? space.lg : space["2xl"],
          paddingTop: space.lg,
          paddingBottom: isMobile() ? space["2xl"] : space["3xl"],
          flexDirection: "column",
          gap: space.md,
        }}
      >
        <If when={!denied()}>
          <BoardHeader
            view={view()}
            taskId={taskId()}
            title={title()}
            purpose={isMobile() && taskId() ? "" : purpose()}
            kicker={kicker()}
            onRefresh={refresh}
            refreshing={refreshing()}
          />
          <BoardNotice />
          <BoardConnectionNotice />
        </If>
        <If when={view() === "queue" && taskId() !== null}>
          <BoardTaskPage
            taskId={taskId()!}
            onBack={() => store.closeBoardTask()}
            onOpenTask={(id) => store.openBoardTask(id)}
          />
        </If>
        <If when={view() === "queue" && taskId() === null}>
          <BoardQueue
            onOpenTask={(id) => store.openBoardTask(id)}
            onNewTask={openNewTaskSheet}
            onCreateChannel={() => {
              newChannelPath.set("");
              newChannelOpen.set(true);
            }}
          />
        </If>
        <If when={view() === "sync"}>
          <If when={denied()} else={<BoardSyncStatus />}>
            <QuietBoardPermission testID="board-sync-permission" />
          </If>
        </If>
        <If when={view() === "automation"}>
          <If when={denied()} else={<BoardAutomation />}>
            <QuietBoardPermission testID="board-automation-permission" />
          </If>
        </If>
        <NewTaskSheet onCreated={(id) => store.openBoardTask(id)} />
        <ChannelSheet />
        <ChannelManageSheet />
        <ChannelRenameSheet />
        <ChannelOwnersSheet />
        <TaskDialogs taskId={taskId() ?? ""} />
      </View>
    </View>
  );
}

function MigrationPage() {
  return (
    <View testID="board-migrate" style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <PageEmpty
        icon="spark"
        title={t("board.migration.title")}
        description={t("board.migration.description")}
        primaryLabel={t("board.migration.copy")}
        buttonSize="field"
        onPrimary={() => void copyText(t("board.migration.request"))}
        secondaryLabel={t("board.migration.back")}
        onSecondary={() => store.openChapter("workspace")}
      />
    </View>
  );
}

function NotFoundPage() {
  return (
    <View testID="board-not-found" style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <PageUnavailable
        icon="lock"
        title={t("board.notFound.title")}
        description={t("board.notFound.description")}
      >
        <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.md }}>
          <Button size="field" label={t("board.gone.back")} accessibilityLabel={t("board.gone.back")} onPress={() => store.openChapter("workspace")} style={touchStyle()} />
          <Button
            variant="outline"
            size="field"
            label={t("board.notFound.copy")}
            accessibilityLabel={t("board.notFound.copy")}
            onPress={() => void copyText(t("board.notFound.request"))}
            style={touchStyle()}
          />
        </View>
      </PageUnavailable>
    </View>
  );
}

function DisabledPage() {
  return (
    <View testID="board-disabled" style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <PageUnavailable
        icon="layers"
        title={t("board.disabled.title")}
        description={t("board.disabled.description")}
      >
        <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.md }}>
          <Button size="field" label={t("board.gone.back")} accessibilityLabel={t("board.gone.back")} onPress={() => store.openChapter("workspace")} style={touchStyle()} />
        </View>
      </PageUnavailable>
    </View>
  );
}
