// The draft conversation page (#530 / #371): one Bot, no Session yet.
//
// The reader can think, type and attach before a single byte is recorded. The
// page owns only the shell; `workDraft` owns the per-Bot text and the create +
// first-message lifecycle, and `Composer` stays the one editor.
import { cleanup, effect, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { botAccess } from "../data/bots";
import { can } from "../data/permissions";
import { store, type PendingAttachment } from "../data/store";
import { registerDraftComposerCapture, registerDraftComposerPurge, registerDraftComposerRestore, workDraft } from "../data/work-draft";
import {
  AlertDialog,
  Button,
  color,
  ComposerDock,
  radius,
  rowHeight,
  column,
  corners,
  space,
  typeScale,
  weight,
  workshop,
  WORKSPACE_SHELL_HEADER_HEIGHT_PX,
} from "../ui/kit";
import { Icon } from "../ui/icons";
import { Composer, clearComposerForAccount, composerAttachments, composerDraft, prefillComposer } from "./composer";
import { EmptyConversation } from "./messages";
import { BotMark } from "./books/bot-mark";
import { StateNote, isMobile, touchStyle } from "./books/common";
import { createDerivedWeightController, createDraftAbandonState } from "../weights/workspace-nav/runtime";
import { machine as draftMachine, workDraftPanelStateOf, type WorkDraftPanelFacts, type WorkDraftPanelState } from "../weights/workspace-nav/work-draft-panel.machine";
import { WorkDraftPanelFace } from "../weights/workspace-nav/faces";
import type { WeightPort } from "../weights/types";

// Logout/account switch clears the draft store; the one shared composer must
// leave with it, or the next account could reopen the old words.
registerDraftComposerPurge(() => clearComposerForAccount());
registerDraftComposerRestore((text, pending) => prefillComposer(text, pending));
registerDraftComposerCapture(() => ({ text: composerDraft(), pending: composerAttachments() }));

export function WorkDraftPanel(props: {
  botId: string;
  onOpenSession: (sessionId: string) => void;
}) {
  // The abandon-confirm flag is per-mount (the base signal was component-local):
  // an unmounted draft never reopens with a stale dialog flag.
  const abandonOpenState = createDraftAbandonState();
  const bot = () => botAccess.bots().find((row) => row.botId === props.botId);
  // Neutral "Bot" fallback, the same as App.tsx's shell title: an unloaded or
  // permission-gated Bot row must not name the draft「未命名会话」while the
  // toolbar says「新对话 · Bot」(B-axis follow-up).
  const name = () => bot()?.name ?? "Bot";
  const entry = () => workDraft.entry(props.botId);
  // The draft page's phase (open / submitting / error / created-retry / denied
  // / abandon-confirm / closed) is the WorkDraftPanelMachine's; its facts are
  // synced from the store + the abandon dialog flag below.
  const draftFacts = (): WorkDraftPanelFacts => ({
    botId: workDraft.botId(),
    submitting: workDraft.submitting() === props.botId,
    error: entry().error !== null,
    createdSessionId: entry().createdSessionId,
    denyReason:
      bot()?.archived === true
        ? "archived"
        : bot()?.modelKind === "decision"
          ? "decision"
          : !can("session.write") || !can("bot.invoke", { archived: bot()?.archived === true })
            ? "permission"
            : null,
    abandonOpen: abandonOpenState(),
  });
  const draftPort: WeightPort = {
    "open-abandon": () => abandonOpenState.set(true),
    "close-abandon": () => abandonOpenState.set(false),
    abandon: () => {
      abandonOpenState.set(false);
      void workDraft.abandon(props.botId).then((ok) => {
        if (!ok) return;
        const prior = workDraft.takeSuspendedComposer();
        if (prior) prefillComposer(prior.text, prior.pending);
        else clearComposerForAccount();
      });
    },
  };
  const draftController = createDerivedWeightController(draftMachine, () => workDraftPanelStateOf(draftFacts()), draftPort);
  // The dialog's cancel must land back on the state the page was in before
  // the dialog opened (not on `created-retry`): the derived facts know that
  // pre-dialog phase and pass it as `resume`.
  let preDialogPhase: WorkDraftPanelState = "open";
  const draftPhase = () => draftController.state();
  const busy = () => draftPhase() === "submitting" || workDraft.submitting() === props.botId;
  // The detail row's real state decides: an archived row or a decision model
  // never gets an input, no matter what the capability gate would say.
  const abandonOpen = () => draftPhase() === "abandon-confirm";
  const setAbandonOpen = (open: boolean) => {
    if (open) {
      preDialogPhase = draftPhase() === "abandon-confirm" ? preDialogPhase : draftPhase();
      draftController.dispatch({ type: "abandon-open" });
    } else {
      draftController.dispatch({ type: "abandon-cancel", resume: preDialogPhase });
    }
  };
  const writable = () =>
    bot()?.archived !== true &&
    bot()?.modelKind !== "decision" &&
    can("session.write") &&
    can("bot.invoke", { archived: bot()?.archived === true });
  effect(() => {
    if (can("bot.read")) void botAccess.ensureBots();
  });
  // The composer is one editor shared by every surface, so the draft page
  // saves the reader's text per Bot when the target changes (or the page
  // unmounts) and restores that Bot's text when it opens.
  let active: string | null = null;
  const save = () => {
    // Only save while this panel still owns the draft target. After close the
    // composer already holds the restored conversation text, and a submitted
    // draft has no entry to overwrite.
    if (active && workDraft.botId() === active && workDraft.has(active) && workDraft.submitting() !== active) {
      workDraft.setDraft(active, composerDraft(), composerAttachments());
    }
  };
  workDraft.registerActiveFlusher(save);
  effect(() => {
    const botId = workDraft.botId();
    if (botId === active) return;
    untracked(() => {
      active = botId;
      if (botId) {
        // First mount and a remount after a chapter detour both restore the
        // Bot's saved words; the suspended conversation snapshot is owned by
        // the store and is never re-captured here.
        prefillComposer(workDraft.entry(botId).text, workDraft.entry(botId).pending);
      } else {
        const prior = workDraft.takeSuspendedComposer();
        if (prior) prefillComposer(prior.text, prior.pending);
      }
    });
  });
  cleanup(() => workDraft.clearActiveFlusher(save));
  cleanup(save);

  const submit = async (text: string, pending: PendingAttachment[], fromRetry = false): Promise<boolean> => {
    workDraft.setDraft(props.botId, text, pending);
    const result = await workDraft.submit(props.botId, text, pending);
    if (result.sessionId) {
      // The new Session starts empty; do not put the previous conversation's
      // unsent words into it. A retry bypasses Composer.send's own clear, so
      // clear the shared editor here.
      workDraft.discardSuspendedComposer();
      if (fromRetry) clearComposerForAccount();
      props.onOpenSession(result.sessionId);
      return true;
    }
    // A stale result has no composer to restore: the account switched or the
    // page left this Bot. Answer true so the old editor keeps nothing.
    return result.stale === true;
  };
  return (
    <View testID="work-draft-page" style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
      <WorkDraftPanelFace facts={draftFacts} markerOnly />
      <View
        style={{
          height: isMobile() ? rowHeight.band : WORKSPACE_SHELL_HEADER_HEIGHT_PX,
          flexShrink: 0,
          flexDirection: "row",
          alignItems: "center",
          gap: space.md,
          paddingHorizontal: isMobile() ? workshop.mobileGutter : space.xl,
          borderBottomWidth: 1,
          borderColor: color.border,
        }}
      >
        <Button
          testID="work-draft-back"
          variant="ghost"
          size="sm"
          icon="chevron-left"
          label={t("work.column.title")}
          accessibilityLabel={t("work.draft.backA11y")}
          onPress={() => workDraft.close()}
          style={touchStyle()}
        />
        <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {t("work.draft.title", { name: name() })}
        </Text>
        <If when={!isMobile()}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexShrink: 0 }}>
            <Icon name="lock" size={12} tint={color.mutedForeground} />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}>
              {t("work.draft.lockNote")}
            </Text>
          </View>
        </If>
        <Button
          testID="work-draft-detail"
          variant="ghost"
          size="sm"
          icon="bot"
          label={isMobile() ? t("work.draft.detailShort") : t("work.draft.detail")}
          accessibilityLabel={t("work.draft.detail")}
          onPress={() => {
            workDraft.close();
            store.openBot(props.botId);
          }}
          style={touchStyle()}
        />
      </View>
      <View
        style={{
          flex: 1,
          minHeight: 0,
          width: "100%",
          maxWidth: column.prosePanel,
          alignSelf: "center",
          flexDirection: "column",
          paddingHorizontal: isMobile() ? workshop.mobileGutter : space.xl,
        }}
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingTop: space.lg }}>
          <BotMark avatar={bot()?.avatar} name={name()} size={40} />
          <View style={{ flexDirection: "column", gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {entry().createdSessionId ? t("work.draft.badgeCreated") : t("work.draft.badge")}
            </Text>
          </View>
        </View>
        <EmptyConversation
          onSuggestion={(text) => prefillComposer(text)}
          title={t("work.draft.welcomeTitle", { name: name() })}
          description={t("work.draft.welcomeDescription", { name: name() })}
        />
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, textAlign: "center", paddingBottom: space.sm }}>
          {t("work.draft.note")}
        </Text>
      </View>
      <ComposerDock draft rail={false} testID="work-draft-dock">
        {entry().error ? (
          <StateNote testID="work-draft-error" tone="danger" icon="alert" text={entry().error ?? ""}>
            {busy() ? null : (
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                <Button
                  testID="work-draft-retry"
                  variant="outline"
                  size="sm"
                  icon="refresh"
                  label={t("work.draft.retry")}
                  accessibilityLabel={t("work.draft.retry")}
                  onPress={() => void submit(composerDraft(), composerAttachments(), true)}
                />
                <If when={entry().createdSessionId !== null && can("session.delete")}>
                  <Button
                    testID="work-draft-abandon"
                    variant="ghost"
                    size="sm"
                    icon="trash"
                    label={t("work.draft.abandon")}
                    accessibilityLabel={t("work.draft.abandonA11y")}
                    onPress={() => setAbandonOpen(true)}
                  />
                </If>
              </View>
            )}
          </StateNote>
        ) : null}
        {writable() ? (
          <Composer
            view={null}
            compact={isMobile()}
            onSubmit={submit}
            onSubmitTarget={() => workDraft.botId()}
          />
        ) : (
          <View
            testID="work-draft-permission"
            style={{
              flexDirection: "column",
              gap: space.xs,
              padding: space.md,
              borderRadius: radius.md,
              ...corners(),
              borderWidth: 1,
              borderColor: color.border,
              backgroundColor: color.card,
            }}
          >
            <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
              {bot()?.archived === true
                ? t("work.draft.archivedBlocked")
                : bot()?.modelKind === "decision"
                  ? t("work.draft.decisionBlocked")
                  : t("work.draft.permission", {
                      keys: [!can("session.write") ? "session.write" : "", !can("bot.invoke", { archived: false }) ? "bot.invoke" : ""]
                        .filter(Boolean)
                        .join(" · "),
                    })}
            </Text>
          </View>
        )}
      </ComposerDock>
      <AlertDialog
        testID="work-draft-abandon-dialog"
        open={abandonOpen()}
        title={t("work.draft.abandonTitle")}
        description={t("work.draft.abandonBody")}
        confirmLabel={t("work.draft.abandon")}
        cancelLabel={t("common.cancel")}
        destructive
        onConfirm={() => {
          draftController.dispatch({ type: "abandon-confirm" });
        }}
        onCancel={() => setAbandonOpen(false)}
      />
    </View>
  );
}
