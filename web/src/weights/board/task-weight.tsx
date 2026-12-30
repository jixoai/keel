// BoardThread + BoardTaskCard + the action dialogs — keel-board-v1 tasks
// 15.2/15.3/15.4.
//
// The task page is a working log, not a dashboard: the root task card sits
// above/next to its thread, the actions come from the server's `moves` only,
// and every dangerous action asks once with its consequence spelled out. The
// claim token lives in the data layer's memory; a reload shows one truth —
// 「认领凭据不在本标签页」— and waits for expiry or an owner action.
import { effect, keymap, Text, View } from "nsh";
import { t } from "nsh/i18n";
import {
  AlertDialog,
  Badge,
  Button,
  Card,
  Checkbox,
  Collapsible,
  Dialog,
  Empty,




  Input,
  Progress,
  RadioGroup,
  ScrollArea,
  Select,
  Sheet,
  Textarea,
  color,
  font,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  column,
  controlHeight,
  corners,
  rowHeight,
  box,
  overlay,} from "../../ui/kit";
import {
  boardActorAvatarFileId,
  boardActorAvatarUrl,
  boardMoveLabel,
  BOARD_KEY_MOVES,
  boardActorName,
  boardAgeText,
  boardClock,
  boardDeadlineText,
  boardFailureCopy,
  boardLeaseFacts,
  boardNeedsFact,
  boardPlatformLabel,
  boardProviderErrorLine,
  boardRenderableMoves,
  boardStateIcon,
  boardStateLabel,
  boardStateTone,
  boardStore,
  boardThreadRefLabel,
  boardTimeShort,
  boardVisibleLabels,
  effectiveTaskState,
  hasMove,
  type BoardMove,
  type BoardQueueRow,
  type BoardTone,
} from "../../data/board";
import type { BoardActorView, BoardMessageView, BoardTaskCopy, BoardTaskView } from "../../data/board-wire";
import { can } from "../../data/permissions";
import { StoredIcon } from "../../ui/stored-icon";
import {
  BookAvatar,
  FactLine,
  Hairline,
  PageError,
  PageLoading,
  PressRow,
  SectionLabel,
  StateNote,
  copyText,
  formatWhen,
  touchStyle,
} from "./atoms";
import { createDerivedWeightController, createWeightController } from "./runtime";
import { WeightRoot } from "./faces";
import type { WeightPort } from "../types";
import { machine as taskMachine, boardTaskStateOf, type BoardTaskEvent, type BoardTaskFacts, type BoardTaskState } from "./task.machine";
import { machine as composerMachine, composerStateOf, type BoardComposerEvent, type BoardComposerFacts, type BoardComposerState } from "./composer.machine";
import { machine as taskCardMachine, boardTaskCardStateOf, type BoardTaskCardEvent, type BoardTaskCardFacts, type BoardTaskCardState } from "./task-card.machine";
import { machine as foldMachine, type BoardFoldEvent, type BoardFoldState } from "./fold.machine";
import type { BoardDialogFacts } from "./dialog.machine";
import { boardViewMobile, boardViewReadOnly, boardViewTwoPane } from "../../embed/board-runtime";
import {
  boardDialog,
  closeDialog,
  dialogFailed,
  dialogState,
  dialogSubmitted,
  dialogSyncFacts,
  dialogUnavailable,
  openDialog,
  submitDialog,
} from "./dialog-state";
import {
  assignTarget,
  blockKind,
  blockReason,
  cancelReason,
  completeResult,
  failReason,
  needsPicked,
  needsQuery,
  replyDraft,
  unblockNote,
} from "./ui-state";

const toneVariant = (
  tone: BoardTone,
): "default" | "destructive" | "warning" | "success" | "info" | "outline" | "secondary" =>
  tone === "destructive" ? "destructive" : tone === "warning" ? "warning" : tone === "success" ? "success" : tone === "info" ? "info" : tone === "outline" ? "outline" : tone === "default" ? "default" : "secondary";

const twoPane = (): boolean => boardViewTwoPane();

const rowOf = (id: string): BoardQueueRow | undefined => {
  const message = boardStore.cache().messages[id];
  const task = boardStore.cache().tasks[id];
  if (!message || !task) return undefined;
  return {
    id,
    channel: message.channel,
    message,
    task,
    state: task.state,
    labels: message.labels ?? {},
    replies: boardStore.cache().threads[id]?.replyCount ?? 0,
  };
};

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

/** The board actor mark: the stored image when the actor document carries a
 * reference (`/v1/files/<id>` from a Bot's image avatar, or a synced
 * platform's https URL), the one-letter fallback otherwise. 24px is
 * BookAvatar's `sm` step; the outer box keeps that footprint so a row's
 * metrics and hit targets do not change when the image mounts. */
const BOARD_ACTOR_MARK = 24;

function BoardActorAvatar(props: { actor?: BoardActorView | null; name: string }) {
  const reference = () => boardActorAvatarFileId(props.actor?.avatar) || boardActorAvatarUrl(props.actor?.avatar);
  const initials = () => <BookAvatar name={props.name} size="sm" />;
  return (
    <View
      testID="board-actor-mark"
      style={{ width: BOARD_ACTOR_MARK, height: BOARD_ACTOR_MARK, flexShrink: 0, alignItems: "center", justifyContent: "center" }}
    >
      {reference() !== "" ? (
        <StoredIcon
          fileId={reference()}
          size={BOARD_ACTOR_MARK}
          shape="circle"
          testID="board-actor-avatar"
          accessibilityLabel={props.name}
          fallback={initials()}
        />
      ) : (
        <View testID="board-actor-avatar-initials">{initials()}</View>
      )}
    </View>
  );
}

// ---- task card ------------------------------------------------------------

function LeaseBlock(props: { taskId: string; task: BoardTaskView }) {
  const now = () => boardStore.clock();
  const facts = () => boardLeaseFacts(props.task, now(), {
    hasToken: boardStore.heldByThisTab(props.taskId, now()),
    mine: boardStore.isMyActor(props.task.claim?.actor),
  });
  const holderText = () => {
    const holder = facts().holder;
    if (holder === "this-tab") return t("board.lease.heldByThisTab");
    if (holder === "another-tab") return t("board.lease.heldByAnotherTab");
    if (holder === "someone") return t("board.lease.heldBy", { name: boardActorName(boardStore.cache(), props.task.claim?.actor) });
    return "";
  };
  return (
    <View testID="board-task-lease" style={{ flexDirection: "column", gap: space.xs }}>
      <View style={{ flexDirection: "row", alignItems: "baseline", gap: space.sm }}>
        <Text
          testID="board-task-lease-text"
          style={{
            fontFamily: font.mono,
            fontSize: typeScale.section,
            fontWeight: weight.medium,
            color: facts().tone === "danger" ? color.destructive : facts().tone === "warning" ? color.warning : color.foreground,
          }}
        >
          {facts().expired ? t("board.lease.expired") : facts().text}
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{holderText()}</Text>
      </View>
      <Progress
        testID="board-task-lease-progress"
        value={facts().fraction}
        label={facts().expired ? t("board.lease.expired") : t("board.lease.prefix", { text: facts().text })}
      />
    </View>
  );
}

function NeedsList(props: { taskId: string; task: BoardTaskView; onOpenTask: (id: string) => void }) {
  const facts = () => boardNeedsFact(boardStore.cache(), props.task);
  return (
    <View style={{ flexDirection: "column", gap: space.xs }}>
      <SectionLabel
        mobile={boardViewMobile()}
        text={t("board.task.section.needs")}
        note={facts().length ? t("board.needs.completedOf", { done: facts().filter((fact) => fact.done).length, total: facts().length }) : t("board.needs.none")}
      />
      <If when={facts().length > 0}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
          <Each of={facts()} key={(fact) => fact.id}>
            {(fact) => (
              <Badge
                testID={`board-need-${fact().id}`}
                variant={fact().done ? "success" : fact().state === "failed" || fact().state === "canceled" ? "destructive" : "outline"}
                icon={fact().done ? "check" : fact().state === "failed" ? "alert" : "clock"}
                label={`#${fact().id} ${boardStateLabel(fact().state)}`}
                onPress={() => props.onOpenTask(fact().id)}
              />
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}

function TaskFacts(props: { task: BoardTaskView; message: BoardMessageView }) {
  const cache = () => boardStore.cache();
  const owner = () => boardActorName(cache(), props.task.owner);
  const by = () => boardActorName(cache(), props.task.by);
  const source = () => {
    const origin = props.task.origin;
    const copy = props.task.copies?.[0];
    if (origin?.platform === "superagent") return t("board.task.source.superagentTicket");
    if (origin?.platform) return t("board.task.source.platformThread", { platform: boardPlatformLabel(origin.platform) });
    if (copy?.platform) return boardPlatformLabel(copy.platform);
    return t("board.task.source.board");
  };
  return (
    <If
      when={boardViewMobile()}
      else={
        <View style={{ flexDirection: "column", gap: space.xs }}>
          <FactLine label={t("board.task.fact.creator")} value={owner()} />
          <If when={by() !== owner()}>
            <FactLine label={t("board.task.fact.by")} value={by()} />
          </If>
          <FactLine label={t("board.task.fact.assignee")} value={boardActorName(cache(), props.task.for)} />
          <FactLine label={t("board.task.fact.source")} value={source()} />
          <FactLine label={t("board.task.fact.channel")} value={props.message.channel} mono />
        </View>
      }
    >
      <View style={{ flexDirection: "row", flexWrap: "wrap", columnGap: space.md, rowGap: space.xxs }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.task.fact.creator")} <Text style={{ color: color.foreground }}>{owner()}</Text>
        </Text>
        <If when={by() !== owner()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("board.task.fact.by")} <Text style={{ color: color.foreground }}>{by()}</Text>
          </Text>
        </If>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.task.fact.assignee")} <Text style={{ color: color.foreground }}>{boardActorName(cache(), props.task.for)}</Text>
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.task.fact.source")} <Text style={{ color: color.foreground }}>{source()}</Text>
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.task.fact.channel")} <Text style={{ fontFamily: font.mono, color: color.foreground }}>{props.message.channel}</Text>
        </Text>
      </View>
    </If>
  );
}

/** One external copy. The failure sentence stays product-level; the raw
 * provider code is behind an explicit disclosure so an operator can copy it
 * without putting it in every reader's face. */
function CopyRow(props: { copy: BoardTaskCopy }) {
  const fold = createWeightController<BoardFoldState, BoardFoldEvent>(foldMachine);
  const open = () => fold.state() === "expanded";
  const setOpen = (next: boolean) => fold.dispatch({ type: "set", open: next });
  const id = (props.copy.target ?? props.copy.platform ?? "copy").replace(/[^a-zA-Z0-9_-]+/g, "-");
  const copyLabel = () => (props.copy.target ? boardThreadRefLabel(props.copy.target) : boardPlatformLabel(props.copy.platform));
  return (
    <View style={{ flexDirection: "column", gap: space.xxs, minWidth: 0 }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0 }}>
        <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {copyLabel()}
        </Text>
        <Badge
          variant={props.copy.status === "synced" ? "success" : props.copy.status === "failed" ? "destructive" : "warning"}
          label={props.copy.status ?? t("board.task.copy.unknown")}
        />
      </View>
      <If when={!!props.copy.lastError}>
        <Text style={{ fontSize: typeScale.sm, color: color.destructive }}>{boardProviderErrorLine(props.copy.lastError)}</Text>
        <Collapsible
          open={open()}
          testID={`board-task-copy-error-panel-${id}`}
          title={open() ? t("board.task.copy.hideRaw") : t("board.task.copy.showRaw")}
          onOpenChange={(next) => setOpen(next === true)}
        >
          <Text testID={`board-task-copy-error-raw-${id}`} style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
            {t("board.task.copy.rawError", { error: props.copy.lastError ?? "" })}
          </Text>
        </Collapsible>
      </If>
    </View>
  );
}

function CopiesList(props: { task: BoardTaskView }) {
  const copies = props.task.copies ?? [];
  return (
    <If when={copies.length > 0}>
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <SectionLabel text={t("board.task.copies")} mobile={boardViewMobile()} />
        <Each of={copies} key={(copy) => `${copy.target}-${copy.status}`}>
          {(copy) => <CopyRow copy={copy()} />}
        </Each>
      </View>
    </If>
  );
}

function TaskActions(props: { taskId: string; task: BoardTaskView; onOpenTask: (id: string) => void }) {
  const now = () => boardStore.clock();
  const stale = () => boardStore.threadStale();
  const canWrite = () => can("board.write") && !boardViewReadOnly();
  const claimLost = () =>
    canWrite() &&
    effectiveTaskState(props.task, now()) === "claimed" &&
    boardStore.isMyActor(props.task.claim?.actor) &&
    !boardStore.heldByThisTab(props.taskId, now()) &&
    !boardLeaseFacts(props.task, now(), {
      hasToken: false,
      mine: true,
    }).expired;
  const moves = () =>
    boardRenderableMoves(props.task, {
      hasToken: boardStore.heldByThisTab(props.taskId, now()),
      mine: boardStore.isMyActor(props.task.claim?.actor),
      identityKnown: boardStore.meLoaded(),
      now: now(),
    });
  const actionMoves = (): BoardMove[] => moves().filter((move) => move !== "reply");
  const primary = () =>
    (["complete", "claim", "unblock", "reopen"] as BoardMove[]).find((move) => actionMoves().includes(move));
  const secondary = () =>
    (["renew", "release", "block", "assign", "needs"] as BoardMove[]).filter((move) => actionMoves().includes(move));
  const dangerous = () => (["fail", "cancel"] as BoardMove[]).filter((move) => actionMoves().includes(move));
  const overflow = () =>
    actionMoves().filter(
      (move) =>
        move !== primary() &&
        !secondary().includes(move) &&
        !dangerous().includes(move),
    );
  const run = (move: BoardMove) => {
    switch (move) {
      case "claim":
        void boardStore.claim(props.taskId);
        break;
      case "renew":
        void boardStore.renew(props.taskId);
        break;
      case "release":
      case "complete":
      case "fail":
      case "block":
      case "unblock":
      case "reopen":
      case "assign":
      case "needs":
      case "cancel":
        openDialog(move, props.taskId);
        break;
      default:
        break;
    }
  };
  const buttonFor = (move: BoardMove, tier: "primary" | "secondary" | "danger" | "overflow") => (
    <Button
      testID={`board-action-${move}`}
      variant={tier === "primary" ? "default" : tier === "danger" ? "destructive" : "outline"}
      size="field"
      label={boardMoveLabel(move)}
      accessibilityLabel={`${boardMoveLabel(move)} #${props.taskId}`}
      onPress={() => run(move)}
      style={touchStyle(boardViewMobile())}
    />
  );
  return (
    <View testID="board-task-actions" style={{ flexDirection: "column", gap: space.sm }}>
      <If when={props.task.archived === true}>
        <StateNote tone="info" icon="lock" text={t("board.task.status.archived")} />
      </If>
      <If when={props.task.moves === undefined}>
        <StateNote
          testID="board-moves-missing"
          tone="warning"
          icon="alert"
          text={t("board.task.movesMissing")}
        />
      </If>
      <If
        when={
          props.task.moves !== undefined &&
          props.task.archived !== true &&
          actionMoves().length === 0 &&
          !claimLost() &&
          effectiveTaskState(props.task, now()) !== "completed" &&
          effectiveTaskState(props.task, now()) !== "canceled"
        }
      >
        <StateNote
          tone="info"
          icon="lock"
          text={
            canWrite()
              ? t("board.task.noActionsWrite")
              : t("board.task.noActionsRead")
          }
        />
      </If>
      <If when={stale()}>
        <StateNote
          testID="board-stale-write-lock"
          tone="warning"
          icon="refresh"
          text={t("board.task.staleWriteLock")}
        />
      </If>
      <If
        when={
          !stale() &&
          canWrite() &&
          props.task.archived !== true &&
          actionMoves().length > 0
        }
      >
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
            <If when={primary() !== undefined}>{buttonFor(primary()!, "primary")}</If>
            <Each of={secondary()} key={(move) => move}>
              {(move) => buttonFor(move(), "secondary")}
            </Each>
            <Each of={overflow()} key={(move) => move}>
              {(move) => buttonFor(move(), "overflow")}
            </Each>
          </View>
          <If when={dangerous().length > 0}>
            <Hairline />
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
              <Each of={dangerous()} key={(move) => move}>
                {(move) => buttonFor(move(), "danger")}
              </Each>
            </View>
          </If>
        </View>
      </If>
    </View>
  );
}

export function BoardTaskCard(props: {
  taskId: string;
  task: BoardTaskView;
  message: BoardMessageView;
  onOpenTask: (id: string) => void;
  facts?: BoardTaskCardFacts;
}) {
  const now = () => boardStore.clock();
  const canWrite = () => can("board.write") && !boardViewReadOnly();
  const state = () => effectiveTaskState(props.task, now());
  const lease = () => boardLeaseFacts(props.task, now(), {
    hasToken: boardStore.heldByThisTab(props.taskId, now()),
    mine: boardStore.isMyActor(props.task.claim?.actor),
  });
  const claimLost = () =>
    state() === "claimed" && boardStore.isMyActor(props.task.claim?.actor) && !boardStore.heldByThisTab(props.taskId, now()) && !lease().expired;
  const actions = () =>
    boardStore.threadStale()
      ? []
      : boardRenderableMoves(props.task, {
          hasToken: boardStore.heldByThisTab(props.taskId, now()),
          mine: boardStore.isMyActor(props.task.claim?.actor),
          identityKnown: boardStore.meLoaded(),
          now: now(),
        }).filter((move) => move !== "reply");
  // The card's one visible state comes from its pure machine: task state +
  // claim/lease/moves-contract/archived/stale facts. `claim-lost`/`lease-lapsed`
  // map onto the rendered warnings without replacing the state badge.
  const facts = (): BoardTaskCardFacts => ({
    taskState: state(),
    claimLost: claimLost(),
    leaseLapsed: props.task.state === "claimed" && state() === "ready",
    archived: props.task.archived === true,
    movesMissing: props.task.moves === undefined,
    stale: boardStore.threadStale(),
    canWrite: canWrite(),
    actionCount: actions().length,
  });
  const port: WeightPort = {
    move: () => {},
    "copy-link": () => void copyText(`#${props.taskId} ${props.message.channel}`),
  };
  const controller = createDerivedWeightController<BoardTaskCardState, BoardTaskCardEvent>(
    taskCardMachine,
    () => boardTaskCardStateOf(props.facts ?? facts()),
    port,
  );
  const cardMachineState = () => controller.state();
  const dispatch = (event: BoardTaskCardEvent) => {
    controller.dispatch(event);
  };
  return (
    <WeightRoot testID="task-card-weight" title="BoardTaskCard" state={cardMachineState()}>
    <Card
      testID="board-task-card"
      style={{
        padding: boardViewMobile() ? space.md : space.lg,
        gap: boardViewMobile() ? space.sm : space.md,
        flexDirection: "column",
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: space.sm }}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.base, color: color.mutedForeground }}>#{props.taskId}</Text>
        <StateBadge state={state()} testID="board-task-state" />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {claimLost() ? t("board.lease.claimLost") : boardDeadlineText(props.task, props.message, now())}
        </Text>
      </View>
      <If when={!boardStore.meLoaded() && boardStore.meFailure() !== null}>
        <StateNote
          testID="board-identity-unknown"
          tone="warning"
          icon="alert"
          text={
            canWrite()
              ? t("board.task.identityUnknownWrite")
              : t("board.task.identityUnknownRead")
          }
        />
      </If>
      <If when={state() === "claimed" && !claimLost()}>
        <LeaseBlock taskId={props.taskId} task={props.task} />
      </If>
      <If when={cardMachineState() === "lease-lapsed" || (props.task.state === "claimed" && state() === "ready")}>
        <StateNote
          testID="board-lease-ran-out"
          tone="warning"
          icon="clock"
          text={t("board.task.leaseRanOut")}
        />
      </If>
      <If when={claimLost() || cardMachineState() === "claim-lost"}>
        <StateNote
          testID="board-claim-lost"
          tone={canWrite() ? "warning" : "info"}
          icon="alert"
          text={
            canWrite()
              ? t("board.task.claimLostWrite")
              : t("board.task.claimLostRead")
          }
        />
      </If>
      <TaskFacts task={props.task} message={props.message} />
      <NeedsList taskId={props.taskId} task={props.task} onOpenTask={props.onOpenTask} />
      <If when={props.task.blocked !== null && props.task.blocked !== undefined}>
        <StateNote
          testID="board-task-blocked"
          tone="warning"
          icon="alert"
          text={t("board.task.blockedNote", { kind: props.task.blocked?.kind === "awaiting_approval" ? t("board.deadline.awaitingApproval") : t("board.deadline.awaitingReply"), reason: props.task.blocked?.reason ?? "" })}
        />
      </If>
      <If when={(props.task.result ?? "") !== ""}>
        <View style={{ flexDirection: "column", gap: space.xs }}>
          <SectionLabel text={t("board.task.result")} mobile={boardViewMobile()} />
          <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.foreground }}>
            {props.task.result}
          </Text>
        </View>
      </If>
      <If when={(props.task.reason ?? "") !== "" && props.task.state === "failed"}>
        <StateNote testID="board-task-failure" tone="danger" icon="alert" text={t("board.task.failureReason", { reason: props.task.reason ?? "" })} />
      </If>
      <CopiesList task={props.task} />
      <If when={!boardViewReadOnly()}>
        <Hairline />
        <TaskActions taskId={props.taskId} task={props.task} onOpenTask={props.onOpenTask} />
      </If>
      <PressRow
        testID="board-task-copy-link"
        accessibilityLabel={t("board.task.copyLinkA11y", { id: props.taskId })}
        onPress={() => dispatch({ type: "copy-link" })}
        style={{ gap: space.sm }}
      >
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.copyLink")}</Text>
      </PressRow>
    </Card>
    </WeightRoot>
  );
}

// ---- thread ---------------------------------------------------------------

function ReplyBlock(props: { message: BoardMessageView; pending?: boolean }) {
  const author = () => props.message.by?.name ?? props.message.author?.name ?? props.message.by?.handle ?? t("board.task.unknownAuthor");
  return (
    <View
      testID={`board-reply-${props.message.id}`}
      style={{ flexDirection: "column", gap: space.xs, paddingVertical: space.md }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <BoardActorAvatar actor={props.message.by ?? props.message.author ?? null} name={author()} />
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{author()}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {props.pending ? t("board.task.sending") : formatWhen(props.message.createdAt)}
        </Text>
      </View>
      <Text
        style={{
          fontSize: typeScale.base,
          lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
          color: props.pending ? color.mutedForeground : color.foreground,
        }}
      >
        {props.message.text}
      </Text>
    </View>
  );
}

const replyAllowed = (task: BoardTaskView): boolean =>
  task.archived !== true && hasMove(task, "reply");

function Composer(props: { taskId: string; task: BoardTaskView; facts?: BoardComposerFacts }) {
  const canReply = () => replyAllowed(props.task) && !boardStore.threadStale();
  const sending = () => boardStore.replySending();
  const error = () => boardStore.replyError();
  // The reply box's one state: disabled / idle / typing / sending / error /
  // stale, derived from the live facts through the pure composer machine.
  const send = () => {
    if (boardViewReadOnly() || !canReply() || sending()) return;
    const text = replyDraft().trim();
    if (!text) return;
    void boardStore.reply(text).then((ok) => {
      if (ok) replyDraft.set("");
      controller.dispatch({ type: ok ? "sent" : "failed" });
    });
  };
  const controller = createDerivedWeightController<BoardComposerState, BoardComposerEvent>(
    composerMachine,
    () =>
      composerStateOf(
        props.facts ?? {
          allowed: replyAllowed(props.task),
          readOnly: boardViewReadOnly(),
          stale: boardStore.threadStale(),
          sending: boardStore.replySending(),
          error: boardStore.replyError() !== null,
          draft: replyDraft(),
        },
      ),
    { "reply-send": () => send() },
  );
  const state = () => controller.state();
  const dispatch = (event: BoardComposerEvent) => {
    controller.dispatch(event);
  };
  if (!boardViewReadOnly()) keymap.bind("mod+enter", () => submit());
  function submit() {
    if (state() !== "typing") return;
    controller.dispatch({ type: "send" });
  }
  return (
    <View
      testID="board-composer"
      style={{
        flexDirection: "column",
        gap: space.sm,
        paddingTop: space.md,
        borderTopWidth: 1,
        borderTopColor: color.border,
        backgroundColor: color.background,
      }}
    >
      <If when={boardStore.threadStale()}>
        <StateNote tone="warning" icon="refresh" text={t("board.task.staleReply")} />
      </If>
      <If when={canReply()}>
        <Textarea
          testID="board-reply-input"
          value={replyDraft()}
          placeholder={t("board.task.replyPlaceholder")}
          rows={boardViewMobile() ? 2 : 3}
          maxLength={10000}
          disabled={sending() || boardStore.threadStale()}
          accessibilityLabel={t("board.task.replyA11y")}
          onChange={(value) => {
            replyDraft.set(value);
            dispatch({ type: "type", text: value });
          }}
        />
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.replyShortcutHint")}</Text>
          <View style={{ flex: 1 }} />
          <Button
            testID="board-reply-send"
            size="field"
            label={state() === "sending" ? t("board.task.sending") : t("board.task.reply")}
            loading={state() === "sending"}
            disabled={state() === "sending" || state() === "stale" || state() === "idle" || state() === "disabled" || !replyDraft().trim()}
            accessibilityLabel={t("board.task.sendReplyA11y")}
            onPress={submit}
            style={touchStyle(boardViewMobile())}
          />
        </View>
        <If when={error() !== null}>
          <StateNote
            testID="board-reply-error"
            tone="danger"
            icon="alert"
            text={t("board.task.replyError", { message: error()?.message ?? t("board.task.replyFailed") })}
          />
        </If>
      </If>
    </View>
  );
}

export function BoardTaskPage(props: { taskId: string; onBack: () => void; onOpenTask: (id: string) => void; facts?: BoardTaskFacts }) {
  const cache = () => boardStore.cache();
  const row = () => rowOf(props.taskId);
  const thread = () => cache().threads[props.taskId];
  const phase = () => boardStore.threadPhase();
  const error = () => boardStore.threadError();
  const stale = () => boardStore.threadStale();
  const taskKnown = () => row() !== undefined;
  const replies = () => thread()?.replies ?? [];
  const root = () => row()?.message;
  // The page's one visible state comes from its pure machine: first-read
  // loading/error only before a cached root, then stale/ready layout faces.
  const facts = (): BoardTaskFacts => ({
    phase: phase(),
    hasRoot: root() !== undefined,
    stale: stale(),
    mobile: boardViewMobile(),
    twoPane: boardViewTwoPane(),
  });
  const port: WeightPort = {
    back: () => props.onBack(),
    "open-task": (effect) => {
      if (effect.detail) props.onOpenTask(effect.detail);
    },
    retry: () => void boardStore.refreshThread(),
  };
  const controller = createDerivedWeightController<BoardTaskState, BoardTaskEvent>(
    taskMachine,
    () => boardTaskStateOf(props.facts ?? facts()),
    port,
  );
  const state = () => controller.state();
  const dispatch = (event: BoardTaskEvent) => {
    controller.dispatch(event);
  };
  return (
    <WeightRoot testID="board-task-page" title="BoardTaskPage" state={state()}>
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column", gap: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Button
          testID="board-task-back"
          variant="ghost"
          size="default"
          icon="chevron-left"
          label={t("board.task.backQueue")}
          accessibilityLabel={t("board.task.backQueueA11y")}
          onPress={() => dispatch({ type: "back" })}
          style={touchStyle(boardViewMobile())}
        />
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.taskNumber", { id: props.taskId })}</Text>
      </View>
      <If when={state() === "loading"}>
        <PageLoading rows={4} label={t("board.task.loading")} testID="board-task-loading" mobile={boardViewMobile()} />
      </If>
      <If when={state() === "error"}>
        <PageError
          testID="board-task-error"
          title={t("board.task.errorTitle")}
          message={t("board.task.errorMessage", { message: (error()?.message ?? t("board.failure.message.readFailed")).replace(/[。.]$/, "") })}
          requestId={error()?.requestId}
          requestLabel={t("board.common.requestIdLabel")}
          retryLabel={t("board.common.retry")}
          retryA11y={t("board.task.retryA11y")}
          mobile={boardViewMobile()}
          onRetry={() => dispatch({ type: "retry" })}
        />
      </If>
      <If when={state() === "stale" || state() === "ready" || state() === "ready-two-pane" || state() === "ready-compact"}>
        <If when={state() === "stale"}>
          <StateNote
            testID="board-task-stale"
            tone="warning"
            icon="refresh"
            text={t("board.task.stale")}
          >
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm, paddingTop: space.xs }}>
              <Button
                testID="board-task-retry"
                variant="outline"
                size="default"
                icon="refresh"
                label={t("board.common.retry")}
                accessibilityLabel={t("board.task.retryA11y")}
                onPress={() => dispatch({ type: "retry" })}
                style={touchStyle(boardViewMobile())}
              />
            </View>
          </StateNote>
        </If>
        <If
          when={state() === "ready-compact"}
          else={
            <If
              when={state() === "ready-two-pane"}
              else={
                <ScrollArea testID="board-task-scroll" style={{ flex: 1, minHeight: 0 }}>
                  <View style={{ flexDirection: "column", gap: space.lg, paddingBottom: space.xl }}>
                    <BoardTaskCard taskId={props.taskId} task={row()!.task} message={root()!} onOpenTask={props.onOpenTask} />
                    <ThreadBody taskId={props.taskId} root={root()!} replies={replies()} onOpenTask={props.onOpenTask} />
                    <If when={!boardViewReadOnly() && replyAllowed(row()!.task)}>
                      <Composer taskId={props.taskId} task={row()!.task} />
                    </If>
                  </View>
                </ScrollArea>
              }
            >
              <View style={{ flex: 1, minHeight: 0, flexDirection: "row", gap: space.xl }}>
                <View style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
                  <ScrollArea testID="board-task-scroll" style={{ flex: 1, minHeight: 0 }}>
                    <ThreadBody taskId={props.taskId} root={root()!} replies={replies()} onOpenTask={props.onOpenTask} />
                  </ScrollArea>
                  <If when={!boardViewReadOnly() && replyAllowed(row()!.task)}>
                      <Composer taskId={props.taskId} task={row()!.task} />
                    </If>
                </View>
                <View style={{ width: column.inspector, flexShrink: 0, minHeight: 0 }}>
                  <ScrollArea testID="board-task-card-scroll" style={{ flex: 1, minHeight: 0 }}>
                    <BoardTaskCard taskId={props.taskId} task={row()!.task} message={root()!} onOpenTask={props.onOpenTask} />
                  </ScrollArea>
                </View>
              </View>
            </If>
          }
        >
          {/* A phone pins the composer above the bottom tabs: the card and the
              replies scroll under it, so the last action/reply is never hidden
              behind a fixed overlay. */}
          <View style={{ flex: 1, minHeight: 0, flexDirection: "column", gap: space.sm }}>
            <ScrollArea testID="board-task-scroll" style={{ flex: 1, minHeight: 0 }}>
              <View style={{ flexDirection: "column", gap: boardViewMobile() ? space.sm : space.lg, paddingBottom: space.md }}>
                <BoardTaskCard taskId={props.taskId} task={row()!.task} message={root()!} onOpenTask={props.onOpenTask} />
                <ThreadBody taskId={props.taskId} root={root()!} replies={replies()} onOpenTask={props.onOpenTask} />
              </View>
            </ScrollArea>
            <If when={!boardViewReadOnly() && replyAllowed(row()!.task)}>
                      <Composer taskId={props.taskId} task={row()!.task} />
                    </If>
          </View>
        </If>
      </If>
    </View>
    </WeightRoot>
  );
}

function ThreadBody(props: {
  taskId: string;
  root: BoardMessageView;
  replies: BoardMessageView[];
  onOpenTask: (id: string) => void;
}) {
  const pending = () => boardStore.pendingReplies();
  const empty = () => props.replies.length === 0 && pending().length === 0;
  const older = () => boardStore.cache().threads[props.taskId]?.older ?? null;
  const labels = () => boardVisibleLabels(props.root.labels);
  const heading = () => props.root.text.split("\n")[0] ?? "";
  const body = () => props.root.text.split("\n").slice(1).join("\n");
  return (
    <View testID="board-thread" style={{ flexDirection: "column", gap: space.sm }}>
      <View
        testID="board-thread-root"
        style={{
          flexDirection: "column",
          gap: space.sm,
          padding: boardViewMobile() ? space.md : space.lg,
          borderRadius: radius.lg, ...corners(),
          backgroundColor: color.muted,
          borderWidth: 1,
          borderColor: color.border,
        }}
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <BoardActorAvatar
            actor={props.root.by ?? props.root.author ?? null}
            name={props.root.by?.name ?? props.root.author?.name ?? "?"}
          />
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>
            {props.root.by?.name ?? props.root.author?.name ?? t("board.task.unknownAuthor")}
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{formatWhen(props.root.createdAt)}</Text>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>{props.root.channel}</Text>
        </View>
        <View style={{ flexDirection: "column", gap: space.xxs }}>
          <Text
            style={{
              fontSize: typeScale.lg,
              lineHeight: Math.round(typeScale.lg * lineHeight.normal),
              fontWeight: weight.medium,
              color: color.foreground,
            }}
          >
            {heading()}
          </Text>
          <If when={body() !== ""}>
            <Text
              style={{
                fontSize: typeScale.base,
                lineHeight: Math.round(typeScale.base * lineHeight.normal),
                color: color.foreground,
              }}
            >
              {body()}
            </Text>
          </If>
        </View>
        <If when={labels().length > 0}>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
            <Each of={labels()} key={(label) => `${label.key}:${label.value}`}>
              {(label) => <Badge variant={toneVariant(label().tone)} label={label().text} />}
            </Each>
          </View>
        </If>
      </View>
      <If when={empty()}>
        <Empty testID="board-thread-empty" accessibilityLabel={t("board.task.emptyThreadTitle")} icon="message" title={t("board.task.emptyThreadTitle")} description={t("board.task.emptyThreadDescription")} />
      </If>
      <Each of={props.replies} key={(reply) => reply.id}>
        {(reply) => <ReplyBlock message={reply()} />}
      </Each>
      <Each of={pending()} key={(item) => item.id}>
        {(item) => (
          <ReplyBlock
            message={{
              id: item().id,
              channel: props.root.channel,
              text: item().text,
              createdAt: item().createdAt,
              labels: {},
            }}
            pending
          />
        )}
      </Each>
      <If when={older() !== null}>
        <Text testID="board-thread-older" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("board.task.olderReplies")}
        </Text>
      </If>
    </View>
  );
}

// ---- dialogs --------------------------------------------------------------

const taskOf = (id: string | undefined): BoardTaskView | undefined => (id ? boardStore.cache().tasks[id] : undefined);

function requiredNote(value: string, label: string) {
  return value.trim() ? "" : t("board.task.requiredNote", { label });
}

export function TaskDialogs(props: { taskId: string; facts?: BoardDialogFacts }) {
  const dialog = () => boardDialog();
  const facts = (): BoardDialogFacts => {
    const current = dialog();
    const task = taskOf(current?.taskId ?? props.taskId);
    const move = current?.kind;
    return {
      kind: current?.kind ?? null,
      inFlight: current !== null && boardStore.actionInFlight() !== null,
      failed: current !== null && boardStore.actionError() !== null && boardStore.actionError()?.move === move,
      unavailable: current !== null && task !== undefined && move !== undefined && !["shortcuts", "access"].includes(move) && !hasMove(task, move as BoardMove),
    };
  };
  // Feed the live facts into the one dialog machine (dialog-state singleton);
  // every face — including the requesting kind's submitting/error/unavailable
  // faces — comes from that machine's state.
  effect(() => {
    dialogSyncFacts(props.facts ?? facts());
  });
  const dialogStateValue = () => dialogState();
  const isOpen = (kind: string) => {
    const current = dialog()?.kind;
    if (current !== kind) return false;
    const s = dialogStateValue();
    return s === kind || s === "submitting" || s === "submit-error" || s === "unavailable";
  };
  const taskId = () => dialog()?.taskId ?? props.taskId;
  const task = () => taskOf(taskId());
  const message = () => boardStore.cache().messages[taskId()];
  let lastKey = "";
  effect(() => {
    if (boardViewReadOnly()) return;
    const current = dialog();
    const key = current ? `${current.kind}:${current.taskId ?? ""}` : "";
    if (key === lastKey) return;
    lastKey = key;
    if (!current) return;
    completeResult.set("");
    failReason.set("");
    blockReason.set("");
    blockKind.set("needs_input");
    unblockNote.set("");
    cancelReason.set("");
    assignTarget.set(task()?.for ?? null);
    needsQuery.set("");
    needsPicked.set([...(task()?.needs ?? [])]);
    if (current.kind === "needs") {
      // Preload the candidate rows from the queue's cache; the search filters
      // them locally.
    }
  });
  const close = () => closeDialog();
  const finish = (ok: boolean) => {
    if (ok) dialogSubmitted();
    else dialogFailed();
  };
  const requireMove = (move: BoardMove, run: () => void) => {
    if (!task() || !hasMove(task(), move)) {
      dialogUnavailable();
      close();
      return;
    }
    const step = submitDialog();
    if (step.error !== undefined) return;
    run();
  };
  const number = () => taskId();
  const writable = () => !boardViewReadOnly();
  return (
    <View>
      <If when={writable()}>
      <Dialog
        testID="board-dialog-complete"
        open={isOpen("complete")}
        title={t("board.task.dialog.completeTitle", { id: number() })}
        description={t("board.task.dialog.completeDescription")}
        onOpenChange={(open) => !open && close()}
        footer={
          <>
            <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.task.dialog.cancelCompleteA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
            <Button
              testID="board-dialog-complete-submit"
              size="field"
              label={t("board.move.complete")}
              accessibilityLabel={t("board.task.dialog.confirmCompleteA11y")}
              disabled={boardStore.actionInFlight() !== null}
              onPress={() =>
                requireMove("complete", () => {
                  void boardStore.complete(number(), completeResult().trim() || undefined).then((ok) => finish(ok));
                })
              }
              style={touchStyle(boardViewMobile())}
            />
          </>
        }
      >
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.dialog.resultOptional")}</Text>
          <Textarea
            testID="board-dialog-complete-input"
            value={completeResult()}
            placeholder={t("board.task.dialog.resultPlaceholder")}
            maxLength={1000}
            rows={4}
            accessibilityLabel={t("board.task.dialog.resultA11y")}
            onChange={(value) => completeResult.set(value)}
          />
        </View>
      </Dialog>

      <Dialog
        testID="board-dialog-fail"
        open={isOpen("fail")}
        title={t("board.task.dialog.failTitle", { id: number() })}
        description={t("board.task.dialog.failDescription")}
        onOpenChange={(open) => !open && close()}
        footer={
          <>
            <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.task.dialog.cancelFailA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
            <Button
              testID="board-dialog-fail-submit"
              variant="destructive"
              size="field"
              label={t("board.move.fail")}
              accessibilityLabel={t("board.task.dialog.confirmFailA11y")}
              disabled={!!requiredNote(failReason(), t("board.task.dialog.failReason")) || boardStore.actionInFlight() !== null}
              onPress={() =>
                requireMove("fail", () => {
                  void boardStore.fail(number(), failReason().trim()).then((ok) => finish(ok));
                })
              }
              style={touchStyle(boardViewMobile())}
            />
          </>
        }
      >
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.dialog.failReason")}</Text>
          <Textarea
            testID="board-dialog-fail-input"
            value={failReason()}
            placeholder={t("board.task.dialog.failPlaceholder")}
            maxLength={1000}
            rows={3}
            invalid={!!requiredNote(failReason(), t("board.task.dialog.failReason")) && failReason() !== ""}
            accessibilityLabel={t("board.task.dialog.failReason")}
            onChange={(value) => failReason.set(value)}
          />
        </View>
      </Dialog>

      <Dialog
        testID="board-dialog-block"
        open={isOpen("block")}
        title={t("board.task.dialog.blockTitle", { id: number() })}
        description={t("board.task.dialog.blockDescription")}
        onOpenChange={(open) => !open && close()}
        footer={
          <>
            <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.task.dialog.cancelBlockA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
            <Button
              testID="board-dialog-block-submit"
              variant="destructive"
              size="field"
              label={t("board.move.block")}
              accessibilityLabel={t("board.task.dialog.confirmBlockA11y")}
              disabled={!!requiredNote(blockReason(), t("board.task.dialog.blockNoteA11y")) || boardStore.actionInFlight() !== null}
              onPress={() =>
                requireMove("block", () => {
                  void boardStore.block(number(), blockReason().trim(), blockKind()).then((ok) => finish(ok));
                })
              }
              style={touchStyle(boardViewMobile())}
            />
          </>
        }
      >
        <View style={{ flexDirection: "column", gap: space.md }}>
          <RadioGroup
            testID="board-dialog-block-kind"
            value={blockKind()}
            options={[
              { value: "needs_input", label: t("board.deadline.awaitingReply") },
              { value: "awaiting_approval", label: t("board.deadline.awaitingApproval") },
            ]}
            onChange={(value) => blockKind.set(value)}
            accessibilityLabel={t("board.task.dialog.blockKind")}
          />
          <Textarea
            testID="board-dialog-block-input"
            value={blockReason()}
            placeholder={t("board.task.dialog.blockPlaceholder")}
            maxLength={1000}
            rows={3}
            accessibilityLabel={t("board.task.dialog.blockNoteA11y")}
            onChange={(value) => blockReason.set(value)}
          />
        </View>
      </Dialog>

      <Dialog
        testID="board-dialog-unblock"
        open={isOpen("unblock")}
        title={t("board.task.dialog.unblockTitle", { id: number() })}
        description={t("board.task.dialog.unblockDescription")}
        onOpenChange={(open) => !open && close()}
        footer={
          <>
            <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.task.dialog.cancelUnblockA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
            <Button
              testID="board-dialog-unblock-submit"
              size="field"
              label={t("board.move.unblock")}
              accessibilityLabel={t("board.task.dialog.confirmUnblockA11y")}
              disabled={boardStore.actionInFlight() !== null}
              onPress={() =>
                requireMove("unblock", () => {
                  void boardStore.unblock(number(), unblockNote().trim() || undefined).then((ok) => finish(ok));
                })
              }
              style={touchStyle(boardViewMobile())}
            />
          </>
        }
      >
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.dialog.unblockNote")}</Text>
          <Textarea
            testID="board-dialog-unblock-input"
            value={unblockNote()}
            placeholder={t("board.task.dialog.unblockPlaceholder")}
            maxLength={10000}
            rows={3}
            accessibilityLabel={t("board.task.dialog.unblockNoteA11y")}
            onChange={(value) => unblockNote.set(value)}
          />
        </View>
      </Dialog>

      <Dialog
        testID="board-dialog-assign"
        open={isOpen("assign")}
        title={t("board.task.dialog.assignTitle", { id: number() })}
        description={t("board.task.dialog.assignDescription")}
        onOpenChange={(open) => !open && close()}
        footer={
          <>
            <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.task.dialog.cancelAssignA11y")} onPress={close} style={touchStyle(boardViewMobile())} />
            <Button
              testID="board-dialog-assign-submit"
              size="field"
              label={t("board.task.dialog.saveAssign")}
              accessibilityLabel={t("board.task.dialog.saveAssignA11y")}
              disabled={boardStore.actionInFlight() !== null}
              onPress={() =>
                requireMove("assign", () => {
                  void boardStore.assign(number(), assignTarget()).then((ok) => finish(ok));
                })
              }
              style={touchStyle(boardViewMobile())}
            />
          </>
        }
      >
        <Select
          testID="board-dialog-assign-select"
          size="field"
          items={[
            { value: "", title: t("board.newTask.forPool") },
            ...boardStore.actors().map((actor) => ({ value: actor.id, title: actor.name || actor.handle || actor.id })),
          ]}
          value={assignTarget() ?? ""}
          placeholder={t("board.newTask.pool")}
          accessibilityLabel={t("board.newTask.assignA11y")}
          onChange={(value) => assignTarget.set(value ? value : null)}
        />
      </Dialog>

      <NeedsDialog taskId={number()} task={task()} />

      <Dialog
        testID="board-dialog-cancel"
        open={isOpen("cancel")}
        title={t("board.task.dialog.cancelTitle", { id: number() })}
        description={t("board.task.dialog.cancelDescription")}
        onOpenChange={(open) => !open && close()}
        footer={
          <>
            <Button variant="ghost" size="field" label={t("board.task.dialog.keepTask")} accessibilityLabel={t("board.task.dialog.keepTask")} onPress={close} style={touchStyle(boardViewMobile())} />
            <Button
              testID="board-dialog-cancel-submit"
              variant="destructive"
              size="field"
              label={t("board.task.dialog.cancelTask")}
              accessibilityLabel={t("board.task.dialog.confirmCancelA11y")}
              disabled={!!requiredNote(cancelReason(), t("board.task.dialog.cancelReason")) || boardStore.actionInFlight() !== null}
              onPress={() =>
                requireMove("cancel", () => {
                  void boardStore.cancel(number(), cancelReason().trim()).then((ok) => finish(ok));
                })
              }
              style={touchStyle(boardViewMobile())}
            />
          </>
        }
      >
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.dialog.cancelReason")}</Text>
          <Textarea
            testID="board-dialog-cancel-input"
            value={cancelReason()}
            placeholder={t("board.task.dialog.cancelPlaceholder")}
            maxLength={1000}
            rows={3}
            accessibilityLabel={t("board.task.dialog.cancelReasonA11y")}
            onChange={(value) => cancelReason.set(value)}
          />
        </View>
      </Dialog>

      <AlertDialog
        testID="board-dialog-release"
        size="field"
        open={isOpen("release")}
        title={t("board.task.dialog.releaseTitle", { id: number() })}
        description={t("board.task.dialog.releaseDescription")}
        confirmLabel={t("board.task.dialog.release")}
        cancelLabel={t("board.task.dialog.keepHolding")}
        destructive
        onCancel={close}
        onConfirm={() =>
          requireMove("release", () => {
            void boardStore.release(number()).then((ok) => finish(ok));
          })
        }
      />

      <AlertDialog
        testID="board-dialog-reopen"
        size="field"
        open={isOpen("reopen")}
        title={t("board.task.dialog.reopenTitle", { id: number() })}
        description={t("board.task.dialog.reopenDescription")}
        confirmLabel={t("board.task.dialog.reopen")}
        cancelLabel={t("board.task.dialog.keepFailed")}
        onCancel={close}
        onConfirm={() =>
          requireMove("reopen", () => {
            void boardStore.reopen(number()).then((ok) => finish(ok));
          })
        }
      />
      </If>

      <ShortcutHelp />
    </View>
  );
}

function NeedsDialog(props: { taskId: string; task: BoardTaskView | undefined }) {
  const dialog = () => boardDialog();
  const candidates = () => {
    const query = needsQuery().trim().toLowerCase();
    return boardStore
      .queueIds()
      .filter((id) => id !== props.taskId)
      .map((id) => ({ id, task: boardStore.cache().tasks[id], message: boardStore.cache().messages[id] }))
      .filter((entry) => entry.task && entry.message)
      .filter((entry) => {
        if (!query) return true;
        return (
          entry.id.includes(query) ||
          (entry.message?.text ?? "").toLowerCase().includes(query)
        );
      })
      .slice(0, 60);
  };
  const toggle = (id: string) => {
    const current = needsPicked();
    if (current.includes(id)) {
      needsPicked.set(current.filter((value) => value !== id));
      return;
    }
    if (current.length >= 20) {
      boardStore.flash(t("board.task.dialog.maxNeeds"), "warning");
      return;
    }
    needsPicked.set([...current, id]);
  };
  return (
    <Dialog
      testID="board-dialog-needs"
      open={dialog()?.kind === "needs"}
      title={t("board.task.dialog.needsTitle", { id: props.taskId })}
      description={t("board.task.dialog.needsDescription")}
      maxHeight={boardViewMobile() ? overlay.search : overlay.picker}
      onOpenChange={(open) => !open && closeDialog()}
      footer={
        <>
          <Button variant="ghost" size="field" label={t("common.cancel")} accessibilityLabel={t("board.task.dialog.cancelNeedsA11y")} onPress={closeDialog} style={touchStyle(boardViewMobile())} />
          <Button
            testID="board-dialog-needs-submit"
            size="field"
            label={needsPicked().length ? t("board.task.dialog.saveNeedsWithCount", { count: needsPicked().length }) : t("board.task.dialog.saveNeeds")}
            accessibilityLabel={t("board.task.dialog.saveNeedsA11y")}
            disabled={boardStore.actionInFlight() !== null}
            onPress={() => {
              if (!props.task || !hasMove(props.task, "needs")) {
                boardStore.flash(t("board.task.actionUnavailable"), "warning");
                closeDialog();
                return;
              }
              void boardStore.setNeeds(props.taskId, needsPicked()).then((ok) => ok && closeDialog());
            }}
            style={touchStyle(boardViewMobile())}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <Input
          testID="board-dialog-needs-search"
          size="field"
          value={needsQuery()}
          placeholder={t("board.task.dialog.needsSearchPlaceholder")}
          accessibilityLabel={t("board.task.dialog.needsSearchA11y")}
          onChange={(value) => needsQuery.set(value)}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("board.task.dialog.needsPicked", { count: needsPicked().length })}</Text>
        <View style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.md , ...corners()}}>
          <View style={{ flexDirection: "column", padding: space.sm, gap: space.xxs }}>
            <Each of={candidates()} key={(entry) => entry.id}>
              {(entry) => (
                <Checkbox
                  testID={`board-needs-option-${entry().id}`}
                  checked={needsPicked().includes(entry().id)}
                  disabled={!needsPicked().includes(entry().id) && needsPicked().length >= 20}
                  label={`#${entry().id} ${(entry().message?.text.split("\n")[0] ?? "").slice(0, 48)}`}
                  onChange={() => toggle(entry().id)}
                />
              )}
            </Each>
          </View>
        </View>
      </View>
    </Dialog>
  );
}

/** The keyboard help rows. Read rows stay; write moves (and the composer's
 * send) are only offered when the view may write. */
function ShortcutHelp() {
  const open = () => boardDialog()?.kind === "shortcuts";
  const navRows: Array<[string, string]> = [
    ["j / ↓", t("board.shortcuts.nextRow")],
    ["k / ↑", t("board.shortcuts.prevRow")],
    ["Home / End", t("board.shortcuts.firstLastRow")],
    ["Enter", t("board.shortcuts.openTask")],
    ["[ / ]", t("board.shortcuts.prevNextState")],
    ["/", t("board.shortcuts.filterQueue")],
    ["Esc", t("board.shortcuts.closeOrBack")],
    ["?", t("board.shortcuts.thisHelp")],
  ];
  const writeRows: Array<[string, string]> = [
    ["c", t("board.move.claim")],
    ["r", t("board.move.renew")],
    ["l", t("board.move.release")],
    ["e", t("board.move.complete")],
    ["f", t("board.move.fail")],
    ["b", t("board.move.block")],
    ["u", t("board.move.unblock")],
    ["o", t("board.move.reopen")],
    ["a", t("board.move.assign")],
    ["n", t("board.move.needs")],
    ["x", t("board.move.cancel")],
    ["Cmd/Ctrl+Enter", t("board.shortcuts.sendReply")],
  ];
  const rows = () => (boardViewReadOnly() ? navRows : [...navRows.slice(0, 4), ...writeRows, ...navRows.slice(4)]);
  return (
    <Dialog
      testID="board-dialog-shortcuts"
      open={open()}
      title={t("board.shortcuts.title")}
      description={t("board.shortcuts.description")}
      onOpenChange={(open) => !open && closeDialog()}
      footer={<Button size="field" label={t("common.close")} accessibilityLabel={t("board.shortcuts.closeA11y")} onPress={closeDialog} style={touchStyle(boardViewMobile())} />}
    >
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <Each of={rows()} key={([key]) => key}>
          {(row) => (
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: controlHeight("default") }}>
              <Text style={{ width: column.label, fontFamily: font.mono, fontSize: typeScale.sm, color: color.foreground }}>{row()[0]}</Text>
              <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>{row()[1]}</Text>
            </View>
          )}
        </Each>
      </View>
    </Dialog>
  );
}

/** The task page's keyboard bindings: only moves the server allows, read from
 * the current route each time so one binding set survives queue ↔ task. */
export function bindTaskKeys(
  taskId: () => string | null,
  onBack: () => void,
  onOpenTask: (id: string) => void,
  handlers?: { escape?: () => void; shortcuts?: () => void },
): () => void {
  const unbind: Array<() => void> = [];
  const task = () => {
    const id = taskId();
    return id ? boardStore.cache().tasks[id] : undefined;
  };
  const guard = () => !boardDialog() && task() !== undefined;
  const allowed = (move: BoardMove) => {
    const id = taskId();
    if (!id || !task()) return false;
    if (boardStore.threadStale()) return false;
    return boardRenderableMoves(task(), {
      hasToken: boardStore.heldByThisTab(id, boardStore.clock()),
      mine: boardStore.isMyActor(task()?.claim?.actor),
      identityKnown: boardStore.meLoaded(),
      now: boardStore.clock(),
    }).includes(move);
  };
  // A read-only view binds no write move at all; the check inside the handler
  // covers a readOnly prop that flips after mount.
  if (!boardViewReadOnly()) {
    for (const [key, move] of Object.entries(BOARD_KEY_MOVES)) {
      unbind.push(keymap.bind(key, () => {
        if (boardViewReadOnly()) return;
        const id = taskId();
        if (!id || !guard() || !allowed(move)) return;
      if (move === "claim") {
        void boardStore.claim(id);
        return;
      }
      if (move === "renew") {
        void boardStore.renew(id);
        return;
      }
        if (move === "reply" || move === "release.force" || move === "takeover") return;
        openDialog(move, id);
      }, { when: "notEditing" }));
    }
  }
  unbind.push(keymap.bind("escape", handlers?.escape ?? (() => {
    if (!guard()) return;
    onBack();
  }), { when: "notEditing" }));
  unbind.push(keymap.bind("shift+/", handlers?.shortcuts ?? (() => {
    if (!guard()) return;
    openDialog("shortcuts");
  }), { when: "notEditing" }));
  return () => {
    for (const remove of unbind) remove();
  };
}

export function leaseStateForTest(task: BoardTaskView, now: number, hasToken: boolean) {
  return boardLeaseFacts(task, now, { hasToken });
}

export function ageForTest(iso: string | undefined, now: number): string {
  return boardAgeText(iso, now);
}

export function clockForTest(iso: string | undefined): string {
  return boardClock(iso);
}
