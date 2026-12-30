// BoardSyncStatus — keel-board-v1 task 15.5 (sync half).
//
// The health face for external mirrors: entries, their inbox/outbox depth,
// credential state, targets, dead letters and outbox failures. Read-only facts
// except retry (idempotent); credentials and routes are deployment config, so
// the page never offers an OAuth wizard or an arbitrary URL.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { AlertDialog,
  Badge,
  Button,
  Card,




  ScrollArea,
  Sheet,
  Skeleton,
  Switch,
  color,
  font,
  space,
  typeScale,
  weight,
  column, overlayHeight } from "../../ui/kit";
import {
  boardClock,
  boardEventRefLabel,
  boardFailureCopy,
  boardPlatformLabel,
  boardProviderErrorCopy,
  boardProviderErrorLine,
  boardStore,
  boardThreadRefLabel,
  type BoardSyncData,
} from "../../data/board";
import type {
  BoardSyncEntryView,
  BoardSyncFailure,
  BoardSyncInboxItem,
  BoardSyncLag,
  BoardSyncTargetView,
} from "../../data/board-wire";
import { boardViewMobile, boardViewNavigate, boardViewOpenTask } from "../../embed/board-runtime";
import { PageEmpty, PageError, StateNote, touchStyle } from "./atoms";
import { createDerivedWeightController } from "./runtime";
import { WeightRoot } from "./faces";
import type { WeightPort } from "../types";
import { machine as syncMachine, boardSyncStateOf, type BoardSyncFacts, type BoardSyncState, type BoardSyncEvent } from "./sync.machine";
import { BoardPermission } from "./permission-face";
import { syncInboxSheet, syncSwitchConfirmSheet } from "./overlay-state";

function lagAgeText(seconds: number | undefined): string {
  if (seconds === undefined) return t("board.sync.lag.unknown");
  if (seconds < 60) return t("board.sync.lag.seconds", { seconds });
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return t("board.sync.lag.minutes", { minutes });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t("board.sync.lag.hours", { hours });
  return t("board.sync.lag.days", { days: Math.floor(hours / 24) });
}

/** A measured lag object is real data; null/undefined is unknown. An object
 * with both queues null means the queues are empty, not that lag is zero. */
function lagLine(
  lag: BoardSyncLag | null | undefined,
  oldestPendingAgeSeconds?: number | null,
): { lines: string[]; tone?: string } {
  if (lag === undefined || lag === null) {
    if (typeof oldestPendingAgeSeconds === "number") {
      return {
        lines: [t("board.sync.oldestBacklog", { age: lagAgeText(oldestPendingAgeSeconds) })],
        tone: oldestPendingAgeSeconds > 300 ? color.warning : undefined,
      };
    }
    return { lines: [t("board.sync.lagUnknown")] };
  }
  const lines: string[] = [];
  let worst = 0;
  for (const [label, queue] of [[t("board.sync.inbound"), lag.inbox], [t("board.sync.outbound"), lag.outbox]] as const) {
    if (!queue) continue;
    worst = Math.max(worst, queue.ageSeconds ?? 0);
    lines.push(t("board.sync.queueLine", { label, count: queue.outstanding, age: lagAgeText(queue.ageSeconds) }));
  }
  if (lines.length === 0) return { lines: [t("board.sync.noBacklog")] };
  return { lines, tone: worst > 300 ? color.warning : undefined };
}

function targetStatus(status: string): {
  label: string;
  variant: "success" | "warning" | "destructive" | "secondary";
} {
  switch (status) {
    case "synced":
      return { label: t("board.sync.status.synced"), variant: "success" };
    case "pending":
      return { label: t("board.sync.status.pending"), variant: "warning" };
    case "failed":
      return { label: t("board.sync.status.failed"), variant: "destructive" };
    default:
      return { label: status || t("board.sync.status.unknown"), variant: "secondary" };
  }
}

function TargetRow(props: { target: BoardSyncTargetView }) {
  const status = () => targetStatus(props.target.status);
  const details = () => {
    const parts: string[] = [];
    if ((props.target.dead ?? 0) > 0) parts.push(t("board.sync.target.dead", { count: props.target.dead ?? 0 }));
    if ((props.target.undelivered ?? 0) > 0) parts.push(t("board.sync.target.undelivered", { count: props.target.undelivered ?? 0 }));
    if (props.target.attempts) parts.push(t("board.sync.target.attempts", { count: props.target.attempts }));
    if (props.target.lastError) parts.push(boardProviderErrorCopy(props.target.lastError));
    return parts;
  };
  return (
    <View style={{ flexDirection: "column", gap: space.xxs }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0 }}>
        <Text
          style={{
            flex: 1,
            minWidth: 0,
            fontSize: typeScale.sm,
            color: color.mutedForeground,
            numberOfLines: 1,
            textOverflow: "ellipsis",
          }}
        >
          {boardThreadRefLabel(props.target.target)}
        </Text>
        <If when={props.target.root !== undefined}>
          <Button
            variant="link"
            size="default"
            label={`#${props.target.root}`}
            accessibilityLabel={t("board.sync.openTaskA11y", { id: props.target.root ?? "" })}
            onPress={() => boardViewOpenTask(props.target.root!)}
            style={touchStyle(boardViewMobile())}
          />
        </If>
        <Badge variant={status().variant} label={status().label} />
      </View>
      <If when={details().length > 0}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
          <Each of={details()} key={(part) => part}>
            {(part) => <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{part()}</Text>}
          </Each>
        </View>
      </If>
    </View>
  );
}

function credentialBadge(entry: BoardSyncEntryView, data: BoardSyncData) {
  const credential = data.credentials[entry.key]?.credential ?? entry.credential ?? "unknown";
  if (credential === "invalid") return <Badge variant="destructive" icon="alert" label={t("board.sync.credential.invalid")} />;
  if (credential === "missing") return <Badge variant="destructive" icon="alert" label={t("board.sync.credential.missing")} />;
  if (credential === "valid") return <Badge variant="success" icon="check" label={t("board.sync.credential.valid")} />;
  return <Badge variant="outline" icon="info" label={data.credentialsKnown ? t("board.sync.credential.unknown") : t("board.sync.credential.statusUnknown")} />;
}

function Metric(props: { label: string; value: string; tone?: string; testID?: string }) {
  return (
    <View style={{ flexDirection: "column", gap: space.xxs, minWidth: column.metric, maxWidth: "100%", flexShrink: 1 }}>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.label}</Text>
      <Text
        testID={props.testID}
        style={{
          fontFamily: font.mono,
          fontSize: typeScale.base,
          color: props.tone ?? color.foreground,
          // The lag value is a sentence ("入站 2 待处理 · 最老 10 分钟 · …"):
          // on a 320 phone it must wrap inside its card, not run past the edge.
          minWidth: 0,
          flexShrink: 1,
        }}
      >
        {props.value}
      </Text>
    </View>
  );
}

function HealthSummary(props: { data: BoardSyncData }) {
  const entries = () => (props.data.status.keys.length ? props.data.status.keys : props.data.entries);
  const active = () => entries().filter((entry) => entry.enabled).length;
  const credentialOf = (entry: BoardSyncEntryView) =>
    props.data.credentials[entry.key]?.credential ?? entry.credential;
  const invalid = () => entries().filter((entry) => credentialOf(entry) === "invalid").length;
  const missing = () => entries().filter((entry) => credentialOf(entry) === "missing").length;
  const credentialIssues = () => invalid() + missing();
  const deadLetters = () => props.data.dead.length;
  const outboxFailures = () => props.data.failures.length;
  const last = () => {
    const times = entries()
      .flatMap((entry) => entry.targets ?? [])
      .map((target) => Date.parse(target.lastDeliveryAt ?? ""))
      .filter((value) => Number.isFinite(value));
    return times.length ? new Date(Math.max(...times)).toISOString() : undefined;
  };
  const summary = () => {
    if (credentialIssues() > 0 && deadLetters() + outboxFailures() === 0) {
      return t("board.sync.credential.summary");
    }
    if (credentialIssues() + deadLetters() + outboxFailures() === 0) {
      return t("board.sync.health.clean", { last: last() ? t("board.sync.health.lastDelivery", { time: boardClock(last()) }) : "" });
    }
    return t("board.sync.health.failures");
  };
  return (
    <View testID="board-sync-health" style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}>
      <Badge variant="secondary" label={t("board.sync.health.entries", { count: entries().length })} />
      <Badge variant={active() === entries().length ? "success" : "outline"} label={t("board.sync.health.active", { count: active() })} />
      <If when={invalid() > 0}>
        <Badge variant="destructive" icon="alert" label={t("board.sync.health.invalid", { count: invalid() })} />
      </If>
      <If when={missing() > 0}>
        <Badge variant="destructive" icon="alert" label={t("board.sync.health.missing", { count: missing() })} />
      </If>
      <If when={deadLetters() > 0}>
        <Badge variant="destructive" icon="alert" label={t("board.sync.health.dead", { count: deadLetters() })} />
      </If>
      <If when={outboxFailures() > 0}>
        <Badge variant="destructive" icon="alert" label={t("board.sync.health.outbox", { count: outboxFailures() })} />
      </If>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, flexShrink: 1, minWidth: 0 }}>
        {summary()}
      </Text>
    </View>
  );
}

/** The newest target fact is a real board field; the entry itself has no
 * lastDeliveryAt in the v0.1.2 DTO. */
function entryLastDelivery(entry: BoardSyncEntryView): string | undefined {
  const times = (entry.targets ?? [])
    .map((target) => Date.parse(target.lastDeliveryAt ?? ""))
    .filter((value) => Number.isFinite(value));
  return times.length ? new Date(Math.max(...times)).toISOString() : undefined;
}

function EntryCard(props: { entry: BoardSyncEntryView; data: BoardSyncData }) {
  const dead = () => props.data.dead.filter((item) => item.key === props.entry.key);
  const failures = () => props.data.failures.filter((item) => !item.key || item.key === props.entry.key);
  const targetsKnown = () => props.entry.targets !== undefined;
  const targets = () => props.entry.targets ?? [];
  const inbox = () => props.entry.inbox ?? { pending: 0, leased: 0, done: 0, dead: 0 };
  const outbox = () => props.entry.outbox ?? props.data.status.outbox;
  const missingStats = () => props.entry.failures24h === undefined;
  const lagKnown = () =>
    props.entry.lag !== undefined || typeof props.entry.oldestPendingAgeSeconds === "number";
  const lag = () => lagLine(props.entry.lag, props.entry.oldestPendingAgeSeconds);
  const backendGap = () => {
    const missing: string[] = [];
    if (!targetsKnown()) missing.push(t("board.sync.entry.externalTarget"));
    if (!lagKnown()) missing.push(t("board.sync.entry.lag"));
    if (missingStats()) missing.push(t("board.sync.entry.stats24h"));
    if (missing.length === 0) return "";
    return t("board.sync.entry.backendGap", { fields: missing.join(t("board.sync.entry.backendGapSeparator")) });
  };
  const retrying = (id: string) => boardStore.syncRetrying()[id] === true;
  return (
    <Card
      testID={`board-sync-entry-${props.entry.key}`}
      style={{ padding: space.lg, flexDirection: "column", gap: space.sm }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: space.sm }}>
        <Badge variant="outline" label={boardPlatformLabel(props.entry.platform)} />
        <If when={props.entry.key !== props.entry.platform}>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.foreground, flexShrink: 1, minWidth: 0 }}>
            {props.entry.key}
          </Text>
        </If>
        <Badge variant={props.entry.enabled ? "success" : "secondary"} label={props.entry.enabled ? t("board.sync.entry.enabled") : t("board.sync.entry.disabled")} />
        {credentialBadge(props.entry, props.data)}
        <If when={props.entry.owned}>
          <Badge variant="info" label={t("board.sync.entry.owned")} />
        </If>
        <View style={{ flex: 1, minWidth: 0 }} />
        <If when={!!entryLastDelivery(props.entry)}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, flexShrink: 1, minWidth: 0 }}>
            {t("board.sync.entry.lastDelivery", { time: boardClock(entryLastDelivery(props.entry)) })}
          </Text>
        </If>
      </View>
      <If when={(props.data.credentials[props.entry.key]?.credential ?? props.entry.credential) === "invalid"}>
        <StateNote
          testID={`board-sync-credential-${props.entry.key}`}
          tone="danger"
          icon="alert"
          text={t("board.sync.entry.credentialInvalid")}
        />
      </If>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg }}>
        <Metric
          label={t("board.sync.inbound")}
          value={t("board.sync.entry.inboundPending", { count: inbox().pending })}
          testID={`board-sync-inbox-${props.entry.key}`}
        />
        <Metric
          label={t("board.sync.outbound")}
          value={t("board.sync.entry.outboundPending", { count: outbox().pending })}
          testID={`board-sync-outbox-${props.entry.key}`}
        />
        <If when={lagKnown()}>
          <View style={{ flexDirection: "column", gap: space.xxs, minWidth: column.metric, maxWidth: "100%", flexShrink: 1 }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.sync.entry.lag")}</Text>
            <View testID={`board-sync-lag-${props.entry.key}`} style={{ flexDirection: "column", gap: space.xxs, minWidth: 0, maxWidth: "100%", flexShrink: 1 }}>
              <Each of={lag().lines} key={(line) => line}>
                {(line) => (
                  <Text style={{ fontFamily: font.mono, fontSize: typeScale.base, color: lag().tone ?? color.foreground, minWidth: 0, maxWidth: "100%", flexShrink: 1 }}>
                    {line()}
                  </Text>
                )}
              </Each>
            </View>
          </View>
        </If>
        <If when={props.entry.failures24h !== undefined}>
          <Metric
            label={t("board.sync.entry.failures24h")}
            value={t("board.sync.entry.failures24hValue", { count: props.entry.failures24h ?? 0 })}
            tone={(props.entry.failures24h ?? 0) > 0 ? color.destructive : undefined}
            testID={`board-sync-failures24h-${props.entry.key}`}
          />
        </If>
        <Metric label={t("board.sync.dead")} value={t("board.sync.entry.deadCount", { count: dead().length })} tone={dead().length > 0 ? color.destructive : undefined} />
      </View>
      <If when={backendGap() !== ""}>
        <Text
          testID={`board-sync-backend-gap-${props.entry.key}`}
          style={{ fontSize: typeScale.sm, color: color.mutedForeground, flexShrink: 1, minWidth: 0 }}
        >
          {backendGap()}
        </Text>
      </If>
      <If when={(props.entry.routes ?? []).length > 0}>
        <View style={{ flexDirection: "column", gap: space.xxs }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("board.sync.entry.routes")}</Text>
          <Each of={props.entry.routes ?? []} key={(route) => `${route.from}-${route.to}`}>
            {(route) => (
              <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground, flexShrink: 1, minWidth: 0 }}>
                {route().from}
                {route().to ? ` → ${route().to}` : ""}
              </Text>
            )}
          </Each>
        </View>
      </If>
      <If when={targetsKnown() && targets().length === 0}>
        <Text
          testID={`board-sync-targets-empty-${props.entry.key}`}
          style={{ fontSize: typeScale.sm, color: color.mutedForeground, flexShrink: 1, minWidth: 0 }}
        >
          {t("board.sync.entry.noTargets")}
        </Text>
      </If>
      <If when={targets().length > 0}>
        <View style={{ flexDirection: "column", gap: space.xs }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("board.sync.entry.targets")}</Text>
          <Each of={targets().slice(0, 3)} key={(target) => `${target.target}-${target.root ?? ""}`}>
            {(target) => <TargetRow target={target()} />}
          </Each>
          <If when={targets().length > 3}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.sync.entry.moreTargets", { count: targets().length - 3 })}</Text>
          </If>
        </View>
      </If>
      <If when={(props.entry.bridgeHost ?? "") !== ""}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground, flexShrink: 1, minWidth: 0 }}>
          {t("board.sync.entry.bridge", { host: props.entry.bridgeHost ?? "" })}
          {props.entry.bridgeErrors ? t("board.sync.entry.bridgeErrors", { count: props.entry.bridgeErrors }) : ""}
        </Text>
      </If>
      <If when={props.entry.platform === "slack"}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, flexShrink: 1, minWidth: 0 }}>
          {t("board.sync.entry.slackDuplicates")}
        </Text>
      </If>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
        <If when={dead().length > 0}>
          <Button
            testID={`board-sync-retry-${props.entry.key}`}
            variant="outline"
            size="default"
            icon="refresh"
            label={t("board.sync.retryDead")}
            accessibilityLabel={t("board.sync.retryDeadA11y", { key: props.entry.key })}
            onPress={() => void boardStore.retryAllDead()}
            style={touchStyle(boardViewMobile())}
          />
        </If>
        <If when={failures().length > 0}>
          <Button
            testID={`board-sync-retry-outbox-${props.entry.key}`}
            variant="outline"
            size="default"
            icon="refresh"
            label={t("board.sync.retryOutbox")}
            accessibilityLabel={t("board.sync.retryOutboxA11y", { key: props.entry.key })}
            loading={failures().some((failure) => retrying(failure.delivery))}
            onPress={() => {
              for (const failure of failures()) void boardStore.retryOutbox(failure.delivery);
            }}
            style={touchStyle(boardViewMobile())}
          />
        </If>
        <Button
          testID={`board-sync-inbox-open-${props.entry.key}`}
          variant="ghost"
          size="default"
          icon="inbox"
          label={t("board.sync.viewInbox")}
          accessibilityLabel={t("board.sync.viewInboxA11y", { key: props.entry.key })}
          onPress={() => {
            boardStore.syncInboxKey.set(props.entry.key);
            syncInboxSheet.show(props.entry.key);
          }}
          style={touchStyle(boardViewMobile())}
        />
      </View>
    </Card>
  );
}

function DeadLetters(props: { data: BoardSyncData }) {
  const dead = () => props.data.dead;
  const retrying = (id: string) => boardStore.syncRetrying()[id] === true;
  return (
    <View testID="board-sync-dead" style={{ flexDirection: "column", gap: space.sm }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minWidth: 0 }}>
        <Text style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground, flexShrink: 1, minWidth: 0 }}>
          {t("board.sync.deadTitle", { count: dead().length })}
        </Text>
        <View style={{ flex: 1, minWidth: 0 }} />
        <If when={dead().length > 0}>
          <Button
            testID="board-sync-retry-all"
            variant="outline"
            size="default"
            icon="refresh"
            label={t("board.sync.retryAll")}
            accessibilityLabel={t("board.sync.retryAllA11y")}
            onPress={() => void boardStore.retryAllDead()}
            style={touchStyle(boardViewMobile())}
          />
        </If>
      </View>
      <If when={dead().length === 0}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.sync.deadNone")}
        </Text>
      </If>
      <If when={dead().length > 0}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.sync.deadScope")}
        </Text>
        <Each of={dead()} key={(item) => item.id}>
          {(item) => (
            <View
              testID={`board-dead-${item().id}`}
              style={{
                flexDirection: boardViewMobile() ? "column" : "row",
                alignItems: boardViewMobile() ? "flex-start" : "center",
                gap: space.sm,
                paddingVertical: space.sm,
                borderBottomWidth: 1,
                borderBottomColor: color.border,
              }}
            >
              <Text style={{ fontSize: typeScale.sm, color: color.foreground, minWidth: boardViewMobile() ? 0 : column.filterWide, flexShrink: 1 }}>
                {boardEventRefLabel(item().dedupe ?? item().id)}
              </Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, flex: 1, minWidth: 0 }}>
                {boardProviderErrorLine(item().lastError)}
              </Text>
              <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>
                {t("board.sync.deadAttempts", { count: item().attempts })}
              </Text>
              <Button
                testID={`board-dead-retry-${item().id}`}
                variant="outline"
                size="default"
                label={retrying(item().id) ? t("board.sync.requeueing") : t("board.sync.retry")}
                loading={retrying(item().id)}
                accessibilityLabel={t("board.sync.retryDeadLetterA11y", { ref: boardEventRefLabel(item().dedupe ?? item().id) })}
                onPress={() => void boardStore.retryInbox(item().id, item().key)}
                style={touchStyle(boardViewMobile())}
              />
            </View>
          )}
        </Each>
      </If>
    </View>
  );
}

function Failures(props: { failures: BoardSyncFailure[] }) {
  const retrying = (id: string) => boardStore.syncRetrying()[id] === true;
  return (
    <If when={props.failures.length > 0}>
      <View testID="board-sync-failures" style={{ flexDirection: "column", gap: space.sm }}>
        <Text style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground, flexShrink: 1, minWidth: 0 }}>
          {t("board.sync.failuresTitle", { count: props.failures.length })}
        </Text>
        <Each of={props.failures} key={(failure) => failure.delivery}>
          {(failure) => (
            <View
              testID={`board-sync-failure-${failure().delivery}`}
              style={{
                flexDirection: boardViewMobile() ? "column" : "row",
                alignItems: boardViewMobile() ? "stretch" : "center",
                gap: space.sm,
                paddingVertical: space.sm,
                borderBottomWidth: 1,
                borderBottomColor: color.border,
              }}
            >
              <View
                style={
                  boardViewMobile()
                    ? { flexDirection: "column", gap: space.xxs, minWidth: 0 }
                    : { flexDirection: "row", alignItems: "center", gap: space.sm, flex: 1, minWidth: 0 }
                }
              >
                <Text
                  testID={`board-sync-failure-message-${failure().delivery}`}
                  style={{
                    fontFamily: font.mono,
                    fontSize: typeScale.sm,
                    color: color.foreground,
                    minWidth: boardViewMobile() ? 0 : column.filter,
                    flexShrink: 1,
                  }}
                >
                  #{failure().message}
                </Text>
                <Text style={{ flex: boardViewMobile() ? undefined : 1, minWidth: 0, flexShrink: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {boardThreadRefLabel(failure().target)}
                </Text>
                <Text
                  testID={`board-sync-failure-error-${failure().delivery}`}
                  style={{
                    minWidth: 0,
                    // Desktop keeps the baseline's intrinsic error width; on a
                    // phone the explanation wraps inside the card instead.
                    flexShrink: boardViewMobile() ? 1 : 0,
                    fontSize: typeScale.sm,
                    color: color.destructive,
                  }}
                >
                  {boardProviderErrorLine(failure().error)}
                </Text>
              </View>
              <View style={{ flexDirection: "row", justifyContent: boardViewMobile() ? "flex-end" : "flex-start", flexShrink: 0 }}>
                <Button
                  testID={`board-sync-failure-retry-${failure().delivery}`}
                  variant="outline"
                  size="default"
                  label={retrying(failure().delivery) ? t("board.sync.requeueing") : t("board.sync.retry")}
                  loading={retrying(failure().delivery)}
                  accessibilityLabel={t("board.sync.retryOutboxFailureA11y", { id: failure().message })}
                  onPress={() => void boardStore.retryOutbox(failure().delivery)}
                  style={touchStyle(boardViewMobile())}
                />
              </View>
            </View>
          )}
        </Each>
      </View>
    </If>
  );
}

function InboxSheet(props: { data: BoardSyncData }) {
  const key = () => syncInboxSheet.key();
  const items = () => props.data.dead.filter((item) => !key() || item.key === key());
  const close = () => {
    syncInboxSheet.hide();
    boardStore.syncInboxKey.set("");
  };
  return (
    <Sheet
      testID="board-sync-inbox-sheet"
      open={key() !== null}
      side="right"
      title={t("board.sync.inboxTitle", { platform: boardPlatformLabel(key() ?? "") })}
      description={t("board.sync.inboxDescription")}
      onOpenChange={(open) => {
        if (open) return;
        close();
      }}
      footer={
        <Button
          size="field"
          label={t("common.close")}
          accessibilityLabel={t("board.sync.closeInboxA11y")}
          onPress={close}
          style={touchStyle(boardViewMobile())}
        />
      }
    >
      <ScrollArea maxHeight={overlayHeight.full}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <If when={items().length === 0}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.sync.inboxEmpty")}</Text>
          </If>
          <Each of={items()} key={(item) => item.id}>
            {(item) => (
              <View style={{ flexDirection: "column", gap: space.xxs, paddingVertical: space.sm, borderBottomWidth: 1, borderBottomColor: color.border }}>
                <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{boardEventRefLabel(item().dedupe ?? item().id)}</Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("board.sync.inboxLine", { attempts: item().attempts, error: boardProviderErrorLine(item().lastError) })}
                </Text>
              </View>
            )}
          </Each>
        </View>
      </ScrollArea>
    </Sheet>
  );
}

/** The tenant's board.sync.enabled switch (issue #197 P1-5). The read status
 * is the authority; the UI flips optimistically, confirms before stopping, and
 * the store restores the previous face if the write is refused. The switch is
 * also the way back from the sync_disabled face. */
function SyncEnabledSwitch() {
  const known = () =>
    boardStore.sync()?.status.syncEnabled ??
    (boardStore.syncPhase() === "disabled" ? false : undefined);
  const enabled = () => known() === true;
  const busy = () => boardStore.syncSwitchBusy();
  const error = () => boardStore.syncSwitchError();
  return (
    <If when={boardStore.canSwitchSync() && known() !== undefined}>
      <View
        testID="board-sync-switch-row"
        style={{ flexDirection: "column", gap: space.xxs, paddingBottom: space.sm }}
      >
        <Switch
          testID="board-sync-enabled-switch"
          checked={enabled()}
          disabled={busy()}
          label={`${t("board.sync.switch.label")}：${enabled() ? t("board.sync.entry.enabled") : t("board.sync.entry.disabled")}`}
          first
          onChange={(checked) => {
            if (!checked) {
              syncSwitchConfirmSheet.show();
              return;
            }
            void boardStore.setSyncEnabled(true);
          }}
        />
        <If when={busy()}>
          <Text testID="board-sync-switch-busy" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("board.sync.switch.saving")}
          </Text>
        </If>
      </View>
      <If when={error() !== null}>
        <StateNote
          testID="board-sync-switch-error"
          tone="warning"
          icon="alert"
          text={t("board.sync.switch.failed", { message: error()?.message ?? "" })}
        />
      </If>
      <AlertDialog
        testID="board-sync-disable-dialog"
        size="field"
        open={syncSwitchConfirmSheet.open()}
        title={t("board.sync.switch.disableTitle")}
        description={t("board.sync.switch.disableDescription")}
        confirmLabel={t("board.sync.switch.disableConfirm")}
        cancelLabel={t("board.sync.switch.disableCancel")}
        destructive
        onCancel={() => syncSwitchConfirmSheet.hide()}
        onConfirm={() => {
          syncSwitchConfirmSheet.hide();
          void boardStore.setSyncEnabled(false);
        }}
      />
    </If>
  );
}

function SyncSkeleton() {
  return (
    <View testID="board-sync-skeleton" style={{ flexDirection: "column", gap: space.md }}>
      <View style={{ flexDirection: "row", gap: space.md }}>
        <Skeleton width={120} height={20} accessibilityLabel={t("board.common.loading")} />
        <Skeleton width={90} height={20} accessibilityLabel={t("board.common.loading")} />
        <Skeleton width={110} height={20} accessibilityLabel={t("board.common.loading")} />
      </View>
      <Each of={[0, 1]} key={(index) => index}>
        {(index) => (
          <Card style={{ padding: space.lg, flexDirection: "column", gap: space.md }}>
            <Skeleton width="32%" height={16} accessibilityLabel={t("board.common.loading")} />
            <Skeleton width="62%" height={10} accessibilityLabel={t("board.common.loading")} />
            <Skeleton width="48%" height={10} accessibilityLabel={t("board.common.loading")} />
          </Card>
        )}
      </Each>
    </View>
  );
}

export function BoardSyncStatus(props: { facts?: BoardSyncFacts } = {}) {
  // The sync panel's one visible state: permission / loading / error /
  // disabled / empty / ready / stale / switch busies.
  const facts = (): BoardSyncFacts => {
    const data = boardStore.sync();
    return {
      canManage: boardStore.canManage(),
      phase: boardStore.syncPhase(),
      hasData: data !== null,
      entryCount: data?.entries.length ?? 0,
      statusKeyCount: data?.status.keys.length ?? 0,
      stale: boardStore.syncStale(),
      switchBusy: boardStore.syncSwitchBusy(),
      switchError: boardStore.syncSwitchError() !== null,
    };
  };
  const port: WeightPort = {
    retry: () => void boardStore.loadSync(),
    "retry-dead": () => void boardStore.retryAllDead(),
    "retry-outbox": () => {},
    "retry-inbox": () => {},
    "open-inbox": () => {},
    "toggle-switch": (effect) => void boardStore.setSyncEnabled(effect.detail === "enable"),
  };
  const controller = createDerivedWeightController<BoardSyncState, BoardSyncEvent>(
    syncMachine,
    () => boardSyncStateOf(props.facts ?? facts()),
    port,
  );
  return (
    <If
      when={controller.state() === "permission"}
      else={<SyncContent controller={controller} />}
    >
      <View testID="board-sync-permission" style={{ flex: 1, alignItems: "center", justifyContent: "center", paddingTop: space["2xl"] }}>
        <BoardPermission capability={t("board.permission.manageBoard")} capabilityKey="board.manage" />
      </View>
    </If>
  );
}

function SyncContent(props: { controller: { state: () => BoardSyncState; dispatch: (event: BoardSyncEvent) => unknown } }) {
  const phase = () => boardStore.syncPhase();
  const data = () => boardStore.sync();
  const error = () => boardStore.syncError();
  const stale = () => boardStore.syncStale();
  const state = () => props.controller.state();
  const dispatch = (event: BoardSyncEvent) => {
    props.controller.dispatch(event);
  };
  return (
    <WeightRoot testID="board-sync-weight" title="BoardSync" state={state()}>
    <View testID="board-sync" style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <SyncEnabledSwitch />
      <If when={state() === "permission"}>
        <View testID="board-sync-server-permission" style={{ flex: 1, alignItems: "center", justifyContent: "center", paddingTop: space["2xl"] }}>
          <BoardPermission capability={t("board.permission.manageBoard")} capabilityKey="board.manage" />
        </View>
      </If>
      <If when={state() === "loading"}>
        <SyncSkeleton />
      </If>
      <If when={state() === "error"}>
        <PageError
          testID="board-sync-error"
          title={boardFailureCopy(error() ?? { kind: "network", message: t("board.failure.message.readFailed") }, "read").title}
          message={t("board.sync.errorKeep", { description: boardFailureCopy(error() ?? { kind: "network", message: t("board.failure.message.readFailed") }, "read").description })}
          requestId={error()?.requestId}
          requestLabel={t("board.common.requestIdLabel")}
          retryLabel={t("board.common.retry")}
          retryA11y={t("board.sync.retryA11y")}
          buttonSize="field"
          mobile={boardViewMobile()}
          onRetry={() => dispatch({ type: "retry" })}
        />
      </If>
      <If when={state() === "disabled"}>
        <PageEmpty
          testID="board-sync-disabled"
          icon="layers"
          title={t("board.sync.disabledTitle")}
          description={t("board.sync.disabledDescription")}
          primaryLabel={t("board.sync.backQueue")}
          buttonSize="field"
          mobile={boardViewMobile()}
          onPrimary={() => boardViewNavigate({ kind: "view", view: "queue" })}
        />
      </If>
      <If when={state() === "empty" || state() === "ready" || state() === "stale" || state() === "switch-busy" || state() === "switch-error"}>
        <If when={state() === "stale"}>
          <StateNote testID="board-sync-stale" tone="warning" icon="refresh" text={t("board.sync.stale")} />
        </If>
        <If when={state() === "empty"}>
          <PageEmpty
            testID="board-sync-empty"
            icon="layers"
            title={data()!.status.syncEnabled === false ? t("board.sync.emptyTitleOff") : t("board.sync.emptyTitle")}
            description={
              data()!.status.syncEnabled === false
                ? t("board.sync.emptyDescriptionOff")
                : t("board.sync.emptyDescription")
            }
            primaryLabel={t("board.sync.backQueue")}
            buttonSize="field"
            mobile={boardViewMobile()}
            onPrimary={() => boardViewNavigate({ kind: "view", view: "queue" })}
          />
        </If>
        <If when={state() === "ready" || state() === "stale" || state() === "switch-busy" || state() === "switch-error"}>
          <ScrollArea testID="board-sync-scroll" style={{ flex: 1, minHeight: 0 }}>
            <View style={{ flexDirection: "column", gap: space.lg, paddingBottom: space.xl }}>
              <HealthSummary data={data()!} />
              <Each of={data()!.status.keys.length ? data()!.status.keys : data()!.entries} key={(entry) => entry.key}>
                {(entry) => <EntryCard entry={entry()} data={data()!} />}
              </Each>
              <DeadLetters data={data()!} />
              <Failures failures={data()!.failures} />
            </View>
          </ScrollArea>
        </If>
      </If>
      <InboxSheet
        data={
          data() ?? {
            entries: [],
            status: { keys: [], outbox: { pending: 0, leased: 0, done: 0, dead: 0 } },
            dead: [],
            failures: [],
            credentials: {},
            credentialsKnown: false,
          }
        }
      />
    </View>
    </WeightRoot>
  );
}
