// The conversation's rows: user inputs, assistant work segments (thinking,
// grouped tool cards, Markdown), run summaries, compaction dividers,
// attachments and the approval card. Every row is a pure function of a
// `TurnView` / `DecisionView`; state that survives cell recycling lives in
// module signals keyed by turn/segment id.
//
// Every row is built from the kit (`web/src/ui/kit`): Card for a block, the
// Collapsible trigger for a fold's handle, Badge for a state token, Separator
// for the stream's rules, Button (ghost) for the turn's own actions, Button
// decision actions for approvals. No numeric font size, radius or z-index is written
// here — `typeScale` / `radius` / `iconSize` / `space` carry them, which is
// what the migration gate (`scripts/kit-imports.mjs` + review) reads for.
//
// Tool families are *derived* from the tool's own name (`./tool-families`):
// `ToolCallView` is a frozen contract with no family field, so the words and
// the counts the summary line says them with live in that pure module.
import { Clipboard, cleanup, effect, type JSX, keymap, lifecycle, platform, reduceMotion, signal, Text, View, windowSize } from "nsh";
import { TextView } from "nsh/base";
import { t } from "nsh/i18n";
import { isMobile } from "./books/common";
import type {
  AttachmentRef,
  DecisionView,
  InputView,
  QueueItemView,
  RunSummary,
  ToolCallView,
  TurnStatus,
  TurnView,
  WorkSegment,
} from "../data/contract";
import { contentTextOf } from "../data/mcp-apps";
import { displayNameOf, formatDuration, formatTime, formatTokens, preview } from "../data/wire";
import { store } from "../data/store";
import { Icon, type IconName } from "../ui/icons";
import { turnErrorCopy } from "../ui/turn-error";
import { fitCells, wrapCells } from "../ui/text";
import {
  Avatar,
  Badge,
  Button,
  Card,
  Collapsible,
  CollapsibleTrigger,
  Empty,
  EmptyContent,
  IconButton,
  Input,
  Separator,
  Spinner,
  alpha,
  color,
  disabledOpacity,
  focusRingInset,
  font,
  iconSize,
  lineHeight,
  motion,
  radius,
  row,
  space,
  typeScale,
  weight,
  type BadgeVariant,
  box,
  column,
  corners,
  rowHeight,
  workshop,
  touchTarget,
  touchTargetStyle,
} from "../ui/kit";
import { McpAppSlot } from "../surfaces/mcp-app";
import { currentPluginTarget } from "../plugins/forms";
import { PluginMessagePartSlot, PluginToolRendererEntry, PluginToolRendererSlot, hasPluginToolRenderer } from "../plugins/slots";
import { AttachmentRow, uniqueAttachments } from "./attachment-row";
import { MessageResponse } from "./message-markdown";
import { oarAccess } from "../data/oar";
import { taskPanelAccess } from "../data/tasks";
import {
  FAMILY_ICON,
  familyDetail,
  familyLabel,
  groupToolCalls,
  summarizeCalls,
  toolTone,
  type ToolFamily,
} from "./tool-families";

const expandedTools = signal<Record<string, boolean>>({});
const expandedThinking = signal<Record<string, boolean>>({});
const expandedToolsDetails = signal<Record<string, boolean>>({});
const expandedFamilies = signal<Record<string, boolean>>({});
const expandedSegments = signal<Record<string, boolean>>({});
/** Which failure's 详情 fold is open (keyed by turn, `session` for a send that
 * never reached the ledger). Closed by default: the summary is the product
 * sentence, the provider's raw words are one press away. */
const expandedTurnErrors = signal<Record<string, boolean>>({});
/** The terminal approval cursor, keyed by decision id. */
const approvalCursor = signal<Record<string, number>>({});
/** Which copy control just copied (its short "已复制" confirmation). */
const copiedKey = signal<string | null>(null);
/** The turn the pointer is over: its action line becomes fully visible (C3). */
const hoveredTurn = signal<string | null>(null);
let copiedTimer: number | undefined;

const toggle = (mapSignal: typeof expandedTools, key: string, fallback = false) => {
  const map = mapSignal();
  const next = { ...map };
  next[key] = !(map[key] ?? fallback);
  mapSignal.set(next);
};

const isOpen = (map: Record<string, boolean>, key: string, fallback: boolean) =>
  map[key] ?? fallback;

const statusLabel = (status: TurnStatus): string =>
  status === "completed"
    ? t("conversation.status.completed")
    : status === "running" || status === "settling"
      ? t("runState.running")
      : status === "interrupted"
        ? t("runState.stopped")
        : t("runState.failed");

/** A run state's tint family, as the kit's one status token. */
const statusVariant = (status: TurnStatus): BadgeVariant =>
  status === "completed"
    ? "success"
    : status === "running" || status === "settling"
      ? "info"
      : status === "failed"
        ? "destructive"
        : "secondary";

/** The state's tint as a dot: the kit's Badge carries one tint per variant and
 * an empty badge renders exactly that face (`label` absent). Keeps the run line
 * readable at a glance without a second dot language. */
function ToneDot(props: { variant: BadgeVariant }) {
  return (
    <Badge
      variant={props.variant}
      style={{ width: space.md, height: space.md, paddingHorizontal: space.none }}
    />
  );
}

/** The guide states as the kit's own tokens: a landed guide is done, a queued
 * one waits, an inert one is quiet. */
const guideVariant = (state: "consumed" | "pending" | "inert"): BadgeVariant =>
  state === "consumed" ? "success" : state === "pending" ? "warning" : "ghost";

function UserInputRow(props: {
  turnId: string;
  sessionId: string;
  input: InputView;
  attachments?: AttachmentRef[];
  running?: boolean;
}) {
  const guideState = (): "consumed" | "pending" | "inert" =>
    props.input.consumed ? "consumed" : props.running ? "pending" : "inert";
  const guideLabel = () =>
    guideState() === "consumed"
      ? t("conversation.guide.consumed")
      : guideState() === "pending"
        ? t("conversation.guide.pending")
        : t("conversation.guide.inert");
  const rows = () => uniqueAttachments(props.attachments);
  return (
    <View style={{ alignItems: "flex-end", gap: space.sm, paddingVertical: space.sm }}>
      {rows().length ? (
        <View style={{ alignItems: "flex-end", gap: space.sm, maxWidth: "100%" }}>
          {rows().map((item, index) => (
            <AttachmentRow
              item={item}
              index={index}
              sessionId={props.sessionId}
              seq={props.input.seq}
            />
          ))}
        </View>
      ) : null}
      {/* The reader's words sit on a quiet, neutral wash—not another card or a
          jade surface. The answer stays the visual center of the conversation. */}
      <View
        style={{
          maxWidth: "86%",
          borderRadius: radius.xl,
          ...corners(),
          paddingHorizontal: space.xl,
          paddingVertical: space.md,
          gap: space.none,
          backgroundColor: color.muted,
        }}
      >
        <If
          when={platform.idiom === "terminal"}
          else={
            <TextView
              markdown={props.input.text}
              selectable
              styles={{
                root: {
                  fontSize: typeScale.base,
                  lineHeight: Math.round(typeScale.base * lineHeight.normal),
                  color: color.foreground,
                },
                paragraph: {
                  fontSize: typeScale.base,
                  lineHeight: Math.round(typeScale.base * lineHeight.normal),
                },
              }}
            />
          }
        >
          <Text
            style={{
              userSelect: "text",
              fontSize: typeScale.base,
              lineHeight: Math.round(typeScale.base * lineHeight.normal),
              color: color.foreground,
            }}
          >
            {props.input.text}
          </Text>
        </If>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <If when={props.input.delivery === "guide"}>
          <Badge variant={guideVariant(guideState())} icon="external" label={guideLabel()} />
        </If>
        <If when={!!props.input.downgraded}>
          <Badge variant="warning" icon="clock" label={t("conversation.guide.downgraded")} />
        </If>
      </View>
      {/* A user's own message is copyable text too (C3). */}
      <ActionLine turnId={props.turnId} time={props.input.createdAt}>
        <CopyPress id={`input-${props.input.requestId}`} text={props.input.text} />
      </ActionLine>
    </View>
  );
}

/** The last non-empty line of a thinking text — the one-line summary the
 * collapsed block shows while the model is still working (C11). */
function lastLineOf(text: string, max = 48): string {
  const lines = text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  const line = lines[lines.length - 1] ?? "";
  return line.length > max ? `${line.slice(0, max - 1)}…` : line;
}

/** The settled thinking span in whole seconds, as the reference's copy says it
 * (`chat.reasoning.durationSeconds`: 持续了 {seconds} 秒): 6.4s reads 6 秒. */
const thinkingSeconds = (durationMs: number | undefined): number | undefined =>
  durationMs === undefined ? undefined : Math.max(1, Math.round(durationMs / 1000));

/** Thinking is folded by default — streaming shows one live summary line,
 * once settled the fold is titled with how long it took (C11). The fold is the
 * kit's Collapsible, so the chevron is the component's own. */
export function ReasoningBlock(props: {
  turnId: string;
  segmentId: string;
  text: string;
  running: boolean;
  durationMs?: number;
}) {
  // One turn may hold several work segments (a guide starts a new one), each
  // with its own reasoning: the fold key must include the segment or opening
  // one expands all of them.
  const key = `${props.turnId}-thinking-${props.segmentId}`;
  const open = () => isOpen(expandedThinking(), key, false);
  const label = () => {
    // The reference's own words (`chat.reasoning.thinking` / `.thought` /
    // `.durationFewSeconds` / `.durationSeconds`, zh-CN.ts:5374-5377): a
    // Chinese surface never mixes "Thinking" / "Thought · 6.4s" in.
    if (props.running) {
      const line = lastLineOf(props.text);
      return line
        ? t("conversation.thinking.running", { line })
        : t("conversation.thinking.runningBare");
    }
    const seconds = thinkingSeconds(props.durationMs);
    return seconds === undefined
      ? t("conversation.thinking.unknown")
      : t("conversation.thinking.settled", { seconds });
  };
  return (
    <Collapsible
      open={open()}
      accessibilityLabel={t("conversation.thinking.a11y")}
      testID={`reasoning-${props.turnId}-${props.segmentId}`}
      content={
        <View style={{ flexDirection: "row", gap: space.sm, paddingLeft: space.xs }}>
          <View style={{ width: space.xxs, backgroundColor: color.border, borderRadius: radius.pill }} />
          <View style={{ flex: 1 }}>
            <If
              when={platform.idiom === "terminal"}
              else={<MessageResponse text={props.text} compact streaming={props.running} />}
            >
              <Text
                style={{
                  userSelect: "text",
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.relaxed),
                  color: color.mutedForeground,
                }}
              >
                {props.text}
              </Text>
            </If>
          </View>
        </View>
      }
    >
      <CollapsibleTrigger
        accessibilityLabel={t("conversation.thinking.a11y")}
        expanded={open()}
        focusStyle={focusRingInset()}
        onPress={() => toggle(expandedThinking, key, false)}
      >
        {props.running ? (
          <Spinner size={iconSize.xs} tint={color.mutedForeground} />
        ) : (
          <Icon name="brain" size={iconSize.sm} tint={color.mutedForeground} />
        )}
        <Text
          style={{
            flex: 1,
            numberOfLines: 1,
            fontSize: typeScale.sm,
            fontWeight: weight.medium,
            color: color.mutedForeground,
          }}
        >
          {label()}
        </Text>
      </CollapsibleTrigger>
    </Collapsible>
  );
}

/** The one assistant-text renderer: a committed segment's text and the live
 * streaming preview are the same component on the same path, so the moment the
 * preview is committed nothing re-flows, re-wraps or re-styles (C7). The only
 * difference is the streaming flag (parser mode + caret). The terminal keeps
 * its plain-text row: it is a text host, not the graphical Markdown surface. */
function AssistantText(props: { text: string; streaming: boolean }) {
  const termWidth = Math.max(20, Math.floor(windowSize().width / 8) - 6);
  return (
    <If
      when={platform.idiom === "terminal"}
      else={<MessageResponse text={props.text} streaming={props.streaming} />}
    >
      <Text
        style={{
          userSelect: "text",
          fontSize: typeScale.base,
          lineHeight: Math.round(typeScale.base * lineHeight.normal),
          numberOfLines: props.streaming ? 3 : undefined,
          color: color.foreground,
        }}
      >
        {props.streaming
          ? fitCells(props.text, termWidth * 2)
          : wrapCells(props.text, termWidth)}
      </Text>
    </If>
  );
}

/** `service=api · timeoutMs=2000` — a call's arguments as one readable line,
 * never raw JSON as the main view (C9). */
function formatArgs(value: unknown, max = 96): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return preview(value, max);
  if (typeof value !== "object") return String(value);
  if (Array.isArray(value)) return preview(value, max);
  const parts: string[] = [];
  for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
    const text =
      item === null || item === undefined ? "—" : typeof item === "object" ? preview(item, 40) : String(item);
    parts.push(`${key}=${text}`);
  }
  const joined = parts.join(" · ");
  return joined.length > max ? `${joined.slice(0, max - 1)}…` : joined;
}

/** The full arguments for the expanded detail (a string keeps its lines). */
function argumentBody(value: unknown): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  if (typeof value !== "object") return String(value);
  if (Array.isArray(value)) return preview(value, 600);
  const parts: string[] = [];
  for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
    const text =
      item === null || item === undefined
        ? "—"
        : typeof item === "object"
          ? preview(item, 400)
          : String(item);
    parts.push(`${key}=${text}`);
  }
  return parts.join("\n");
}

/** One call inside a group: the kit's Collapsible row, its detail below. */
function ToolRow(props: { call: ToolCallView; waiting?: boolean }) {
  const key = `tool-${props.call.toolCallId}`;
  // A tool with a ready plugin renderer opens by default, so the AI's UI is
  // visible without a second click. A manual collapse is recorded in the map
  // and wins over the fallback.
  const open = () => isOpen(expandedToolsDetails(), key, hasPluginToolRenderer(props.call.name));
  const tone = toolTone(props.call);
  /** A call with no result while the conversation is parked on an open
   * question: the question is the activity, so no motion (C2). */
  const parked = () => tone === "running" && props.waiting === true;
  const duration = () =>
    props.call.finishedAt && props.call.startedAt
      ? formatDuration(props.call.finishedAt - props.call.startedAt)
      : "";
  const resultText = () => {
    if (props.call.error) return props.call.error;
    // The MCP tool's `details` object is the app binding, not its prose: when
    // the complete payload is indexed, the human text blocks win. The details
    // JSON stays the fallback for transports that do not index it.
    const raw = store.toolResultFor(props.call.toolCallId);
    const text = raw ? contentTextOf(raw.content) : "";
    if (text) return preview(text, 1400);
    return props.call.result === undefined ? "" : preview(props.call.result, 1400);
  };
  const toneFace = () =>
    tone === "failed" ? color.dangerTint : tone === "done" ? color.successTint : color.muted;
  return (
    <Collapsible
      open={open()}
      accessibilityLabel={t("conversation.tool.a11y", { name: props.call.name })}
      content={
        <View
          style={{
            gap: space.sm,
            padding: space.md,
            marginBottom: space.md,
            borderRadius: radius.md, ...corners(),
            backgroundColor: color.muted,
            borderWidth: 1,
            borderColor: color.border,
          }}
        >
          {/* A plugin's tool renderer draws above the text result; the text
              stays the fallback and the terminal keeps its own row. */}
          <PluginToolRendererSlot call={props.call} />
          {/* An MCP App renders above the text result; the text stays the
              fallback for every failure and for the terminal host (P2.7/P2.8). */}
          <McpAppSlot call={props.call} />
          {/* Result first: what a call did matters more than what it was asked. */}
          <If
            when={props.call.result !== undefined || !!props.call.error}
            else={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("conversation.tool.waiting")}</Text>}
          >
            <Text style={{ fontSize: typeScale.xs, fontWeight: weight.bold, color: color.mutedForeground }}>
              {t("conversation.tool.result")}
            </Text>
            <Text
              style={{
                userSelect: "text",
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.snug),
                color: props.call.error ? color.danger : color.foreground,
              }}
            >
              {resultText()}
            </Text>
          </If>
          <Text
            style={{
              fontSize: typeScale.xs,
              fontWeight: weight.bold,
              color: color.mutedForeground,
              marginTop: space.xs,
            }}
          >
            {t("conversation.tool.args")}
          </Text>
          <Text
            style={{
              userSelect: "text",
              fontSize: typeScale.xs,
              lineHeight: Math.round(typeScale.xs * lineHeight.snug),
              color: color.mutedForeground,
              fontFamily: font.mono,
            }}
          >
            {argumentBody(props.call.args) || t("conversation.tool.none")}
          </Text>
        </View>
      }
    >
      <CollapsibleTrigger
        accessibilityLabel={t("conversation.tool.a11y", { name: props.call.name })}
        expanded={open()}
        focusStyle={focusRingInset()}
        onPress={() => toggle(expandedToolsDetails, key, false)}
      >
        <View
          style={{
            width: box.chip,
            height: box.chip,
            borderRadius: radius.sm, ...corners(),
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: toneFace(),
          }}
        >
          {tone === "running" ? (
            parked() ? (
              <Icon name="clock" size={iconSize.xs} tint={color.warning} />
            ) : (
              <Spinner size={iconSize.xs} tint={color.brand} />
            )
          ) : (
            <Icon
              name={tone === "failed" ? "alert" : "check"}
              size={iconSize.xs}
              tint={tone === "failed" ? color.danger : color.success}
            />
          )}
        </View>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          {props.call.name}
        </Text>
        <Text style={{ flex: 1, numberOfLines: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>
          {formatArgs(props.call.args, 72)}
        </Text>
        <If when={!!duration()}>
          <Text
            style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: ["tabular-nums"] }}
          >
            {duration()}
          </Text>
        </If>
      </CollapsibleTrigger>
    </Collapsible>
  );
}

/** One family of a segment's calls, collapsed by default: the segment's own
 * summary line already says how many and how many failed (C9). The count sits
 * in the kit's badge, so the row reads as one summary + one state token. */
function ToolFamilyGroup(props: {
  groupId: string;
  family: ToolFamily;
  calls: ToolCallView[];
  waiting?: boolean;
}) {
  const key = `${props.groupId}-${props.family}`;
  // A family holding a tool a plugin renderer draws opens too: the UI is the
  // answer, and a collapsed family would hide it behind two clicks.
  const open = () =>
    isOpen(expandedFamilies(), key, props.calls.some((call) => hasPluginToolRenderer(call.name)));
  const failed = () => props.calls.filter((call) => toolTone(call) === "failed").length;
  return (
    <Collapsible
      open={open()}
      accessibilityLabel={t("conversation.tool.familyA11y", { family: familyLabel(props.family) })}
      content={
        <View style={{ paddingLeft: space.xxs, paddingBottom: space.xxs }}>
          {props.calls.map((call) => (
            <ToolRow call={call} waiting={props.waiting} />
          ))}
        </View>
      }
    >
      <CollapsibleTrigger
        icon={FAMILY_ICON[props.family]}
        label={familyLabel(props.family)}
        expanded={open()}
        onPress={() => toggle(expandedFamilies, key, false)}
        accessibilityLabel={t("conversation.tool.familyA11y", { family: familyLabel(props.family) })}
        focusStyle={focusRingInset()}
      >
        <Badge
          variant={failed() > 0 ? "destructive" : "ghost"}
          label={t("conversation.tool.familyCount", { count: props.calls.length, detail: familyDetail(props.calls) })}
        />
      </CollapsibleTrigger>
    </Collapsible>
  );
}

/** A segment's tool work as one surface: the summary row is the fold's handle,
 * each family (or lone call) as a row inside. The group starts collapsed: the
 * answer is the conversation's subject and the tool work is its evidence, so the
 * reader opens evidence when they want it (DESIGN-LANGUAGE-V2's reading column).
 * `conversation.tui.test.tsx` pins that default ("工具工作默认收束"). A group
 * holding a tool with a ready plugin renderer opens by default instead — the
 * fallback consults `hasPluginToolRenderer` on the segment's calls — so #259's
 * AI surface is visible without a press, and never two clicks away. The trigger
 * takes the same fallback, so one press still collapses it. */
function ToolGroup(props: { segment: WorkSegment; running: boolean; waiting?: boolean }) {
  const key = props.segment.segmentId;
  const calls = () => props.segment.toolCalls;
  /** The group's initial-open fallback: a ready plugin renderer inside it claims
   * the reader's attention; ordinary groups keep the collapsed default. */
  const pluginRendered = () => calls().some((call) => hasPluginToolRenderer(call.name));
  const open = () => isOpen(expandedTools(), key, pluginRendered());
  const failed = () => calls().filter((call) => toolTone(call) === "failed").length;
  return (
    <View testID={`activity-group-${key}`} style={{ gap: space.none }}>
      <Collapsible
        open={open()}
        accessibilityLabel={t("conversation.tool.groupA11y")}
        content={
          <View style={{ paddingBottom: space.xxs }}>
            {groupToolCalls(calls()).map((item) =>
              item.kind === "family" ? (
                <ToolFamilyGroup
                  groupId={key}
                  family={item.family}
                  calls={item.calls}
                  waiting={props.waiting}
                />
              ) : (
                <ToolRow call={item.call} waiting={props.waiting} />
              ),
            )}
            {calls().length === 0 ? (
              <Text
                style={{
                  fontSize: typeScale.sm,
                  color: color.mutedForeground,
                  paddingVertical: space.md,
                }}
              >
                {t("conversation.tool.preparing")}
              </Text>
            ) : null}
          </View>
        }
      >
        <CollapsibleTrigger
          icon="tool"
          label={summarizeCalls(calls(), props.running)}
          expanded={open()}
          onPress={() => toggle(expandedTools, key, pluginRendered())}
          accessibilityLabel={t("conversation.tool.groupA11y")}
          focusStyle={focusRingInset()}
        >
          <If when={props.running}>
            <Spinner size={iconSize.xs} tint={color.mutedForeground} />
          </If>
          <If when={!props.running && failed() > 0}>
            <Badge variant="destructive" icon="alert" label={t("conversation.tool.attention")} />
          </If>
        </CollapsibleTrigger>
      </Collapsible>
    </View>
  );
}

/** The activity spine: reasoning and tool evidence sit on a quiet 2px rail
 * beside the answer, so the transcript reads as one narrative instead of a
 * stack of competing cards. The rail is decorative only (no hit target). */
function WorkActivityRail(props: { children: JSX.Element }) {
  return (
    <View style={{ flexDirection: "row", gap: space.md, paddingLeft: space.xxs }}>
      <View
        accessibilityElementsHidden
        style={{
          width: box.bar,
          flexShrink: 0,
          alignSelf: "stretch",
          marginVertical: space.xxs,
          borderRadius: radius.pill,
          backgroundColor: alpha(color.brand, 0.22),
        }}
      />
      <View style={{ flex: 1, minWidth: 0, gap: space.md }}>{props.children}</View>
    </View>
  );
}

/** The ledger's own line about a run: state, what it cost, and who answered —
 * the model under its display name; the wire identity stays the badge's
 * accessible name, never its label. */
function RunSummaryRow(props: { status: TurnStatus; summary?: RunSummary }) {
  const summary = props.summary;
  const text = () => {
    if (!summary) return statusLabel(props.status);
    const duration = summary.durationMs ? ` · ${formatDuration(summary.durationMs)}` : "";
    const tokens =
      summary.tokensIn || summary.tokensOut
        ? ` · ↑${formatTokens(summary.tokensIn)} ↓${formatTokens(summary.tokensOut)}`
        : "";
    return `${statusLabel(props.status)}${duration}${tokens}`;
  };
  const identity = () => {
    if (!summary || (!summary.provider && !summary.model)) return "";
    return `${summary.provider ? `${summary.provider}/` : ""}${summary.model ?? ""}`;
  };
  const identityName = () => {
    if (!summary) return "";
    if (summary.model) return displayNameOf(summary.model);
    return summary.provider ? displayNameOf(summary.provider) : "";
  };
  /** An unusual end to a run that nevertheless completed (a truncated answer,
   * a tool round). A failure or a stop already says so in the status word. */
  const noteReason = () => {
    if (!summary || props.status !== "completed") return "";
    const reason = summary.stopReason;
    if (!reason || reason === "done" || reason === "end_turn" || reason === "cancelled" || reason === "canceled") return "";
    if (reason === "length" || reason === "max_tokens") return t("conversation.limit.length");
    if (reason === "tool_use") return t("conversation.limit.toolUse");
    return reason;
  };
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.xs }}>
      <ToneDot variant={statusVariant(props.status)} />
      <Text
        style={{ fontSize: typeScale.sm, color: color.mutedForeground, fontVariant: ["tabular-nums"] }}
      >
        {text()}
      </Text>
      <If when={!!noteReason()}>
        <Badge variant="warning" label={noteReason()} />
      </If>
      <If when={!!identity()}>
        <Badge variant="ghost" accessibilityLabel={identity()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {identityName()}
          </Text>
        </Badge>
      </If>
    </View>
  );
}

/** The one retry control: re-asks the turn's own input as a new commit
 * (`POST /v1/sessions/{id}/retry`), spinning while the server is working. */
function RetryPress(props: { turnId: string; compact?: boolean }) {
  const pending = () => store.retryingTurn() === props.turnId;
  return (
    <Button
      variant="ghost"
      size={props.compact ? "sm" : "default"}
      icon="refresh"
      loading={pending()}
      disabled={pending()}
      label={pending() ? t("conversation.retrying") : t("conversation.retry")}
      accessibilityLabel={t("conversation.retryA11y")}
      focusStyle={focusRingInset()}
      style={touchTargetStyle(isMobile() || platform.idiom === "phone")}
      onPress={() => void store.retryTurn(props.turnId)}
    />
  );
}

/** The ledger's own error line inside a turn (the actionable one is the banner
 * above the composer). */
function InlineError(props: { text: string }) {
  return (
    <Card
      style={{
        flexDirection: "row",
        alignItems: "flex-start",
        gap: space.sm,
        padding: space.md,
        backgroundColor: color.dangerTint,
        borderColor: alpha(color.danger, 0.3),
      }}
    >
      <Icon name="alert" size={iconSize.sm} tint={color.danger} />
      <Text
        style={{
          flex: 1,
          userSelect: "text",
          fontSize: typeScale.sm,
          lineHeight: Math.round(typeScale.sm * lineHeight.normal),
          color: color.danger,
        }}
      >
        {props.text}
      </Text>
    </Card>
  );
}

/** The turn-level failure banner (C6). It sits above the composer, carries a
 * human summary of the authority's reason, can be closed, and can be retried
 * when the turn has a committed input to re-ask. The provider's raw error lives
 * in the 详情 fold, never in the summary line. The store keys dismissals by
 * turn, so closing it only silences this failure — reopening the session shows
 * it again. */
export function TurnErrorBanner(props: { compact?: boolean }) {
  const error = () => {
    const row = store.turnError();
    return row && row.sessionId === store.activeId() ? row : null;
  };
  const copy = () => turnErrorCopy(error()?.text ?? "");
  const detailKey = () => `turn-error-${error()?.turnId ?? "session"}`;
  const detailOpen = () => isOpen(expandedTurnErrors(), detailKey(), false);
  return (
    <If when={!!error()}>
      {/* The dock already pads its children by the column's `px-4`
          (`COMPOSER_DOCK_INSET_PX`, composer-dock.tsx:134): a second inset here
          would push the banner off the input shell it belongs to. */}
      <View
        style={{
          width: "100%",
          maxWidth: column.thread,
          alignSelf: "center",
          marginBottom: space.sm,
        }}
      >
        <Card
          testID="turn-error-banner"
          accessibilityLabel={t("conversation.error.a11y")}
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: space.md,
            paddingVertical: space.sm,
            paddingLeft: space.lg,
            paddingRight: space.xs,
            backgroundColor: color.dangerTint,
            borderColor: alpha(color.danger, 0.32),
          }}
        >
          <Icon name="alert" size={iconSize.sm} tint={color.danger} />
          <View style={{ flex: 1, gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.xs, fontWeight: weight.bold, color: color.danger }}>
              {t("conversation.error.title")}
            </Text>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.snug),
                color: color.foreground,
                userSelect: "text",
                numberOfLines: 3,
              }}
            >
              {copy().summary}
            </Text>
            <If when={!!copy().detail}>
              <Collapsible
                open={detailOpen()}
                content={
                  <Text
                    testID="turn-error-detail-text"
                    style={{
                      userSelect: "text",
                      fontFamily: font.mono,
                      fontSize: typeScale.xs,
                      lineHeight: Math.round(typeScale.xs * lineHeight.snug),
                      color: color.mutedForeground,
                    }}
                  >
                    {copy().detail}
                  </Text>
                }
              >
                <CollapsibleTrigger
                  testID="turn-error-detail"
                  label={detailOpen() ? t("conversation.error.detailClose") : t("conversation.error.detail")}
                  expanded={detailOpen()}
                  accessibilityLabel={
                    detailOpen() ? t("conversation.error.detailA11yClose") : t("conversation.error.detailA11yOpen")
                  }
                  onPress={() => toggle(expandedTurnErrors, detailKey(), false)}
                />
              </Collapsible>
            </If>
          </View>
          <If when={!!error()?.turnId && !!error()?.retryable}>
            <RetryPress turnId={error()?.turnId ?? ""} compact={props.compact} />
          </If>
          <IconButton
            icon="x"
            label={t("conversation.error.close")}
            style={touchTargetStyle(isMobile() || platform.idiom === "phone")}
            onPress={() => store.dismissTurnError()}
          />
        </Card>
      </View>
    </If>
  );
}

/** The conversation's offline face (M7): the transport is down, so the input
 * below it cannot reach the service. The same banner shape as the failed-turn
 * card, one tone calmer — the reader needs to know before typing, not after a
 * send disappears. */
export function OfflineBanner() {
  return (
    <If when={store.mode() === "offline"}>
      <View
        style={{
          width: "100%",
          maxWidth: column.thread,
          alignSelf: "center",
          marginBottom: space.sm,
        }}
      >
        <Card
          testID="conversation-offline"
          accessibilityLabel={t("conversation.offline.title")}
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: space.md,
            paddingVertical: space.sm,
            paddingLeft: space.lg,
            paddingRight: space.lg,
            backgroundColor: color.warningTint,
            borderColor: alpha(color.warning, 0.32),
          }}
        >
          <Icon name="alert" size={iconSize.sm} tint={color.warning} />
          <View style={{ flex: 1, gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.xs, fontWeight: weight.bold, color: color.warning }}>
              {t("conversation.offline.title")}
            </Text>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.snug),
                color: color.foreground,
                numberOfLines: 2,
              }}
            >
              {t("conversation.offline.body")}
            </Text>
          </View>
        </Card>
      </View>
    </If>
  );
}

/** A compaction, as the stream's one rule (the kit's Separator). */
function CompactionRow(props: { note?: string }) {
  return (
    <View style={{ paddingVertical: space.sm, gap: space.sm }}>
      <Separator label={t("conversation.compacted")} />
      <If when={!!props.note}>
        <Text
          style={{
            alignSelf: "flex-start",
            maxWidth: column.reading,
            numberOfLines: 3,
            textOverflow: "ellipsis",
            fontSize: typeScale.sm,
            lineHeight: Math.round(typeScale.sm * lineHeight.normal),
            color: color.foreground,
          }}
        >
          {props.note ?? ""}
        </Text>
      </If>
    </View>
  );
}

function AssistantHeader(props: { ordinal: number }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, height: space["2xl"] }}>
      <Avatar
        size={20}
        accessibilityLabel=""
        fallback={<Icon name="spark" size={iconSize.xs} tint={color.brand} />}
        style={{ borderWidth: 1, borderColor: color.border, backgroundColor: color.brandTint }}
      />
      <Text style={{ fontSize: typeScale.sm, fontWeight: weight.bold, color: color.foreground }}>Keel</Text>
      <Text
        style={{
          fontSize: typeScale.xs,
          color: color.mutedForeground,
          fontVariant: ["tabular-nums"],
        }}
      >
        #{props.ordinal}
      </Text>
    </View>
  );
}

/** The ledger's own thinking window for a segment: from the segment's first
 * event to the first tool it triggered; a segment that never called a tool
 * falls back to its own span, then to the run's duration (C11). */
function thinkingDurationMs(turn: TurnView, segment: WorkSegment): number | undefined {
  const start = segment.startedAt;
  if (start !== undefined) {
    const toolStarts = segment.toolCalls
      .map((call) => call.startedAt)
      .filter((value): value is number => value !== undefined);
    if (toolStarts.length) {
      const first = Math.min(...toolStarts);
      return first > start ? first - start : undefined;
    }
    if (segment.endedAt !== undefined && segment.endedAt > start) return segment.endedAt - start;
  }
  if (!segment.toolCalls.length && (turn.runSummary?.durationMs ?? 0) > 0) {
    return turn.runSummary?.durationMs;
  }
  return undefined;
}

/** `12 秒` / `1 分 20 秒` — a work segment's own words (C10). */
function formatElapsed(ms: number): string {
  const seconds = Math.max(0, Math.round(ms / 1000));
  if (seconds < 60) return t("conversation.elapsed.seconds", { seconds });
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return rest
    ? t("conversation.elapsed.minutesSeconds", { minutes, seconds: rest })
    : t("conversation.elapsed.minutes", { minutes });
}

/** A segment's settled span from the ledger, with the run's duration as the
 * fallback for the single-run turn (the segment was the run). */
function segmentDurationMs(turn: TurnView, segment: WorkSegment, isLast: boolean): number | undefined {
  if (segment.startedAt !== undefined && segment.endedAt !== undefined && segment.endedAt > segment.startedAt) {
    return segment.endedAt - segment.startedAt;
  }
  if (isLast && (turn.runSummary?.durationMs ?? 0) > 0) return turn.runSummary?.durationMs;
  return undefined;
}

/** The first non-empty line of a segment — the preview a folded segment keeps. */
function firstLineOf(text: string | undefined, max = 64): string {
  const line = (text ?? "")
    .split("\n")
    .map((item) => item.trim())
    .find(Boolean) ?? "";
  return line.length > max ? `${line.slice(0, max - 1)}…` : line;
}

/** The one work-segment header: 工作中 N 秒 / 已工作 N 秒 / 已停止 (C10). It is
 * the fold's handle; the latest answer always renders outside the fold. A
 * segment with nothing to fold keeps the same row, without a dead chevron. */
function SegmentHeader(props: {
  label: () => string;
  preview: () => string;
  running: () => boolean;
  foldable: () => boolean;
  open: () => boolean;
  onToggle: () => void;
}) {
  const content = () => (
    <>
      {props.running() ? (
        <Spinner size={iconSize.xs} tint={color.mutedForeground} />
      ) : (
        <Icon name="clock" size={iconSize.sm} tint={color.mutedForeground} />
      )}
      <Text
        style={{
          fontSize: typeScale.sm,
          fontWeight: weight.semibold,
          color: color.mutedForeground,
          fontVariant: ["tabular-nums"],
        }}
      >
        {props.label()}
      </Text>
      <Text style={{ flex: 1, numberOfLines: 1, fontSize: typeScale.xs, color: color.mutedForeground }}>
        {props.preview()}
      </Text>
    </>
  );
  return props.foldable() ? (
    <CollapsibleTrigger
      accessibilityLabel={props.label()}
      expanded={props.open()}
      focusStyle={focusRingInset()}
      onPress={props.onToggle}
    >
      {content()}
    </CollapsibleTrigger>
  ) : (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.sm,
        height: space["3xl"],
        paddingHorizontal: space.sm,
      }}
    >
      {content()}
    </View>
  );
}

/** Copy with a short in-place confirmation; a failure is never swallowed. */
function CopyPress(props: { id: string; text: string; label?: string }) {
  const copied = () => copiedKey() === props.id;
  const copy = () => {
    void Clipboard.writeText(props.text).then(
      () => {
        copiedKey.set(props.id);
        if (copiedTimer !== undefined) clearTimeout(copiedTimer);
        copiedTimer = setTimeout(() => {
          copiedKey.set(null);
          copiedTimer = undefined;
        }, 1600) as unknown as number;
      },
      (error: unknown) => {
        store.flash({
          tone: "danger",
          text: t("conversation.copyFailed", { message: error instanceof Error ? error.message : String(error) }),
        });
      },
    );
  };
  return (
    <Button
      variant="ghost"
      size="sm"
      icon={copied() ? "check" : "file"}
      label={copied() ? t("conversation.copied") : props.label ?? t("conversation.copy")}
      accessibilityLabel={props.label ?? t("conversation.copy")}
      focusStyle={focusRingInset()}
      onPress={copy}
    />
  );
}

/** Touch screens and terminals have no hover: the action line just shows. */
const actionsAlwaysVisible = () =>
  platform.idiom === "terminal" || platform.idiom === "phone" || platform.idiom === "tv";

/** The quiet action line under a message: only a pointer over the turn (or a
 * platform without hover) reveals it — it reserves its place either way, so
 * nothing on screen jumps when it appears (C3). */
function ActionLine(props: { turnId: string; time?: number; children: JSX.Element | JSX.Element[] }) {
  const revealed = () => actionsAlwaysVisible() || hoveredTurn() === props.turnId;
  // `formatTime` answers "" for a missing/epoch stamp: no empty Text either.
  const stamp = () => formatTime(props.time);
  return (
    <View
      style={[
        row(),
        {
          gap: space.xxs,
          height: space["2xl"],
          opacity: revealed() ? 1 : 0,
          pointerEvents: revealed() ? "auto" : "none",
          transitionProperty: "opacity",
          transitionDuration: reduceMotion() ? motion.instant : motion.base,
        },
      ]}
    >
      {props.children}
      <View style={{ flex: 1 }} />
      <If when={stamp() !== ""}>
        <Text
          style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: ["tabular-nums"] }}
        >
          {stamp()}
        </Text>
      </If>
    </View>
  );
}

// ---- external runs (change keel-oar-renderer) ------------------------------

/** The note `payloadNote` writes for an OAR record: the external payload's
 * `type` is `oar.record` (`internal/externalgw/agent.go`). */
const OAR_RECORD_NOTE = "oar.record";

/** The existing text row: the one face an external record has when no card may
 * draw it (no contribution, a 404/501/5xx projection, the terminal). */
function ExternalEventRow(props: { note: string }) {
  return (
    <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
      {t("conversation.external.event", { note: props.note })}
    </Text>
  );
}

/** The row that owns the session's single external-run card: the newest
 * `oar.record` in the open conversation. The projection is the session's, so
 * every other record of the same run draws nothing (one run, one card). */
const oarCardSeat = (): { turnId: string; seq: number } | null => {
  const turns = store.conversation()?.turns ?? [];
  for (let index = turns.length - 1; index >= 0; index -= 1) {
    const turn = turns[index]!;
    for (let at = turn.postTurnEvents.length - 1; at >= 0; at -= 1) {
      const event = turn.postTurnEvents[at]!;
      if (event.kind === "external.event" && event.note === OAR_RECORD_NOTE) {
        return { turnId: turn.turnId, seq: event.seq };
      }
    }
  }
  return null;
};

/** Open the existing card an external run is attributed to: the task panel's
 * own read and selection. The attribution never creates a card — a task id
 * outside this session's tree is reported, not drawn. */
const openOarTask = (sessionId: string, taskId: string): void => {
  void taskPanelAccess.focus(sessionId, taskId).then((found) => {
    store.flash({
      tone: found ? "info" : "warn",
      text: found
        ? t("conversation.external.located", { taskId })
        : t("conversation.external.missing", { taskId }),
    });
  });
};

/** The external run card's host: one projection read per record burst (cached
 * in `oarAccess`), drawn through the builtin `keel.ui.tool-renderer`
 * contribution (`toolName: "oar"`). The terminal, a missing contribution, a
 * failed chunk and a 4xx/5xx projection all degrade to the existing text row: a
 * plugin can never park a turn (spec: 外部运行记录经 tool-renderer 呈现).
 * Exported for the harness; the conversation is its only product caller. */
export function ExternalRunRow(props: { sessionId: string; seq: number }) {
  effect(() => {
    // The terminal has no card to fill: the record is its text row, so the
    // projection read is not asked for there.
    if (props.sessionId && currentPluginTarget() !== "tui") {
      oarAccess.ensure(props.sessionId, props.seq);
    }
  });
  const projection = () => {
    const state = oarAccess.state(props.sessionId);
    return state.status === "ready" ? state.projection : null;
  };
  // The card is a graphical face: the terminal keeps the text row.
  const cardReady = () => currentPluginTarget() !== "tui" && projection() !== null;
  const fallback = () => <ExternalEventRow note={OAR_RECORD_NOTE} />;
  return (
    <If when={cardReady()} else={fallback()}>
      <PluginToolRendererEntry
        toolName="oar"
        props={{
          sessionId: props.sessionId,
          projection: projection(),
          onOpenTask: (taskId: string) => openOarTask(props.sessionId, taskId),
        }}
        fallback={fallback()}
      />
    </If>
  );
}

export function TurnRow(props: {
  turn: () => TurnView;
  /** The open session's id: the external run card's projection is the
   * session's, and its task attribution opens that session's own card. */
  sessionId: () => string;
  attachmentsFor: (requestId: string) => AttachmentRef[] | undefined;
  partialText: () => string | undefined;
  isLastRunning: () => boolean;
  /** The conversation is parked on an open question (C2): the approval card
   * is the current activity, so the turn shows no loading motion. */
  waiting: () => boolean;
  /** The newest turn: its answer is the one a reader may want again (C3). */
  isLast: () => boolean;
  /** The conversation panel's clock, read only while something is running. */
  now: () => number;
}) {
  const synthetic = () => {
    const turn = props.turn();
    if (turn.visibleInputs.length > 0) return false;
    // The projection always opens one segment; a maintenance turn is the one
    // whose segment holds no answer and no tool work.
    return turn.workSegments.every(
      (segment) => !segment.assistantText && !segment.assistantThinking && segment.toolCalls.length === 0,
    );
  };
  const streaming = () => {
    const turn = props.turn();
    return props.isLastRunning() && turn.status === "running" && !!props.partialText();
  };
  /** The streaming preview lands inside the last segment — the place the
   * committed text will occupy — and only floats free before any segment
   * exists (C7). */
  const streamInSegment = () => streaming() && props.turn().workSegments.length > 0;
  const waitingForWords = () => {
    const turn = props.turn();
    return (
      turn.status === "running" &&
      !props.waiting() &&
      !turn.workSegments.some((segment) => segment.assistantText || segment.toolCalls.length || segment.assistantThinking) &&
      !streaming()
    );
  };
  /** The turn's merged assistant text: what 复制 puts on the clipboard, tool
   * JSON excluded (C3). */
  const copyText = () => props.turn().assistantOutput ?? "";
  const settledTime = () => {
    const turn = props.turn();
    if (turn.status === "running" || turn.status === "settling") return undefined;
    const segments = turn.workSegments;
    for (let index = segments.length - 1; index >= 0; index -= 1) {
      const segment = segments[index]!;
      if (segment.endedAt !== undefined) return segment.endedAt;
      if (segment.startedAt !== undefined) return segment.startedAt;
    }
    const inputs = turn.visibleInputs;
    return inputs.length ? inputs[inputs.length - 1]!.createdAt : undefined;
  };
  /** A settled turn may be asked again: the newest one (the reader is not
   * happy with the answer) or a failed one (C3) — and only when it has a
   * committed input to re-ask. A maintenance turn (compaction) has none: the
   * server would refuse the retry, so the button must not be offered. */
  const hasCommittedInput = () => props.turn().visibleInputs.some((input) => input.seq !== undefined);
  // A frozen session accepts no action at all: the honest UI is "no entry
  // point", not "entry point that errors". The server would refuse this retry
  // with 409 session_frozen, so the control is absent while the lock is in
  // force and returns when it is cleared.
  const retryable = () =>
    !store.sessionFreeze().frozen &&
    props.turn().status !== "running" &&
    props.turn().status !== "settling" &&
    hasCommittedInput() &&
    (props.isLast() || props.turn().status === "failed");
  return (
    <View
      onMouseEnter={() => hoveredTurn.set(props.turn().turnId)}
      onMouseLeave={() => {
        if (hoveredTurn() === props.turn().turnId) hoveredTurn.set(null);
      }}
      // The row's own `px-4`: the reference's timeline content container pads
      // its rows 16px inside the column (`ConversationTimeline.tsx:2005`), and
      // the kit's message column carries the column inset/cap but no inner
      // pad, while `ComposerDock` does (`COMPOSER_DOCK_INSET_PX` 16,
      // composer-dock.tsx:52,134). Without it the rows and the composer below
      // them disagree by 16px.
      style={{ paddingHorizontal: space.xl, paddingVertical: space.sm }}
    >
      <If when={synthetic()}>
        <View style={{ paddingVertical: space.xs }}>
          {props.turn().postTurnEvents.map((event) =>
            event.kind === "compaction" ? <CompactionRow note={event.note} /> : null,
          )}
        </View>
      </If>
      <If when={!synthetic()}>
        <View style={{ gap: space.sm }}>
          {props.turn().visibleInputs.map((input) => (
            <UserInputRow
              turnId={props.turn().turnId}
              sessionId={props.sessionId()}
              input={input}
              attachments={props.attachmentsFor(input.requestId)}
              running={props.turn().status === "running"}
            />
          ))}
          <AssistantHeader ordinal={props.turn().ordinal} />
          <View style={{ gap: space.md }}>
            {props.turn().workSegments.map((segment, index) => {
              const isLast = () => index === props.turn().workSegments.length - 1;
              const segmentKey = `${props.turn().turnId}:seg:${segment.segmentId}`;
              // Earlier segments fold once the turn moved past them; the last
              // one stays open, and its answer renders outside the fold anyway.
              const foldOpen = () => isOpen(expandedSegments(), segmentKey, isLast());
              const foldable = () => !!segment.assistantThinking || segment.toolCalls.length > 0;
              const segmentLabel = () => {
                const turn = props.turn();
                if (isLast() && turn.status === "running") {
                  // A parked question is not work in progress (C2): the clock
                  // is not running while the run waits on the human.
                  if (props.waiting()) return t("conversation.segment.waiting");
                  const elapsed = segment.startedAt !== undefined ? formatElapsed(props.now() - segment.startedAt) : "";
                  return elapsed
                    ? t("conversation.segment.working", { elapsed })
                    : t("conversation.segment.workingBare");
                }
                if (isLast() && turn.status === "interrupted") return t("runState.stopped");
                const duration = segmentDurationMs(turn, segment, isLast());
                return duration !== undefined
                  ? t("conversation.segment.worked", { elapsed: formatElapsed(duration) })
                  : t("conversation.segment.workedBare");
              };
              const segmentPreview = () =>
                foldOpen()
                  ? ""
                  : firstLineOf(segment.assistantText) ||
                    firstLineOf(segment.assistantThinking) ||
                    (segment.toolCalls.length
                      ? segment.toolCalls.length === 1
                        ? t("conversation.segment.toolsOne")
                        : t("conversation.segment.tools", { count: segment.toolCalls.length })
                      : "");
              const headerVisible = () =>
                props.turn().workSegments.length > 1 || (isLast() && props.turn().status === "running");
              return (
                <View style={{ gap: space.md }}>
                  <If when={index > 0 && !!segment.triggerInput}>
                    <Separator label={t("conversation.segment.guideDivider")} />
                  </If>
                  <Collapsible
                    open={foldOpen()}
                    content={
                      <View style={{ gap: space.md }}>
                        {/* The spine belongs to evidence only: a text-only
                            answer keeps the plain reading rhythm, so a long
                            transcript's row heights do not gain an empty rail. */}
                        <If when={!!segment.assistantThinking || segment.toolCalls.length > 0}>
                          <WorkActivityRail>
                            <View style={{ gap: space.md }}>
                              <If when={!!segment.assistantThinking}>
                                <ReasoningBlock
                                  turnId={props.turn().turnId}
                                  segmentId={segment.segmentId}
                                  text={segment.assistantThinking ?? ""}
                                  durationMs={thinkingDurationMs(props.turn(), segment)}
                                  running={
                                    props.turn().status === "running" &&
                                    !props.waiting() &&
                                    isLast() &&
                                    !segment.assistantText &&
                                    segment.toolCalls.length === 0
                                  }
                                />
                              </If>
                              <If when={segment.toolCalls.length > 0}>
                                <ToolGroup
                                  segment={segment}
                                  waiting={props.waiting()}
                                  running={
                                    props.turn().status === "running" &&
                                    !props.waiting() &&
                                    segment.toolCalls.some((call) => call.result === undefined && !call.error)
                                  }
                                />
                              </If>
                            </View>
                          </WorkActivityRail>
                        </If>
                        {/* A plugin may draw a part of the assistant segment
                            (a task card, a deliverable). It renders before the
                            host's own text and never replaces it. */}
                        <PluginMessagePartSlot
                          partKind="assistant"
                          props={{
                            turnId: props.turn().turnId,
                            segmentId: segment.segmentId,
                            text: segment.assistantText,
                          }}
                        />
                        <If when={!!segment.assistantText && !isLast()}>
                          <AssistantText text={segment.assistantText ?? ""} streaming={false} />
                        </If>
                      </View>
                    }
                  >
                    <If when={headerVisible()}>
                      <SegmentHeader
                        label={segmentLabel}
                        preview={segmentPreview}
                        running={() => isLast() && props.turn().status === "running" && !props.waiting()}
                        foldable={foldable}
                        open={foldOpen}
                        onToggle={() => toggle(expandedSegments, segmentKey, isLast())}
                      />
                    </If>
                  </Collapsible>
                  {/* The latest answer is never inside the fold. */}
                  <If when={!!segment.assistantText && isLast()}>
                    <AssistantText text={segment.assistantText ?? ""} streaming={false} />
                  </If>
                  <If when={streamInSegment() && isLast()}>
                    <AssistantText text={props.partialText() ?? ""} streaming />
                  </If>
                </View>
              );
            })}
            <If when={streaming() && props.turn().workSegments.length === 0}>
              <AssistantText text={props.partialText() ?? ""} streaming />
            </If>
            {/* A failed turn's reason belongs in one place: the failure card
                above the composer. While that card shows this turn, the
                transcript keeps only its own "Failed" status row — no
                self-referential "see the banner" paragraph. An older failure
                (no active card) keeps its human summary here. */}
            <If
              when={
                props.turn().status === "failed" &&
                !!props.turn().error &&
                !(
                  store.turnError()?.sessionId === props.sessionId() &&
                  store.turnError()?.turnId === props.turn().turnId
                )
              }
            >
              <InlineError text={turnErrorCopy(props.turn().error ?? "").summary} />
            </If>
            <If when={waitingForWords()}>
              {/* Loading is motion only (C7): no "thinking…" words. */}
              <View style={{ flexDirection: "row", alignItems: "center", height: space["2xl"] }}>
                <Spinner size={iconSize.xs} tint={color.brand} />
              </View>
            </If>
            {props.turn().postTurnEvents.map((event) => {
              if (event.kind === "compaction") return <CompactionRow note={event.note} />;
              if (event.kind === "assistant.error") {
                return <InlineError text={event.note ?? t("conversation.model.error")} />;
              }
              if (event.kind === "external.event") {
                if (event.note === OAR_RECORD_NOTE) {
                  // One card per session: the newest record seats it, and the
                  // other records of the same run draw nothing (they are the
                  // same projection; the text row is not repeated per record).
                  const seat = oarCardSeat();
                  const here = seat?.turnId === props.turn().turnId && seat.seq === event.seq;
                  return here ? <ExternalRunRow sessionId={props.sessionId()} seq={event.seq} /> : null;
                }
                return <ExternalEventRow note={event.note ?? event.kind} />;
              }
              return null;
            })}
            <If when={!!copyText() || retryable()}>
              {/* 复制/重试/时间 for the turn's answer (C3). */}
              <ActionLine turnId={props.turn().turnId} time={settledTime()}>
                <If when={!!copyText()}>
                  <CopyPress id={`turn-${props.turn().turnId}`} text={copyText()} label={t("conversation.copyAnswer")} />
                </If>
                <If when={retryable()}>
                  <RetryPress turnId={props.turn().turnId} />
                </If>
              </ActionLine>
            </If>
            <If
              when={
                props.turn().status === "completed" ||
                props.turn().status === "interrupted" ||
                props.turn().status === "failed"
              }
            >
              <RunSummaryRow status={props.turn().status} summary={props.turn().runSummary} />
            </If>
          </View>
        </View>
      </If>
    </View>
  );
}

/** What one unmount-cleanup resume tick should do: stop when the typing pause
 * is already cleared (a blur/background resume was accepted) or the decision
 * settled in the window (a stray resume would be a duplicate or a 409); wait
 * while another countdown write is in flight; else send the resume. */
export type TypingResumeRetry = "stop" | "wait" | "resume";
export function typingResumeRetry(state: {
  pausedByTyping: boolean;
  open: boolean;
  adjusting: boolean;
}): TypingResumeRetry {
  if (!state.pausedByTyping || !state.open) return "stop";
  if (state.adjusting) return "wait";
  return "resume";
}

/** One question of a multi-question decision card. Each row locks
 * independently: an answered/skipped question shows its durable answer and is
 * no longer editable while the other questions remain answerable. */
function BatchQuestionRow(props: {
  decision: () => DecisionView;
  questionId: string;
  readOnly?: boolean;
  submitting: () => boolean;
  canSkip?: () => boolean;
  onAnswer: (
    decisionId: string,
    optionId: string,
    text?: string,
    extra?: { questionId?: string; skip?: boolean },
  ) => void | Promise<void>;
}) {
  const question = () =>
    props.decision().questions?.find((item) => item.questionId === props.questionId);
  const answer = () => props.decision().answers?.[props.questionId];
  const open = () => props.decision().status === "open";
  const lockedQuestion = () => answer() !== undefined;
  const disabled = () =>
    !open() || lockedQuestion() || props.submitting() || props.readOnly === true;
  const draft = signal("");
  const submit = () => {
    const text = draft().trim();
    if (!text || disabled()) return;
    draft.set("");
    void props.onAnswer(props.decision().decisionId, "", text, { questionId: props.questionId });
  };
  const answerText = () => {
    const stored = answer();
    if (!stored) return "";
    if (stored.skipped === true) return t("approval.answer.skipped");
    const label = question()?.options.find((option) => option.optionId === stored.optionId)?.label;
    return stored.text || label || stored.optionId || "";
  };
  return (
    <View
      testID={`approval-question-${props.questionId}`}
      style={{ gap: space.sm, paddingVertical: space.sm }}
    >
      <Text
        style={{
          fontSize: typeScale.base,
          fontWeight: weight.semibold,
          color: lockedQuestion() ? color.mutedForeground : color.foreground,
        }}
      >
        {question()?.prompt ?? ""}
      </Text>
      <If when={lockedQuestion()}>
        <View
          testID={`approval-answer-${props.questionId}`}
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: space.sm,
            alignSelf: "flex-start",
            paddingHorizontal: space.md,
            minHeight: space["2xl"],
            borderRadius: radius.md, ...corners(),
            backgroundColor: color.muted,
          }}
        >
          <Icon name="check" size={iconSize.sm} tint={color.mutedForeground} />
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{answerText()}</Text>
        </View>
      </If>
      <If when={!lockedQuestion()}>
        <View style={{ gap: space.sm }}>
          <If when={(question()?.options.length ?? 0) > 0}>
            <View style={{ flexDirection: "column", gap: space.sm }}>
              {(question()?.options ?? []).map((option) => (
                <Button
                  testID={`approval-question-${props.questionId}-option-${option.optionId}`}
                  accessibilityLabel={option.label}
                  variant="outline"
                  disabled={disabled()}
                  onPress={() => {
                    if (disabled()) return;
                    void props.onAnswer(props.decision().decisionId, option.optionId, undefined, {
                      questionId: props.questionId,
                    });
                  }}
                >
                  {option.label}
                </Button>
              ))}
            </View>
          </If>
          <If when={question()?.allowFreeText === true}>
            <View style={{ gap: space.sm }}>
              <Input
                testID={`approval-question-${props.questionId}-input`}
                accessibilityLabel={t("approval.batchQuestionA11y", { id: props.questionId })}
                value={draft()}
                onChange={(value) => draft.set(value)}
                onSubmit={submit}
                placeholder={t("approval.input.placeholder")}
                disabled={disabled()}
                maxLength={2000}
              />
              <Button
                testID={`approval-question-${props.questionId}-submit`}
                accessibilityLabel={t("approval.batchSubmitA11y")}
                disabled={disabled() || draft().trim() === ""}
                onPress={submit}
              >
                {t("approval.submit")}
              </Button>
            </View>
          </If>
          <If when={question()?.skipAllowed === true && props.canSkip?.() !== false}>
            <Button
              testID={`approval-question-${props.questionId}-skip`}
              accessibilityLabel={t("approval.batchSkipA11y")}
              label={t("approval.skip")}
              variant="ghost"
              size="sm"
              disabled={disabled()}
              onPress={() => {
                if (disabled()) return;
                void props.onAnswer(props.decision().decisionId, "", undefined, {
                  questionId: props.questionId,
                  skip: true,
                });
              }}
            />
          </If>
        </View>
      </If>
    </View>
  );
}

export function ApprovalCard(props: {
  decision: () => DecisionView;
  /** The last open decision takes the terminal key bindings. */
  active: () => boolean;
  timeoutAt: () => number | undefined;
  submitting: () => boolean;
  /** A read-only embed: the options stay readable and are not answerable. */
  readOnly?: boolean;
  /** The session this card belongs to, captured when the row mounted. A
   * leave/unmount resume must target it even after the reader switched
   * sessions (when the store's active id is already another session or null). */
  sessionId: string;
  onAnswer: (
    decisionId: string,
    optionId: string,
    text?: string,
    extra?: { questionId?: string; skip?: boolean },
  ) => void | Promise<void>;
  /** Pause/resume the server-owned countdown (never cancel the decision).
   * Resolves true only when the write was accepted. */
  onAdjustDeadline: (
    decisionId: string,
    mode: "pause" | "resume",
    sessionId: string,
  ) => Promise<boolean>;
  /** A countdown write is in flight for this decision. */
  adjusting?: () => boolean;
  /** The inline refusal a 404/409/timeout produced for this decision. */
  conflict?: () => string | undefined;
  /** The deployment advertises the deadline route (`decisions.deadline`). */
  canAdjust?: () => boolean;
  /** The deployment advertises the batch clarify / skip primitives
   * (`decision.batchClarify` / `decision.skip`); explicit false hides them. */
  canSkip?: () => boolean;
  canBatch?: () => boolean;
  now: () => number;
}) {
  const open = () => props.decision().status === "open";
  const answered = () => props.decision().status === "answered";
  // With the status pane open the decision board is ~288px wide. Shave the
  // outer gutter in that pane so the question and options keep their text
  // width; the card is still inset from the turns' edge.
  const cardNarrow = signal(false);
  const timedOut = () => props.decision().status === "timeout";
  const cancelled = () => props.decision().status === "cancelled";
  const paused = () => open() && props.decision().paused === true;
  const expired = () => {
    const deadline = props.timeoutAt();
    // A paused server countdown cannot expire: the durable deadline keeps
    // running in wall-clock terms, but the server will not fire it until
    // resume. The card must not lock itself on that stale comparison.
    return open() && !paused() && deadline !== undefined && props.now() >= deadline;
  };
  const remaining = () => {
    const deadline = props.timeoutAt();
    if (deadline === undefined) return "";
    // While paused the visible clock stops at `pausedAt`; it never advances
    // against the wall clock. Without a pausedAt the server clock is unknown,
    // so the deadline comparison is the honest fallback.
    const now = paused() ? props.decision().pausedAt ?? props.now() : props.now();
    const left = Math.max(0, Math.round((deadline - now) / 1000));
    return `${Math.floor(left / 60)}:${String(left % 60).padStart(2, "0")}`;
  };
  const batch = () => (props.decision().questions?.length ?? 0) > 1;
  const batchRemaining = () => props.decision().remaining ?? 0;
  const answerSummary = () => {
    const row = props.decision();
    if ((row.questions?.length ?? 0) > 1) {
      return row.questions!
        .map((question) => {
          const stored = row.answers?.[question.questionId];
          const answer = !stored
            ? t("approval.answer.notAnswered")
            : stored.skipped === true
              ? t("approval.answer.skippedShort")
              : (() => {
                  const label = question.options.find((option) => option.optionId === stored.optionId)?.label;
                  return stored.text || label || stored.optionId || t("approval.answer.answered");
                })();
          return t("approval.answer.pair", { prompt: question.prompt, answer });
        })
        .join(t("approval.answer.separator"));
    }
    return answerLabel() || t("approval.answer.selected");
  };
  const promptDraft = signal("");
  /** The server declared the free-text answer secret; only this marker masks
   * the input. Kind, option ids and the prompt are never a masking basis. */
  const sensitive = () => props.decision().sensitive === true;
  /** Whether a sensitive field is currently shown in plain text. The reveal is
   * the reader's explicit choice and resets when the card settles. */
  const revealed = signal(false);
  /** True when THIS card paused the server countdown because the reader
   * started typing. It stays true until a resume write is ACCEPTED, so a
   * refused/blurred/unmounted attempt can be retried instead of silently
   * leaving a safety approval frozen. An explicit pause never sets it. */
  const pausedByTyping = signal(false);
  /** A resume is owed but a countdown write was in flight; retry when it
   * settles (never clear `pausedByTyping` before the server accepts). */
  const resumeWhenIdle = signal(false);
  const freeText = () => props.decision().allowFreeText === true;
  const answerLabel = () => {
    const answer = props.decision().answer;
    if (!answer) return "";
    if (typeof answer === "object" && answer.skipped === true) return t("approval.answer.skipped");
    const optionId = typeof answer === "string" ? answer : answer.optionId;
    const text = typeof answer === "string" ? undefined : answer.text || undefined;
    const optionLabel = props.decision().options.find((option) => option.optionId === optionId)?.label;
    if (sensitive()) {
      // A sensitive answer body must never become rendered text. Only the
      // menu's own label (a declared option, not typed content) may show.
      return optionLabel ?? "";
    }
    return text || optionLabel || optionId || "";
  };
  const withSubtitles = () => props.decision().options.every((option) => !!option.description);
  /** The keyboard cursor's option — undefined until the terminal's ↑↓ moved
   * it. It is what the radios call checked: the question has no answer until
   * the human gives one. */
  const cursor = (): number | undefined => {
    const decision = props.decision();
    const stored = approvalCursor()[decision.decisionId];
    return stored !== undefined && stored < decision.options.length ? stored : undefined;
  };
  /** What Enter answers: the cursor's option, else the recommendation (the
   * 推荐位), else the first. */
  const answerIndex = (): number => {
    const decision = props.decision();
    const at = cursor();
    if (at !== undefined) return at;
    const recommended = decision.options.findIndex((option) => option.optionId === decision.recommendation);
    return recommended >= 0 ? recommended : 0;
  };
  const moveCursor = (delta: number) => {
    const count = props.decision().options.length;
    if (!count) return;
    const next = (answerIndex() + delta + count) % count;
    approvalCursor.update((map) => ({ ...map, [props.decision().decisionId]: next }));
  };
  const answerCursor = () => {
    const option = props.decision().options[answerIndex()];
    if (option) props.onAnswer(props.decision().decisionId, option.optionId);
  };
  /** The rows are locked while the question is not answerable any more. */
  const locked = () => !open() || expired() || props.submitting() || props.readOnly === true;
  const adjust = (mode: "pause" | "resume") =>
    props.onAdjustDeadline(props.decision().decisionId, mode, props.sessionId);
  /** Resume only a TYPING pause, and only claim success when the server took
   * the write. If another countdown write is in flight, remember the debt and
   * let the effect below retry once it settles. */
  const resumeTypingPause = async (): Promise<boolean> => {
    if (!pausedByTyping()) return false;
    if (!open()) {
      // The decision settled (answered/timed out/cancelled): nothing to re-arm.
      pausedByTyping.set(false);
      resumeWhenIdle.set(false);
      return false;
    }
    if (props.adjusting?.() === true) {
      resumeWhenIdle.set(true);
      return false;
    }
    const accepted = await adjust("resume");
    if (accepted) {
      pausedByTyping.set(false);
      resumeWhenIdle.set(false);
      return true;
    }
    if (props.adjusting?.() === true) resumeWhenIdle.set(true);
    return false;
  };
  const resumeOnLeave = () => {
    if (pausedByTyping()) void resumeTypingPause();
  };
  effect(() => {
    if (!resumeWhenIdle()) return;
    if (props.adjusting?.() === true) return;
    if (!pausedByTyping() || !open()) {
      resumeWhenIdle.set(false);
      return;
    }
    resumeWhenIdle.set(false);
    void resumeTypingPause();
  });
  // NSH's lifecycle is the cross-platform visibility fact: a web tab hidden,
  // a native app backgrounded. A typing pause must never outlive the reader's
  // attention.
  effect(() => {
    if (lifecycle() === "background") resumeOnLeave();
  });
  // A card can unmount while its decision is still open (session switch, a
  // host swapping views). Resume the card's OWN session even after the store's
  // active session moved on; if the decision is terminal there is nothing to
  // do. An unmount during an in-flight adjustment cannot be reported by the
  // card's signals, so retry briefly until that write settles.
  cleanup(() => {
    // Recheck the card's own state on EVERY tick, not only at unmount: during
    // the in-flight window an accepted blur/background resume clears
    // `pausedByTyping`, and the decision may settle (answer/timeout/cancel).
    // Sending the resume then would be a duplicate or a 409.
    const step = () =>
      typingResumeRetry({
        pausedByTyping: pausedByTyping(),
        open: open(),
        adjusting: props.adjusting?.() === true,
      });
    const resume = () => {
      const action = step();
      if (action === "stop") return true;
      if (action === "wait") return false;
      void props.onAdjustDeadline(props.decision().decisionId, "resume", props.sessionId);
      return true;
    };
    if (resume()) return;
    let tries = 0;
    const timer = setInterval(() => {
      tries += 1;
      if (resume() || tries >= 50) clearInterval(timer);
    }, 100);
  });
  const pauseForTyping = () => {
    if (!open() || paused() || locked() || props.adjusting?.()) return;
    pausedByTyping.set(true);
    void adjust("pause");
  };
  const changeDraft = (value: string) => {
    promptDraft.set(value);
    if (value.length > 0) pauseForTyping();
  };
  // A settled card must not keep a sensitive draft in its input state: the
  // field unmounts, and a later reopen starts masked and empty.
  effect(() => {
    if (open()) return;
    if (promptDraft() !== "") promptDraft.set("");
    if (revealed()) revealed.set(false);
  });
  const submitPrompt = async () => {
    const text = promptDraft().trim();
    if (!text || locked()) return;
    const decisionId = props.decision().decisionId;
    await props.onAnswer(decisionId, "", text);
    if (!open()) {
      promptDraft.set("");
      revealed.set(false);
    }
    // A refused answer leaves the row open. Re-arm a typing pause so the
    // decision can time out; the flag clears only when the server accepts.
    if (open() && pausedByTyping()) await resumeTypingPause();
  };
  const toggleCountdown = () => {
    if (!open() || locked() || props.adjusting?.()) return;
    if (paused()) {
      void (async () => {
        const accepted = await adjust("resume");
        if (accepted) {
          pausedByTyping.set(false);
          resumeWhenIdle.set(false);
        } else if (pausedByTyping() && props.adjusting?.() === true) {
          resumeWhenIdle.set(true);
        }
      })();
    } else {
      // Explicit pause is the reader's choice: it never sets pausedByTyping,
      // so blur/unmount/background must not silently resume it.
      void adjust("pause");
    }
  };
  const keyboardReady = () =>
    open() && !expired() && !props.submitting() && props.readOnly !== true && props.active();
  if (platform.idiom === "terminal") {
    keymap.bind("up", () => keyboardReady() && moveCursor(-1), { when: "notEditing" });
    keymap.bind("left", () => keyboardReady() && moveCursor(-1), { when: "notEditing" });
    keymap.bind("down", () => keyboardReady() && moveCursor(1), { when: "notEditing" });
    keymap.bind("right", () => keyboardReady() && moveCursor(1), { when: "notEditing" });
    keymap.bind("enter", () => keyboardReady() && answerCursor(), { when: "notEditing" });
  }

  /** The server's own answer receipt: when `answeredAt`/`answeredBy` are on
   * the wire, show them; otherwise the card states only what it owns. Never
   * invent an actor or a time from the local clock. */
  const answeredActor = () => {
    const answer = props.decision().answer;
    return typeof answer === "object" && answer !== null ? answer.answeredBy : undefined;
  };
  const answeredAtValue = () => {
    const answer = props.decision().answer;
    const raw = typeof answer === "object" && answer !== null ? answer.at : undefined;
    const parsed = raw !== undefined ? Date.parse(raw) : Number.NaN;
    return Number.isFinite(parsed) ? parsed : props.decision().answeredAt;
  };
  const answeredReceipt = () => {
    const actor = answeredActor();
    const when = formatTime(answeredAtValue());
    if (actor && when) return t("approval.answer.actorAt", { actor, when });
    if (actor) return t("approval.answer.actor", { actor });
    if (when) return t("approval.answer.at", { when });
    return t("approval.answer.irreversible");
  };

  const title = () =>
    answered()
      ? t("approval.title.confirmed")
      : cancelled()
        ? t("approval.title.cancelled")
        : timedOut() || expired()
          ? t("approval.title.timedOut")
          : t("approval.title.pending");
  /** Waiting — the card is parked on the human — is the warning family: this
   * theme has no `interaction-confirmation-*` pair (zcode's green waiting
   * treatment), so the warning tokens carry it. Registered deviation. */
  const waiting = () => open() && !expired();
  const icon = (): IconName => (waiting() ? "alert" : answered() ? "check" : "clock");
  const ink = () =>
    waiting() || timedOut() || expired() || cancelled() ? color.warning : color.mutedForeground;
  const fill = () =>
    waiting() || timedOut() || expired() || cancelled() ? color.warningTint : color.muted;

  return (
    <View
      onLayout={(event) => {
        const narrow = event.bounds.size.width < 340;
        if (narrow !== cardNarrow()) cardNarrow.set(narrow);
      }}
      style={{ flexDirection: "column" }}
    >
    {/* The row's `px-4`, as the turns have it: the message column carries the
        column inset/cap but no inner pad, while the composer's dock carries 16
        (`COMPOSER_DOCK_INSET_PX`), so the card keeps the same left/right edge.
        The decision board is a bounded panel: one surface, one border, one
        16px inset — the options inside are its actions, not floating pills. */}
    <Card
      testID="approval-card"
      accessibilityLabel={t("approval.a11y", {
        question: props.decision().question || t("approval.question.fallback"),
      })}
      style={{
        gap: space.md,
        marginHorizontal: cardNarrow() ? space.md : space.xl,
        borderRadius: radius.xl, ...corners(),
        borderWidth: 1,
        borderColor: alpha(ink(), 0.28),
        backgroundColor: color.card,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <View
          style={{
            width: box.mark,
            height: box.mark,
            borderRadius: radius.md, ...corners(),
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: fill(),
          }}
        >
          <Icon name={icon()} size={iconSize.sm} tint={ink()} />
        </View>
        <Text
          testID="approval-state-title"
          style={{ fontSize: typeScale.caption, fontWeight: weight.bold, color: color.foreground }}
        >
          {title()}
        </Text>
        <If when={batch()}>
          <Badge
            variant="secondary"
            label={t("approval.batch", {
              total: props.decision().questions?.length ?? 0,
              remaining: batchRemaining(),
            })}
          />
        </If>
        <View style={{ flex: 1 }} />
        <If when={open() && props.timeoutAt() !== undefined}>
          {/* The deadline is the ledger's own (`store.decisionTimeout`); the
              waiting time is a token, not a progress bar. While paused the
              remaining time is frozen at `pausedAt` and the badge says so. */}
          <Badge
            testID="approval-deadline"
            variant="warning"
            icon={paused() ? "pause" : "clock"}
            label={
              expired()
                ? t("approval.deadline.expired")
                : paused()
                  ? t("approval.deadline.paused", { remaining: remaining() })
                  : t("approval.deadline.remaining", { remaining: remaining() })
            }
            accessibilityLabel={
              expired()
                ? t("approval.deadline.expiredA11y")
                : paused()
                  ? t("approval.deadline.pausedA11y", { remaining: remaining() })
                  : t("approval.deadline.remainingA11y", { remaining: remaining() })
            }
          />
        </If>
      </View>
      <Text
        testID="approval-question"
        style={{
          userSelect: "text",
          fontSize: typeScale.section,
          lineHeight: Math.round(typeScale.section * lineHeight.snug),
          fontWeight: weight.semibold,
          color: answered() ? color.mutedForeground : color.foreground,
        }}
      >
        {batch() && !props.decision().question
          ? t("approval.batchPrompt")
          : props.decision().question || (batch() ? t("approval.batchPrompt") : t("approval.question.fallback"))}
      </Text>
      <If when={open()}>
        {/* The decision's consequence, next to the question: the filled
            recommended option is a hierarchy mark, not a promise of safety. */}
        <Text
          testID="approval-risk"
          style={{
            fontSize: typeScale.xs,
            lineHeight: Math.round(typeScale.xs * lineHeight.normal),
            color: color.warning,
          }}
        >
          {t("approval.risk")}
        </Text>
      </If>
      <If when={open() && props.timeoutAt() !== undefined && props.canAdjust?.() !== false}>
        {/* Owner request (#299): a stop-countdown control. It maps to the
            server pause mode, which freezes the durable countdown without
            cancelling the decision; the label says exactly that. */}
        {/* Stacked, not a squeezed row: with the status pane open the board can
            be ~285px wide, and a row turns the hint into a 4–5 line 11px
            column beside the button. The hint gets the card's full width. */}
        <View style={{ flexDirection: "column", alignItems: "flex-start", gap: space.xxs }}>
          <Button
            testID={paused() ? "approval-deadline-resume" : "approval-deadline-pause"}
            accessibilityLabel={paused() ? t("approval.resume") : t("approval.pause")}
            label={paused() ? t("approval.resume") : t("approval.pause")}
            variant="outline"
            size="sm"
            icon={paused() ? "play" : "pause"}
            disabled={locked() || props.adjusting?.() === true}
            onPress={toggleCountdown}
            style={touchTargetStyle(isMobile() || platform.idiom === "phone")}
          />
          <Text style={{ fontSize: typeScale.xs, lineHeight: Math.round(typeScale.xs * lineHeight.normal), color: color.mutedForeground }}>
            {paused() ? t("approval.resumeHint") : t("approval.pauseHint")}
          </Text>
        </View>
      </If>
      <If when={!!props.conflict?.()}>
        <Text
          testID="approval-conflict"
          style={{ fontSize: typeScale.sm, color: color.warning }}
        >
          {props.conflict?.() ?? ""}
        </Text>
      </If>
      {/* Permission state: the decision stays visible, but this surface cannot
          answer it. The reason and the next step are stated instead of leaving
          a silently disabled option list. */}
      <If when={open() && props.readOnly === true}>
        <View
          testID="approval-readonly"
          style={{
            flexDirection: "row",
            alignItems: "flex-start",
            gap: space.sm,
            padding: space.md,
            borderRadius: radius.md, ...corners(),
            backgroundColor: color.muted,
          }}
        >
          <Icon name="lock" size={iconSize.sm} tint={color.mutedForeground} />
          <View style={{ flex: 1, gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
              {t("approval.readOnly.title")}
            </Text>
            <Text style={{ fontSize: typeScale.xs, lineHeight: Math.round(typeScale.xs * lineHeight.normal), color: color.mutedForeground }}>
              {t("approval.readOnly.body")}
            </Text>
          </View>
        </View>
      </If>
      <If
        when={answered()}
        else={
          <If
            when={timedOut()}
            else={
              <If
                when={cancelled()}
                else={
                  <View style={{ gap: space.sm }}>
                    <If when={batch() && props.canBatch?.() !== false}>
                      <View testID="approval-batch" style={{ gap: space.sm }}>
                        {(props.decision().questions ?? []).map((question) => (
                          <BatchQuestionRow
                            decision={() => props.decision()}
                            questionId={question.questionId}
                            readOnly={props.readOnly}
                            submitting={() => props.submitting()}
                            canSkip={props.canSkip}
                            onAnswer={props.onAnswer}
                          />
                        ))}
                      </View>
                    </If>
                    <If when={!batch()}>
                    <If when={freeText()}>
                      <View style={{ gap: space.sm }}>
                        <Input
                          testID="approval-prompt-input"
                          accessibilityLabel={sensitive() ? t("approval.sensitiveA11y") : t("approval.freeTextA11y")}
                          value={promptDraft()}
                          onChange={changeDraft}
                          onSubmit={submitPrompt}
                          onBlur={resumeOnLeave}
                          placeholder={sensitive() ? t("approval.input.sensitivePlaceholder") : t("approval.input.placeholder")}
                          masked={sensitive() && !revealed()}
                          disabled={locked()}
                          maxLength={2000}
                        />
                        <If when={sensitive()}>
                          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                            <Button
                              testID="approval-sensitive-toggle"
                              accessibilityLabel={revealed() ? t("approval.sensitive.hide") : t("approval.sensitive.show")}
                              label={revealed() ? t("approval.sensitive.hide") : t("approval.sensitive.show")}
                              variant="outline"
                              size="sm"
                              icon={revealed() ? "lock" : "key"}
                              disabled={locked()}
                              onPress={() => revealed.set(!revealed())}
                            />
                            <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.mutedForeground }}>
                              {revealed()
                                ? t("approval.sensitive.revealedHint")
                                : t("approval.sensitive.maskedHint")}
                            </Text>
                          </View>
                        </If>
                        <Button
                          testID="approval-prompt-submit"
                          accessibilityLabel={t("approval.submitA11y")}
                          disabled={locked() || promptDraft().trim() === ""}
                          onPress={() => void submitPrompt()}
                        >{t("approval.submit")}</Button>
                      </View>
                    </If>
                    <If when={props.decision().options.length > 0}>
                    {/* Approval choices are actions, not a persistent toggle set. */}
                    <View
                      accessibilityLabel={t("approval.optionsA11y", {
                        question: props.decision().question || t("approval.question.fallback"),
                      })}
                      style={{ flexDirection: "column", gap: space.sm }}
                    >
                      {props.decision().options.map((option, index) => {
                        const recommended = () => props.decision().recommendation === option.optionId;
                        /** The arrow-key cursor remains presentation state; the
                         * server's decision status stays the only answer truth. */
                        const onCursor = () => cursor() === index;
                        return (
                          <View
                            testID={`approval-option-${option.optionId}-row`}
                            style={{
                              height: rowHeight.decision,
                              minHeight: rowHeight.decision,
                              width: "100%",
                              minWidth: 0,
                              flexShrink: 0,
                            }}
                          >
                          <Button
                            variant={recommended() ? "default" : "outline"}
                            selected={onCursor()}
                            disabled={locked()}
                            accessibilityLabel={option.label}
                            testID={`approval-option-${option.optionId}`}
                            onPress={() => {
                              if (locked()) return;
                              approvalCursor.update((map) => ({
                                ...map,
                                [props.decision().decisionId]: index,
                              }));
                              props.onAnswer(props.decision().decisionId, option.optionId);
                            }}
                            style={{
                              flex: 1,
                              alignSelf: "stretch",
                              flexDirection: "row",
                              alignItems: "center",
                              justifyContent: "flex-start",
                              gap: space.md,
                              width: "100%",
                              paddingHorizontal: space.lg,
                              paddingVertical: space.xs,
                              borderRadius: radius.md, ...corners(),
                              borderWidth: onCursor() ? 2 : 1,
                              borderColor: recommended()
                                ? onCursor() ? color.primaryForeground : color.primary
                                : onCursor() ? color.primary : color.border,
                              backgroundColor: recommended()
                                ? color.primary
                                : onCursor() ? color.selected : "transparent",
                            }}
                          >
                            <If when={platform.idiom === "terminal" && onCursor()}>
                              <Text
                                testID={`approval-option-marker-${option.optionId}`}
                                style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: recommended() ? color.primaryForeground : color.primary }}
                              >
                                ›
                              </Text>
                            </If>
                            <View style={{ flex: 1, minWidth: 0, gap: space.xxs, justifyContent: "center" }}>
                              <Text
                                style={{
                                  fontSize: typeScale.base,
                                  lineHeight: Math.round(typeScale.base * lineHeight.snug),
                                  fontWeight: weight.semibold,
                                  color: recommended() ? color.primaryForeground : color.foreground,
                                }}
                              >
                                {option.label}
                              </Text>
                              <If when={withSubtitles()}>
                                <Text
                                  style={{
                                    fontSize: typeScale.caption,
                                    lineHeight: Math.round(typeScale.caption * lineHeight.snug),
                                    color: recommended() ? color.primaryForeground : color.mutedForeground,
                                  }}
                                >
                                  {option.description ?? ""}
                                </Text>
                              </If>
                            </View>
                            <If when={recommended()}>
                              <Badge variant="secondary" label={t("approval.recommended")} />
                            </If>
                          </Button>
                          </View>
                        );
                      })}
                    </View>
                    </If>
                    <If when={props.decision().skipAllowed === true && props.canSkip?.() !== false}>
                      <Button
                        testID="approval-skip"
                        accessibilityLabel={t("approval.skipA11y")}
                        label={t("approval.skip")}
                        variant="outline"
                        size="sm"
                        disabled={locked()}
                        onPress={() => {
                          if (locked()) return;
                          props.onAnswer(props.decision().decisionId, "", undefined, { skip: true });
                        }}
                      />
                    </If>
                    <If when={platform.idiom === "terminal" && props.decision().options.length > 0}>
                      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                        {t("approval.keyboardHint")}
                      </Text>
                    </If>
                    </If>
                    <If when={props.submitting()}>
                      <View testID="approval-submitting" style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                        <Spinner size={iconSize.sm} tint={color.brand} />
                        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("approval.submitting")}</Text>
                      </View>
                    </If>
                  </View>
                }
              >
                <View testID="approval-cancelled" style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                  <Icon name="x" size={iconSize.sm} tint={color.mutedForeground} />
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("approval.cancelledBody")}</Text>
                </View>
              </If>
            }
          >
            <View testID="approval-timed-out" style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <Icon name="clock" size={iconSize.sm} tint={color.warning} />
              <Text style={{ fontSize: typeScale.sm, color: color.warning }}>{t("approval.timedOutBody")}</Text>
            </View>
          </If>
        }
      >
        {/* The answered chip stays shrink-to-fit on the desktop. On a phone a
            long answer is wider than the conversation column, so the chip caps
            at the column (`maxWidth`) and the status text shrinks/wraps inside
            it (#314): the trailing `· 已记录你的选择` and the right corner stay
            visible instead of being cut by the viewport. */}
        <View
          testID="approval-answered"
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: space.md,
            paddingHorizontal: space.md,
            minHeight: space["3xl"],
            borderRadius: radius.md, ...corners(),
            backgroundColor: color.successTint,
            borderWidth: 1,
            borderColor: alpha(color.success, 0.25),
            alignSelf: "flex-start",
            maxWidth: "100%",
          }}
        >
          <Icon name="check" size={iconSize.sm} tint={color.success} />
          <View style={{ flexShrink: 1, minWidth: 0, gap: space.xxs }}>
            <Text
              testID="approval-answered-status"
              style={{
                flexShrink: 1,
                minWidth: 0,
                fontSize: typeScale.sm,
                fontWeight: weight.semibold,
                color: color.foreground,
              }}
            >
              {t("approval.answer.recorded", { answer: answerSummary() })}
            </Text>
            {/* The durable answer's consequence. Who/when come from the
                server's decision events; until the API carries them this card
                states the one fact it owns. */}
            <Text
              testID="approval-answered-note"
              style={{ fontSize: typeScale.xs, color: color.mutedForeground }}
            >
              {answeredReceipt()}
            </Text>
          </View>
        </View>
      </If>
    </Card>
    </View>
  );
}

/** A guide that has not landed yet (C12). It is shown at the tail of the
 * stream — the place it will be injected — instead of a banner above the
 * composer, so a reader sees where the guidance is going to arrive. */
export function GuideWaitingRow(props: { item: QueueItemView; stopping: boolean }) {
  const ink = () => (props.stopping ? color.warning : color.brand);
  return (
    // The row's `px-4`, like the turns and the approval card beside it.
    <Card
      accessibilityLabel={t("conversation.guide.a11y")}
      style={{
        alignSelf: "flex-start",
        maxWidth: "86%",
        marginHorizontal: space.xl,
        gap: space.sm,
        paddingHorizontal: space.lg,
        paddingVertical: space.md,
        backgroundColor: props.stopping ? color.warningTint : color.brandMuted,
        borderColor: alpha(ink(), 0.3),
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        {props.stopping ? (
          <Icon name="clock" size={iconSize.sm} tint={ink()} />
        ) : (
          <Spinner size={iconSize.sm} tint={ink()} />
        )}
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: ink() }}>
          {props.stopping ? t("conversation.guide.stopping") : t("conversation.guide.waiting")}
        </Text>
      </View>
      <Text
        style={{
          userSelect: "text",
          fontSize: typeScale.sm,
          lineHeight: Math.round(typeScale.sm * lineHeight.normal),
          numberOfLines: 3,
          color: color.foreground,
        }}
      >
        {props.item.text}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {props.stopping ? t("conversation.guide.queuedHint") : t("conversation.guide.hint")}
      </Text>
    </Card>
  );
}

export function QueuePanel(props: { queue: QueueItemView[]; onRemove?: (requestId: string) => void }) {
  // Guides render at the stream's tail (C12); the panel keeps the queue.
  const items = () => props.queue.filter((item) => item.delivery !== "guide");
  return (
    <If when={items().length > 0}>
      <Card size="sm" accessibilityLabel={t("conversation.queue.a11y")} style={{ gap: space.sm }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Icon name="clock" size={iconSize.sm} tint={color.mutedForeground} />
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.bold, color: color.mutedForeground }}>
            {t("conversation.queue.title", { count: items().length })}
          </Text>
          <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.mutedForeground }}>
            {t("conversation.queue.description")}
          </Text>
        </View>
        {items().map((item, index) => (
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: space.sm,
              minHeight: space["2xl"],
            }}
          >
            <Text
              style={{
                width: space.xl,
                fontSize: typeScale.xs,
                color: color.mutedForeground,
                fontVariant: ["tabular-nums"],
              }}
            >
              {index + 1}
            </Text>
            <Text style={{ flex: 1, numberOfLines: 1, fontSize: typeScale.sm, color: color.foreground }}>
              {item.text}
            </Text>
            <If when={!!props.onRemove}>
              <IconButton
                icon="x"
                label={t("conversation.queue.remove")}
                size="sm"
                focusStyle={focusRingInset()}
                onPress={() => props.onRemove?.(item.requestId)}
              />
            </If>
          </View>
        ))}
      </Card>
    </If>
  );
}

export function EmptyConversation(props: {
  onSuggestion: (text: string) => void;
  suggestions?: boolean;
  /** The draft page names the employee it is addressed to; the conversation
   * welcome keeps the product's own words. */
  title?: string;
  description?: string;
}) {
  // Kept reactive: a language switch re-reads the four keys without a reload
  // (the component body runs once; every read sits in the JSX getter).
  const suggestionTexts = (): string[] => [
    t("welcome.suggestion1"),
    t("welcome.suggestion2"),
    t("welcome.suggestion3"),
  ];
  return (
    <Empty
      testID="conversation-welcome"
      accessibilityLabel={t("welcome.a11y")}
      style={{
        flex: 1,
        minHeight: 0,
        justifyContent: "center",
        alignItems: "center",
        paddingHorizontal: isMobile() ? workshop.mobileGutter : space.xl,
        paddingVertical: space["2xl"],
        gap: space["3xl"],
      }}
    >
      {/* A composed opening: a small jade kicker, one display sentence and a
          plain explanation, bounded by the reading measure. The mark stays in
          the shell's BrandMark, so this surface has one identity. */}
      <View
        style={{
          width: "100%",
          maxWidth: workshop.welcomeMeasure,
          flexDirection: "column",
          alignItems: "flex-start",
          gap: space.md,
        }}
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <View
            accessibilityElementsHidden
            style={{
              width: box.dot,
              height: box.dot,
              borderRadius: radius.pill,
              backgroundColor: color.brand,
            }}
          />
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.brand }}>
            {t("welcome.kicker")}
          </Text>
        </View>
        <Text
          testID="conversation-welcome-title"
          style={{
            fontSize: isMobile() ? typeScale["2xl"] : typeScale["3xl"],
            lineHeight: Math.round((isMobile() ? typeScale["2xl"] : typeScale["3xl"]) * lineHeight.tight),
            fontWeight: weight.semibold,
            color: color.foreground,
            textAlign: "left",
          }}
        >
          {props.title ?? t("welcome.title")}
        </Text>
        <Text
          style={{
            fontSize: typeScale.prose,
            lineHeight: Math.round(typeScale.prose * lineHeight.prose),
            color: color.mutedForeground,
            textAlign: "left",
          }}
        >
          {props.description ?? t("welcome.description")}
        </Text>
      </View>
      {/* Suggestions only prefill the real composer; they never submit a turn.
          One bordered group with hairline dividers keeps the three starts
          together instead of three unowned rows floating on the canvas. */}
      <If when={props.suggestions !== false}>
        <EmptyContent
          style={{
            width: "100%",
            maxWidth: workshop.welcomeMeasure,
            flexDirection: "column",
            alignItems: "stretch",
            gap: space.none,
            borderRadius: radius.xl,
            ...corners(),
            borderWidth: 1,
            borderColor: color.border,
            backgroundColor: color.card,
            overflow: "hidden",
          }}
        >
          {suggestionTexts().map((text, index, list) => (
            <Button
              testID={`conversation-welcome-suggestion-${index + 1}`}
              variant="ghost"
              accessibilityLabel={t("welcome.suggestionA11y", { text })}
              focusStyle={focusRingInset()}
              style={{
                height: rowHeight.band,
                minHeight: rowHeight.band,
                alignSelf: "stretch",
                justifyContent: "flex-start",
                paddingHorizontal: space.lg,
                borderRadius: radius.none,
                ...corners(),
                borderBottomWidth: index < list.length - 1 ? 1 : 0,
                borderBottomColor: color.border,
              }}
              onPress={() => props.onSuggestion(text)}
            >
              <View
                accessibilityElementsHidden
                style={{
                  width: box.tile,
                  height: box.tile,
                  marginRight: space.md,
                  borderRadius: radius.sm,
                  ...corners(),
                  alignItems: "center",
                  justifyContent: "center",
                  backgroundColor: color.brandTint,
                }}
              >
                <Icon name="message" size={14} tint={color.brand} />
              </View>
              <Text
                style={{
                  flex: 1,
                  minWidth: 0,
                  fontSize: typeScale.base,
                  lineHeight: Math.round(typeScale.base * lineHeight.snug),
                  color: color.foreground,
                  numberOfLines: 2,
                  textOverflow: "ellipsis",
                }}
              >
                {text}
              </Text>
              <Icon name="chevron-right" size={14} tint={color.mutedForeground} />
            </Button>
          ))}
        </EmptyContent>
      </If>
    </Empty>
  );
}
