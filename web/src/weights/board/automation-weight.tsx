// BoardAutomation — keel-board-v1 task 15.5 (watchers/schedules half).
//
// Watchers react to events with a deployed action; schedules send on a plan.
// The page observes and toggles them; it never edits an arbitrary runtime URL.
// A schedule whose creator lost the channel's editor permission is shown as
// stopped and can only be canceled — the server refuses a forced resume.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { AlertDialog,
  Badge,
  Button,
  ScrollArea,
  Select,
  Sheet,
  Skeleton,
  Switch,
  Textarea,
  color,
  font,
  space,
  typeScale,
  weight, overlayHeight } from "../../ui/kit";
import {
  boardActorName,
  boardClock,
  boardDateTime,
  boardFailureCopy,
  boardProviderErrorCopy,
  boardProviderErrorLine,
  boardStore,
  boardWatcherActionLabel,
} from "../../data/board";
import type { BoardScheduleView, BoardWatcherView } from "../../data/board-wire";
import { boardViewMobile } from "../../embed/board-runtime";
import { PageEmpty, PageError, StateNote, touchStyle } from "./atoms";
import { createDerivedWeightController } from "./runtime";
import { WeightRoot } from "./faces";
import type { WeightPort } from "../types";
import { machine as automationMachine, boardAutomationStateOf, type BoardAutomationFacts, type BoardAutomationState, type BoardAutomationEvent } from "./automation.machine";
import { BoardPermission } from "./permission-face";
import { newScheduleSheet, newWatcherSheet, scheduleCancelSheet, watcherSheet } from "./overlay-state";
import {
  newScheduleChannel,
  newScheduleEvery,
  newScheduleText,
  newWatcherChannel,
  newWatcherText,
  newWatcherTypes,
} from "./ui-state";

/** The automation store's status set (board v0.1.1):
 * pending / disabled / done / canceled / dead. Unknown tokens stay verbatim. */
const scheduleStatusLabel = (status: string): string => {
  const key =
    status === "pending"
      ? "board.auto.status.pending"
      : status === "disabled"
        ? "board.auto.status.disabled"
        : status === "done"
          ? "board.auto.status.done"
          : status === "canceled"
            ? "board.auto.status.canceled"
            : status === "dead"
              ? "board.auto.status.dead"
              : "";
  return key ? t(key as Parameters<typeof t>[0]) : status || t("board.common.unknown");
};

const scheduleStatusTone = (status: string): "success" | "secondary" | "outline" | "destructive" =>
  status === "pending" ? "success" : status === "dead" ? "destructive" : status === "done" ? "outline" : "secondary";

/** The server records the one true revoked fact: CancelReason `revoked`.
 * Nothing is inferred from last_error text. */
const permissionRevoked = (schedule: BoardScheduleView): boolean => schedule.cancelReason === "revoked";

const deliveryStateLabel = (state: string): string => {
  switch (state) {
    case "done":
      return t("board.auto.delivery.done");
    case "pending":
      return t("board.auto.delivery.pending");
    case "leased":
      return t("board.auto.delivery.leased");
    case "dead":
      return t("board.auto.delivery.dead");
    default:
      return state ? t("board.auto.delivery.processing") : t("board.common.unknown");
  }
};

const cadence = (schedule: BoardScheduleView): string => {
  if (!schedule.everySeconds) return schedule.untilAt ? t("board.auto.cadence.until", { time: boardClock(schedule.untilAt) }) : t("board.auto.cadence.once");
  const seconds = schedule.everySeconds;
  if (seconds === 86400) return t("board.auto.cadence.daily");
  if (seconds === 604800) return t("board.auto.cadence.weekly");
  if (seconds === 3600) return t("board.auto.cadence.hourly");
  if (seconds % 60 === 0) return t("board.auto.cadence.minutes", { count: seconds / 60 });
  return t("board.auto.cadence.seconds", { count: seconds });
};

function WatcherRow(props: { watcher: BoardWatcherView; dispatch: (event: BoardAutomationEvent) => void }) {
  const busy = () => boardStore.automationBusy()[props.watcher.id] === true;
  const dead = () => props.watcher.dead ?? 0;
  const stats = () => {
    if (!props.watcher.lastDeliveryAt) return "";
    return t("board.auto.watcher.lastDelivery", { time: boardClock(props.watcher.lastDeliveryAt) });
  };
  return (
    <View
      testID={`board-watcher-${props.watcher.id}`}
      style={{
        flexDirection: boardViewMobile() ? "column" : "row",
        alignItems: boardViewMobile() ? "flex-start" : "center",
        gap: space.md,
        paddingVertical: space.md,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
      }}
    >
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.dense }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.base, color: color.foreground }}>{props.watcher.id}</Text>
          <Badge variant={props.watcher.enabled ? "success" : "secondary"} label={props.watcher.enabled ? t("board.auto.watcher.enabled") : t("board.auto.watcher.disabled")} />
          <If when={dead() > 0}>
            <Badge variant="destructive" icon="alert" label={t("board.auto.watcher.dead", { count: dead() })} />
          </If>
          <If when={dead() === 0 && !!props.watcher.lastError}>
            <Badge variant="destructive" icon="alert" label={t("board.auto.watcher.recentFailure")} />
          </If>
        </View>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2 }}>
          {t("board.auto.watcher.line", {
            channel: props.watcher.channel,
            action: boardWatcherActionLabel(props.watcher.action),
            bot: props.watcher.bot ? boardActorName(boardStore.cache(), props.watcher.bot) : t("board.auto.watcher.noBot"),
          })}
        </Text>
        <If when={stats() !== ""}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{stats()}</Text>
        </If>
        <If when={!!props.watcher.lastError}>
          <Text style={{ fontSize: typeScale.sm, color: color.destructive }}>
            {t("board.auto.watcher.lastFailure", { error: boardProviderErrorLine(props.watcher.lastError) })}
          </Text>
        </If>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Button
          variant="ghost"
          size="default"
          icon="activity"
          label={t("board.auto.watcher.viewDeliveries")}
          accessibilityLabel={t("board.auto.watcher.viewDeliveriesA11y", { id: props.watcher.id })}
          onPress={() => props.dispatch({ type: "open-watcher-deliveries", id: props.watcher.id })}
          style={touchStyle(boardViewMobile())}
        />
        <If when={dead() > 0}>
          <Button
            testID={`board-watcher-retry-${props.watcher.id}`}
            variant="outline"
            size="default"
            icon="refresh"
            label={t("board.auto.watcher.retryDead")}
            accessibilityLabel={t("board.auto.watcher.retryDeadA11y", { id: props.watcher.id })}
            loading={busy()}
            onPress={() => props.dispatch({ type: "retry-watcher-dead", id: props.watcher.id })}
            style={touchStyle(boardViewMobile())}
          />
        </If>
        <Switch
          testID={`board-watcher-switch-${props.watcher.id}`}
          checked={props.watcher.enabled}
          disabled={busy()}
          label={props.watcher.enabled ? t("board.auto.watcher.toggleOff", { id: props.watcher.id }) : t("board.auto.watcher.toggleOn", { id: props.watcher.id })}
          first
          onChange={(checked) => props.dispatch({ type: "toggle-watcher", id: props.watcher.id, enabled: checked })}
        />
      </View>
    </View>
  );
}

function ScheduleRow(props: { schedule: BoardScheduleView; dispatch: (event: BoardAutomationEvent) => void }) {
  const busy = () => boardStore.automationBusy()[props.schedule.id] === true;
  const revoked = () => permissionRevoked(props.schedule);
  const canSwitch = () => props.schedule.status === "pending" || props.schedule.status === "disabled";
  const canCancel = () => props.schedule.status === "pending" || props.schedule.status === "disabled";
  const canClear = () => props.schedule.status === "dead";
  return (
    <View
      testID={`board-schedule-${props.schedule.id}`}
      style={{
        flexDirection: boardViewMobile() ? "column" : "row",
        alignItems: boardViewMobile() ? "flex-start" : "center",
        gap: space.md,
        paddingVertical: space.md,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
      }}
    >
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.dense }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.base, color: color.foreground }}>{props.schedule.id}</Text>
          <Badge
            variant={revoked() ? "destructive" : scheduleStatusTone(props.schedule.status)}
            label={scheduleStatusLabel(props.schedule.status)}
          />
        </View>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2 }}>
          {t("board.auto.schedule.line", {
            channel: props.schedule.channel,
            cadence: cadence(props.schedule),
            next: t("board.auto.schedule.nextRun", { time: boardDateTime(props.schedule.nextRunAt), count: props.schedule.sent }),
          })}
        </Text>
        <If when={revoked()}>
          <Text testID={`board-schedule-revoked-${props.schedule.id}`} style={{ fontSize: typeScale.sm, color: color.destructive }}>
            {t("board.auto.schedule.revoked", { channel: props.schedule.channel })}
          </Text>
        </If>
        <If when={!revoked() && !!props.schedule.lastError}>
          <Text style={{ fontSize: typeScale.sm, color: color.destructive }}>
            {t("board.auto.schedule.lastFailure", { error: boardProviderErrorLine(props.schedule.lastError) })}
          </Text>
        </If>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <If when={canClear()}>
          <Button
            testID={`board-schedule-cancel-${props.schedule.id}`}
            variant="destructive"
            size="default"
            icon="trash"
            label={t("board.auto.schedule.clear")}
            accessibilityLabel={t("board.auto.schedule.clearA11y", { id: props.schedule.id })}
            disabled={busy()}
            onPress={() => props.dispatch({ type: "cancel-schedule", id: props.schedule.id })}
            style={touchStyle(boardViewMobile())}
          />
        </If>
        <If when={canCancel()}>
          <Button
            testID={`board-schedule-cancel-${props.schedule.id}`}
            variant="destructive"
            size="default"
            icon="x"
            label={t("board.auto.schedule.cancel")}
            accessibilityLabel={t("board.auto.schedule.cancelA11y", { id: props.schedule.id })}
            disabled={busy()}
            onPress={() => props.dispatch({ type: "cancel-schedule", id: props.schedule.id })}
            style={touchStyle(boardViewMobile())}
          />
        </If>
        <Switch
          testID={`board-schedule-switch-${props.schedule.id}`}
          checked={props.schedule.status === "pending"}
          disabled={busy() || revoked() || !canSwitch()}
          label={props.schedule.status === "disabled" ? t("board.auto.schedule.resume", { id: props.schedule.id }) : t("board.auto.schedule.pause", { id: props.schedule.id })}
          first
          onChange={(checked) => props.dispatch({ type: "toggle-schedule", id: props.schedule.id, enabled: checked })}
        />
      </View>
    </View>
  );
}

function WatcherSheet() {
  const id = () => watcherSheet.key();
  const deliveries = () => (id() ? boardStore.watcherDeliveries()[id()!] ?? [] : []);
  const depth = () => (id() ? boardStore.watcherDeliveryDepth()[id()!] : undefined);
  const busy = () => boardStore.watcherDeliveryBusy() === id();
  return (
    <Sheet
      testID="board-watcher-sheet"
      open={id() !== null}
      side="right"
      title={t("board.auto.deliveries.title", { id: id() ?? "" })}
      description={t("board.auto.deliveries.description")}
      onOpenChange={(open) => !open && watcherSheet.hide()}

      footer={<Button size="field" label={t("common.close")} accessibilityLabel={t("board.auto.deliveries.closeA11y")} onPress={() => watcherSheet.hide()} style={touchStyle(boardViewMobile())} />}
    >
      <ScrollArea maxHeight={overlayHeight.full}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <If when={depth() !== undefined}>
            <Text testID={`board-watcher-depth-${id()}`} style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {t("board.auto.deliveries.depth", { pending: depth()!.pending, leased: depth()!.leased, done: depth()!.done, dead: depth()!.dead })}
            </Text>
          </If>
          <If when={busy() && deliveries().length === 0}>
            <Skeleton width="70%" height={12} accessibilityLabel={t("board.common.loading")} />
          </If>
          <If when={!busy() && deliveries().length === 0}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.auto.deliveries.empty")}</Text>
          </If>
          <Each of={deliveries()} key={(delivery) => `${delivery.event}-${delivery.state}`}>
            {(delivery) => (
              <View style={{ flexDirection: "column", gap: space.xxs, paddingVertical: space.sm, borderBottomWidth: 1, borderBottomColor: color.border }}>
                <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.foreground }}>
                  {t("board.auto.deliveries.line", { event: delivery().event, state: deliveryStateLabel(delivery().state) })}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("board.auto.deliveries.attempts", { count: delivery().attempts, time: boardClock(delivery().nextAt) })}
                </Text>
                <If when={!!delivery().lastError}>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{boardProviderErrorLine(delivery().lastError)}</Text>
                </If>
              </View>
            )}
          </Each>
        </View>
      </ScrollArea>
    </Sheet>
  );
}

function CancelScheduleDialog(props: { dispatch: (event: BoardAutomationEvent) => void }) {
  const id = () => scheduleCancelSheet.key();
  const schedule = () => (id() ? boardStore.automation()?.schedules.find((row) => row.id === id()) : undefined);
  return (
    <AlertDialog
      testID="board-schedule-cancel-dialog"
      size="field"
      open={id() !== null}
      title={t("board.auto.cancelDialog.title", { id: id() ?? "" })}
      description={
        schedule()?.cancelReason === "revoked"
          ? t("board.auto.cancelDialog.revoked")
          : t("board.auto.cancelDialog.body", { failure: schedule()?.lastError ? t("board.auto.cancelDialog.failure", { error: boardProviderErrorCopy(schedule()?.lastError) }) : "" })
      }
      confirmLabel={schedule()?.status === "dead" ? t("board.auto.cancelDialog.confirmClear") : t("board.auto.cancelDialog.confirmCancel")}
      cancelLabel={t("board.auto.cancelDialog.keep")}
      destructive
      onCancel={() => scheduleCancelSheet.hide()}
      onConfirm={() => {
        const target = id();
        if (!target) return;
        props.dispatch({ type: "confirm-cancel" });
        void boardStore.cancelSchedule(target).then((ok) => {
          if (ok) scheduleCancelSheet.hide();
        });
      }}
    />
  );
}

function AutomationSkeleton() {
  return (
    <View testID="board-automation-skeleton" style={{ flexDirection: "column", gap: space.md }}>
      <Skeleton width={160} height={20} accessibilityLabel={t("board.common.loading")} />
      <Each of={[0, 1, 2]} key={(index) => index}>
        {(index) => (
          <View style={{ flexDirection: "column", gap: space.sm, paddingVertical: space.md, borderBottomWidth: 1, borderBottomColor: color.border }}>
            <Skeleton width="30%" height={14} accessibilityLabel={t("board.common.loading")} />
            <Skeleton width="62%" height={10} accessibilityLabel={t("board.common.loading")} />
          </View>
        )}
      </Each>
    </View>
  );
}

function NewWatcherSheet(props: { dispatch: (event: BoardAutomationEvent) => void }) {
  const channels = () => boardStore.channelChoices();
  const busy = () => boardStore.automationBusy()["new-watcher"] === true;
  const valid = () => !!newWatcherChannel().trim() && !!newWatcherText().trim() && !busy();
  const close = () => {
    props.dispatch({ type: "close-sheet" });
    newWatcherSheet.hide();
  };
  return (
    <Sheet
      testID="board-watcher-create-sheet"
      open={newWatcherSheet.open()}
      side={boardViewMobile() ? "bottom" : "right"}
      title={t("board.auto.newWatcher.title")}
      description={t("board.auto.newWatcher.description")}
      onOpenChange={(open) => !open && close()}
      footer={
        <>
          <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.auto.newWatcher.cancelA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
          <Button
            testID="board-watcher-create-submit"
            size="field"
            label={t("board.auto.newWatcher.create")}
            loading={busy()}
            disabled={!valid()}
            accessibilityLabel={t("board.auto.newWatcher.create")}
            onPress={() => {
              if (!valid()) return;
              props.dispatch({ type: "submit-create-watcher" });
              void boardStore
                .createWatcher({
                  channel: newWatcherChannel(),
                  text: newWatcherText().trim(),
                  ...(newWatcherTypes() ? { types: [newWatcherTypes()] } : {}),
                })
                .then((ok) => {
                  if (!ok) return;
                  newWatcherSheet.hide();
                  newWatcherText.set("");
                });
            }}
            style={touchStyle(boardViewMobile())}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Select
          testID="board-watcher-create-channel"
          items={channels().map((channel) => ({ value: channel.path, title: boardStore.channelLabel(channel.path) }))}
          value={newWatcherChannel()}
          placeholder={t("board.auto.newWatcher.channelPlaceholder")}
          size="field"
          accessibilityLabel={t("board.auto.newWatcher.channelA11y")}
          onChange={(value) => newWatcherChannel.set(value ?? "")}
        />
        <Select
          testID="board-watcher-create-type"
          items={[
            { value: "", title: t("board.auto.newWatcher.allEvents") },
            { value: "message.posted", title: t("board.auto.newWatcher.messagePosted") },
            { value: "task.claimed", title: t("board.auto.newWatcher.taskClaimed") },
            { value: "task.completed", title: t("board.auto.newWatcher.taskCompleted") },
          ]}
          value={newWatcherTypes()}
          size="field"
          accessibilityLabel={t("board.auto.newWatcher.triggerA11y")}
          onChange={(value) => newWatcherTypes.set(value ?? "")}
        />
        <Textarea
          testID="board-watcher-create-text"
          value={newWatcherText()}
          placeholder={t("board.auto.newWatcher.textPlaceholder")}
          rows={3}
          maxLength={2000}
          accessibilityLabel={t("board.auto.newWatcher.textA11y")}
          onChange={(value) => newWatcherText.set(value)}
        />
        <If when={channels().length === 0}>
          <StateNote tone="warning" icon="alert" text={t("board.auto.newWatcher.noChannels")} />
        </If>
        <If when={boardStore.automationError() !== null}>
          <StateNote testID="board-watcher-create-error" tone="danger" icon="alert" text={boardStore.automationError()?.message ?? t("board.auto.newWatcher.createFailed")} />
        </If>
      </View>
    </Sheet>
  );
}

function NewScheduleSheet(props: { dispatch: (event: BoardAutomationEvent) => void }) {
  const channels = () => boardStore.channelChoices();
  const busy = () => boardStore.automationBusy()["new-schedule"] === true;
  const valid = () => !!newScheduleChannel().trim() && !!newScheduleText().trim() && !busy();
  const close = () => {
    props.dispatch({ type: "close-sheet" });
    newScheduleSheet.hide();
  };
  return (
    <Sheet
      testID="board-schedule-create-sheet"
      open={newScheduleSheet.open()}
      side={boardViewMobile() ? "bottom" : "right"}
      title={t("board.auto.newSchedule.title")}
      description={t("board.auto.newSchedule.description")}
      onOpenChange={(open) => !open && close()}
      footer={
        <>
          <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.auto.newSchedule.cancelA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
          <Button
            testID="board-schedule-create-submit"
            size="field"
            label={t("board.auto.newSchedule.create")}
            loading={busy()}
            disabled={!valid()}
            accessibilityLabel={t("board.auto.newSchedule.create")}
            onPress={() => {
              if (!valid()) return;
              props.dispatch({ type: "submit-create-schedule" });
              void boardStore
                .createSchedule({
                  channel: newScheduleChannel(),
                  text: newScheduleText().trim(),
                  everySeconds: newScheduleEvery(),
                })
                .then((ok) => {
                  if (!ok) return;
                  newScheduleSheet.hide();
                  newScheduleText.set("");
                });
            }}
            style={touchStyle(boardViewMobile())}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Select
          testID="board-schedule-create-channel"
          items={channels().map((channel) => ({ value: channel.path, title: boardStore.channelLabel(channel.path) }))}
          value={newScheduleChannel()}
          placeholder={t("board.auto.newSchedule.channelPlaceholder")}
          size="field"
          accessibilityLabel={t("board.auto.newSchedule.channelA11y")}
          onChange={(value) => newScheduleChannel.set(value ?? "")}
        />
        <Select
          testID="board-schedule-create-every"
          items={[
            { value: "3600", title: t("board.auto.newSchedule.hourly") },
            { value: "86400", title: t("board.auto.newSchedule.daily") },
            { value: "604800", title: t("board.auto.newSchedule.weekly") },
          ]}
          value={String(newScheduleEvery())}
          size="field"
          accessibilityLabel={t("board.auto.newSchedule.frequency")}
          onChange={(value) => newScheduleEvery.set(Number(value ?? "3600"))}
        />
        <Textarea
          testID="board-schedule-create-text"
          value={newScheduleText()}
          placeholder={t("board.auto.newSchedule.textPlaceholder")}
          rows={3}
          maxLength={10000}
          accessibilityLabel={t("board.auto.newSchedule.textA11y")}
          onChange={(value) => newScheduleText.set(value)}
        />
        <If when={channels().length === 0}>
          <StateNote tone="warning" icon="alert" text={t("board.auto.newSchedule.noChannels")} />
        </If>
        <If when={boardStore.automationError() !== null}>
          <StateNote testID="board-schedule-create-error" tone="danger" icon="alert" text={boardStore.automationError()?.message ?? t("board.auto.newWatcher.createFailed")} />
        </If>
      </View>
    </Sheet>
  );
}

export function BoardAutomation(props: { facts?: BoardAutomationFacts } = {}) {
  // The automation panel's one visible state: permission / loading / error /
  // empty / ready / stale / revoked / row-busy / creation sheets.
  const facts = (): BoardAutomationFacts => {
    const data = boardStore.automation();
    const schedules = data?.schedules ?? [];
    return {
      canManage: boardStore.canManage(),
      phase: boardStore.automationPhase(),
      hasData: data !== null,
      watcherCount: data?.watchers.length ?? 0,
      scheduleCount: schedules.length,
      stale: boardStore.automationStale(),
      busyCount: Object.values(boardStore.automationBusy()).filter((busy) => busy).length,
      revoked: schedules.some((schedule) => schedule.cancelReason === "revoked"),
      creatingWatcher: newWatcherSheet.open(),
      creatingSchedule: newScheduleSheet.open(),
      canceling: scheduleCancelSheet.key() !== null,
    };
  };
  const port: WeightPort = {
    retry: () => void boardStore.loadAutomation(),
    "open-watcher-deliveries": (effect) => {
      if (!effect.detail) return;
      watcherSheet.show(effect.detail);
      void boardStore.loadWatcherDeliveries(effect.detail);
    },
    "toggle-watcher": (effect) => {
      const [id, stateName] = (effect.detail ?? "").split(":");
      if (id) void boardStore.setWatcherEnabled(id, stateName === "on");
    },
    "retry-watcher-dead": (effect) => {
      if (effect.detail) void boardStore.retryWatcherDead(effect.detail);
    },
    "toggle-schedule": (effect) => {
      const [id, stateName] = (effect.detail ?? "").split(":");
      if (id) void boardStore.setScheduleEnabled(id, stateName === "on");
    },
    "cancel-schedule": (effect) => {
      if (effect.detail) scheduleCancelSheet.show(effect.detail);
    },
    "open-create-watcher": () => {
      newWatcherChannel.set(boardStore.channelChoices()[0]?.path ?? "");
      newWatcherText.set("");
      newWatcherSheet.show();
    },
    "open-create-schedule": () => {
      newScheduleChannel.set(boardStore.channelChoices()[0]?.path ?? "");
      newScheduleText.set("");
      newScheduleSheet.show();
    },
    "submit-create-watcher": () => {},
    "submit-create-schedule": () => {},
    "confirm-cancel": () => {},
    "close-sheet": () => {
      newWatcherSheet.hide();
      newScheduleSheet.hide();
      scheduleCancelSheet.hide();
    },
  };
  const controller = createDerivedWeightController<BoardAutomationState, BoardAutomationEvent>(
    automationMachine,
    () => boardAutomationStateOf(props.facts ?? facts()),
    port,
  );
  return (
    <If
      when={controller.state() === "permission"}
      else={<AutomationContent controller={controller} />}
    >
      <View testID="board-automation-permission" style={{ flex: 1, alignItems: "center", justifyContent: "center", paddingTop: space["2xl"] }}>
        <BoardPermission capability={t("board.permission.manageBoard")} capabilityKey="board.manage" />
      </View>
    </If>
  );
}

function AutomationContent(props: { controller: { state: () => BoardAutomationState; dispatch: (event: BoardAutomationEvent) => unknown } }) {
  const phase = () => boardStore.automationPhase();
  const data = () => boardStore.automation();
  const error = () => boardStore.automationError();
  const stale = () => boardStore.automationStale();
  const state = () => props.controller.state();
  const dispatch = (event: BoardAutomationEvent) => {
    props.controller.dispatch(event);
  };
  return (
    <WeightRoot testID="board-automation-weight" title="BoardAutomation" state={state()}>
    <View testID="board-automation" style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <If when={state() === "permission"}>
        <View testID="board-automation-server-permission" style={{ flex: 1, alignItems: "center", justifyContent: "center", paddingTop: space["2xl"] }}>
          <BoardPermission capability={t("board.permission.manageBoard")} capabilityKey="board.manage" />
        </View>
      </If>
      <If when={state() === "loading"}>
        <AutomationSkeleton />
      </If>
      <If when={state() === "error"}>
        <PageError
          testID="board-automation-error"
          title={boardFailureCopy(error() ?? { kind: "network", message: t("board.failure.message.readFailed") }, "read").title}
          message={t("board.auto.errorKeep", { description: boardFailureCopy(error() ?? { kind: "network", message: t("board.failure.message.readFailed") }, "read").description })}
          requestId={error()?.requestId}
          requestLabel={t("board.common.requestIdLabel")}
          retryLabel={t("board.common.retry")}
          retryA11y={t("board.auto.retryA11y")}
          buttonSize="field"
          mobile={boardViewMobile()}
          onRetry={() => dispatch({ type: "retry" })}
        />
      </If>
      <If when={state() === "empty" || state() === "ready" || state() === "stale" || state() === "row-busy" || state() === "schedule-revoked" || state() === "create-watcher" || state() === "create-schedule" || state() === "cancel-confirm"}>
        <If when={state() === "stale"}>
          <StateNote testID="board-automation-stale" tone="warning" icon="refresh" text={t("board.auto.stale")} />
        </If>
        <If when={state() === "empty"}>
          <PageEmpty
            testID="board-automation-empty"
            icon="clock"
            title={t("board.auto.emptyTitle")}
            description={t("board.auto.emptyDescription")}
            primaryLabel={t("board.auto.emptySchedule")}
            buttonSize="field"
            mobile={boardViewMobile()}
            primaryTestID="board-schedule-create-open"
            onPrimary={() => dispatch({ type: "open-create-schedule" })}
            secondaryLabel={t("board.auto.emptyWatcher")}
            onSecondary={() => dispatch({ type: "open-create-watcher" })}
          />
        </If>
        <If when={state() !== "empty"}>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm, paddingBottom: space.sm }}>
            <Button
              testID="board-watcher-create-open"
              variant="outline"
              size="field"
              icon="plus"
              label={t("board.auto.createWatcher")}
              accessibilityLabel={t("board.auto.createWatcher")}
              onPress={() => dispatch({ type: "open-create-watcher" })}
              style={touchStyle(boardViewMobile())}
            />
            <Button
              testID="board-schedule-create-open"
              variant="outline"
              size="field"
              icon="plus"
              label={t("board.auto.createSchedule")}
              accessibilityLabel={t("board.auto.createSchedule")}
              onPress={() => dispatch({ type: "open-create-schedule" })}
              style={touchStyle(boardViewMobile())}
            />
          </View>
          <ScrollArea testID="board-automation-scroll" style={{ flex: 1, minHeight: 0 }}>
            <View style={{ flexDirection: "column", gap: space.xl, paddingBottom: space.xl }}>
              <View style={{ flexDirection: "column", gap: space.sm }}>
                <Text style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground }}>{t("board.auto.section.watchers")}</Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("board.auto.section.watchersDescription")}
                </Text>
                <If when={data()!.watchers.length === 0}>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.auto.section.noneWatcher")}</Text>
                </If>
                <Each of={data()!.watchers} key={(watcher) => watcher.id}>
                  {(watcher) => <WatcherRow watcher={watcher()} dispatch={dispatch} />}
                </Each>
              </View>
              <View style={{ flexDirection: "column", gap: space.sm }}>
                <Text style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground }}>{t("board.auto.section.schedules")}</Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("board.auto.section.schedulesDescription")}
                </Text>
                <If when={data()!.schedules.length === 0}>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.auto.section.noneSchedule")}</Text>
                </If>
                <Each of={data()!.schedules} key={(schedule) => schedule.id}>
                  {(schedule) => <ScheduleRow schedule={schedule()} dispatch={dispatch} />}
                </Each>
              </View>
            </View>
          </ScrollArea>
        </If>
      </If>
      <WatcherSheet />
      <NewWatcherSheet dispatch={dispatch} />
      <NewScheduleSheet dispatch={dispatch} />
      <CancelScheduleDialog dispatch={dispatch} />
    </View>
    </WeightRoot>
  );
}
