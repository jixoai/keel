// BoardSurface — the shared board surface for the Keel app and the embeddable
// BoardView — change keel-embeddable-board-view, slice B1.
//
// One implementation renders both hosts: the app route adapter (page.tsx)
// passes its route's view and taskId, and KeelHarnessBoardView maps its
// embed faces onto the same app vocabulary (view="task" → view="queue" +
// taskId). Presentation, permission chain and dialogs live here; navigation
// and layout come from the board runtime seam (embed/board-runtime.ts) so the
// app and an embed share one tree. The retired /superagent face stays in
// page.tsx as the app-only exception.
import { cleanup, effect, keymap, Text, View, type ViewRef } from "nsh";
import { t } from "nsh/i18n";
import { Badge,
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
  column,
  corners,
  rowHeight,
  overlayHeight } from "../../ui/kit";
import {
  boardClock,
  boardFailureCopy,
  boardSearchOf,
  boardStore,
  newTaskChannelSelectable,
  normalizeNewTaskChannel,
} from "../../data/board";
import { can } from "../../data/permissions";
import {
  BOOK_PAPER_MAX_WIDTH_PX,
  PageEmpty,
  PageError,
  PageUnavailable,
  SheetHead,
  StateNote,
  copyText,
  navigateAfterDialogClose,
  touchStyle,
} from "./atoms";
import { createDerivedWeightController } from "./runtime";
import { WeightRoot } from "./faces";
import type { WeightPort } from "../types";
import { machine as pageMachine, boardPageStateOf, type BoardPageEvent, type BoardPageFacts, type BoardPageState } from "./page.machine";
import { machine as liveMachine, boardLiveStateOf, type BoardLiveEvent, type BoardLiveFacts, type BoardLiveState } from "./live.machine";
import { machine as newTaskMachine, boardNewTaskStateOf, type BoardNewTaskEvent, type BoardNewTaskFacts, type BoardNewTaskState } from "./new-task.machine";
import { machine as channelMachine, boardChannelStateOf, type BoardChannelFacts, type BoardChannelState, type BoardChannelEvent } from "./channel.machine";
import {
  boardViewBack,
  boardViewDensity,
  boardViewMeasuresView,
  boardViewMobile,
  boardViewNavigate,
  boardViewOpenTask,
  boardViewQueryChange,
  boardViewReadOnly,
  boardViewSetMeasuredWidth,
  boardViewSlot,
  boardViewVisibility,
  boardViewWorkspace,
} from "../../embed/board-runtime";
import type { BoardView } from "../../data/route";
import { BoardPermission } from "./permission-face";
import { BoardQueue, BoardViewEscape, boardSurfaceFocused, finishFilterSheetClose, setBoardSurfaceFocusEntry } from "./queue-weight";
import { BoardTaskPage, TaskDialogs, bindTaskKeys } from "./task-weight";
import { BoardSyncStatus } from "./sync-weight";
import { BoardAutomation } from "./automation-weight";
import { boardDialog, openDialog } from "./dialog-state";
import {
  channelManageSheet,
  channelOwnersSheet,
  channelRenameSheet,
  filterSheet,
  newChannelSheet,
  newTaskSheet,
} from "./overlay-state";
import {
  boardQueryNotice,
  setBoardQueryNotice,
  requestFilterSheetClose,
  newTaskChannel,
  newTaskClaim,
  newTaskFor,
  newTaskLabelKey,
  newTaskLabelValue,
  newChannelPath,
  channelSwitchPending,
  channelRenameDraft,
  channelOwnerDraft,
  newTaskLease,
  newTaskNeeds,
  newTaskText,
  resetBoardUi,
} from "./ui-state";

/** The app's route vocabulary: the queue/thread face plus the two management
 * faces. The embed never passes "sync"/"automation"; it maps its task face to
 * "queue" + taskId. */
export type BoardSurfaceView = BoardView;

export interface BoardSurfaceProps {
  view: BoardSurfaceView;
  taskId: string | null;
  /** Whether mounting the surface takes the keyboard focus for its root
   * (#738 P1-6): the app route and the embed default to true; a canvas preview
   * card sets false so a grid of every page does not steal focus from the
   * canvas camera surface on load. The root still becomes the focus scope when
   * a reader actually focuses it. */
  focusOnMount?: boolean;
}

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
  newTaskSheet.show();
}

// ---- header ---------------------------------------------------------------

/** A blank queue read that failed is not a live face: the Live badge, the
 * last-event line and the error body must agree. A stale list with rows keeps
 * its own stale banner. */
const blankQueueError = (): boolean => boardStore.queueError() !== null && boardStore.queueIds().length === 0;

/** The live connection's one state from its pure machine. */
function useLiveState(): () => BoardLiveState {
  const facts = (): BoardLiveFacts => ({ status: boardStore.liveStatus(), blankQueueError: blankQueueError() });
  const controller = createDerivedWeightController<BoardLiveState, BoardLiveEvent>(
    liveMachine,
    () => boardLiveStateOf(facts()),
    { reconnect: () => boardStore.reconnect() },
  );
  return () => controller.state();
}

function LiveBadge() {
  const status = useLiveState();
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
  const icon = () => (status() === "offline" || status() === "disconnected" ? "wifi-off" : status() === "live" ? "wifi" : "refresh");
  return <Badge testID="board-live" variant={variant()} icon={icon()} label={label()} />;
}

function LastEventText() {
  const at = () => boardStore.lastEventAt();
  const status = useLiveState();
  return (
    <Text testID="board-last-event" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
      {blankQueueError()
        ? t("board.live.disconnected")
        : at()
          ? t("board.live.lastUpdate", { time: boardClock(at()) })
          : status() === "live"
            ? t("board.live.waitingEvent")
            : status() === "connecting"
              ? t("board.live.connectingUpdates")
              : status() === "disconnected"
                ? t("board.live.disconnected")
                : t("board.live.staleData")}
    </Text>
  );
}

/** The realtime queue's own connection face. While the stream is offline or
 * retrying, the rows are explicitly pre-disconnect data and the only action is
 * reopening the stream — never a list refresh or a polling fallback. */
function BoardConnectionNotice() {
  const status = useLiveState();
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
              style={touchStyle(boardViewMobile())}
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
        onPress={() => boardViewNavigate({ kind: "view", view: "sync" })}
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
      onPress={() => boardViewNavigate({ kind: "view", view: id })}
      style={[{ height: rowHeight.line }, touchStyle(boardViewMobile())]}
    />
  );
  return (
    <View testID="board-view-tabs" style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
      {tab("queue", t("board.view.queue"), "inbox")}
      <If when={props.manage && boardViewVisibility("sync")}>
        {tab("sync", t("board.view.sync"), "refresh")}
      </If>
      <If when={props.manage && boardViewVisibility("automation")}>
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
        newChannelSheet.show();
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
    newTaskSheet.show();
  };
  return (
      <SheetHead
      testID="board-header"
      titleScale="title"
      kicker={{ icon: "inbox", text: props.kicker }}
      title={props.title}
      description={boardViewMobile() ? "" : props.purpose}
      mobile={boardViewMobile()}

      badges={
        <>
          <LiveBadge />
          <IdentityBadge />
          <MovesContractBadge />
          <If when={canManage() && boardViewVisibility("sync")}>
            <HealthBadge />
          </If>
        </>
      }
      actions={
        <>
          <If when={!boardViewMobile() && !blankQueueError()}>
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
              style={touchStyle(boardViewMobile())}
            />
          </If>
          <If when={props.view === "queue" && !props.taskId && canWrite() && !boardViewReadOnly() && boardViewVisibility("newTask")}>
            <Button
              testID="board-new-task"
              size="field"
              icon="plus"
              label={t("board.action.newTask")}
              accessibilityLabel={t("board.action.newTask")}
              onPress={startNewTask}
              style={touchStyle(boardViewMobile())}
            />
          </If>
          <Button
            testID="board-shortcuts"
            variant="ghost"
            size="default"
            icon="keyboard"
            label={boardViewMobile() ? undefined : t("board.action.shortcuts")}
            accessibilityLabel={t("board.action.shortcutsA11y")}
            onPress={() => openDialog("shortcuts")}
            style={touchStyle(boardViewMobile())}
          />
        </>
      }
    >
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}>
        <ViewTabs view={props.view} manage={canManage()} />
      </View>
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

// ---- new task -------------------------------------------------------------

function NewTaskSheet(props: { onCreated: (id: string) => void; facts?: BoardNewTaskFacts }) {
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
  const facts = (): BoardNewTaskFacts => ({
    open: newTaskSheet.open(),
    channel: newTaskChannel(),
    text: newTaskText(),
    labelKey: newTaskLabelKey(),
    selectableChannels: channels().length,
    channelSelectable: newTaskChannelSelectable(newTaskChannel(), channels()),
    inFlight: boardStore.actionInFlight()?.move === "create",
    error: boardStore.actionError()?.move === "create",
    claim: newTaskClaim(),
  });
  const port: WeightPort = {
    submit: () => {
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
          if (!id) {
            controller.dispatch({ type: "facts", facts: facts() });
            return;
          }
          controller.dispatch({ type: "created" });
          props.onCreated(id);
        });
    },
    created: () => newTaskSheet.hide(),
  };
  const controller = createDerivedWeightController<BoardNewTaskState, BoardNewTaskEvent>(
    newTaskMachine,
    () => boardNewTaskStateOf(props.facts ?? facts()),
    port,
  );
  const state = () => controller.state();
  // Why the submit is disabled, in the user's words. The machine state owns
  // the answer (no-channel / channel-missing / invalid), so a stopped Create
  // button names its reason instead of sitting silent (issue #747: "连创建都
  // 创建不了"). Two faces intentionally return "": `label-invalid` already
  // shows the field-level `board-new-task-label-error` under the label inputs
  // (same sentence twice would be noise), and `error` carries the server's
  // own failure in `board-new-task-error`.
  const blockedReason = () => {
    switch (state()) {
      case "no-channel":
        return t("board.newTask.blockedNoChannel");
      case "channel-missing":
        return t("board.newTask.blockedChannelMissing");
      case "invalid":
        return newTaskText().trim() ? "" : t("board.newTask.textRequired");
      default:
        return "";
    }
  };
  const submit = () => {
    if (!valid()) return;
    controller.dispatch({ type: "submit" });
  };
  const close = () => {
    newTaskSheet.hide();
    controller.dispatch({ type: "close" });
  };
  return (
    <Sheet
      testID="board-new-task-sheet"
      // Open/closed is the sheet store's own fact. It must not be derived
      // through `state()`: that reads the draft signals, so every keystroke
      // would re-run the native dialog and rebuild it, dropping the field
      // the user is typing into (issue #747).
      open={newTaskSheet.open()}
      side={boardViewMobile() ? "bottom" : "right"}
      width={NEW_TASK_SHEET_WIDTH}
      fullscreen={boardViewMobile()}
      title={t("board.newTask.title")}
      description={t("board.newTask.description")}
      onOpenChange={(open) => !open && close()}

      footer={
        <>
          <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.newTask.cancelA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
          <Button
            testID="board-new-task-submit"
            size="field"
            label={state() === "submitting" ? t("board.newTask.creating") : t("board.newTask.create")}
            loading={state() === "submitting"}
            disabled={state() === "submitting" || state() === "invalid" || state() === "no-channel" || state() === "channel-missing" || state() === "label-invalid"}
            accessibilityLabel={t("board.newTask.create")}
            onPress={submit}
            style={touchStyle(boardViewMobile())}
          />
        </>
      }
    >
      <ScrollArea maxHeight={overlayHeight.full}>
        <View style={{ flexDirection: "column", gap: space.md, paddingBottom: space.md }}>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.fact.channel")}</Text>
            <Select
              testID="board-new-task-channel"
              items={channels().map((channel) => ({ value: channel.path, title: boardStore.channelLabel(channel.path) }))}
              value={newTaskChannel()}
              placeholder={t("board.newTask.channelPlaceholder")}
              size="field"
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
              accessibilityLabel={t("board.newTask.assignA11y")}
              onChange={(value) => newTaskFor.set(value ? value : null)}
            />
          </View>
          <Checkbox
            testID="board-new-task-claim"
            checked={newTaskClaim()}
            label={t("board.newTask.claimNow")}
            onChange={(checked) => newTaskClaim.set(checked)}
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
                      onChange={(checked) =>
                        newTaskNeeds.update((list) =>
                          checked ? [...list.filter((value) => value !== entry().id), entry().id] : list.filter((value) => value !== entry().id),
                        )
                      }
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
                accessibilityLabel={t("board.newTask.lease")}
                onChange={(value) => newTaskLease.set(Number(value ?? "900"))}
              />
            </View>
          </If>
          <If when={!!blockedReason()}>
            <StateNote
              testID="board-new-task-reason"
              tone="info"
              icon="info"
              text={blockedReason()}
            />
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
function channelFacts(): BoardChannelFacts {
  return {
    manageOpen: channelManageSheet.open(),
    managePhase: boardStore.channelAdminPhase(),
    rowCount: boardStore.channelAdmin().length,
    manageError: boardStore.channelAdminError() !== null,
    createOpen: newChannelSheet.open(),
    createBusy: boardStore.actionInFlight()?.taskId === "channel",
    createError: boardStore.actionError()?.taskId === "channel",
    renamePath: channelRenameSheet.key(),
    renameBusy: !!channelRenameSheet.key() && boardStore.channelAdminBusy()[`${channelRenameSheet.key()}:update`] === true,
    renameError: boardStore.channelAdminError() !== null && channelRenameSheet.key() !== null,
    ownersPath: channelOwnersSheet.key(),
  };
}

function useChannelController(): { state: () => BoardChannelState; dispatch: (event: BoardChannelEvent) => void } {
  const controller = createDerivedWeightController<BoardChannelState, BoardChannelEvent>(
    channelMachine,
    () => boardChannelStateOf(channelFacts()),
    { close: () => {}, create: () => {}, rename: () => {}, "switch-channel": () => {} },
  );
  return {
    state: () => controller.state(),
    dispatch: (event) => controller.dispatch(event),
  };
}

function ChannelSheet() {
  const channel = useChannelController();
  const channelState = channel.state;
  const canSubmit = () => !!newChannelPath().trim() && !boardStore.actionInFlight();
  const error = () => {
    const failure = boardStore.actionError();
    return failure?.taskId === "channel" ? failure.failure.message : "";
  };
  const close = () => {
    channel.dispatch({ type: "close" });
    newChannelSheet.hide();
  };
  const submit = () => {
    if (!canSubmit()) return;
    channel.dispatch({ type: "submit-create" });
    void boardStore.createChannel(newChannelPath()).then((path) => {
      if (!path) return;
      newChannelSheet.hide();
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
      open={channelState() === "create-open" || channelState() === "create-submitting" || channelState() === "create-error"}
      side={boardViewMobile() ? "bottom" : "right"}
      title={t("board.channel.create")}
      description={t("board.channel.createDescription")}
      onOpenChange={(open) => !open && close()}
      footer={
        <>
          <Button
            variant="ghost"
            size="field"
            label={t("common.cancel")}
            accessibilityLabel={t("board.channel.cancelCreateA11y")}
            onPress={close}
            style={touchStyle(boardViewMobile())}
          />
          <Button
            testID="board-new-channel-submit"
            size="field"
            label={boardStore.actionInFlight()?.taskId === "channel" ? t("board.channel.creating") : t("board.channel.create")}
            loading={boardStore.actionInFlight()?.taskId === "channel"}
            disabled={!canSubmit()}
            accessibilityLabel={t("board.channel.create")}
            onPress={submit}
            style={touchStyle(boardViewMobile())}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.channel.pathA11y")}</Text>
        <Input
          testID="board-new-channel-path"
          size="field"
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
            channelManageSheet.hide();
          }}
          style={touchStyle(boardViewMobile())}
        />
        <Button
          testID={`board-channel-rename-${props.channel.path}`}
          variant="ghost"
          size="default"
          icon="message"
          label={t("board.channelManage.rename")}
          accessibilityLabel={t("board.channelManage.renameA11y", { path: props.channel.path })}
          onPress={() => {
            channelRenameDraft.set(props.channel.displayName ?? "");
            channelRenameSheet.show(props.channel.path);
          }}
          style={touchStyle(boardViewMobile())}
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
          style={touchStyle(boardViewMobile())}
        />
        <Button
          testID={`board-channel-owners-${props.channel.path}`}
          variant="ghost"
          size="default"
          icon="users"
          label={t("board.channelManage.ownersButton")}
          accessibilityLabel={t("board.channelManage.ownersA11y", { path: props.channel.path })}
          onPress={() => {
            channelOwnerDraft.set("");
            channelOwnersSheet.show(props.channel.path);
          }}
          style={touchStyle(boardViewMobile())}
        />
      </View>
    </View>
  );
}

function ChannelManageSheet() {
  const channel = useChannelController();
  const channelState = channel.state;
  const rows = () => boardStore.channelAdmin();
  const phase = () => boardStore.channelAdminPhase();
  const error = () => boardStore.channelAdminError();
  const close = () => {
    channel.dispatch({ type: "close" });
    channelManageSheet.hide();
  };
  return (
    <Sheet
      testID="board-channel-manage-sheet"
      open={channelState().startsWith("manage-")}
      side={boardViewMobile() ? "bottom" : "right"}
      title={t("board.channelManage.title")}
      description={t("board.channelManage.description")}
      // sg reports the close once (no separate onClose): the queued channel
      // switch navigates after the sheet has gone, as before.
      onOpenChange={(open) => {
        if (open) return;
        close();
        const pending = channelSwitchPending();
        if (pending !== null) {
          channelSwitchPending.set(null);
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
                channelManageSheet.hide();
                newChannelPath.set("");
                newChannelSheet.show();
              }}
              style={touchStyle(boardViewMobile())}
            />
          </If>
          <Button size="field" label={t("common.close")} accessibilityLabel={t("board.channelManage.closeA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
        </>
      }
    >
      <ScrollArea maxHeight={overlayHeight.full}>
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
            mobile={boardViewMobile()}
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
            mobile={boardViewMobile()}
            onPrimary={() => {
              channelManageSheet.hide();
              newChannelPath.set("");
              newChannelSheet.show();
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
  const channel = useChannelController();
  const channelState = channel.state;
  const path = () => channelRenameSheet.key();
  const valid = () => !!path() && !boardStore.channelAdminBusy()[`${path()}:update`];
  const close = () => {
    channel.dispatch({ type: "close" });
    channelRenameSheet.hide();
  };
  return (
    <Sheet
      testID="board-channel-rename-sheet"
      open={channelState() === "rename-open" || channelState() === "rename-submitting" || channelState() === "rename-error"}
      side={boardViewMobile() ? "bottom" : "right"}
      title={t("board.channelRename.title")}
      description={t("board.channelRename.description")}
      onOpenChange={(open) => !open && close()}
      footer={
        <>
          <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.channelRename.cancelA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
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
              channel.dispatch({ type: "submit-rename" });
              void boardStore.updateChannel({ path: target, displayName: channelRenameDraft() }).then((ok) => {
                if (ok) close();
              });
            }}
            style={touchStyle(boardViewMobile())}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>{path()}</Text>
        <Input
          testID="board-channel-rename-input"
          size="field"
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
  const channel = useChannelController();
  const channelState = channel.state;
  const path = () => channelOwnersSheet.key();
  const channelRow = () => boardStore.channelAdmin().find((row) => row.path === path());
  const busy = () => !!path() && boardStore.channelAdminBusy()[`${path()}:owners`] === true;
  const ownerIds = () =>
    new Set(
      (channelRow()?.owners ?? []).flatMap((owner) =>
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
      open={channelState() === "owners-open"}
      side={boardViewMobile() ? "bottom" : "right"}
      title={t("board.channelOwners.title", { path: path() ?? "" })}
      description={t("board.channelOwners.description")}
      onOpenChange={(open) => !open && channelOwnersSheet.hide()}

      footer={<Button size="field" label={t("common.close")} accessibilityLabel={t("board.channelOwners.closeA11y")} onPress={() => channelOwnersSheet.hide()} style={touchStyle(boardViewMobile())} />}
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Each of={channelRow()?.owners ?? []} key={(owner) => `${owner.subjectType}:${owner.subjectId}`}>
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
                  style={touchStyle(boardViewMobile())}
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
            style={touchStyle(boardViewMobile())}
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

// ---- the surface ----------------------------------------------------------

function BoardSurfaceImpl(props: BoardSurfaceProps & { state: () => BoardPageState; dispatch: (event: BoardPageEvent) => unknown }) {
  const view = () => props.view;
  const taskId = () => props.taskId;
  let self: ViewRef | null = null;
  let focused = false;
  // Module-level dialog/draft state is one BoardView per engine (design §7):
  // a fresh mount and a leaving mount both start from a clean UI state.
  // A fresh mount baselines the serialized search without notifying (the
  // runtime never hears "changed" for the state it opens with); later query
  // changes notify once. `applyBoardQuery` already delivered its search
  // synchronously, so the shared dedupe keeps one notification per change.
  const baselineSearch = boardSearchOf(boardStore.query());
  resetBoardUi();
  setBoardQueryNotice(baselineSearch);
  cleanup(() => resetBoardUi());
  // A readOnly transition resets module UI state (design §7): a write dialog or
  // draft left open by a previous writable instance cannot leak across it.
  let lastReadOnly = boardViewReadOnly();
  effect(() => {
    const readOnly = boardViewReadOnly();
    if (readOnly === lastReadOnly) return;
    lastReadOnly = readOnly;
    resetBoardUi();
  });
  effect(() => {
    const search = boardSearchOf(boardStore.query());
    if (search === boardQueryNotice()) return;
    setBoardQueryNotice(search);
    boardViewQueryChange(search);
  });
  // The surface root owns the board's keyboard focus scope: mounting and
  // every route enter put focus on it, and leaving it (a sibling ChatView, a
  // control outside the board) releases the queue keys. `boardViewRouteKey`
  // tracks view/taskId so entering a task or a management view re-arms focus.
  // The task view has no Enter/arrow meaning of its own, but a sibling
  // ChatView's approval card binds those keys globally (a newer binding wins).
  // While the surface root itself holds the keyboard focus, bind them as
  // no-ops with `forFocus` so an Enter in the board thread never answers the
  // chat's open decision (design §11.1 key isolation); leaving the root drops
  // them and the chat keeps its keys. The root's own focus (onFocus/onBlur) is
  // the binding lifecycle — a layout seam, not a machine face, so it stays a
  // plain closure variable instead of a signal.
  let selfFocusUnbind: (() => void) | null = null;
  let selfFocusedNow = false;
  const bindSelfFocusKeys = () => {
    if (selfFocusUnbind !== null || taskId() === null) return;
    const remove = ["enter", "up", "down", "left", "right"].map((key) =>
      keymap.bind(key, () => {}, { when: "notEditing", forFocus: true }),
    );
    selfFocusUnbind = () => {
      for (const fn of remove) fn();
    };
  };
  const dropSelfFocusKeys = () => {
    selfFocusUnbind?.();
    selfFocusUnbind = null;
  };
  cleanup(dropSelfFocusKeys);
  let lastRouteKey = "";
  effect(() => {
    const routeKey = `${view()}|${taskId() ?? ""}`;
    if (focused && lastRouteKey === routeKey) return;
    focused = true;
    lastRouteKey = routeKey;
    if (props.focusOnMount === false) return;
    boardSurfaceFocused.set(true);
    self?.focus();
    dropSelfFocusKeys();
    if (selfFocusedNow && taskId() !== null) bindSelfFocusKeys();
  });
  cleanup(() => {
    boardSurfaceFocused.set(false);
    setBoardSurfaceFocusEntry(null);
  });
  setBoardSurfaceFocusEntry(() => {
    self?.focus();
    boardSurfaceFocused.set(true);
  });
  // Escape precedence (design §7): an open dialog keeps its own scope, then
  // the sheets close, then a task view goes back, then a management view
  // returns to the queue. The queue view is a no-op. ReadOnly changes nothing
  // here: navigation keys stay usable.
  const surfaceEscape = () => {
    if (boardDialog()) return;
    if (newChannelSheet.open()) {
      newChannelSheet.hide();
      return;
    }
    if (newTaskSheet.open()) {
      newTaskSheet.hide();
      return;
    }
    if (filterSheet.open()) {
      requestFilterSheetClose(boardStore.query());
      finishFilterSheetClose();
      return;
    }
    if (view() === "queue" && taskId() !== null) {
      boardViewBack();
      return;
    }
    if (view() !== "queue") {
      boardViewNavigate({ kind: "view", view: "queue" });
    }
  };
  const surfaceShortcuts = () => {
    if (boardDialog() || newTaskSheet.open() || newChannelSheet.open() || filterSheet.open()) return;
    if (!boardSurfaceFocused()) return;
    openDialog("shortcuts");
  };
  // The surface's own keys (shift+/, escape and bindTaskKeys) bind only while
  // the board owns focus and no board dialog is open: a newer binding consumes
  // its key even when its guard is false, so an always-bound board Escape
  // would swallow both a sibling ChatView's Escape and an open dialog's own
  // close (design §7: the dialog's scope owns the key). Leaving the surface or
  // opening a dialog removes them; entering/closing re-arms them.
  effect(() => {
    if (!boardSurfaceFocused() || boardDialog()) return;
    const unbind = bindTaskKeys(
      () => props.taskId,
      () => boardViewBack(),
      (id) => boardViewOpenTask(id),
      {
        escape: surfaceEscape,
        shortcuts: surfaceShortcuts,
      },
    );
    cleanup(unbind);
  });
  // The task view has no Enter/arrow meaning of its own, but a sibling
  // ChatView's approval card binds those keys globally (a newer binding wins).
  // While the surface root itself holds the keyboard focus, bind them as
  // no-ops with `forFocus` so an Enter in the board thread never answers the
  // chat's open decision (design §11.1 key isolation); leaving the root drops
  // them and the chat keeps its keys. The root's own focus (onFocus/onBlur) is
  // the binding lifecycle — a layout seam, not a machine face, so it stays a
  // plain closure variable instead of a signal.
  // The gates are an <If> chain, not a body-level return: NSH runs a component
  // body once, so a permission/phase read made in a body-level `if` would
  // freeze the first (often unknown) answer.
  return (
    <WeightRoot testID="board-page-weight" title="BoardPage" state={props.state()}>
    <View
      testID="board-page"
      focusable
      ref={(node) => {
        self = node;
      }}
      onFocusIn={() => boardSurfaceFocused.set(true)}
      onFocusOut={() => boardSurfaceFocused.set(false)}
      onFocus={() => {
        selfFocusedNow = true;
        bindSelfFocusKeys();
      }}
      onBlur={() => {
        selfFocusedNow = false;
        dropSelfFocusKeys();
      }}
      onLayout={(event) => {
        if (!boardViewMeasuresView()) return;
        boardViewSetMeasuredWidth(event.bounds.size.width);
      }}
      style={{ flex: 1, minHeight: 0, flexDirection: "column" }}
    >
      <BoardPhaseGate view={props.view} taskId={props.taskId} state={props.state} dispatch={props.dispatch} />
    </View>
    </WeightRoot>
  );
}

/** The shared board surface: the app route adapter and the embeddable
 * KeelHarnessBoardView both render this one component. */
export function BoardSurface(props: BoardSurfaceProps & { facts?: BoardPageFacts }) {
  // The page's one visible face comes from its pure machine: the permission
  // chain, the deployment phase, the route view and the quiet 403 faces.
  const facts = (): BoardPageFacts => ({
    canRead: can("board.read"),
    canTaskRead: can("task.read"),
    canManage: can("board.manage"),
    phase: boardStore.phase(),
    view: props.view,
    taskId: props.taskId,
    syncPhase: boardStore.syncPhase(),
    automationPhase: boardStore.automationPhase(),
    blankQueueError: boardStore.queueError() !== null && boardStore.queueIds().length === 0,
  });
  const port: WeightPort = {
    "refresh-section": (effect) => {
      if (effect.detail === "sync") void boardStore.loadSync();
      else if (effect.detail === "automation") void boardStore.loadAutomation();
      else void boardStore.refresh();
    },
    navigate: (effect) => {
      if (effect.detail === "sync" || effect.detail === "automation" || effect.detail === "queue") {
        boardViewNavigate({ kind: "view", view: effect.detail });
      }
    },
    "open-task": (effect) => {
      if (effect.detail) boardViewOpenTask(effect.detail);
    },
    back: () => boardViewBack(),
    workspace: () => boardViewWorkspace(),
  };
  // The page Weight's one state comes from its pure machine through the
  // derived controller; every action dispatches an event.
  const controller = createDerivedWeightController<BoardPageState, BoardPageEvent>(
    pageMachine,
    () => boardPageStateOf(props.facts ?? facts()),
    port,
  );
  return <BoardSurfaceImpl view={props.view} taskId={props.taskId} focusOnMount={props.focusOnMount} state={() => controller.state()} dispatch={(event) => controller.dispatch(event)} />;
}

function BoardPhaseGate(props: BoardSurfaceProps & { state: () => BoardPageState; dispatch: (event: BoardPageEvent) => unknown }) {
  return (
    <If
      when={props.state() === "disabled"}
      else={
        <If
          when={props.state() === "permission"}
          else={
            <If
              when={props.state() === "not-found"}
              else={
                <If when={props.state() === "migrate"} else={<BoardSurfaceContent view={props.view} taskId={props.taskId} state={props.state} dispatch={props.dispatch} />}>
                  <MigrationPage />
                </If>
              }
            >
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

function BoardSurfaceContent(props: BoardSurfaceProps & { state: () => BoardPageState; dispatch: (event: BoardPageEvent) => unknown }) {
  const view = () => props.view;
  const taskId = () => props.taskId;
  // Sync/automation deep links answer 403 when board.manage is missing (the
  // key map or the server read). That 403 owns the whole frame: the queue's
  // header/tabs/filters are not rendered above it.
  const denied = () => props.state() === "sync-denied" || props.state() === "automation-denied";
  const refresh = () => {
    if (view() === "sync") props.dispatch({ type: "refresh" });
    else if (view() === "automation") props.dispatch({ type: "refresh" });
    else props.dispatch({ type: "refresh" });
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
          : blankQueueError()
            ? t("board.purpose.queueOffline")
            : t("board.purpose.queue");
  const kicker = () =>
    view() === "sync"
      ? t("board.kicker.sync")
      : view() === "automation"
        ? t("board.kicker.automation")
        : taskId()
          ? t("board.kicker.task")
          : t("board.kicker.queue");
  const headerSlot = () => boardViewSlot("header");
  const footerSlot = () => boardViewSlot("footer");
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <If when={boardViewVisibility("sync") || boardViewVisibility("automation")}>
        <BoardViewEscape />
      </If>
      <If when={!!headerSlot()}>
        <View testID="board-slot-header" style={{ flexShrink: 0, paddingHorizontal: boardViewMobile() ? space.lg : space["2xl"], paddingTop: boardViewDensity() === "compact" ? space.xs : space.sm }}>
          {headerSlot()}
        </View>
      </If>
      <View
        testID="board-content"
        style={{
          width: "100%",
          maxWidth: BOOK_PAPER_MAX_WIDTH_PX,
          alignSelf: "center",
          flex: 1,
          minHeight: 0,
          paddingHorizontal: boardViewMobile() ? space.lg : space["2xl"],
          paddingTop: boardViewDensity() === "compact" ? space.sm : space.lg,
          paddingBottom: boardViewMobile() ? space["2xl"] : space["3xl"],
          flexDirection: "column",
          gap: boardViewDensity() === "compact" ? space.sm : space.md,
        }}
      >
        <If when={!denied() && boardViewVisibility("header")}>
          <BoardHeader
            view={view()}
            taskId={taskId()}
            title={title()}
            purpose={boardViewMobile() && taskId() ? "" : purpose()}
            kicker={kicker()}
            onRefresh={refresh}
            refreshing={refreshing()}
          />
          <BoardNotice />
          <BoardConnectionNotice />
        </If>
        <If when={!denied() && !boardViewVisibility("header")}>
          <BoardNotice />
          <BoardConnectionNotice />
        </If>
        <If when={view() === "queue" && taskId() !== null}>
          <BoardTaskPage
            taskId={taskId()!}
            onBack={() => {
              props.dispatch({ type: "back" });
            }}
            onOpenTask={(id) => {
              props.dispatch({ type: "open-task", taskId: id });
            }}
          />
        </If>
        <If when={view() === "queue" && taskId() === null}>
          <BoardQueue
            onOpenTask={(id) => {
              props.dispatch({ type: "open-task", taskId: id });
            }}
            onNewTask={openNewTaskSheet}
            onCreateChannel={() => {
              newChannelPath.set("");
              newChannelSheet.show();
            }}
          />
        </If>
        <If when={view() === "sync" && boardViewVisibility("sync")}>
          <If when={denied()} else={<BoardSyncStatus />}>
            <QuietBoardPermission testID="board-sync-permission" />
          </If>
        </If>
        <If when={view() === "automation" && boardViewVisibility("automation")}>
          <If when={denied()} else={<BoardAutomation />}>
            <QuietBoardPermission testID="board-automation-permission" />
          </If>
        </If>
        <If when={!boardViewReadOnly() && boardViewVisibility("newTask")}>
          <NewTaskSheet onCreated={(id) => boardViewOpenTask(id)} />
        </If>
        <If when={!boardViewReadOnly() && boardViewVisibility("channelAdmin")}>
          <ChannelSheet />
          <ChannelManageSheet />
          <ChannelRenameSheet />
          <ChannelOwnersSheet />
        </If>
        <TaskDialogs taskId={taskId() ?? ""} />
      </View>
      <If when={!!footerSlot()}>
        <View testID="board-slot-footer" style={{ flexShrink: 0, paddingHorizontal: boardViewMobile() ? space.lg : space["2xl"], paddingBottom: space.md }}>
          {footerSlot()}
        </View>
      </If>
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
        mobile={boardViewMobile()}
        onSecondary={() => boardViewWorkspace()}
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
          <Button size="field" label={t("board.gone.back")} accessibilityLabel={t("board.gone.back")} onPress={() => boardViewWorkspace()} style={touchStyle(boardViewMobile())} />
          <Button
            variant="outline"
            size="field"
            label={t("board.notFound.copy")}
            accessibilityLabel={t("board.notFound.copy")}
            onPress={() => void copyText(t("board.notFound.request"))}
            style={touchStyle(boardViewMobile())}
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
          <Button size="field" label={t("board.gone.back")} accessibilityLabel={t("board.gone.back")} onPress={() => boardViewWorkspace()} style={touchStyle(boardViewMobile())} />
        </View>
      </PageUnavailable>
    </View>
  );
}