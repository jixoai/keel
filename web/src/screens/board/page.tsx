// The board page — keel-board-v1 tasks 14.1/15.6.
//
// One route, three views: the queue (the default), the task thread, and the
// two management faces. The page owns the five states, the header's live badge,
// the view tabs, the new-task sheet and the retired-address page. Every read
// and write goes through `data/board.ts`; the route is the only navigation
// state (the filters live in its search).
import { effect, keymap, Text, View } from "nsh";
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
import { store } from "../../data/store";
import {
  BOOK_PAPER_MAX_WIDTH_PX,
  PageEmpty,
  PageError,
  PagePermission,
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
import { BoardQueue, applyBoardQuery } from "./queue";
import { BoardTaskPage, TaskDialogs, bindTaskKeys } from "./task";
import { BoardSyncStatus } from "./sync";
import { BoardAutomation } from "./automation";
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
  resetBoardUi,
  shortcutHelpOpen,
  openDialog,
} from "./state";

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
  left.archived === right.archived;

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
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>当前频道</Text>
      <View style={{ minWidth: isMobile() ? "100%" : column.node, flexGrow: 1, maxWidth: isMobile() ? "100%" : column.nodemax }}>
        <Select
          testID="board-channel-select"
          items={items()}
          value={active()}
          placeholder="全部频道"
          height={fieldHeightProp()}
          accessibilityLabel="切换当前频道"
          onChange={(value) => applyBoardQuery({ channel: value ?? "" })}
        />
      </View>
      <If when={boardStore.canManageChannels() || canCreate()}>
        <Button
          testID="board-channel-manage"
          variant="outline"
          size="sm"
          icon={boardStore.canManageChannels() ? "settings" : "plus"}
          label={boardStore.canManageChannels() ? "管理频道" : "创建频道"}
          accessibilityLabel={boardStore.canManageChannels() ? "管理频道" : "创建频道"}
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
      ? "实时"
      : status() === "connecting"
        ? "连接中"
        : status() === "reconnecting"
          ? "重连中"
          : status() === "offline"
            ? "已断开"
            : "未连接";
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
        ? `最后更新 ${boardClock(at())}`
        : boardStore.liveStatus() === "live"
          ? "等待事件"
          : boardStore.liveStatus() === "connecting"
            ? "正在连接实时更新"
            : "显示的是断开前加载的数据"}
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
      ? "实时连接已断开。当前页面停在断开前的数据；请检查网络或登录状态后重连。"
      : "实时连接已断开，正在重连；当前页面暂时停在断开前的数据。";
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
              size="sm"
              icon="refresh"
              label="重连"
              accessibilityLabel="重连实时更新"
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
      <Badge testID="board-identity-unknown" variant="warning" icon="alert" label="身份未知" />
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
      <Badge testID="board-moves-missing" variant="warning" icon="alert" label="动作未开放（缺 moves）" />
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
        label={`故障 ${total()}`}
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
      size="sm"
      icon={icon}
      label={label}
      selected={props.view === id}
      accessibilityLabel={`${label}${props.view === id ? "，当前" : ""}`}
      onPress={() => store.openBoard(id, null, id === "queue" ? boardSearchOf(boardStore.query()) : "")}
      style={touchStyle()}
    />
  );
  return (
    <View testID="board-view-tabs" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
      {tab("queue", "队列", "inbox")}
      <If when={props.manage}>
        {tab("sync", "同步", "refresh")}
        {tab("automation", "自动化", "clock")}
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
      kicker={{ icon: "inbox", text: props.kicker }}
      title={props.title}
      description={props.purpose}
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
              size="sm"
              icon="refresh"
              label="刷新"
              loading={props.refreshing}
              accessibilityLabel="刷新任务面"
              onPress={props.onRefresh}
              style={touchStyle()}
            />
          </If>
          <If when={props.view === "queue" && !props.taskId && canWrite()}>
            <Button
              testID="board-new-task"
              size="sm"
              icon="plus"
              label="新建任务"
              accessibilityLabel="新建任务"
              onPress={startNewTask}
              style={touchStyle()}
            />
          </If>
          <Button
            testID="board-shortcuts"
            variant="ghost"
            size="sm"
            icon="keyboard"
            label={isMobile() ? undefined : "快捷键"}
            accessibilityLabel="查看快捷键"
            onPress={() => openDialog("shortcuts")}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}>
        <ViewTabs view={props.view} manage={canManage()} />
        <If when={props.view === "queue" && filtered() > 0}>
          <Badge variant="outline" label={`${filtered()} 个筛选`} />
        </If>
      </View>
      <ChannelSwitcher />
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
        title="这个地址已经下线"
        description="旧超级助理看板已删除，任务在「任务队列」。旧工单 id 与任务 id 不是同一套编号，因此这里不做重定向。"
      >
        <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.md }}>
          <Button
            testID="board-gone-queue"
            label="打开任务队列"
            accessibilityLabel="打开任务队列"
            onPress={() => store.openBoard("queue")}
            style={touchStyle()}
          />
          <Button
            variant="outline"
            label="返回工作区"
            accessibilityLabel="返回工作区"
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
    newTaskLabelKey().trim().startsWith("board.") ? "系统标签由任务状态维护，不能手动设置。" : "";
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
      title="新建任务"
      description="任务是一个线程根；频道决定谁能看到它。"
      onOpenChange={(event) => !event.open && newTaskOpen.set(false)}
      onClose={() => newTaskOpen.set(false)}
      footer={
        <>
          <Button variant="ghost" label="取消" accessibilityLabel="取消新建任务" onPress={() => newTaskOpen.set(false)} style={touchStyle()} />
          <Button
            testID="board-new-task-submit"
            label={boardStore.actionInFlight() ? "创建中…" : "创建任务"}
            loading={boardStore.actionInFlight()?.move === "create"}
            disabled={!valid()}
            accessibilityLabel="创建任务"
            onPress={submit}
            style={touchStyle()}
          />
        </>
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <View style={{ flexDirection: "column", gap: space.md, paddingBottom: space.md }}>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>频道</Text>
            <Select
              testID="board-new-task-channel"
              items={channels().map((channel) => ({ value: channel.path, title: boardStore.channelLabel(channel.path) }))}
              value={newTaskChannel()}
              placeholder="选择频道"
              height={fieldHeightProp()}
              accessibilityLabel="任务频道"
              onChange={(value) => newTaskChannel.set(value ?? "")}
            />
          </View>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>任务说明</Text>
            <Textarea
              testID="board-new-task-text"
              value={newTaskText()}
              placeholder="一句话说清要做什么、做到什么程度算完成。"
              rows={4}
              maxLength={10000}
              accessibilityLabel="任务说明"
              onChange={(value) => newTaskText.set(value)}
            />
          </View>
          <View style={{ flexDirection: "row", gap: space.sm }}>
            <Input
              testID="board-new-task-label-key"
              value={newTaskLabelKey()}
              placeholder="标签 key（可选）"
              invalid={!!labelError()}
              accessibilityLabel="标签 key"
              onChange={(value) => newTaskLabelKey.set(value)}
              style={{ flex: 1 }}
            />
            <Input
              testID="board-new-task-label-value"
              value={newTaskLabelValue()}
              placeholder="值"
              accessibilityLabel="标签值"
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
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>指派（可选）</Text>
            <Select
              testID="board-new-task-for"
              items={[
                { value: "", title: "池中（任何有编辑权限的人）" },
                ...boardStore.actors().map((actor) => ({ value: actor.id, title: actor.name || actor.handle || actor.id })),
              ]}
              value={newTaskFor() ?? ""}
              placeholder="池中"
              height={fieldHeightProp()}
              accessibilityLabel="指派给"
              onChange={(value) => newTaskFor.set(value ? value : null)}
            />
          </View>
          <Checkbox
            testID="board-new-task-claim"
            checked={newTaskClaim()}
            label="创建后立即认领"
            accessibilityLabel="创建后立即认领"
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
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>前置依赖（可选，最多 20）</Text>
            <ScrollArea maxHeight={column.wide} style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.md , ...corners()}}>
              <View style={{ flexDirection: "column", padding: space.sm, gap: space.xxs }}>
                <Each of={candidates().slice(0, 50)} key={(entry) => entry.id}>
                  {(entry) => (
                    <Checkbox
                      testID={`board-new-task-need-${entry().id}`}
                      checked={newTaskNeeds().includes(entry().id)}
                      disabled={!newTaskNeeds().includes(entry().id) && newTaskNeeds().length >= 20}
                      label={`#${entry().id} ${(entry().message?.text.split("\n")[0] ?? "").slice(0, 40)}`}
                      accessibilityLabel={`前置任务 #${entry().id}`}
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
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>认领租约</Text>
              <Select
                testID="board-new-task-lease"
                items={[
                  { value: "30", title: "30 秒" },
                  { value: "900", title: "15 分钟" },
                  { value: "3600", title: "60 分钟" },
                ]}
                value={String(newTaskLease())}
                height={fieldHeightProp()}
                accessibilityLabel="认领租约"
                onChange={(value) => newTaskLease.set(Number(value ?? "900"))}
              />
            </View>
          </If>
          <If when={boardStore.actionError()?.move === "create"}>
            <StateNote
              testID="board-new-task-error"
              tone="danger"
              icon="alert"
              text={boardStore.actionError()?.failure.message ?? "创建失败"}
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
      title="创建频道"
      description="任务按频道隔离；你是这个频道的所有者，可以再邀请其他人加入。"
      onOpenChange={(event) => !event.open && newChannelOpen.set(false)}
      onClose={() => newChannelOpen.set(false)}
      footer={
        <>
          <Button
            variant="ghost"
            label="取消"
            accessibilityLabel="取消创建频道"
            onPress={() => newChannelOpen.set(false)}
            style={touchStyle()}
          />
          <Button
            testID="board-new-channel-submit"
            label={boardStore.actionInFlight()?.taskId === "channel" ? "创建中…" : "创建频道"}
            loading={boardStore.actionInFlight()?.taskId === "channel"}
            disabled={!canSubmit()}
            accessibilityLabel="创建频道"
            onPress={submit}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>频道路径</Text>
        <Input
          testID="board-new-channel-path"
          value={newChannelPath()}
          placeholder="例如 team/tasks"
          accessibilityLabel="频道路径"
          onChange={(value) => newChannelPath.set(value)}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          用 / 分层；子频道先从父频道继承权限。创建后直接进入新建任务。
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
            <Skeleton width="38%" height={14} accessibilityLabel="加载中" />
            <Skeleton width="62%" height={10} accessibilityLabel="加载中" />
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
        <Badge variant={active() ? "info" : "outline"} label={active() ? "当前" : "可切换"} />
        <If when={props.channel.archived}>
          <Badge variant="warning" icon="layers" label="已归档" />
        </If>
        <Badge
          testID={`board-channel-owner-count-${props.channel.path}`}
          variant="secondary"
          label={`${props.channel.owners.length} 位有效所有者${inherited() > 0 ? ` · ${inherited()} 位继承` : ""}`}
        />
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {props.channel.displayName?.trim() ? `显示名：${props.channel.displayName}` : "未设置显示名"}
        {` · ${props.channel.messages} 条消息 · ${props.channel.threads} 个线程`}
      </Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
        <Button
          testID={`board-channel-switch-${props.channel.path}`}
          variant={active() ? "default" : "outline"}
          size="sm"
          icon="check"
          label={active() ? "使用中" : "切换"}
          disabled={active()}
          accessibilityLabel={`切换到频道 ${props.channel.path}`}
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
          size="sm"
          icon="message"
          label="改名"
          accessibilityLabel={`修改频道 ${props.channel.path} 的显示名`}
          onPress={() => {
            channelRenamePath.set(props.channel.path);
            channelRenameDraft.set(props.channel.displayName ?? "");
          }}
          style={touchStyle()}
        />
        <Button
          testID={`board-channel-archive-${props.channel.path}`}
          variant="ghost"
          size="sm"
          icon="layers"
          label={props.channel.archived ? "恢复" : "归档"}
          loading={busy()}
          accessibilityLabel={props.channel.archived ? `恢复频道 ${props.channel.path}` : `归档频道 ${props.channel.path}`}
          onPress={() => void boardStore.updateChannel({ path: props.channel.path, archived: !props.channel.archived })}
          style={touchStyle()}
        />
        <Button
          testID={`board-channel-owners-${props.channel.path}`}
          variant="ghost"
          size="sm"
          icon="users"
          label="所有者"
          accessibilityLabel={`管理频道 ${props.channel.path} 的所有者`}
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
      title="频道管理"
      description="频道路径由任务流创建且不可改名；这里维护显示名、归档状态与所有者。"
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
              icon="plus"
              label="创建频道"
              accessibilityLabel="创建频道"
              onPress={() => {
                channelManageOpen.set(false);
                newChannelPath.set("");
                newChannelOpen.set(true);
              }}
              style={touchStyle()}
            />
          </If>
          <Button label="关闭" accessibilityLabel="关闭频道管理" onPress={() => channelManageOpen.set(false)} style={touchStyle()} />
        </>
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <If when={phase() === "permission"}>
          <View testID="board-channel-manage-permission" style={{ paddingVertical: space["2xl"] }}>
            <PagePermission capability="管理任务面" capabilityKey="board.manage" />
          </View>
        </If>
        <If when={phase() === "loading" && rows().length === 0}>
          <ChannelManageSkeleton />
        </If>
        <If when={phase() === "error" && rows().length === 0}>
          <PageError
            testID="board-channel-manage-error"
            title={boardFailureCopy(error() ?? { kind: "network", message: "读取失败。" }).title}
            message={boardFailureCopy(error() ?? { kind: "network", message: "读取失败。" }).description}
            requestId={error()?.requestId}
            onRetry={() => void boardStore.loadChannelAdmin()}
          />
        </If>
        <If when={phase() === "empty" && rows().length === 0}>
          <PageEmpty
            testID="board-channel-manage-empty"
            icon="inbox"
            title="还没有频道"
            description="创建第一个频道后，任务、任务队列和自动化都以它为边界。"
            primaryLabel="创建频道"
            onPrimary={() => {
              channelManageOpen.set(false);
              newChannelPath.set("");
              newChannelOpen.set(true);
            }}
          />
        </If>
        <If when={rows().length > 0}>
          <If when={error() !== null && phase() === "ready"}>
            <StateNote testID="board-channel-manage-stale" tone="warning" icon="alert" text={error()?.message ?? "上次操作没有生效。"} />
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
      title="修改显示名"
      description="只改显示名；频道路径保持不变，任务与权限不会移动。"
      onOpenChange={(event) => !event.open && channelRenamePath.set(null)}
      onClose={() => channelRenamePath.set(null)}
      footer={
        <>
          <Button variant="ghost" label="取消" accessibilityLabel="取消改名" onPress={() => channelRenamePath.set(null)} style={touchStyle()} />
          <Button
            testID="board-channel-rename-submit"
            label="保存"
            accessibilityLabel="保存频道显示名"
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
          value={channelRenameDraft()}
          placeholder="例如 客房运营"
          maxLength={200}
          accessibilityLabel="频道显示名"
          onChange={(value) => channelRenameDraft.set(value)}
        />
        <If when={boardStore.channelAdminError() !== null}>
          <StateNote
            testID="board-channel-rename-error"
            tone="danger"
            icon="alert"
            text={boardStore.channelAdminError()?.message ?? "改名没有生效。"}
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
    if (owner.subjectType === "group") return `群组 ${name}（系统授权）`;
    if (owner.subjectType === "team_bot") return `Team Bot ${name}（共享授权）`;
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
      title={`所有者 · ${path() ?? ""}`}
      description="所有者可以管理频道与任意任务；父频道所有者自动继承；群组/Team Bot 是系统授权，只读；已停用账号不计入有效所有者；至少保留一位所有者。"
      onOpenChange={(event) => !event.open && channelOwnersPath.set(null)}
      onClose={() => channelOwnersPath.set(null)}
      footer={<Button label="关闭" accessibilityLabel="关闭所有者管理" onPress={() => channelOwnersPath.set(null)} style={touchStyle()} />}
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
                    label={`继承自 ${owner().inheritedFrom}`}
                  />
                </If>
              </View>
              <If when={owner().subjectType === "account"}>
                <Button
                  testID={`board-channel-owner-remove-${owner().subjectId}`}
                  variant="ghost"
                  size="sm"
                  icon="trash"
                  label="移除"
                  disabled={busy() || !owner().canRemove}
                  accessibilityLabel={
                    owner().inheritedFrom
                      ? `继承自 ${owner().inheritedFrom}，请在该父频道移除`
                      : `移除所有者 ${owner().accountId || owner().subjectId}`
                  }
                  onPress={() => void boardStore.updateChannelOwner(path()!, owner().accountId!, "remove")}
                  style={touchStyle()}
                />
              </If>
            </View>
          )}
        </Each>
        <View style={{ flexDirection: "column", gap: space.xs }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>添加所有者</Text>
          <If
            when={candidates().length > 0}
            else={
              <Input
                testID="board-channel-owner-input"
                value={channelOwnerDraft()}
                placeholder="账号 ID（UUID）"
                accessibilityLabel="输入要添加的频道所有者账号 ID"
                onChange={(value) => channelOwnerDraft.set(value)}
              />
            }
          >
            <Select
              testID="board-channel-owner-select"
              items={[{ value: "", title: "选择账号" }, ...candidates().map((entry) => ({ value: entry.id, title: entry.label }))]}
              value={channelOwnerDraft()}
              placeholder="选择账号"
              height={fieldHeightProp()}
              accessibilityLabel="选择要添加的频道所有者"
              onChange={(value) => channelOwnerDraft.set(value ?? "")}
            />
          </If>
          <Button
            testID="board-channel-owner-add"
            variant="outline"
            size="sm"
            icon="user-plus"
            label={busy() ? "处理中…" : "添加"}
            loading={busy()}
            disabled={!channelOwnerDraft() || busy()}
            accessibilityLabel="添加频道所有者"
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
            text={boardStore.channelAdminError()?.message ?? "操作没有生效。"}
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
            <PagePermission capability="查看任务面" capabilityKey="board.read" testID="board-permission" />
          </View>
        </If>
      }
    >
      <DisabledPage />
    </If>
  );
}

function BoardContent() {
  const view = () => store.routeBoardView();
  const taskId = () => store.routeObjectId();
  const refresh = () => {
    if (view() === "sync") void boardStore.loadSync();
    else if (view() === "automation") void boardStore.loadAutomation();
  };
  const refreshing = () =>
    boardStore.syncPhase() === "loading" || boardStore.automationPhase() === "loading";
  const title = () =>
    view() === "sync" ? "同步" : view() === "automation" ? "自动化" : taskId() ? `任务 #${taskId()}` : "任务队列";
  const purpose = () =>
    view() === "sync"
      ? "外部平台的线程与任务双向镜像。这里只看健康与故障处置；凭据与路由由部署配置管理。"
      : view() === "automation"
        ? "监视器按事件触发已声明的动作；定时任务按计划发消息。失败不阻塞任务主路径。"
        : taskId()
          ? "任务卡与线程：动作在卡里，工作日志在线程里。"
          : "最早优先的队列：谁可以接、谁在干、卡在哪里。实时更新，不需要刷新页面。";
  const kicker = () =>
    view() === "sync"
      ? "02 / 任务 · 同步"
      : view() === "automation"
        ? "02 / 任务 · 自动化"
        : taskId()
          ? "02 / 任务 · 任务"
          : "02 / 任务 · 队列";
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
          <BoardSyncStatus />
        </If>
        <If when={view() === "automation"}>
          <BoardAutomation />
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
        title="任务面已升级，还差一步"
        description="旧 task.read 仍在、新 board.read 未生效。管理员启用 board 时会给默认角色加上 board.read；归档记录只读保留。"
        primaryLabel="复制申请说明"
        onPrimary={() => void copyText("我需要「查看任务面」（board.read）能力；请把我的账号加入有该能力的权限组。")}
        secondaryLabel="返回工作区"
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
        title="任务面不存在，或你没有访问权限"
        description="不区分不存在与无权限；它可能已被删除，或你的频道权限已变化。"
      >
        <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.md }}>
          <Button label="返回工作区" accessibilityLabel="返回工作区" onPress={() => store.openChapter("workspace")} style={touchStyle()} />
          <Button
            variant="outline"
            label="复制说明"
            accessibilityLabel="复制说明"
            onPress={() => void copyText("我打不开任务面：需要确认这个租户是否已启用任务看板，以及我的账号是否有 board.read。")}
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
        title="任务看板未启用"
        description="这个租户还没有开启任务看板。找租户管理员开启后再试；不是权限问题。"
      >
        <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.md }}>
          <Button label="返回工作区" accessibilityLabel="返回工作区" onPress={() => store.openChapter("workspace")} style={touchStyle()} />
        </View>
      </PageUnavailable>
    </View>
  );
}
