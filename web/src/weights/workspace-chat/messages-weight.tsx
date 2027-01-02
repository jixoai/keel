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
import { Clipboard, cleanup, effect, type JSX, keymap, lifecycle, openUrl, platform, reduceMotion, Text, type TextStyle, untracked, View, windowSize } from "nsh";
import { TextView } from "nsh/base";
import { t } from "nsh/i18n";
import { tCount } from "../../ui/locale";
import { isMobile } from "./responsive";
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
} from "../../data/contract";
import { contentTextOf } from "../../data/mcp-apps";
import { displayNameOf, formatDuration, formatTime, formatTokens, preview } from "../../data/wire";
import { store } from "../../data/store";
import { Icon, type IconName } from "../../ui/icons";
import { turnErrorCopy } from "../../ui/turn-error";
import { fitCells, wrapCells } from "../../ui/text";
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Collapsible,
  IconButton,
  Input,
  Link,
  Separator,
  Spinner,
  alpha,
  color,
  focusRingInset,
  font,
  iconSize,
  lineHeight,
  motion,
  radius,
  space,
  typeScale,
  weight,
  type BadgeVariant,
  box,
  column,
  corners,
  rowHeight,
  workshop,
  touchTargetStyle,
} from "../../ui/kit";
import {
  Bubble,
  BubbleContent,
  BubbleGroup,
  Marker,
  Message,
  MessageAvatar,
  MessageContent,
  MessageFooter,
  MessageHeader,
  Reasoning,
  Suggestion,
  Tool,
  Trace,
  TurnStatus as SgTurnStatus,
  type ToolStatus,
  type TraceStatus,
} from "../../ui/solid-glass";
import {
  approvalIsOpen,
  approvalIsTerminal,
  approvalLocked,
  approvalStateOf,
  approvalWaiting,
  machine as approvalMachine,
  typingResumeRetry,
  type ApprovalCardState as ApprovalState,
  type ApprovalCardFacts as ApprovalFacts,
  type ApprovalCardEvent as ApprovalEvent,
} from "./approval-card.machine";
import { machine as batchQuestionMachine, batchQuestionStateOf, type BatchQuestionState } from "./batch-question.machine";
import { foldStateOf, foldToggle, foldSet, foldOpen, type FoldState } from "./fold.machine";
import { machine as guideWaitingRowMachine, guideWaitingRowStateOf as guideStateOf, type GuideWaitingRowState as GuideState } from "./guide-waiting-row.machine";
import { machine as offlineBannerMachine, offlineBannerStateOf, type OfflineBannerState } from "./offline-banner.machine";
import { machine as reasoningMachine, reasoningStateOf, type ReasoningState } from "./reasoning-block.machine";
import { machine as toolRowMachine, toolRowStateOf, type ToolRowState as ToolState } from "./tool-row.machine";
import { machine as turnRowMachine, turnRowStateOf as turnStateOf, turnFactsOf, turnStreamPosition, turnStreamPreview, type TurnRowState as TurnState } from "./turn-row.machine";
import { machine as turnErrorBannerMachine, turnErrorBannerStateOf, type TurnErrorBannerState } from "./turn-error-banner.machine";
import { ordinalDetail, segmentHintKind } from "./messages.machine";
import { machine as emptyConversationMachine, emptyConversationStateOf as welcomeStateOf, type EmptyConversationState as WelcomeState } from "./empty-conversation.machine";
import { McpAppSlot } from "../../surfaces/mcp-app";
import { currentPluginTarget } from "../../plugins/forms";
import { PluginMessagePartSlot, PluginToolRendererEntry, PluginToolRendererSlot, hasPluginToolRenderer } from "../../plugins/slots";
import { AttachmentRow, uniqueAttachments } from "./attachment-row-weight";
import { MessageResponse } from "./message-markdown-weight";
import { isOpenableSourceUrl, searchActivityOf, type SearchActivityView, type SearchSourceView } from "./search-sources";
import { formatElapsed, segmentDurationMs, thinkingDurationMs } from "./message-timing";
import { oarAccess } from "../../data/oar";
import { taskPanelAccess } from "../../data/tasks";
import {
  FAMILY_ICON,
  familyDetail,
  familyLabel,
  groupToolCalls,
  summarizeCalls,
  toolTone,
  type ToolFamily,
  type ToolTone,
} from "./tool-families";
import {
  approvalCardNarrow,
  approvalCursor as sharedApprovalCursor,
  approvalPausedByTyping,
  approvalPromptDrafts,
  approvalResumeWhenIdle,
  approvalRevealed,
  batchQuestionDrafts,
  copiedKey as sharedCopiedKey,
  copyRuntime,
  createDerivedController,
  expandedFamilies as sharedExpandedFamilies,
  expandedSegments as sharedExpandedSegments,
  expandedThinking as sharedExpandedThinking,
  expandedTools as sharedExpandedTools,
  expandedToolsDetails as sharedExpandedToolsDetails,
  expandedTurnErrors as sharedExpandedTurnErrors,
  hoveredTurn as sharedHoveredTurn,
  localRunStart as sharedLocalRunStart,
  updateRecord,
} from "./runtime";

// Per-turn / per-decision view values live in the domain runtime seam
// (`runtime.ts`), keyed by turn or decision id; no local signal is declared in
// this Weight module.
const expandedTools = sharedExpandedTools;
const expandedThinking = sharedExpandedThinking;
const expandedToolsDetails = sharedExpandedToolsDetails;
const expandedFamilies = sharedExpandedFamilies;
const expandedSegments = sharedExpandedSegments;
/** Which failure's 详情 fold is open (keyed by turn, `session` for a send that
 * never reached the ledger). */
const expandedTurnErrors = sharedExpandedTurnErrors;
/** The terminal approval cursor, keyed by decision id. */
const approvalCursor = sharedApprovalCursor;
/** Which copy control just copied (its short "已复制" confirmation). */
const copiedKey = sharedCopiedKey;
/** The turn the pointer is over: its action line becomes fully visible (C3). */
const hoveredTurn = sharedHoveredTurn;
/** Local-clock fallback for a running turn whose ledger has no plausible
 * timestamp. */
const localRunStart = sharedLocalRunStart;

const toggle = (mapSignal: typeof expandedTools, key: string, fallback = false) => {
  const next = foldToggle(mapSignal(), key, fallback);
  mapSignal.set(next);
};

/** Set one fold key explicitly (sg's controlled `open`/`onOpenChange` gives
 * the next state, so the map stores it rather than flipping a stale read). */
const setOpen = (mapSignal: typeof expandedTools, key: string, next: boolean) => {
  mapSignal.set(foldSet(mapSignal(), key, next));
};

const isOpen = (map: Record<string, boolean>, key: string, fallback: boolean) =>
  foldOpen(foldStateOf(map, key, fallback));

const statusLabel = (status: TurnStatus): string =>
  status === "completed"
    ? t("conversation.status.completed")
    : status === "running" || status === "settling"
      ? t("runState.running")
      : status === "interrupted"
        ? t("runState.stopped")
        : t("runState.failed");

/** The guide states as the kit's own tokens: a landed guide is done, a queued
 * one waits, an inert one is quiet. */
const guideVariant = (state: "consumed" | "pending" | "inert"): BadgeVariant =>
  state === "consumed" ? "success" : state === "pending" ? "warning" : "ghost";

function UserInputRow(props: {
  sessionId: string;
  input: InputView;
  attachments?: AttachmentRef[];
  running?: boolean;
  /** The turn already carries a copyable answer on its always-visible bottom
   * row: the user's own copy line stays hidden while the run is active, so
   * the streaming turn shows ONE copy action, not two (Owner #759). */
  copySuppressed?: boolean;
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
  const hasBadges = () => props.input.delivery === "guide" || !!props.input.downgraded;
  const hoverKey = () => `user:${props.input.requestId}`;
  return (
    <View
      onMouseEnter={() => hoveredTurn.set(hoverKey())}
      onMouseLeave={() => {
        if (hoveredTurn() === hoverKey()) hoveredTurn.set(null);
      }}
      style={{ paddingVertical: space.sm }}
    >
      {/* Owner #604: the user row is sg AI Elements' Message/MessageContent
          layout with the bubble family as-is (no Keel paint overrides). The
          attachments stay Keel's AttachmentRow (Slice B) above the bubble and
          the reader's words stay `nsh/base` TextView inside BubbleContent. */}
      <Message align="end" testID={`msg-user-${props.input.requestId}`}>
        <MessageContent align="end">
          <If when={rows().length > 0}>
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
          </If>
          {/* #656: the kit's `fit-content` bubble makes a definite width out of
              its parent. With the percentage cap on the bubble itself, the nsh
              layout measured the text's min-content (a CJK line breaks between
              any two characters), so `你好` collapsed to one character per
              line. The cap now lives on a definite 80% column instead: the
              bubble sizes to its whole line, and long text still wraps at the
              same 80% cap. */}
          <View style={{ width: "80%", alignItems: "flex-end" }}>
            <BubbleGroup style={{ width: "100%" }}>
              <Bubble align="end" style={{ maxWidth: "100%" }}>
                <BubbleContent variant="secondary" align="end" testID={`bubble-user-${props.input.requestId}`}>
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
                </BubbleContent>
              </Bubble>
            </BubbleGroup>
          </View>
          <If when={hasBadges()}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <If when={props.input.delivery === "guide"}>
                <Badge variant={guideVariant(guideState())} icon="external" label={guideLabel()} />
              </If>
              <If when={!!props.input.downgraded}>
                <Badge variant="warning" icon="clock" label={t("conversation.guide.downgraded")} />
              </If>
            </View>
          </If>
          {/* A user's own message is copyable text too (C3); its own hover
              key reveals this line only (Owner #759: hovering the reply used
              to reveal both the user copy and the reply's 复制回答 at once).
              While the running turn's pinned row carries the copyable answer,
              this line keeps its place and time but no second copy button. */}
          <ActionLine hoverKey={hoverKey()} time={props.input.createdAt} align="end" testID={`actions-user-${props.input.requestId}`}>
            <If when={props.copySuppressed !== true}>
              <CopyPress id={`input-${props.input.requestId}`} text={props.input.text} />
            </If>
          </ActionLine>
        </MessageContent>
      </Message>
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
 * once settled the fold is titled with how long it took (C11). Owner #604:
 * the row is pinned sg `Reasoning` as-is (no Keel paint): the disclosure,
 * chevron, streaming shimmer and left-border body are sg's; Keel keeps its
 * per-segment fold map (controlled `open`/`onOpenChange`), the localized copy
 * and the `nsh/base` TextView body (`MessageResponse compact`). */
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
  const open = () => foldOpen(foldStateOf(expandedThinking(), key, false));
  const streamingLine = () => lastLineOf(props.text);
  const controller = createDerivedController(
    reasoningMachine,
    () => reasoningStateOf({ running: props.running, open: open() }),
  );
  const machineState = (): ReasoningState => controller.state();
  /** The settled detail from `conversation.thinking.*`: the product's one
   * localized sentence with the seconds in the interface language (never sg's
   * English `formatDuration`); it goes in `durationLabel` (so `duration` is
   * omitted — no `4.4s` mixing), and the title is the short settled word. */
  const settledDetail = () => {
    const seconds = thinkingSeconds(props.durationMs);
    return seconds === undefined
      ? t("conversation.thinking.unknown")
      : t("conversation.thinking.settled", { seconds });
  };
  return (
    <Reasoning
      open={open()}
      onOpenChange={(next) => {
        setOpen(expandedThinking, key, next);
        controller.dispatch({ type: "open", open: next });
      }}
      streaming={machineState().startsWith("streaming")}
      title={machineState().startsWith("streaming") ? t("conversation.thinking.runningBare") : t("conversation.thinking.title")}
      streamingDescription={machineState().startsWith("streaming") && streamingLine() ? streamingLine() : undefined}
      durationLabel={machineState().startsWith("streaming") ? undefined : settledDetail()}
      testID={`reasoning-${props.turnId}-${props.segmentId}`}
      accessibilityLabel={t("conversation.thinking.a11y")}
    >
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
    </Reasoning>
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

/** Open a search source or citation link outside the app. Mirrors
 * MessageResponse's link contract: only real http(s) targets leave the app,
 * and a refusal or rejected open is surfaced through store.flash instead of
 * vanishing. */
function openSearchSource(url: string): void {
  if (!isOpenableSourceUrl(url)) return;
  void openUrl(url).then(
    (result) => {
      if (!result.opened) {
        store.flash({ tone: "danger", text: t("conversation.webSearch.openFailed", { url }) });
      }
    },
    (error: unknown) => {
      store.flash({
        tone: "danger",
        text: t("conversation.webSearch.openError", {
          message: error instanceof Error ? error.message : String(error),
        }),
      });
    },
  );
}

const searchSectionStyle = (): TextStyle => ({
  fontSize: typeScale.xs,
  fontWeight: weight.semibold,
  color: color.mutedForeground,
});
const searchBodyStyle = (): TextStyle => ({
  fontSize: typeScale.sm,
  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
  color: color.foreground,
});
const searchMetaStyle = (): TextStyle => ({
  fontSize: typeScale.xs,
  lineHeight: Math.round(typeScale.xs * lineHeight.normal),
  color: color.mutedForeground,
});
const searchTerminalStyle = (): TextStyle => ({
  userSelect: "text",
  fontSize: typeScale.sm,
  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
  color: color.foreground,
});

/** A source's readable name: its title, or the localized untitled fallback
 * (the host stays on the metadata line / in the terminal line's URL). */
function searchSourceTitle(source: SearchSourceView): string {
  return source.title?.trim() || t("conversation.webSearch.noTitle");
}

/** One source row (a web result or a citation): clickable title when the URL
 * can leave the app (http/https only), the host and the provider's page age
 * as secondary metadata. Kit `Link` opens via `onPress` (no href) so the
 * failure path stays in `openSearchSource` and never double-opens. */
function SearchSourceRow(props: { source: () => SearchSourceView; testID: string }) {
  const title = () => searchSourceTitle(props.source());
  const openable = () => isOpenableSourceUrl(props.source().url);
  return (
    <View testID={`${props.testID}-row`} style={{ gap: space.xxs, minWidth: 0 }}>
      <If
        when={openable()}
        else={
          <Text testID={props.testID} style={searchBodyStyle()}>
            {title()}
          </Text>
        }
      >
        <Link
          testID={props.testID}
          label={title()}
          accessibilityLabel={t("conversation.webSearch.open", { title: title() })}
          onPress={() => openSearchSource(props.source().url)}
          style={{ flexShrink: 1, minWidth: 0 }}
        />
      </If>
      <If when={props.source().host !== "" || !!props.source().pageAge}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>
          <If when={props.source().host !== ""}>
            <Text style={searchMetaStyle()}>{props.source().host}</Text>
          </If>
          <If when={!!props.source().pageAge}>
            <Badge variant="secondary" icon="clock" label={props.source().pageAge ?? ""} />
          </If>
        </View>
      </If>
    </View>
  );
}

/** The terminal's plain-text source/citation summary line: no pixel card. The
 * line stays pressable when the URL can open (same `onPress` contract). */
function SearchTerminalSourceRow(props: {
  source: () => SearchSourceView;
  testID: string;
  citation?: boolean;
  termWidth: number;
}) {
  const line = () => {
    const source = props.source();
    const title = searchSourceTitle(source);
    if (props.citation === true) {
      return t("conversation.webSearch.citationLine", { title, url: source.url });
    }
    return source.pageAge
      ? t("conversation.webSearch.sourceLineAge", {
          title,
          url: source.url,
          age: source.pageAge,
        })
      : t("conversation.webSearch.sourceLine", { title, url: source.url });
  };
  return (
    <If
      when={isOpenableSourceUrl(props.source().url)}
      else={
        <Text testID={props.testID} style={searchTerminalStyle()}>
          {wrapCells(line(), props.termWidth)}
        </Text>
      }
    >
      <Link
        testID={props.testID}
        label={wrapCells(line(), props.termWidth)}
        accessibilityLabel={t("conversation.webSearch.open", { title: searchSourceTitle(props.source()) })}
        onPress={() => openSearchSource(props.source().url)}
        style={{ flexShrink: 1, minWidth: 0 }}
      />
    </If>
  );
}

/** Provider-native web search activity + citations for one segment (issue
 * #777 point 3). The graphical branch is a kit Card: queries, results with
 * clickable title/host/pageAge, citation-only sources, provider errors and
 * the no-sources line. The terminal branch is plain-text summary lines. A
 * segment with neither field renders nothing (ordinary answer unchanged);
 * `replay` and encrypted provider tokens are not in the view at all. */
function SearchSources(props: { segment: WorkSegment }) {
  const segmentId = props.segment.segmentId;
  const activity = () => searchActivityOf(props.segment);
  const queries = () => activity()?.queries ?? [];
  const resultSources = () => (activity()?.sources ?? []).filter((source) => source.fromResult);
  const citationSources = () =>
    (activity()?.sources ?? []).filter((source) => source.cited && !source.fromResult);
  const errors = () => activity()?.errors ?? [];
  const cardTitle = () =>
    (activity()?.searchCount ?? 0) > 0
      ? t("conversation.webSearch.title")
      : t("conversation.webSearch.citations");
  const sourceCount = () =>
    tCount("conversation.webSearch.sourcesCount", "conversation.webSearch.sourcesOne", resultSources().length);
  const termWidth = Math.max(20, Math.floor(windowSize().width / 8) - 6);
  return (
    <If when={!!activity()}>
      <If
        when={platform.idiom === "terminal"}
        else={
          <Card
            testID={`web-search-${segmentId}`}
            accessibilityLabel={t("conversation.webSearch.a11y")}
          >
            <CardHeader
              leading={<Icon name="search" size={iconSize.sm} tint={color.mutedForeground} />}
              title={cardTitle()}
            />
            <CardContent>
              <View style={{ gap: space.md }}>
                <If when={queries().length > 0}>
                  <View testID={`web-search-queries-${segmentId}`} style={{ gap: space.xs }}>
                    <Text style={searchSectionStyle()}>{t("conversation.webSearch.queries")}</Text>
                    <Each of={queries()} key={(query) => query}>
                      {(query, index) => (
                        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
                          <Icon name="search" size={iconSize.xs} tint={color.mutedForeground} />
                          <Text testID={`web-search-query-${segmentId}-${index()}`} style={searchBodyStyle()}>
                            {query()}
                          </Text>
                        </View>
                      )}
                    </Each>
                  </View>
                </If>
                <If when={resultSources().length > 0}>
                  <View testID={`web-search-sources-${segmentId}`} style={{ gap: space.xs }}>
                    <View
                      style={{
                        flexDirection: "row",
                        alignItems: "center",
                        gap: space.xs,
                        flexWrap: "wrap",
                      }}
                    >
                      <Text style={searchSectionStyle()}>{t("conversation.webSearch.sources")}</Text>
                      <Text testID={`web-search-count-${segmentId}`} style={searchMetaStyle()}>
                        {sourceCount()}
                      </Text>
                    </View>
                    <Each of={resultSources()} key={(source) => source.url}>
                      {(source, index) => (
                        <SearchSourceRow
                          source={source}
                          testID={`web-search-source-${segmentId}-${index()}`}
                        />
                      )}
                    </Each>
                  </View>
                </If>
                <If when={citationSources().length > 0}>
                  <View testID={`web-search-citations-${segmentId}`} style={{ gap: space.xs }}>
                    <If when={(activity()?.searchCount ?? 0) > 0}>
                      <Text style={searchSectionStyle()}>{t("conversation.webSearch.citations")}</Text>
                    </If>
                    <Each of={citationSources()} key={(source) => source.url}>
                      {(source, index) => (
                        <SearchSourceRow
                          source={source}
                          testID={`web-search-citation-${segmentId}-${index()}`}
                        />
                      )}
                    </Each>
                  </View>
                </If>
                <If when={errors().length > 0}>
                  <View testID={`web-search-errors-${segmentId}`} style={{ gap: space.xs }}>
                    <Each of={errors()} key={(error) => error}>
                      {(error, index) => (
                        <View
                          testID={`web-search-error-${segmentId}-${index()}`}
                          style={{ flexDirection: "row", alignItems: "flex-start", gap: space.xs }}
                        >
                          <Icon name="alert" size={iconSize.sm} tint={color.danger} />
                          <Text style={{ ...searchBodyStyle(), color: color.danger, flexShrink: 1 }}>
                            {t("conversation.webSearch.error", { message: error() })}
                          </Text>
                        </View>
                      )}
                    </Each>
                  </View>
                </If>
                <If when={activity()?.empty === true}>
                  <Text testID={`web-search-empty-${segmentId}`} style={searchMetaStyle()}>
                    {t("conversation.webSearch.empty")}
                  </Text>
                </If>
              </View>
            </CardContent>
          </Card>
        }
      >
        <View
          testID={`web-search-${segmentId}`}
          accessibilityLabel={t("conversation.webSearch.a11y")}
          style={{ gap: space.xxs }}
        >
          <Text style={searchSectionStyle()}>{cardTitle()}</Text>
          <Each of={queries()} key={(query) => query}>
            {(query, index) => (
              <Text testID={`web-search-query-${segmentId}-${index()}`} style={searchTerminalStyle()}>
                {wrapCells(t("conversation.webSearch.queryLine", { query: query() }), termWidth)}
              </Text>
            )}
          </Each>
          <Each of={resultSources()} key={(source) => source.url}>
            {(source, index) => (
              <SearchTerminalSourceRow
                source={source}
                testID={`web-search-source-${segmentId}-${index()}`}
                termWidth={termWidth}
              />
            )}
          </Each>
          <Each of={citationSources()} key={(source) => source.url}>
            {(source, index) => (
              <SearchTerminalSourceRow
                source={source}
                testID={`web-search-citation-${segmentId}-${index()}`}
                citation
                termWidth={termWidth}
              />
            )}
          </Each>
          <Each of={errors()} key={(error) => error}>
            {(error, index) => (
              <Text
                testID={`web-search-error-${segmentId}-${index()}`}
                style={{ ...searchTerminalStyle(), color: color.danger }}
              >
                {wrapCells(t("conversation.webSearch.error", { message: error() }), termWidth)}
              </Text>
            )}
          </Each>
          <If when={activity()?.empty === true}>
            <Text testID={`web-search-empty-${segmentId}`} style={searchTerminalStyle()}>
              {t("conversation.webSearch.empty")}
            </Text>
          </If>
        </View>
      </If>
    </If>
  );
}

/** `service=api, timeoutMs=2000` — a call's arguments as one readable line,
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
  const joined = parts.join(", ");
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

/** `toolTone` → sg `ToolStatus`: a failed call is sg `error`; ChatView never
 * emits `denied` (no approval gate on a tool call in this projection). */
const toolStatus = (tone: ToolTone): ToolStatus =>
  tone === "failed" ? "error" : tone === "done" ? "done" : "running";

/** One call inside a group: pinned sg `Tool` as-is (status icon/word, title +
 * args description, input/output CodeBlocks and the plugin/MCP children). The
 * status follows `toolTone` (running→running, done→done, failed→error;
 * ChatView never emits `denied`). sg has no paused status, so a call left
 * unfinished while the conversation waits on a decision keeps sg's `running`
 * mark — recorded as the accepted delta (upstream ask: a paused face). */
export function ToolRow(props: { call: ToolCallView }) {
  const key = `tool-${props.call.toolCallId}`;
  // A tool with a ready plugin renderer opens by default, so the AI's UI is
  // visible without a second click. A manual collapse is recorded in the map
  // and wins over the fallback.
  const open = () => isOpen(expandedToolsDetails(), key, hasPluginToolRenderer(props.call.name));
  const tone = toolTone(props.call);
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
  const started = () => props.call.startedAt !== undefined;
  const controller = createDerivedController(
    toolRowMachine,
    () => toolRowStateOf({ tone, started: started() }),
  );
  const toolState = (): ToolState => controller.state();
  return (
    <Tool
      testID={key}
      accessibilityLabel={t("conversation.tool.a11y", { name: props.call.name })}
      title={props.call.name}
      status={toolState() === "failed" ? "error" : toolState() === "done" ? "done" : "running"}
      statusLabels={{
        running: t("conversation.tool.status.running"),
        done: t("conversation.tool.status.done"),
        error: t("conversation.tool.status.failed"),
        denied: t("conversation.tool.status.denied"),
      }}
      description={`${formatArgs(props.call.args, 72)}${duration() ? `, ${duration()}` : ""}`}
      inputLabel={t("conversation.tool.args")}
      outputLabel={t("conversation.tool.result")}
      copyLabel={t("conversation.copy")}
      copiedLabel={t("conversation.copied")}
      input={argumentBody(props.call.args) || t("conversation.tool.none")}
      output={resultText()}
      open={open()}
      onOpenChange={(next) => setOpen(expandedToolsDetails, key, next)}
    >
      {/* A plugin's tool renderer draws inside the call's body; the text stays
          the fallback and the terminal keeps its own row. */}
      <PluginToolRendererSlot call={props.call} />
      {/* An MCP App renders inside the call's body; the text stays the
          fallback for every failure and for the terminal host (P2.7/P2.8). */}
      <McpAppSlot call={props.call} />
      <If when={toolState() === "waiting" || toolState() === "running"}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("conversation.tool.waiting")}</Text>
      </If>
    </Tool>
  );
}

/** One family of a segment's calls, collapsed by default: the segment's own
 * summary line already says how many and how many failed (C9). Pinned sg
 * `Trace` carries the fold and its status mark; the count stays the description. */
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
  const familyStatus = (): TraceStatus => {
    const rollup = props.calls.map(toolTone);
    if (rollup.includes("failed")) return "error";
    if (rollup.includes("running")) return props.waiting ? "pending" : "running";
    return "success";
  };
  return (
    <Trace
      testID={`tool-family-${key}`}
      accessibilityLabel={t("conversation.tool.familyA11y", { family: familyLabel(props.family) })}
      title={familyLabel(props.family)}
      description={t("conversation.tool.familyCount", { count: props.calls.length, detail: familyDetail(props.calls) })}
      icon={FAMILY_ICON[props.family]}
      status={familyStatus()}
      open={open()}
      onOpenChange={(next) => setOpen(expandedFamilies, key, next)}
    >
      {props.calls.map((call) => (
        <ToolRow call={call} />
      ))}
    </Trace>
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
 * takes the same fallback, so one press still collapses it.
 *
 * Owner #604: pinned sg `Trace` is the group surface; `summarizeCalls` stays
 * the summary line and `activity-group-<segment>` stays the id on the trigger
 * (`Trace` puts testID on the line, pressed by its accessible label). */
function ToolGroup(props: { segment: WorkSegment; running: boolean; waiting?: boolean }) {
  const key = props.segment.segmentId;
  const calls = () => props.segment.toolCalls;
  /** The group's initial-open fallback: a ready plugin renderer inside it claims
   * the reader's attention; ordinary groups keep the collapsed default. */
  const pluginRendered = () => calls().some((call) => hasPluginToolRenderer(call.name));
  const open = () => isOpen(expandedTools(), key, pluginRendered());
  const groupStatus = (): TraceStatus => {
    if (calls().length === 0) return props.running ? "running" : "pending";
    const rollup = calls().map(toolTone);
    if (rollup.includes("failed")) return "error";
    if (props.running) return "running";
    // Parked on a decision (waiting) or an unfinished call: the line shows a
    // pending mark, never a running spinner (same gate as the summary words).
    return rollup.includes("running") ? "pending" : "success";
  };
  return (
    <Trace
      testID={`activity-group-${key}`}
      accessibilityLabel={t("conversation.tool.groupA11y")}
      title={summarizeCalls(calls(), props.running)}
      icon="tool"
      status={groupStatus()}
      open={open()}
      onOpenChange={(next) => setOpen(expandedTools, key, next)}
    >
      {groupToolCalls(calls()).map((item) =>
        item.kind === "family" ? (
          <ToolFamilyGroup
            groupId={key}
            family={item.family}
            calls={item.calls}
            waiting={props.waiting}
          />
        ) : (
          <ToolRow call={item.call} />
        ),
      )}
      <If when={calls().length === 0}>
        <Text
          style={{
            fontSize: typeScale.sm,
            color: color.mutedForeground,
            paddingVertical: space.md,
          }}
        >
          {t("conversation.tool.preparing")}
        </Text>
      </If>
    </Trace>
  );
}

/** The activity spine's layout: reasoning and tool evidence sit beside the
 * answer in one column. Owner #604 dropped the old 2px brand rail: sg
 * `Reasoning` carries its own left border and sg `Trace`/`Tool` are quiet
 * surface panes, so a second decorative rail is a Keel ornament on top of
 * their visual (no sg restyle; recorded in the evidence README). */
function WorkActivityRail(props: { children: JSX.Element }) {
  return (
    <View style={{ flexDirection: "row", gap: space.md, paddingLeft: space.xxs }}>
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
    const duration = summary.durationMs ? `, ${formatDuration(summary.durationMs)}` : "";
    const tokens =
      summary.tokensIn || summary.tokensOut
        ? `, ↑${formatTokens(summary.tokensIn)} ↓${formatTokens(summary.tokensOut)}`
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
    <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm, paddingVertical: space.xs }}>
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
  const controller = createDerivedController(
    turnErrorBannerMachine,
    () => turnErrorBannerStateOf({ visible: !!error(), detailOpen: detailOpen() }),
    {
      dismiss: () => store.dismissTurnError(),
      "toggle-detail": (effect) => {
        void effect;
      },
    },
  );
  const machineState = (): TurnErrorBannerState => controller.state();
  return (
    <If when={machineState() !== "hidden"}>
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
                testID="turn-error-detail"
                title={detailOpen() ? t("conversation.error.detailClose") : t("conversation.error.detail")}
                onOpenChange={() => {
                  toggle(expandedTurnErrors, detailKey(), false);
                  controller.dispatch({ type: "toggle-detail" });
                }}
              >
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
            onPress={() => controller.dispatch({ type: "dismiss" })}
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
  const controller = createDerivedController(
    offlineBannerMachine,
    () => offlineBannerStateOf({ offline: store.mode() === "offline" }),
  );
  const machineState = (): OfflineBannerState => controller.state();
  return (
    <If when={machineState() === "offline"}>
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

/** A compaction, as the stream's one rule: pinned sg `Marker` in its legacy
 * divider form (label pill between two hairlines) with the note below. */
function CompactionRow(props: { note?: string }) {
  return (
    <View style={{ paddingVertical: space.sm, gap: space.sm }}>
      <Marker label={t("conversation.compacted")} icon="clock" />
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

/** The header detail for a turn ordinal (jixoai/keel#687 review): only a
 * positive session ordinal renders as `#N`. Non-session turns (assistant-only
 * continuation turns, extra implicit segments) carry `ordinal <= 0`; the
 * header omits the detail rather than printing a bogus `#-1`. Exported so the
 * display rule is pinned by a unit test. */
export { ordinalDetail } from "./messages.machine";

/** The assistant's header: pinned sg `MessageHeader` with the speaker name and
 * the turn's ordinal `#N` as its detail (omitted for non-session turns); the
 * spark→sparkles map (sg maps `spark`→`sparkles`, same glyph in the lucide
 * table) is the as-is icon. `MessageHeader` takes no `testID`; no selector
 * needs one. */
function AssistantHeader(props: { ordinal: number }) {
  return (
    // ui-doctrine: allow-no-sparkles-icon Owner #604 as-is: sg MessageHeader icon="sparkles" (sg maps spark→sparkles, same glyph)
    <MessageHeader name="Keel" detail={ordinalDetail(props.ordinal)} icon="sparkles" ghost />
  );
}

/** The first non-empty line of a segment — the preview a folded segment keeps. */
function firstLineOf(text: string | undefined, max = 64): string {
  const line = (text ?? "")
    .split("\n")
    .map((item) => item.trim())
    .find(Boolean) ?? "";
  return line.length > max ? `${line.slice(0, max - 1)}…` : line;
}

/** Copy with a short in-place confirmation; a failure is never swallowed. */
function CopyPress(props: { id: string; text: string; label?: string }) {
  const copied = () => copiedKey() === props.id;
  const copy = () => {
    void Clipboard.writeText(props.text).then(
      () => {
        copiedKey.set(props.id);
        if (copyRuntime.timer !== undefined) clearTimeout(copyRuntime.timer);
        copyRuntime.timer = setTimeout(() => {
          copiedKey.set(null);
          copyRuntime.timer = undefined;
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

/** The quiet action line under a message: only a pointer over THAT message
 * (or a platform without hover) reveals it — it reserves its place either way,
 * so nothing on screen jumps when it appears (C3). `pinned` overrides the
 * hover gate while a turn is active: its running indicator must always be
 * visible. Owner #604: the row is pinned sg `MessageFooter` (the button
 * children stay kit Button / #601 timestamp); `align` follows the message
 * side.
 *
 * The reveal is keyed by the message's own hover key (`user:<requestId>` or
 * `turn:<turnId>`), never the shared turn id: a turn holding a user message
 * and an assistant reply has two action lines, and keying both on the turn
 * revealed two copy buttons at once under one pointer (Owner #759). */
function ActionLine(props: {
  hoverKey: string;
  time?: number;
  pinned?: () => boolean;
  align?: "start" | "end";
  testID?: string;
  children: JSX.Element | JSX.Element[];
}) {
  const revealed = () => props.pinned?.() === true || actionsAlwaysVisible() || hoveredTurn() === props.hoverKey;
  // `formatTime` answers "" for a missing/epoch stamp: no empty Text either.
  const stamp = () => formatTime(props.time);
  return (
    <View
      testID={props.testID}
      style={{
        width: "100%",
        minHeight: space["2xl"],
        opacity: revealed() ? 1 : 0,
        pointerEvents: revealed() ? "auto" : "none",
        transitionProperty: "opacity",
        transitionDuration: reduceMotion() ? motion.instant : motion.base,
      }}
    >
      <View style={{ flex: 1 }}>
        <MessageFooter align={props.align} ghost>
          {/* The footer's row holds Copy answer + Retry + the stamp at 768 px in
              English (281 px of content in a 249 px column): wrap onto a
              second line instead of painting the stamp past the column (P1-D-01
              follow-up on chat-tools-open-en-768; pre-existing, visible since
              the actions scroll into view). Layout-only wrapper; no sg paint. */}
          <View
            style={{
              flexDirection: "row",
              flexWrap: "wrap",
              alignItems: "center",
              columnGap: space.sm,
              rowGap: space.xxs,
              width: "100%",
              minWidth: 0,
              justifyContent: props.align === "end" ? "flex-end" : "flex-start",
            }}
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
        </MessageFooter>
      </View>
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
  const controller = createDerivedController(
    turnRowMachine,
    () =>
      turnStateOf(
        turnFactsOf(props.turn(), {
          isLastRunning: props.isLastRunning(),
          waiting: props.waiting(),
          partialText: props.partialText(),
        }),
      ),
  );
  const machineState = (): TurnState => controller.state();
  const synthetic = () => machineState() === "synthetic";
  const streaming = () => machineState() === "streaming";
  /** The streaming preview lands inside the last segment — the place the
   * committed text will occupy — and only floats free before any segment
   * exists (C7). */
  const streamInSegment = () =>
    turnStreamPosition(machineState(), { hasSegments: (props.turn()?.workSegments.length ?? 0) > 0 }) === "segment";
  /** The running turn's persistent loading state: whole turn (before words,
   * streaming, thinking, tool calls) except while parked on an approval. A
   * settling turn is still an open run (the verifier is working), so it keeps
   * the indicator too. */
  const runningActive = () => {
    const current = machineState();
    return current === "running" || current === "streaming";
  };
  // A running turn with no ledger timestamp still needs a started-at
  // reference for 工作中 N 秒. Remember when this turn (in this session) was
  // first seen running; the reference is local to the renderer and never
  // written into the view. A turn change or settle resets it.
  // A recycled row can briefly read an evicted turn (windowed prepend) or a
  // sentinel cell between renders: the guarded key keeps the effect safe.
  const localRunKey = () => {
    const turn = props.turn();
    return turn ? `${props.sessionId()}:${turn.turnId}` : "";
  };
  effect(() => {
    const key = localRunKey();
    if (!key) return;
    const active = runningActive();
    const current = untracked(localRunStart);
    if (!active) {
      if (current?.key === key) localRunStart.set(null);
      return;
    }
    if (current?.key === key) return;
    localRunStart.set({ key, at: Date.now() });
  });
  cleanup(() => {
    const key = localRunKey();
    if (key && untracked(localRunStart)?.key === key) localRunStart.set(null);
  });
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
  /** The assistant message's own hover key: hovering the reply reveals its
   * action line only (not the user message's copy above it, Owner #759). */
  const assistantHoverKey = () => `turn:${props.turn().turnId}`;
  return (
    <View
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
              sessionId={props.sessionId()}
              input={input}
              attachments={props.attachmentsFor(input.requestId)}
              running={props.turn().status === "running"}
              copySuppressed={runningActive() && !!copyText()}
            />
          ))}
          <View
            onMouseEnter={() => hoveredTurn.set(assistantHoverKey())}
            onMouseLeave={() => {
              if (hoveredTurn() === assistantHoverKey()) hoveredTurn.set(null);
            }}
            style={{ width: "100%" }}
          >
            <Message align="start" testID={`msg-assistant-${props.turn().turnId}`}>
              {/* ui-doctrine: allow-no-sparkles-icon Owner #604 as-is: sg MessageAvatar icon="sparkles" (sg maps spark→sparkles, same glyph) */}
              <MessageAvatar name="Keel" icon="sparkles" size="sm" accessibilityLabel="" />
              <MessageContent testID={`msg-assistant-content-${props.turn().turnId}`}>
                <AssistantHeader ordinal={props.turn().ordinal} />
                {/* sg `MessageContent` is a flex column with `alignItems:
                    flex-start` (ai.tsx); without a stretch width its children
                    shrink-to-fit to max-content and the markdown TextView lays
                    out wider than the 252 px column at 768, painting past the
                    row's 16 px padding to the card border (P1-D-01). A
                    layout-only stretch wrapper keeps every row inside the
                    column; no sg paint or typing change. */}
                <View style={{ width: "100%", minWidth: 0, gap: space.md }}>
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
                        const localStart = localRunStart();
                        const elapsed =
                          segment.startedAt !== undefined
                            ? formatElapsed(props.now() - segment.startedAt)
                            : localStart?.key === localRunKey()
                              ? formatElapsed(Math.max(0, props.now() - localStart.at))
                              : "";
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
                    const segmentPreview = () => {
                      const kind = segmentHintKind({
                        open: foldOpen(),
                        isLast: isLast(),
                        hasText: !!segment.assistantText,
                        hasThinking: !!segment.assistantThinking,
                        toolCount: segment.toolCalls.length,
                      });
                      if (kind === "text") return firstLineOf(segment.assistantText);
                      if (kind === "thinking") return firstLineOf(segment.assistantThinking);
                      if (kind === "tools") {
                        return segment.toolCalls.length === 1
                          ? t("conversation.segment.toolsOne")
                          : t("conversation.segment.tools", { count: segment.toolCalls.length });
                      }
                      return "";
                    };
                    const headerVisible = () =>
                      props.turn().workSegments.length > 1 || (isLast() && props.turn().status === "running");
                    const segmentBody = () => (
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
                        {/* Search activity and its sources sit above the
                            answer the search informed; replay never renders. */}
                        <SearchSources segment={segment} />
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
                    );
                    return (
                      <View style={{ gap: space.md }}>
                        <If when={index > 0 && !!segment.triggerInput}>
                          <Marker label={t("conversation.segment.guideDivider")} />
                        </If>
                        <If when={headerVisible()} else={segmentBody()}>
                          <If
                            when={foldable()}
                            else={
                              <View style={{ gap: space.md }}>
                                <View style={{ height: space["3xl"], paddingHorizontal: space.sm, justifyContent: "center" }}>
                                  <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.mutedForeground }}>
                                    {segmentLabel()}
                                  </Text>
                                </View>
                                {segmentBody()}
                              </View>
                            }
                          >
                            <Collapsible
                              open={foldOpen()}
                              title={segmentLabel()}
                              description={segmentPreview()}
                              icon="layers"
                              onOpenChange={(next) => setOpen(expandedSegments, segmentKey, next)}
                            >
                              {segmentBody()}
                            </Collapsible>
                          </If>
                        </If>
                        {/* The latest answer is never inside the fold. The live
                            preview is an overlay, never a second copy of the
                            settled body:
                              duplicate: the partial equals the committed text (a
                                resumed snapshot / stale frame replaying the
                                committed body) OR is only a strict prefix of it
                                (the new step has not caught up with the longer
                                committed paragraph) -> the committed paragraph
                                renders once; the partial is hidden (Owner #759;
                                review P1-1);
                              extend: the partial strictly continues the committed
                                text -> only the streaming preview renders;
                              preview: a genuinely new step's text (a multi-step
                                tool turn) -> the committed steps stay above it. */}
                        <If
                          when={
                            !!segment.assistantText &&
                            isLast() &&
                            turnStreamPreview(
                              streamInSegment() ? props.partialText() : undefined,
                              segment.assistantText,
                            ) !== "extend"
                          }
                        >
                          <AssistantText text={segment.assistantText ?? ""} streaming={false} />
                        </If>
                        <If
                          when={
                            streamInSegment() &&
                            isLast() &&
                            ["extend", "preview"].includes(
                              turnStreamPreview(props.partialText(), segment.assistantText),
                            )
                          }
                        >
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
                  <If when={runningActive() || !!copyText() || retryable()}>
                    {/* 复制/重试/时间 for the turn's answer (C3); while the turn is
                        running the same bottom row carries the persistent loading
                        indicator — pinned sg TurnStatus, which renders the localized
                        status label (运行中 / Running) beside its motion glyph, so
                        the earlier "no 'thinking…' words: motion only" note no
                        longer applies; no sg English elapsed formatter is shown.
                        #601 owns the visibility gate. */}
                    <ActionLine hoverKey={assistantHoverKey()} time={settledTime()} pinned={runningActive} testID={`actions-${props.turn().turnId}`}>
                      <If when={runningActive()}>
                        <SgTurnStatus activity="running" label={t("runState.running")} testID="turn-running-indicator" />
                      </If>
                      {/* 复制回答 carries the turn's merged answer text. While
                          the turn is running this pinned row is the ONE copy
                          action on screen: the user message's own copy line is
                          suppressed while the answer exists (Owner #759). */}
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
              </MessageContent>
            </Message>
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
export { typingResumeRetry } from "./approval-card.machine";
export type { TypingResumeRetry } from "./approval-card.machine";

/** One question of a multi-question decision card. Each row locks
 * independently: an answered/skipped question shows its durable answer and is
 * no longer editable while the other questions remain answerable. */
export function BatchQuestionRow(props: {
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
  const controller = createDerivedController(
    batchQuestionMachine,
    () =>
      batchQuestionStateOf({
        open: props.decision().status === "open",
        answered: answer() !== undefined,
        submitting: props.submitting(),
        readOnly: props.readOnly === true,
      }),
  );
  const machineState = (): BatchQuestionState => controller.state();
  const lockedQuestion = () => machineState() === "locked";
  const disabled = () => machineState() === "disabled" || lockedQuestion();
  const draftKey = () => `${props.decision().decisionId}:${props.questionId}`;
  const draft = () => batchQuestionDrafts()[draftKey()] ?? "";
  const setDraft = (value: string) => updateRecord(batchQuestionDrafts, draftKey(), value);
  const submit = () => {
    const text = draft().trim();
    if (!text || disabled()) return;
    setDraft("");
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
            borderRadius: radius.md,
            ...corners(),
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
                onChange={(value) => setDraft(value)}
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
  // Per-decision view values live in the domain runtime seam keyed by decision
  // id, so a recycled card keeps its draft/reveal/pause-narrow facts and this
  // Weight component declares no local signal.
  const decisionKey = () => props.decision().decisionId;
  const cardNarrow = () => approvalCardNarrow()[decisionKey()] ?? false;
  const setCardNarrow = (value: boolean) => updateRecord(approvalCardNarrow, decisionKey(), value);
  const pausedRaw = () => props.decision().status === "open" && props.decision().paused === true;
  const expiredRaw = () => {
    const deadline = props.timeoutAt();
    // A paused server countdown cannot expire: the durable deadline keeps
    // running in wall-clock terms, but the server will not fire it until
    // resume. The card must not lock itself on that stale comparison.
    return props.decision().status === "open" && !pausedRaw() && deadline !== undefined && props.now() >= deadline;
  };
  const controller = createDerivedController(
    approvalMachine,
    (): ApprovalState =>
      approvalStateOf({
        status: props.decision().status,
        paused: pausedRaw(),
        expired: expiredRaw(),
        submitting: props.submitting(),
        readOnly: props.readOnly === true,
        conflict: !!props.conflict?.(),
      }),
  );
  const machineState = (): ApprovalState => controller.state();
  const open = () => approvalIsOpen(machineState());
  const answered = () => machineState() === "answered";
  const timedOut = () => machineState() === "timeout";
  const cancelled = () => machineState() === "cancelled";
  const paused = () => machineState() === "paused";
  const expired = () => machineState() === "expired";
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
  const promptDraft = () => approvalPromptDrafts()[decisionKey()] ?? "";
  const setPromptDraft = (value: string) => updateRecord(approvalPromptDrafts, decisionKey(), value);
  /** The server declared the free-text answer secret; only this marker masks
   * the input. Kind, option ids and the prompt are never a masking basis. */
  const sensitive = () => props.decision().sensitive === true;
  /** Whether a sensitive field is currently shown in plain text. The reveal is
   * the reader's explicit choice and resets when the card settles. */
  const revealed = () => approvalRevealed()[decisionKey()] === true;
  const setRevealed = (value: boolean) => updateRecord(approvalRevealed, decisionKey(), value);
  /** True when THIS card paused the server countdown because the reader
   * started typing. It stays true until a resume write is ACCEPTED, so a
   * refused/blurred/unmounted attempt can be retried instead of silently
   * leaving a safety approval frozen. An explicit pause never sets it. */
  const pausedByTyping = () => approvalPausedByTyping()[decisionKey()] === true;
  const setPausedByTyping = (value: boolean) => updateRecord(approvalPausedByTyping, decisionKey(), value);
  /** A resume is owed but a countdown write was in flight; retry when it
   * settles (never clear `pausedByTyping` before the server accepts). */
  const resumeWhenIdle = () => approvalResumeWhenIdle()[decisionKey()] === true;
  const setResumeWhenIdle = (value: boolean) => updateRecord(approvalResumeWhenIdle, decisionKey(), value);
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
  const locked = () => approvalLocked(machineState());
  const adjust = (mode: "pause" | "resume") =>
    props.onAdjustDeadline(props.decision().decisionId, mode, props.sessionId);
  /** Resume only a TYPING pause, and only claim success when the server took
   * the write. If another countdown write is in flight, remember the debt and
   * let the effect below retry once it settles. */
  const resumeTypingPause = async (): Promise<boolean> => {
    if (!pausedByTyping()) return false;
    if (!open()) {
      // The decision settled (answered/timed out/cancelled): nothing to re-arm.
      setPausedByTyping(false);
      setResumeWhenIdle(false);
      return false;
    }
    if (props.adjusting?.() === true) {
      setResumeWhenIdle(true);
      return false;
    }
    const accepted = await adjust("resume");
    if (accepted) {
      setPausedByTyping(false);
      setResumeWhenIdle(false);
      return true;
    }
    if (props.adjusting?.() === true) setResumeWhenIdle(true);
    return false;
  };
  const resumeOnLeave = () => {
    if (pausedByTyping()) void resumeTypingPause();
  };
  effect(() => {
    if (!resumeWhenIdle()) return;
    if (props.adjusting?.() === true) return;
    if (!pausedByTyping() || !open()) {
      setResumeWhenIdle(false);
      return;
    }
    setResumeWhenIdle(false);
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
    setPausedByTyping(true);
    void adjust("pause");
  };
  const changeDraft = (value: string) => {
    setPromptDraft(value);
    if (value.length > 0) pauseForTyping();
  };
  // A settled card must not keep a sensitive draft in its input state: the
  // field unmounts, and a later reopen starts masked and empty.
  effect(() => {
    if (open()) return;
    if (promptDraft() !== "") setPromptDraft("");
    if (revealed()) setRevealed(false);
  });
  const submitPrompt = async () => {
    const text = promptDraft().trim();
    if (!text || locked()) return;
    const decisionId = props.decision().decisionId;
    await props.onAnswer(decisionId, "", text);
    if (!open()) {
      setPromptDraft("");
      setRevealed(false);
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
          setPausedByTyping(false);
          setResumeWhenIdle(false);
        } else if (pausedByTyping() && props.adjusting?.() === true) {
          setResumeWhenIdle(true);
        }
      })();
    } else {
      // Explicit pause is the reader's choice: it never sets pausedByTyping,
      // so blur/unmount/background must not silently resume it.
      void adjust("pause");
    }
  };
  const keyboardReady = () => machineState() === "open" && props.active();
  if (platform.idiom === "terminal") {
    keymap.bind("up", () => keyboardReady() && moveCursor(-1), { when: "notEditing" });
    keymap.bind("left", () => keyboardReady() && moveCursor(-1), { when: "notEditing" });
    keymap.bind("down", () => keyboardReady() && moveCursor(1), { when: "notEditing" });
    keymap.bind("right", () => keyboardReady() && moveCursor(1), { when: "notEditing" });
    keymap.bind("enter", () => keyboardReady() && answerCursor(), { when: "notEditing", overFocused: "pointer" });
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
        : timedOut() || machineState() === "expired"
          ? t("approval.title.timedOut")
          : t("approval.title.pending");
  /** Waiting — the card is parked on the human — is the warning family: this
   * theme has no `interaction-confirmation-*` pair (zcode's green waiting
   * treatment), so the warning tokens carry it. Registered deviation. A
   * cancelled card is neutral (not waiting, not a warning) and an answered
   * card carries the success family; warning stays an accent, never body ink. */
  const waiting = () => approvalWaiting(machineState());
  const expiredState = () => expired() || machineState() === "expired";
  const icon = (): IconName =>
    cancelled() ? "x" : answered() ? "check" : waiting() && !expiredState() ? "alert" : "clock";
  const ink = () =>
    answered()
      ? color.success
      : cancelled()
        ? color.mutedForeground
        : waiting() || timedOut() || expiredState()
          ? color.warning
          : color.mutedForeground;
  const fill = () =>
    answered()
      ? color.successTint
      : cancelled()
        ? color.muted
        : waiting() || timedOut() || expiredState()
          ? color.warningTint
          : color.muted;
  const dimmed = () => answered() || cancelled() || timedOut() || expiredState();

  return (
    <View
      onLayout={(event) => {
        const narrow = event.bounds.size.width < 340;
        if (narrow !== cardNarrow()) setCardNarrow(narrow);
      }}
      style={{ flexDirection: "column" }}
    >
      {/* The row's `px-4`, as the turns have it: the decision row carries no
          inner pad while the composer dock carries 16 (`COMPOSER_DOCK_INSET_PX`),
          so the card keeps the same left/right edge. Inside, the sg `CardHeader`
          and `CardContent` own the card's one 16px inset, one surface and one
          border — its content never touches the edge, and the options are the
          card's actions, not floating pills. */}
      <Card
        testID="approval-card"
        accessibilityLabel={t("approval.a11y", {
          question: props.decision().question || t("approval.question.fallback"),
        })}
        style={{ marginHorizontal: cardNarrow() ? space.md : space.xl }}
      >
        <CardHeader
          leading={
            <View
              style={{
                width: box.mark,
                height: box.mark,
                borderRadius: radius.md,
                ...corners(),
                alignItems: "center",
                justifyContent: "center",
                backgroundColor: fill(),
              }}
            >
              <Icon name={icon()} size={iconSize.sm} tint={ink()} />
            </View>
          }
          title={title()}
          titleTestID="approval-state-title"
          action={
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                justifyContent: "flex-end",
                gap: space.xs,
                flexWrap: "wrap",
                flexShrink: 1,
              }}
            >
              <If when={batch()}>
                <Badge
                  variant="secondary"
                  label={t("approval.batch", {
                    total: props.decision().questions?.length ?? 0,
                    remaining: batchRemaining(),
                  })}
                />
              </If>
              <If when={(machineState() === "open" || machineState() === "paused" || machineState() === "submitting") && props.timeoutAt() !== undefined}>
                {/* The deadline is the ledger's own (`store.decisionTimeout`);
                    the waiting time is a token, not a progress bar. While paused
                    the remaining time is frozen at `pausedAt` and the badge says so. */}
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
          }
        />
        <CardContent>
          <Text
            testID="approval-question"
            style={{
              userSelect: "text",
              fontSize: typeScale.base,
              lineHeight: Math.round(typeScale.base * lineHeight.normal),
              fontWeight: weight.medium,
              color: dimmed() ? color.mutedForeground : color.foreground,
            }}
          >
            {batch() && !props.decision().question
              ? t("approval.batchPrompt")
              : props.decision().question || (batch() ? t("approval.batchPrompt") : t("approval.question.fallback"))}
          </Text>
          <If when={open()}>
            {/* The decision's consequence, next to the question: the filled
                recommended option is a hierarchy mark, not a promise of safety.
                The warning ink stays on the mark; the sentence reads as muted
                body copy instead of a coloured paragraph. */}
            <View testID="approval-risk" style={{ flexDirection: "row", alignItems: "flex-start", gap: space.xs }}>
              <Icon name="alert" size={iconSize.xs} tint={color.warning} />
              <Text
                style={{
                  flex: 1,
                  minWidth: 0,
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.mutedForeground,
                }}
              >
                {t("approval.risk")}
              </Text>
            </View>
          </If>
          <If when={(machineState() === "open" || machineState() === "paused" || machineState() === "submitting") && props.timeoutAt() !== undefined && props.canAdjust?.() !== false}>
            {/* Owner request (#299): a stop-countdown control. It maps to the
                server pause mode, which freezes the durable countdown without
                cancelling the decision; the label says exactly that. One row:
                the control, then the hint in the remaining width. */}
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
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
              <Text
                style={{
                  flex: 1,
                  minWidth: 0,
                  fontSize: typeScale.xs,
                  lineHeight: Math.round(typeScale.xs * lineHeight.normal),
                  color: color.mutedForeground,
                }}
              >
                {paused() ? t("approval.resumeHint") : t("approval.pauseHint")}
              </Text>
            </View>
          </If>
          <If when={!!props.conflict?.()}>
            <View
              testID="approval-conflict"
              role="alert"
              style={{
                flexDirection: "row",
                alignItems: "flex-start",
                gap: space.sm,
                padding: space.md,
                borderRadius: radius.md,
                ...corners(),
                backgroundColor: color.warningTint,
              }}
            >
              <Icon name="alert" size={iconSize.sm} tint={color.warning} />
              <Text
                style={{
                  flex: 1,
                  minWidth: 0,
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.foreground,
                }}
              >
                {props.conflict?.() ?? ""}
              </Text>
            </View>
          </If>
          {/* Permission state: the decision stays visible, but this surface cannot
              answer it. The reason and the next step are stated instead of leaving
              a silently disabled option list. */}
          <If when={machineState() === "readonly"}>
            <View
              testID="approval-readonly"
              style={{
                flexDirection: "row",
                alignItems: "flex-start",
                gap: space.sm,
                padding: space.md,
                borderRadius: radius.md,
                ...corners(),
                backgroundColor: color.muted,
              }}
            >
              <Icon name="lock" size={iconSize.sm} tint={color.mutedForeground} />
              <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
                <Text style={{ fontSize: typeScale.caption, fontWeight: weight.semibold, color: color.foreground }}>
                  {t("approval.readOnly.title")}
                </Text>
                <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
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
                      <View style={{ gap: space.md }}>
                        <If when={batch() && props.canBatch?.() !== false}>
                          <View testID="approval-batch" style={{ gap: space.sm }}>
                            {(props.decision().questions ?? []).map((question, index) => (
                              <>
                                <If when={index > 0}>
                                  <View testID={`approval-batch-separator-${index}`}>
                                    <Separator />
                                  </View>
                                </If>
                                <BatchQuestionRow
                                  decision={() => props.decision()}
                                  questionId={question.questionId}
                                  readOnly={props.readOnly}
                                  submitting={() => props.submitting()}
                                  canSkip={props.canSkip}
                                  onAnswer={props.onAnswer}
                                />
                              </>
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
                                    onPress={() => setRevealed(!revealed())}
                                  />
                                  <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, lineHeight: Math.round(typeScale.xs * lineHeight.normal), color: color.mutedForeground }}>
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
                            {/* Approval choices are actions, not a persistent toggle set.
                                The option rows are the kit's Button as-is: recommended is
                                the one solid primary surface, the others outline glass. */}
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
                                      selected={onCursor() && !recommended()}
                                      disabled={locked()}
                                      accessibilityLabel={option.label}
                                      testID={`approval-option-${option.optionId}`}
                                      onPress={() => {
                                        const step = controller.dispatch({
                                          type: "answer",
                                          decisionId: props.decision().decisionId,
                                          optionId: option.optionId,
                                        });
                                        if (step.error) return;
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
                                        borderRadius: radius.md,
                                        ...corners(),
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
                                        {/* The recommended row is the primary button surface; the
                                            badge must take the primary ink (not the secondary tone,
                                            which is the opposite scheme's ink and collapses to 1:1
                                            on the dark primary and 1.07:1 on the light one). */}
                                        <Badge variant="default" label={t("approval.recommended")} />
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
                                const step = controller.dispatch({
                                  type: "skip",
                                  decisionId: props.decision().decisionId,
                                });
                                if (step.error) return;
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
                        <If when={machineState() === "submitting"}>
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
                      <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.caption, lineHeight: Math.round(typeScale.caption * lineHeight.normal), color: color.mutedForeground }}>
                        {t("approval.cancelledBody")}
                      </Text>
                    </View>
                  </If>
                }
              >
                <View testID="approval-timed-out" style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                  <Icon name="clock" size={iconSize.sm} tint={color.warning} />
                  <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.caption, lineHeight: Math.round(typeScale.caption * lineHeight.normal), color: color.mutedForeground }}>
                    {t("approval.timedOutBody")}
                  </Text>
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
                borderRadius: radius.md,
                ...corners(),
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
        </CardContent>
      </Card>
    </View>
  );
}

/** A guide that has not landed yet (C12). It is shown at the tail of the
 * stream — the place it will be injected — instead of a banner above the
 * composer, so a reader sees where the guidance is going to arrive. */
export function GuideWaitingRow(props: { item: QueueItemView; stopping: boolean }) {
  const controller = createDerivedController(
    guideWaitingRowMachine,
    () => guideStateOf({ stopping: props.stopping }),
  );
  const machineState = (): GuideState => controller.state();
  const ink = () => (machineState() === "stopping" ? color.warning : color.brand);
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
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        {machineState() === "stopping" ? (
          <Icon name="clock" size={iconSize.sm} tint={ink()} />
        ) : (
          <Spinner size={iconSize.sm} tint={ink()} />
        )}
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: ink() }}>
          {machineState() === "stopping" ? t("conversation.guide.stopping") : t("conversation.guide.waiting")}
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
        {machineState() === "stopping" ? t("conversation.guide.queuedHint") : t("conversation.guide.hint")}
      </Text>
    </Card>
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
  // Kept reactive: a language switch re-reads the three suggestion keys
  // without a reload (the component body runs once; every read sits in the
  // JSX getter).
  const controller = createDerivedController(
    emptyConversationMachine,
    () => welcomeStateOf({ suggestions: props.suggestions !== false, prefilled: false }),
    { "prefill-composer": (effect) => props.onSuggestion(effect.detail ?? "") },
  );
  const machineState = (): WelcomeState => controller.state();
  const suggestionOptions = () => [
    { id: "suggestion-1", label: t("welcome.suggestion1"), icon: "message" as const, testID: "conversation-welcome-suggestion-1" },
    { id: "suggestion-2", label: t("welcome.suggestion2"), icon: "message" as const, testID: "conversation-welcome-suggestion-2" },
    { id: "suggestion-3", label: t("welcome.suggestion3"), icon: "message" as const, testID: "conversation-welcome-suggestion-3" },
  ];
  return (
    <View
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
          Owner #604: the rows are the pinned sg `Suggestion` as-is in its
          `rows` layout (44 pt floor, `rowMinHeight` 56 for the welcome band) —
          each option carries its own `testID` and its accessible name is the
          suggestion text. The wrapper is layout-only (the reading measure). */}
      <If when={machineState() !== "no-suggestions" && props.suggestions !== false}>
        <View style={{ width: "100%", maxWidth: workshop.welcomeMeasure }}>
          <Suggestion
            layout="rows"
            rowMinHeight={rowHeight.band}
            suggestions={suggestionOptions()}
            onSelect={(option) => controller.dispatch({ type: "pick", text: option.label })}
          />
        </View>
      </If>
    </View>
  );
}
