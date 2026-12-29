// The workspace's right pane: the open session's running facts (change
// keel-harness-shell, C6 — the pane that `web/App.tsx` used to stand in for
// with a bare status capsule).
//
// What it shows, and where each fact comes from:
//
//   · the run state       `conversationState(store.conversation())` — the same
//                         vocabulary the header's badge uses, one word;
//   · the model           the session's own selection, else the tenant default
//                         (`selectionDisplay`: the display name, never the raw
//                         wire identity);
//   · the reasoning level that selection's level, in the pickers' words;
//   · the usage           the open view's run summaries added up;
//   · the tool calls      every work segment's tool calls, counted;
//   · the plugins         the assembled extension surface, once it is loaded
//                         (the pane asks for it when it opens).
//
// A row without a fact is not drawn: the pane never prints a placeholder for
// something it cannot read. With no session open it is an honest empty state,
// never an empty panel.
//
// NSH components run once: every reactive read sits in a getter the JSX calls
// (or in an `<If>`), never in a body-level local.
import { Clipboard, cleanup, effect, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { tCount } from "../ui/locale";
import { store } from "../data/store";
import { formatTokens, reasoningLabel, selectionDisplay } from "../data/wire";
import {
  Alert,
  Badge,
  Button,
  IconButton,
  ScrollArea,
  Skeleton,
  color,
  font,
  lineHeight,
  space,
  typeScale,
  weight,
  type BadgeVariant,
  radius,
  corners,
  rowHeight,
  box,
} from "../ui/kit";
import {
  conversationState,
  queueDetailText,
  runStateText,
  runStateTone,
  type RunState,
  type RunTone,
} from "../ui/run-state";
import { exportAvailable, exportSummary, sessionQueryAccess } from "../data/session-query";
import {
  deliverablesAccess,
  deliverableSize,
  shortDeliverableHash,
  type DeliverablePreview,
} from "../data/deliverables";
import type { DeliverableView } from "../data/contract";
import { createDerivedWeightController } from "../weights/workspace-nav/runtime";
import { SessionStatusPaneFace } from "../weights/workspace-nav/faces";
import {
  machine as statusPaneMachine,
  statusPaneStateOf,
  type DeliverablesPhase,
  type PluginsPhase,
  type StatusPaneFacts,
} from "../weights/workspace-nav/session-status-pane.machine";
import type { WeightPort } from "../weights/types";

// The pane's visible phase is the SessionStatusPaneMachine's (#717); the pane's
// controller derives it from live facts (active session, plugin/deliverables
// reads, preview). Only the active-session change (`session-activated`) asks
// for the plugin/deliverables reads, so facts syncing never refetches in a loop.
const statusPanePort: WeightPort = {
  "load-plugins": (effect) => {
    // A plugin retry is an explicit refresh; the initial load runs once per
    // active session (see session-activated).
    if (store.mode() !== "http") return;
    if (effect.detail === "retry") {
      void store.loadPlugins();
      return;
    }
    if (!store.plugins() && !store.pluginsLoading()) void store.loadPlugins();
  },
  "ensure-deliverables": (effect) => {
    const sessionId = String(effect.detail ?? store.activeId() ?? "");
    if (sessionId && deliverablesAccess.available() && store.mode() === "http") deliverablesAccess.ensure(sessionId);
  },
  "refresh-deliverables": (effect) => {
    const sessionId = String(effect.detail ?? store.activeId() ?? "");
    if (sessionId && deliverablesAccess.available() && store.mode() === "http") void deliverablesAccess.refresh(sessionId);
  },
  "open-preview": (effect) => {
    const path = String(effect.detail ?? "");
    const row = deliverablesAccess.rows().find((item) => item.path === path);
    if (row) void deliverablesAccess.openPreview(row);
  },
  "close-preview": () => deliverablesAccess.closePreview(),
};
const statusPaneFacts = (): StatusPaneFacts => ({
  activeSessionId: store.activeId(),
  pluginsPhase: pluginsPhaseOf(),
  deliverablesPhase: deliverablesPhaseOf(),
  previewOpen: deliverablesAccess.preview() !== null,
});
const statusPaneController = createDerivedWeightController(statusPaneMachine, () => statusPaneStateOf(statusPaneFacts()), statusPanePort);
const pluginsPhaseOf = (): PluginsPhase => {
  if (store.pluginsError() !== null) return store.pluginsErrorStatus() === 403 ? "denied" : "error";
  if (store.pluginsLoading() && !store.plugins()) return "loading";
  if (store.plugins()) return "ready";
  return "idle";
};
const deliverablesPhaseOf = (): DeliverablesPhase => {
  if (!deliverablesAccess.available()) return "unavailable";
  const own = deliverablesAccess.phase();
  return own === "permission" ? "denied" : own === "loading" ? "loading" : own === "empty" ? "empty" : own === "error" ? "error" : "ready";
};
const statusPanePhase = () => statusPaneController.state();

const stateBadge: Record<RunTone, BadgeVariant> = {
  neutral: "secondary",
  brand: "info",
  warning: "warning",
  danger: "destructive",
};

/** The header's state: a 202 queue admission wins over the conversation
 * projection, which has no queue fact and would otherwise say 就绪 while the
 * run waits in line. */
const headerState = (): RunState => (store.activeQueue() ? "queued" : conversationState(store.conversation()));
const headerStateLabel = (): string => {
  const queue = store.activeQueue();
  return queue ? queueDetailText(queue) : runStateText(headerState());
};

/** The connection in the reader's words. */
const connectionLabel = (status: string): string => {
  switch (status) {
    case "open":
      return t("status.conn.open");
    case "connecting":
      return t("status.conn.connecting");
    case "reconnecting":
      return t("status.conn.reconnecting");
    default:
      return t("status.conn.closed");
  }
};

/** One fact: its name above its value. The name is the quiet line, but it is
 * still read at 1× on a wide screen — 12px is the UI floor (10px CJK ink
 * smears), while the value keeps its 1.5 line height because it wraps. */
function StatusFact(props: { label: string; value: string }) {
  return (
    <View style={{ gap: space.xxs }}>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.label}</Text>
      <Text
        style={{
          fontSize: typeScale.sm,
          lineHeight: Math.round(typeScale.sm * lineHeight.normal),
          color: color.foreground,
          userSelect: "text",
        }}
      >
        {props.value}
      </Text>
    </View>
  );
}

/** The open session's model: the session's own input fact wins over the tenant
 * default, the way the header's chip reads it. */
const effectiveSelection = () => store.sessionSelection() ?? store.tenantSelection();

/** Tokens in/out, added across the open view's runs; `null` while no run has
 * reported usage. */
const usageTotals = () => {
  const turns = store.conversation()?.turns ?? [];
  let tokensIn = 0;
  let tokensOut = 0;
  let runs = 0;
  for (const turn of turns) {
    const summary = turn.runSummary;
    if (!summary) continue;
    tokensIn += summary.tokensIn;
    tokensOut += summary.tokensOut;
    runs += 1;
  }
  return runs > 0 ? { tokensIn, tokensOut } : null;
};

/** Tool calls across every work segment of the open view. */
const toolCallCount = () => {
  const turns = store.conversation()?.turns ?? [];
  let count = 0;
  for (const turn of turns) {
    for (const segment of turn.workSegments) count += segment.toolCalls.length;
  }
  return count;
};

/** One manifest row: the path, the size/hash the manifest records, and a press
 * that opens the row's bounded preview. The preview link is the server's own
 * `/file-preview` URL (the row carries it), never a client-composed path. */
function DeliverableRow(props: { row: DeliverableView; onOpen: () => void }) {
  const row = () => props.row;
  return (
    <View
      testID={`deliverable-row-${row().path}`}
      role="button"
      focusable
      onPress={props.onOpen}
      accessibilityLabel={t("deliverable.previewA11y", { path: row().path })}
      hoverStyle={{ backgroundColor: color.hover }}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.sm,
        minHeight: box.row,
        paddingVertical: space.xxs,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
      }}
    >
      <Text
        style={{
          flex: 1,
          minWidth: 0,
          fontFamily: font.mono,
          fontSize: typeScale.key,
          color: color.foreground,
          numberOfLines: 1,
          textOverflow: "ellipsis",
        }}
      >
        {row().path}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{deliverableSize(row().size)}</Text>
      <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>
        {shortDeliverableHash(row().hash)}
      </Text>
    </View>
  );
}

/** The open preview: the manifest's current bytes, whether they still match the
 * row's hash, and the server's preview link (copyable). */
function DeliverablePreviewCard(props: { preview: DeliverablePreview; onClose: () => void }) {
  const preview = () => props.preview;
  const matchLabel = () =>
    preview().matches === null
      ? t("deliverable.match.unknown")
      : preview().matches
        ? t("deliverable.match.same")
        : t("deliverable.match.changed");
  return (
    <View
      testID="deliverable-preview"
      style={{
        flexDirection: "column",
        gap: space.xs,
        padding: space.md,
        borderRadius: radius.md, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
        backgroundColor: color.card,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Text style={{ flex: 1, minWidth: 0, fontFamily: font.mono, fontSize: typeScale.key, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {preview().row.path}
        </Text>
        <Button variant="ghost" size="sm" label={t("deliverable.close")} accessibilityLabel={t("deliverable.closeA11y")} onPress={props.onClose} />
      </View>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {deliverableSize(preview().view.size)} · {shortDeliverableHash(preview().view.hash)} · {matchLabel()}
      </Text>
      <Text
        testID="deliverable-preview-content"
        style={{
          fontFamily: font.mono,
          fontSize: typeScale.key,
          lineHeight: Math.round(typeScale.key * lineHeight.normal),
          color: color.foreground,
          userSelect: "text",
          numberOfLines: 40,
          textOverflow: "ellipsis",
        }}
      >
        {preview().view.content}
      </Text>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Button
          testID="deliverable-copy-link"
          variant="outline"
          size="sm"
          icon="copy"
          label={t("deliverable.copyLink")}
          onPress={() => {
            void Clipboard.writeText(preview().row.previewUrl).then(
              () => store.flash({ tone: "success", text: t("deliverable.copied") }),
              () => store.flash({ tone: "danger", text: t("deliverable.clipboardUnavailable") }),
            );
          }}
        />
        <Text style={{ flex: 1, minWidth: 0, fontFamily: font.mono, fontSize: typeScale["2xs"], color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {preview().row.previewUrl}
        </Text>
      </View>
    </View>
  );
}

/** The workspace-changes / deliverables section: the session manifest's rows,
 * five states, and one bounded preview at a time. */
function DeliverablesSection(props: { phase: () => string }) {
  const rows = () => deliverablesAccess.rows();
  const phase = (): "loading" | "denied" | "error" | "empty" | "ready" => {
    const machinePhase = props.phase();
    if (machinePhase === "deliverables-loading") return "loading";
    if (machinePhase === "deliverables-denied") return "denied";
    if (machinePhase === "deliverables-error") return "error";
    if (machinePhase === "deliverables-empty") return "empty";
    if (machinePhase === "preview-open" || machinePhase === "ready" || machinePhase === "plugins-loading" || machinePhase === "plugins-denied" || machinePhase === "plugins-error") return "ready";
    const own = deliverablesAccess.phase();
    return own === "permission" ? "denied" : own === "loading" ? "loading" : own === "empty" ? "empty" : own === "error" ? "error" : "ready";
  };
  return (
    <View testID="deliverables-section" style={{ flexDirection: "column", gap: space.sm }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          {t("deliverable.section")}
        </Text>
        <If when={rows().length > 0}>
          <Text testID="deliverables-count" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {tCount("deliverable.count", "deliverable.countOne", rows().length)}
          </Text>
        </If>
        <Button
          testID="deliverables-refresh"
          variant="ghost"
          size="sm"
          icon="refresh"
          label={t("deliverable.refresh")}
          accessibilityLabel={t("deliverable.refresh")}
          onPress={() => statusPaneController.dispatch({ type: "refresh-deliverables" })}
        />
      </View>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {t("deliverable.note")}
      </Text>
      <If when={phase() === "loading"}>
        <Skeleton testID="deliverables-loading" lines={3} accessibilityLabel={t("deliverable.loading")} />
      </If>
      <If when={phase() === "denied"}>
        <Alert
          testID="deliverables-permission"
          variant="destructive"
          icon="lock"
          title={t("deliverable.permissionTitle")}
          description={deliverablesAccess.error()?.message ?? ""}
        />
      </If>
      <If when={phase() === "error"}>
        <Alert
          testID="deliverables-error"
          variant="destructive"
          icon="alert"
          title={t("deliverable.errorTitle")}
          description={deliverablesAccess.error()?.message ?? ""}
          action={
            <Button
              variant="outline"
              size="sm"
              label={t("deliverable.retry")}
              onPress={() => {
                const sessionId = store.activeId();
                if (sessionId) void deliverablesAccess.refresh(sessionId);
              }}
            />
          }
        />
      </If>
      <If when={phase() === "empty"}>
        <Text testID="deliverables-empty" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("deliverable.empty")}
        </Text>
      </If>
      <If when={phase() === "ready"}>
        <View testID="deliverables-list" style={{ flexDirection: "column" }}>
          <Each of={rows()} key={(row) => row.path}>
            {(row) => <DeliverableRow row={row()} onOpen={() => statusPaneController.dispatch({ type: "preview-open", path: row().path })} />}
          </Each>
        </View>
      </If>
      <If when={deliverablesAccess.hasMore()}>
        <Button
          testID="deliverables-more"
          variant="outline"
          size="sm"
          label={t("deliverable.more")}
          onPress={() => void deliverablesAccess.more()}
        />
      </If>
      <If when={deliverablesAccess.previewLoading() !== null}>
        <Text testID="deliverable-preview-loading" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("deliverable.previewLoading")}
        </Text>
      </If>
      <If when={deliverablesAccess.previewError() !== null}>
        <Alert
          testID="deliverable-preview-error"
          variant="destructive"
          icon="alert"
          title={t("deliverable.previewErrorTitle")}
          description={deliverablesAccess.previewError()?.message ?? ""}
        />
      </If>
      <If when={deliverablesAccess.preview() !== null}>
        <DeliverablePreviewCard
          preview={deliverablesAccess.preview()!}
          onClose={() => statusPaneController.dispatch({ type: "preview-close" })}
        />
      </If>
    </View>
  );
}

export function SessionStatusPane() {
  // The reads follow the active session: one `session-activated` dispatch per
  // session id asks the machine's port for the plugin surface and the
  // deliverables page. The machine emits `load-plugins`/`ensure-deliverables`
  // only on this event, never on every facts sync (no refetch loop).
  effect(() => {
    const sessionId = store.activeId();
    if (store.mode() !== "http" || !sessionId) return;
    const timer = setTimeout(() => {
      statusPaneController.dispatch({ type: "session-activated", sessionId });
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  // Every render branch below reads the machine's derived state from live
  // facts (`statusPaneController.state()`).
  const phase = () => statusPanePhase();

  return (
    <View
      testID="session-status-pane"
      style={{ flex: 1, minHeight: 0, flexDirection: "column" }}
    >
      <SessionStatusPaneFace
        facts={statusPaneFacts}
        markerOnly
        onRetry={() => statusPaneController.dispatch({ type: "plugins-retry" })}
        onRefreshDeliverables={() => statusPaneController.dispatch({ type: "refresh-deliverables" })}
      />
      <View
        style={{
          flexShrink: 0,
          gap: space.xs,
          paddingHorizontal: space.xl,
          paddingVertical: space.lg,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
        }}
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Text
            style={{
              flex: 1,
              fontSize: typeScale.base,
              fontWeight: weight.semibold,
              color: color.foreground,
            }}
          >
            {t("status.title")}
          </Text>
          <If when={!!store.activeId() && exportAvailable()}>
            <IconButton
              testID="session-export"
              icon="download"
              label={t("status.export")}
              onPress={async () => {
                const sessionId = store.activeId();
                if (!sessionId) return;
                try {
                  const { view, jsonl } = await sessionQueryAccess.exportSession(sessionId);
                  if (jsonl) await Clipboard.writeText(jsonl);
                  store.flash({ tone: view.messages?.length ? "success" : "info", text: exportSummary(view) });
                } catch (error) {
                  const message = error instanceof Error ? error.message : String(error);
                  store.flash({ tone: "danger", text: t("status.exportFailed", { message }) });
                }
              }}
            />
          </If>
          <If when={!!store.activeId()}>
            <Badge
              testID="session-status-state"
              variant={stateBadge[runStateTone[headerState()]]}
              label={headerStateLabel()}
            />
          </If>
        </View>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("status.subtitle")}
        </Text>
      </View>

      <ScrollArea
        style={{ flex: 1, minHeight: 0 }}
        contentStyle={{ flexDirection: "column", padding: space.xl, gap: space.xl }}
        accessibilityLabel={t("status.detailA11y")}
      >
        <If
          when={!!store.activeId()}
          else={
            <View style={{ gap: space.xs }}>
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                {t("status.empty.title")}
              </Text>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.mutedForeground,
                }}
              >
                {t("status.empty.description")}
              </Text>
            </View>
          }
        >
          <If when={!!effectiveSelection()}>
            <StatusFact label={t("status.fact.model")} value={selectionDisplay(effectiveSelection())} />
          </If>
          <If when={!!effectiveSelection()?.reasoningLevel}>
            <StatusFact
              label={t("status.fact.reasoning")}
              value={reasoningLabel(effectiveSelection()?.reasoningLevel)}
            />
          </If>
          <StatusFact
            label={t("status.fact.connection")}
            value={connectionLabel(store.connection().status)}
          />
          <If when={usageTotals() !== null}>
            <StatusFact
              label={t("status.fact.usage")}
              value={t("status.usage.value", {
                input: formatTokens(usageTotals()?.tokensIn ?? 0),
                output: formatTokens(usageTotals()?.tokensOut ?? 0),
              })}
            />
          </If>
          <If when={toolCallCount() > 0}>
            <StatusFact label={t("status.fact.tools")} value={tCount("status.tools.value", "status.tools.valueOne", toolCallCount())} />
          </If>
          <If when={phase() === "plugins-loading"}>
            <Skeleton testID="session-status-plugins-loading" lines={2} accessibilityLabel={t("status.plugins.loading")} />
          </If>
          {/* The error owns the row whenever the last read failed, even if an
              earlier read left a cache: a stale count would suppress the 403
              explanation or the 503 retry. The store clears plugins() with the
              failure too, so this and the count never disagree. */}
          <If when={phase() === "plugins-denied" || phase() === "plugins-error"}>
            <Alert
              testID="session-status-plugins-error"
              variant={phase() === "plugins-denied" ? "destructive" : "default"}
              icon={phase() === "plugins-denied" ? "lock" : "alert"}
              title={phase() === "plugins-denied" ? t("status.plugins.deniedTitle") : t("status.plugins.errorTitle")}
              description={
                phase() === "plugins-denied"
                  ? t("status.plugins.deniedDescription")
                  : t("status.plugins.errorDescription")
              }
              action={
                phase() === "plugins-denied" ? undefined : (
                  <Button
                    testID="session-status-plugins-retry"
                    variant="outline"
                    size="sm"
                    label={t("status.plugins.retry")}
                    onPress={() => statusPaneController.dispatch({ type: "plugins-retry" })}
                  />
                )
              }
            />
          </If>
          <If when={phase() !== "plugins-loading" && phase() !== "plugins-denied" && phase() !== "plugins-error" && !!store.plugins()}>
            <StatusFact
              label={t("status.fact.plugins")}
              value={t("status.plugins.combined", {
                plugins: tCount(
                  "status.plugins.pluginCount",
                  "status.plugins.pluginCountOne",
                  (store.plugins()?.plugins ?? []).length,
                ),
                tools: tCount(
                  "status.plugins.toolCount",
                  "status.plugins.toolCountOne",
                  (store.plugins()?.tools ?? []).length,
                ),
              })}
            />
          </If>
        </If>
        <If when={!!store.activeId() && deliverablesAccess.available()}>
          <DeliverablesSection phase={phase} />
        </If>
      </ScrollArea>
    </View>
  );
}
