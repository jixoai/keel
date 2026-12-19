// The 02 员工 chapter — change keel-bot-identity-access, A4.4b.
//
// A Bot index and one Bot page. The index answers 「我的 AI 员工有哪些、各自能
// 干什么、现在能不能用」; the page is the Bot's spec sheet: identity (Profile =
// account + persona), working mode (model kind, default model, instruction),
// capabilities (account range ∩ harness → effective), keys and the session
// index.
//
// Two product facts drive the copy:
//   - a Bot's Harness permission list is a strict allow-list. Empty does not
//     mean "inherit the account"; it means the Bot can do nothing. The page says
//     so instead of following the older design's inheritance wording.
//   - the model's answer is not this page's: 试跑 starts a real session and the
//     page shows the receipt, then opens the workspace for the stream.
import { effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import {
  AlertDialog,
  Badge,
  Button,
  Checkbox,
  Dialog,
  DropdownMenu,
  DropdownMenuItem,
  DropdownMenuSeparator,
  Field,
  Input,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  IconButton,
  ScrollArea,
  Segmented,
  Select,
  Sheet,
  Tab,
  Tabs,
  Textarea,
  alpha,
  color,
  font,
  lineHeight,
  radius,
  rowHeight,
  space,
  typeScale,
  weight,
  column,
  corners,
  overlayHeight,
  box,
  overlay,
  tracking,} from "../../ui/kit";
import { Icon } from "../../ui/icons";
import { runStateText, sessionState } from "../../ui/run-state";
import { ProviderLogo } from "../../ui/provider-logo";
import { store } from "../../data/store";
import { can } from "../../data/permissions";
import { canCreateBotIdentity, identityAccess } from "../../data/identity-access";
import type { AccessFailure } from "../../data/identity-access";
import { botAccess, type BotChange, type BotOption } from "../../data/bots";
import { canShareResource, openBotShare } from "../../data/shares";
import { capabilityLabel, scopeLabel, type CapabilityRisk } from "../../data/permission-catalog";
import type { BotKeyView, BotView, ModelRef } from "../../data/identity";
import type { SessionSummary } from "../../data/contract";
import { displayNameOf } from "../../data/wire";
import { saveBotAvatarText } from "../../data/icon-save";
import { iconImageSaveAvailable } from "../../data/icon-image";
import { workDraft } from "../../data/work-draft";
import { workNavigation } from "../../data/work-navigation";
import { sessionTitle } from "../../ui/session-title";
import {
  BOOK_FIELD_HEIGHT_PX,
  BandHead,
  FactLine,
  PageEmpty,
  PageError,
  PageLoading,
  PagePermission,
  PageUnavailable,
  RiskBadge,
  StateNote,
  accountKindLabel,
  copyText,
  fieldHeight,
  fieldHeightProp,
  firstLetter,
  formatWhen,
  isMobile,
  isNarrow,
  navigateAfterDialogClose,
  touchStyle, BOOK_PAPER_MAX_WIDTH_PX,
} from "./common";
import { PersonaEditor } from "./persona-editor";
import { BotMark } from "./bot-mark";
import { IconPreview } from "../../ui/icon-preview";

// ---- labels ---------------------------------------------------------------

const modelKindLabel = (kind: string | undefined): string =>
  kind ? t(`identity.modelKind.${kind}` as Parameters<typeof t>[0]) : t("identity.modelKind.unset");

const modelKindItems = () => [
  { value: "text", title: t("identity.modelKind.text") },
  { value: "image", title: t("identity.modelKind.image") },
  { value: "decision", title: t("identity.modelKind.decision") },
  { value: "realtime", title: t("identity.modelKind.realtime") },
];

const modelKeyOf = (model: ModelRef | undefined): string =>
  model && model.providerId && model.modelId ? `${model.providerId}/${model.modelId}` : "";

const modelOfKey = (key: string): ModelRef | undefined => {
  const slash = key.indexOf("/");
  if (slash <= 0) return undefined;
  return { providerId: key.slice(0, slash), modelId: key.slice(slash + 1) };
};

const modelLabel = (model: ModelRef | undefined): string => {
  if (!model || (!model.providerId && !model.modelId)) return t("identity.modelKind.unset");
  return `${model.providerId ? `${model.providerId} / ` : ""}${displayNameOf(model.modelId) || model.modelId}`;
};

const statusBadge = (bot: BotView) =>
  bot.archived ? (
    <Badge variant="secondary" label={t("identity.bots.status.archived")} icon="lock" style={{ alignSelf: "flex-start" }} />
  ) : (
    <Badge variant="success" label={t("identity.bots.status.available")} style={{ alignSelf: "flex-start" }} />
  );

const accountLabel = (accountId: string | undefined): string =>
  botAccess.accountNameOf(accountId) ||
  (accountId ? t("identity.bots.accountNameUnread") : t("identity.bots.accountUnknown"));

// ---- the page state -------------------------------------------------------

type BotSection = "identity" | "work" | "capabilities" | "keys" | "sessions";

const BOT_SECTIONS: Array<{ id: BotSection; num: string; labelKey: string }> = [
  { id: "identity", num: "01", labelKey: "identity.bots.section.identity" },
  { id: "work", num: "02", labelKey: "identity.bots.section.work" },
  { id: "capabilities", num: "03", labelKey: "identity.bots.section.capabilities" },
  { id: "keys", num: "04", labelKey: "identity.bots.section.keys" },
  { id: "sessions", num: "05", labelKey: "identity.bots.section.sessions" },
];

const botSection = signal<BotSection>("capabilities");
const botShowAll = signal(false);
const botCapQuery = signal("");
const botTryOpen = signal(false);
const botTryText = signal("");
const botLedgerOpen = signal(false);
const botConfirmHigh = signal<Record<string, boolean>>({});
const botArchiveOpen = signal(false);
const botIssueOpen = signal(false);
const botIssueLabel = signal("");
const botRevoke = signal<{ keyId: string; label: string } | null>(null);
const botRebindOpen = signal(false);
const botRebindAccount = signal("");
const botRebindProfile = signal("");
const botCreateOpen = signal(false);
/** Overlays that render the shared action error in their own body. The page
 * note stays silent while one is open, so one failure never renders twice.
 * Revoke/archive are bare confirmations that stay open on failure, so their
 * error must keep the page note (nothing inside the alert would show it). */
const botActionErrorSurfaceOpen = () => botIssueOpen() || botRebindOpen() || botCreateOpen();
/** The ledger sheet is the save-error surface; the page note yields to it. */
const botSaveErrorSurfaceOpen = () => botLedgerOpen();
const botCreateName = signal("");
const botCreateUsername = signal("");
const botCreatePersona = signal("");
const botCreateKind = signal("text");
const botCreateModel = signal("");
const botCreateFormError = signal<string | null>(null);
const botCreateBusy = signal(false);
const botKeyCopied = signal(false);
const botAvatarText = signal("");
const botAvatarBusy = signal(false);
const botAvatarError = signal<string | null>(null);
/** The Bot avatar's composition is designed on a 32pt mark; the editor preview
 * renders at 48pt with the same relative type size (change
 * keel-icon-image-storage). */
const BOT_AVATAR_FONT_SIZE = 18;
const BOT_AVATAR_DISPLAY_SIZE = 32;
const BOT_AVATAR_PREVIEW_SIZE = 48;
const lastBotId = signal<string | null>(null);

/** Open the try sheet with a localized example when the field is still empty. */
const openBotTry = (): void => {
  botAccess.resetTryRun();
  if (!botTryText().trim()) botTryText.set(t("identity.bots.try.sampleOrder"));
  botTryOpen.set(true);
};

const sectionLabel = (section: BotSection): string => {
  const item = BOT_SECTIONS.find((entry) => entry.id === section);
  return item ? t(item.labelKey as Parameters<typeof t>[0]) : t("identity.bots.section.capabilities");
};

const sectionNum = (section: BotSection): string => BOT_SECTIONS.find((item) => item.id === section)?.num ?? "03";

/** Drop the reader's transient UI (sections, sheets, drafts' confirmations) when
 * the session changes. Data lives in `botAccess`, which clears itself. */
export function resetBotsUi(): void {
  botSection.set("identity");
  botShowAll.set(false);
  botCapQuery.set("");
  botTryOpen.set(false);
  botTryText.set("");
  botLedgerOpen.set(false);
  botConfirmHigh.set({});
  botArchiveOpen.set(false);
  botIssueOpen.set(false);
  botIssueLabel.set("");
  botRevoke.set(null);
  botRebindOpen.set(false);
  botRebindAccount.set("");
  botRebindProfile.set("");
  botCreateOpen.set(false);
  botCreateName.set("");
  botCreateUsername.set("");
  botCreatePersona.set("");
  botCreateKind.set("text");
  botCreateModel.set("");
  botCreateFormError.set(null);
  botCreateBusy.set(false);
  botKeyCopied.set(false);
  botAvatarText.set("");
  botAvatarBusy.set(false);
  botAvatarError.set(null);
  lastBotId.set(null);
}

/** Open the one create dialog the employee surface keeps (the sprite account
 * entry left with the chapter; 身份 · 账号 still creates 精灵 accounts once). */
export const openBotCreateDialog = (): void => {
  botCreateOpen.set(true);
};

// ---- the page -------------------------------------------------------------

export function EmployeeDetailPanel(props: {
  botId: string;
  onClose: () => void;
  onOpenSession: (sessionId: string) => void;
}) {
  const id = () => props.botId;
  effect(() => {
    if (!can("bot.read")) {
      botAccess.clearBotDetail();
      return;
    }
    const botId = id();
    if (lastBotId() !== botId) {
      lastBotId.set(botId);
      botSection.set("identity");
      botShowAll.set(false);
      botCapQuery.set("");
      botConfirmHigh.set({});
    }
    if (botAccess.botDetailId() !== botId || botAccess.botDetail() === null) void botAccess.loadBot(botId);
  });
  // The Keys tab's count must be the real count on the identity face too; read
  // the keys as soon as the detail opens when the caller may manage them.
  effect(() => {
    if (!can("bot.read")) return;
    const botId = id();
    if (can("bot.manage", { archived: botAccess.botDetail()?.archived === true }) && !botAccess.botKeysLoaded()) {
      void botAccess.loadBotKeys(botId);
    }
  });
  const bot = () => botAccess.botDetail();
  const loading = () => botAccess.botDetailLoading() && bot() === null;
  const failed = () => botAccess.botDetailError() !== null;
  const error = () => botAccess.botDetailError();
  const name = () =>
    can("bot.read")
      ? (bot()?.name ?? botAccess.bots().find((entry) => entry.botId === id())?.name ?? "Bot")
      : "";
  const role = () => botAccess.roleOf(botAccess.profileOf(bot()))?.name;
  const dirty = () => botAccess.botChanges().length > 0;
  const canManage = () => can("bot.manage", { archived: bot()?.archived === true });
  const canBind = () => can("bot.bind", { archived: bot()?.archived === true });
  const tryReason = () =>
    bot()?.archived
      ? t("identity.bots.tryReason.archived")
      : !can("bot.invoke", { archived: false })
        ? t("identity.bots.tryReason.missingInvoke")
        : "";
  const sessions = (): SessionSummary[] =>
    store.sessions()
      .filter((row) => row.bot?.id === id() && row.sharedWithMe !== true)
      .sort((a, b) => (b.updatedAt ?? b.lastMessageAt ?? "").localeCompare(a.updatedAt ?? a.lastMessageAt ?? ""));
  const lastActivity = () => {
    const latest = sessions()[0];
    return latest ? formatWhen(latest.updatedAt ?? latest.lastMessageAt) : t("identity.bots.value.unrecorded");
  };
  const facts = () => [
    { id: "owner", label: t("identity.bots.fact.owner"), value: accountLabel(bot()?.accountId) },
    { id: "persona", label: t("identity.bots.fact.persona"), value: role() ?? t("identity.bots.value.unread") },
    { id: "activity", label: t("identity.bots.column.lastActivity"), value: lastActivity() },
    { id: "shared", label: t("identity.bots.fact.shared"), value: bot()?.sharedCount ? t("identity.bots.fact.sharedViewers", { count: bot()!.sharedCount ?? 0 }) : t("identity.bots.value.unshared") },
    { id: "status", label: t("identity.bots.column.status"), value: bot()?.archived ? t("identity.bots.status.archived") : t("identity.bots.status.available") },
  ];
  const tabItems = () => BOT_SECTIONS.map((item) => ({
    ...item,
    label: t(item.labelKey as Parameters<typeof t>[0]),
    count:
      item.id === "capabilities"
        ? botAccess.botCapabilityRows(false, "").length
        : item.id === "keys"
          ? (botAccess.botKeysLoaded() ? botAccess.botKeys().filter((key) => !key.revokedAt).length : undefined)
          : item.id === "sessions"
            ? (can("session.read") ? sessions().length : undefined)
            : undefined,
  }));
  const selectSection = (next: string) => {
    botSection.set(next as BotSection);
    if (next === "keys" && canManage() && !botAccess.botKeysLoaded()) void botAccess.loadBotKeys(id());
  };
  return (
    <View testID="bot-page" style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
      <If when={can("bot.read")}>
      <View
        testID="bot-page-header"
        style={{
          height: isMobile() ? rowHeight.band : rowHeight.task,
          flexShrink: 0,
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
          paddingHorizontal: isMobile() ? space.md : space.xl,
          borderBottomWidth: 1,
          borderColor: color.border,
        }}
      >
        <Button
          testID="bot-collapse"
          variant="ghost"
          size="sm"
          icon="chevron-left"
          label={isMobile() ? t("work.column.title") : t("identity.bots.action.collapse")}
          accessibilityLabel={t("identity.bots.action.collapse")}
          onPress={props.onClose}
          style={touchStyle()}
        />
        <BotMark avatar={bot()?.avatar} name={name()} size={26} />
        <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
          <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
            {name()}
          </Text>
          <If when={!isMobile()}>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
              {bot() ? `${bot()!.modelKind} · ${modelLabel(bot()!.defaultModel)}` : ""}
            </Text>
          </If>
        </View>
        <If when={!isMobile() && bot() !== null}>
          <Badge
            variant={bot()!.archived ? "secondary" : "success"}
            icon={bot()!.archived ? "lock" : undefined}
            label={bot()!.archived ? t("identity.bots.status.archived") : t("identity.bots.status.available")}
          />
        </If>
        <If when={!isMobile()}>
          <Button
            testID="bot-try"
            variant={dirty() ? "outline" : "default"}
            size="sm"
            icon="play"
            label={t("identity.bots.action.try")}
            accessibilityLabel={t("identity.bots.action.tryLabel")}
            disabled={tryReason() !== ""}
            onPress={openBotTry}
            style={touchStyle()}
          />
          <Button
            testID="bot-share"
            variant="ghost"
            size="sm"
            icon="users"
            label={t("identity.bots.action.shareShort")}
            accessibilityLabel={t("identity.bots.action.share")}
            disabled={!canShareResource("bot", bot()?.accountId)}
            onPress={() => openBotShare(id(), name())}
            style={touchStyle()}
          />
        </If>
        <DropdownMenu
          testID="bot-more"
          accessibilityLabel={t("identity.bots.action.more")}
          align="end"
          trigger={<Button variant="ghost" size="sm" icon="dots" label={isMobile() ? undefined : t("identity.bots.action.moreShort")} accessibilityLabel={t("identity.bots.action.more")} style={touchStyle()} />}
        >
          <DropdownMenuItem
            label={t("identity.bots.action.try")}
            icon="play"
            disabled={tryReason() !== ""}
            onSelect={openBotTry}
          />
          <DropdownMenuItem
            label={t("identity.bots.action.share")}
            icon="users"
            disabled={!canShareResource("bot", bot()?.accountId)}
            onSelect={() => openBotShare(id(), name())}
          />
          <DropdownMenuItem
            label={t("identity.bots.action.rebind")}
            icon="users"
            disabled={!canBind() || !canManage()}
            onSelect={() => {
              botRebindAccount.set(bot()?.accountId ?? "");
              botRebindProfile.set("");
              botRebindOpen.set(true);
            }}
          />
          <DropdownMenuSeparator />
          <DropdownMenuItem
            label={t("identity.bots.action.archive")}
            icon="trash"
            danger
            disabled={!canManage() || bot()?.archived === true}
            onSelect={() => botArchiveOpen.set(true)}
          />
        </DropdownMenu>
      </View>

      {isNarrow() ? (
        <ScrollArea
          testID="bot-segment"
          horizontal
          accessibilityLabel={t("identity.bots.sectionLabel")}
          style={{ flexShrink: 0, maxHeight: rowHeight.base, borderBottomWidth: 1, borderBottomColor: color.border }}
          contentStyle={{ flexDirection: "row", alignItems: "center", gap: space.xs, paddingHorizontal: space.md }}
        >
          <Each of={tabItems()} key={(item) => item.id}>
            {(item) => (
              <Button
                testID={`bot-segment-${item().id}`}
                variant="ghost"
                size="sm"
                label={item().count === undefined ? item().label : `${item().label} ${item().count}`}
                selected={botSection() === item().id}
                accessibilityLabel={item().count === undefined ? item().label : `${item().label} ${item().count}`}
                onPress={() => selectSection(item().id)}
                style={[touchStyle(), { flexShrink: 0 }]}
              />
            )}
          </Each>
        </ScrollArea>
      ) : (
        <View testID="bot-detail-tabs" style={{ flexShrink: 0, paddingHorizontal: space.xl, borderBottomWidth: 1, borderBottomColor: color.border }}>
          <Tabs accessibilityLabel={t("identity.bots.sectionLabel")}>
            <Each of={tabItems()} key={(item) => item.id}>
              {(item) => (
                <Tab
                  testID={`bot-tab-${item().id}`}
                  label={item().count === undefined ? item().label : `${item().label} ${item().count}`}
                  selected={botSection() === item().id}
                  onPress={() => selectSection(item().id)}
                  style={touchStyle()}
                />
              )}
            </Each>
          </Tabs>
        </View>
      )}

      <If when={bot() !== null && !failed()}>
        <View
          testID="bot-facts"
          style={{
            flexShrink: 0,
            flexDirection: "row",
            flexWrap: "wrap",
            gap: space.md,
            paddingHorizontal: isMobile() ? space.md : space.xl,
            paddingVertical: space.sm,
            borderBottomWidth: 1,
            borderBottomColor: color.border,
          }}
        >
          <Each of={facts()} key={(fact) => fact.id}>
            {(fact) => (
              <View
                testID={`bot-fact-${fact().id}`}
                style={{
                  width: isMobile() ? (fact().id === "status" ? "100%" : "47%") : "18%",
                  flexGrow: 1,
                  minWidth: 0,
                  flexDirection: "column",
                  gap: space.xxs,
                }}
              >
                <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>
                  {fact().label}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                  {fact().value}
                </Text>
              </View>
            )}
          </Each>
        </View>
      </If>
      </If>

      <ScrollArea testID="bot-page-scroll" accessibilityLabel={can("bot.read") ? t("identity.bots.pageLabel", { name: name() }) : t("work.column.title")} style={{ flex: 1, minHeight: 0 }}>
        <View
          style={{
            width: "100%",
            maxWidth: column.prosePanel,
            alignSelf: "center",
            paddingHorizontal: isMobile() ? space.lg : space["2xl"],
            paddingTop: space.lg,
            paddingBottom: space.lg,
            flexDirection: "column",
            gap: space.lg,
          }}
        >
          <If when={!can("bot.read")}>
            <PagePermission capability={capabilityLabel("bot.read")} capabilityKey="bot.read" testID="bot-permission" />
          </If>
          <If when={can("bot.read") && loading()}>
            <PageLoading rows={6} shape="cards" cardLines={1} testID="bot-loading" />
          </If>
          <If when={can("bot.read") && failed() && !loading()}>
            <If when={error()?.status === 403} else={
              error()?.status === 404
                ? <PageUnavailable
                    icon="bot"
                    title={t("identity.bots.notFound.title")}
                    description={t("identity.bots.notFound.body")}
                    testID="bot-not-found"
                  />
                : <PageError
                    title={t("identity.bots.detailError")}
                    message={(error()?.status ?? 0) >= 500 ? t("common.serviceUnavailable") : error()?.message ?? ""}
                    requestId={error()?.requestId}
                    onRetry={() => void botAccess.loadBot(id())}
                    retrying={botAccess.botDetailLoading()}
                    testID="bot-error"
                  />
            }>
              <PagePermission
                capability={capabilityLabel(error()?.requiredKey ?? "bot.read")}
                capabilityKey={error()?.requiredKey ?? "bot.read"}
              />
            </If>
          </If>
          <If when={can("bot.read") && bot() !== null && !failed()}>
            <If when={botAccess.botNotice() !== null}>
              <StateNote tone="success" icon="check" text={botAccess.botNotice() ?? ""} testID="bot-notice" />
            </If>
            <If when={botAccess.botStale()}>
              <View testID="bot-stale" style={{ flexDirection: "column", gap: space.sm }}>
                <StateNote tone="warning" icon="alert" text="数据已更新 · 你的未保存修改仍在" />
                <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
                  <Button variant="outline" label="应用服务端" accessibilityLabel="应用服务端最新数据" onPress={() => void botAccess.applyStaleBot()} style={touchStyle()} />
                  <Button variant="ghost" label="保留我的修改" accessibilityLabel="保留我的修改" onPress={() => botAccess.keepStaleBotDraft()} style={touchStyle()} />
                </View>
              </View>
            </If>
            <If when={botAccess.botActionError() !== null && !botActionErrorSurfaceOpen()}>
              <StateNote tone="danger" icon="alert" text={botAccess.botActionError() ?? ""} testID="bot-action-error" />
            </If>
            <If when={botAccess.botSaveError() !== null && !botSaveErrorSurfaceOpen()}>
              <StateNote tone="danger" icon="alert" text={botAccess.botSaveError() ?? ""} testID="bot-save-error" />
            </If>
            <If when={bot()?.archived === true}>
              <StateNote testID="bot-archived-band" tone="warning" icon="lock" text={t("identity.bots.archivedNote")} />
            </If>
            <If when={botSection() === "identity"}><BotIdentitySection /></If>
            <If when={botSection() === "work"}><BotWorkSection /></If>
            <If when={botSection() === "capabilities"}><BotCapabilitiesSection /></If>
            <If when={botSection() === "keys"}><BotKeysSection botId={id()} /></If>
            <If when={botSection() === "sessions"}><BotSessionsSection botId={id()} onOpenSession={props.onOpenSession} /></If>
          </If>
        </View>
      </ScrollArea>
      <If when={can("bot.read") && bot() !== null && !failed() && dirty()}>
        <View style={{ width: "100%", maxWidth: column.prosePanel, alignSelf: "center", paddingHorizontal: isMobile() ? space.lg : space["2xl"], paddingBottom: isMobile() ? space.md : 0 }}>
          <BotSignoff />
        </View>
      </If>
    </View>
  );
}

// ---- identity -------------------------------------------------------------

function BotIdentitySection() {
  const bot = () => botAccess.botDetail();
  const profile = () => botAccess.profileOf(bot());
  const role = () => botAccess.roleOf(profile());
  const account = () => identityAccess.accounts().find((entry) => entry.accountId === bot()?.accountId);
  const canManage = () => can("bot.manage", { archived: bot()?.archived === true });
  const canBind = () => can("bot.bind", { archived: bot()?.archived === true });
  const canRenderIcon = iconImageSaveAvailable();
  const saveAvatar = async () => {
    if (!canRenderIcon) {
      botAvatarError.set(t("identity.bots.avatar.unsupported"));
      return;
    }
    const row = bot();
    if (!row) return;
    const text = botAvatarText().trim() || firstLetter(row.name);
    if (!text) {
      botAvatarError.set(t("identity.bots.avatar.empty"));
      return;
    }
    botAvatarBusy.set(true);
    botAvatarError.set(null);
    try {
      // The input stays text/emoji; the stored fact is a rendered image
      // (change keel-icon-image-storage).
      await saveBotAvatarText(
        row.botId,
        text,
        (botId, avatar) => botAccess.saveBotAvatar(botId, avatar),
      );
      botAvatarText.set("");
    } catch (error) {
      botAvatarError.set(botAccess.botActionError() ?? (error instanceof Error ? error.message : String(error)));
    } finally {
      botAvatarBusy.set(false);
    }
  };
  return (
    <View testID="bot-identity" style={{ flexDirection: "column", gap: space.lg }}>
      <View style={{ flexDirection: "column", gap: space.sm, maxWidth: column.prosePanel }}>
        {/* The five facts (owner/persona/activity/shared/status) stay in the
            strip above every tab; this tab lists only what the strip lacks. */}
        <FactLine label={t("identity.bots.identity.accountKind")} value={accountKindLabel(account()?.kind)} />
        <FactLine label={t("identity.bots.identity.profile")} value={bot()?.profileId ?? "—"} mono />
        <FactLine label={t("identity.bots.identity.created")} value={formatWhen(bot()?.createdAt)} />
        <FactLine label={t("identity.bots.identity.updated")} value={formatWhen(bot()?.updatedAt)} />
      </View>
      <View testID="bot-avatar-editor" style={{ flexDirection: "column", gap: space.sm, maxWidth: column.prosePanel }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("identity.bots.avatar.title")}</Text>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          {botAvatarText().trim() ? (
            <IconPreview
              testID="bot-avatar-draft-preview"
              imageTestID="bot-avatar-draft-image"
              accessibilityLabel={t("identity.bots.avatar.previewA11y")}
              recipe={() => ({
                text: botAvatarText().trim(),
                fontSize: BOT_AVATAR_FONT_SIZE,
                displaySize: BOT_AVATAR_DISPLAY_SIZE,
                shape: "circle",
              })}
              size={BOT_AVATAR_PREVIEW_SIZE}
              shape="circle"
              fallback={<BotMark avatar={bot()?.avatar} name={bot()?.name} size={BOT_AVATAR_PREVIEW_SIZE} />}
            />
          ) : (
            <BotMark avatar={bot()?.avatar} name={bot()?.name} size={BOT_AVATAR_PREVIEW_SIZE} />
          )}
          <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xs }}>
            <Input
              testID="bot-avatar-text"
              value={botAvatarText()}
              onChange={botAvatarText.set}
              placeholder={t("identity.bots.avatar.placeholder")}
              accessibilityLabel={t("identity.bots.avatar.textA11y")}
              maxLength={8}
              disabled={!canManage() || botAvatarBusy()}
            />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {t("identity.bots.avatar.hint")}
            </Text>
          </View>
        </View>
        <If when={bot()?.avatar?.kind === "text"}>
          <StateNote tone="info" icon="info" text={t("identity.bots.avatar.legacyNote")} />
        </If>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <Button
            testID="bot-avatar-save"
            variant="outline"
            label={t("identity.bots.avatar.save")}
            accessibilityLabel={t("identity.bots.avatar.save")}
            loading={botAvatarBusy()}
            disabled={!canManage() || botAvatarBusy() || !canRenderIcon}
            onPress={() => void saveAvatar()}
            style={touchStyle()}
          />
          <Text style={{ fontSize: typeScale.xs, color: canRenderIcon ? color.mutedForeground : color.danger }}>
            {canRenderIcon ? t("identity.bots.avatar.format") : t("identity.bots.avatar.unsupported")}
          </Text>
        </View>
        <If when={botAvatarError() !== null}>
          <Text testID="bot-avatar-error" style={{ fontSize: typeScale.sm, color: color.danger }}>{botAvatarError()}</Text>
        </If>
      </View>
      <If when={botAccess.profilesError() !== null}>
        <StateNote
          tone="info"
          icon="info"
          text={t("identity.bots.identity.profileError", { message: botAccess.profilesError()?.message ?? "" })}
        />
      </If>
      <If when={role()?.instruction}>
        <View style={{ flexDirection: "column", gap: space.xs, maxWidth: column.prosePanel }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.bots.identity.personaNote")}</Text>
          <Text style={{ fontSize: typeScale.base, lineHeight: Math.round(typeScale.base * lineHeight.normal), color: color.foreground }}>
            {role()?.instruction}
          </Text>
        </View>
      </If>
      <StateNote
        tone="info"
        icon="info"
        text={t("identity.bots.identity.personaHint")}
      />
      <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
        <Button
          testID="bot-rebind"
          variant="outline"
          label={t("identity.bots.action.rebind")}
          accessibilityLabel={t("identity.bots.action.rebind")}
          disabled={!canBind() || !canManage()}
          onPress={() => {
            botRebindAccount.set(bot()?.accountId ?? "");
            botRebindProfile.set("");
            botRebindOpen.set(true);
          }}
          style={touchStyle()}
        />
        <Button
          testID="bot-archive"
          variant="outline"
          icon="trash"
          label={t("identity.bots.action.archive")}
          accessibilityLabel={t("identity.bots.action.archive")}
          disabled={!canManage() || bot()?.archived === true}
          onPress={() => botArchiveOpen.set(true)}
          style={touchStyle()}
        />
      </View>
      <If when={!canBind()}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.identity.bindingHint")}
        </Text>
      </If>
    </View>
  );
}

// ---- working mode ---------------------------------------------------------

function BotWorkSection() {
  const bot = () => botAccess.botDetail();
  const draft = () => botAccess.botDraft();
  const canManage = () => can("bot.manage", { archived: bot()?.archived === true });
  effect(() => {
    if (!store.registryLoaded() && !store.modelsError()) void store.loadRegistry();
  });
  const modelItems = () => {
    const current = modelKeyOf(draft()?.defaultModel);
    const rows = store.models()
      .filter((model) => model.selectable !== false && model.executable !== false)
      .map((model) => ({
        value: `${model.providerId}/${model.modelId}`,
        title: `${displayNameOf(model.modelId) || model.modelId} · ${model.providerId}`,
        group: model.providerId,
        disabled: model.enabled === false,
      }));
    if (current && !rows.some((row) => row.value === current)) {
      rows.unshift({
        value: current,
        title: t("identity.bots.work.currentModel", { model: modelLabel(draft()?.defaultModel) }),
        group: t("identity.bots.work.currentGroup"),
        disabled: false,
      });
    }
    return rows;
  };
  return (
    <View testID="bot-work" style={{ flexDirection: "column", gap: space.lg, maxWidth: column.panel }}>
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("identity.bots.column.kind")}</Text>
        <Select
          testID="bot-model-kind"
          size="field"
          items={modelKindItems()}
          value={draft()?.modelKind ?? bot()?.modelKind ?? "text"}
          disabled={!canManage()}
          onChange={(value) => {
            if (value) botAccess.setBotField("modelKind", value);
          }}
          accessibilityLabel={t("identity.bots.column.kind")}
          height={fieldHeightProp()}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.work.kindHint")}
        </Text>
      </View>
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("identity.bots.column.model")}</Text>
        <Select
          testID="bot-default-model"
          size="field"
          items={modelItems()}
          value={modelKeyOf(draft()?.defaultModel)}
          disabled={!canManage() || modelItems().length === 0}
          searchable
          searchPlaceholder={t("identity.bots.work.searchModel")}
          triggerLeading={
            <ProviderLogo
              providerId={draft()?.defaultModel?.providerId || bot()?.defaultModel.providerId}
              size="sm"
              testID="bot-default-model-logo"
            />
          }
          renderItemLeading={(entry) => (
            <ProviderLogo
              providerId={modelOfKey(entry.value)?.providerId}
              size="sm"
              testID={`bot-default-model-option-logo-${entry.value}`}
            />
          )}
          onChange={(value) => {
            const model = value ? modelOfKey(value) : undefined;
            if (model) botAccess.setBotDefaultModel(model);
          }}
          accessibilityLabel={t("identity.bots.column.model")}
          height={fieldHeightProp()}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.work.modelHint")}{" "}
          <If when={modelItems().length === 0}>{t("identity.bots.work.catalogMissing")}</If>
        </Text>
      </View>
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("identity.bots.work.reasoning")}</Text>
        <Select
          testID="bot-default-reasoning"
          size="field"
          items={[
            { value: "", title: t("identity.bots.work.reasoningUnset") },
            { value: "off", title: t("identity.bots.work.reasoningOff") },
            { value: "minimal", title: t("identity.bots.work.reasoningMinimal") },
            { value: "low", title: t("identity.bots.work.reasoningLow") },
            { value: "medium", title: t("identity.bots.work.reasoningMedium") },
            { value: "high", title: t("identity.bots.work.reasoningHigh") },
            { value: "xhigh", title: t("identity.bots.work.reasoningXHigh") },
            { value: "max", title: t("identity.bots.work.reasoningMax") },
          ]}
          value={draft()?.defaultReasoning ?? ""}
          disabled={!canManage()}
          onChange={(value) => botAccess.setBotReasoning(value ?? "")}
          accessibilityLabel={t("identity.bots.work.reasoning")}
          height={fieldHeightProp()}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.work.reasoningHint")}
        </Text>
      </View>
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("identity.bots.work.instruction")}</Text>
        <Textarea
          testID="bot-instruction"
          value={draft()?.instruction ?? ""}
          onChange={(value) => botAccess.setBotField("instruction", value)}
          rows={6}
          maxLength={4000}
          disabled={!canManage()}
          placeholder={t("identity.bots.work.instructionPlaceholder")}
          accessibilityLabel={t("identity.bots.work.instruction")}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.work.instructionCount", { count: draft()?.instruction.length ?? 0 })}
        </Text>
      </View>
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("identity.bots.work.tools")}</Text>
        <If
          when={(bot()?.harness.tools.length ?? 0) > 0}
          else={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.bots.work.noTools")}</Text>}
        >
          <View style={{ flexDirection: "row", gap: space.xs, flexWrap: "wrap" }}>
            <Each of={bot()?.harness.tools ?? []} key={(tool) => tool}>
              {(tool) => <Badge variant="outline" label={tool()} />}
            </Each>
          </View>
        </If>
      </View>
      <If when={!canManage()}>
        <StateNote tone="warning" icon="lock" text={t("identity.bots.work.readonly")} />
      </If>
    </View>
  );
}

// ---- capabilities ---------------------------------------------------------

function BotCapabilitiesSection() {
  const bot = () => botAccess.botDetail();
  const rows = () => botAccess.botCapabilityRows(botShowAll(), botCapQuery());
  const allowed = () => rows().filter((row) => row.effective === "usable").length;
  const narrowed = () => rows().filter((row) => row.effective === "narrowed").length;
  const missing = () => rows().filter((row) => row.effective === "missing").length;
  const unknown = () => botAccess.unknownDraftKeys();
  const canManage = () => can("bot.manage", { archived: bot()?.archived === true });
  return (
    <View testID="bot-capabilities" style={{ flexDirection: "column", gap: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.capabilities.summary", { allowed: allowed(), narrowed: narrowed(), missing: missing() })}
        </Text>
        <View style={{ marginLeft: "auto", width: isMobile() ? "100%" : column.searchWide }}>
          <Input
            testID="bot-capability-search"
            value={botCapQuery()}
            onChange={(value) => botCapQuery.set(value)}
            placeholder={t("identity.bots.capabilities.searchPlaceholder")}
            accessibilityLabel={t("identity.bots.capabilities.searchLabel")}
            size="field"
            height={fieldHeightProp()}
            style={{ width: "100%" }}
          />
        </View>
      </View>
      <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
        {t("identity.bots.capabilities.note")}
      </Text>
      <If when={unknown().length > 0}>
        <StateNote
          tone="danger"
          icon="alert"
          text={t("identity.bots.capabilities.unknownKeys", { keys: unknown().join(" · ") })}
        />
      </If>
      <If when={!botAccess.accountScopeKnown(bot()?.accountId)}>
        <StateNote
          tone="info"
          icon="info"
          text={t("identity.bots.capabilities.scopeUnread")}
        />
      </If>
      <If when={rows().length === 0}>
        <PageEmpty
          icon="search"
          title={t("identity.bots.capabilities.noMatch")}
          description={t("identity.bots.capabilities.noMatchHint")}
          primaryLabel={t("identity.bots.capabilities.clearSearch")}
          onPrimary={() => botCapQuery.set("")}
        />
      </If>
      <If when={rows().length > 0}>
        <If when={!isMobile()} else={<BotCapabilityRowsPhone rows={rows()} canManage={canManage()} />}>
          <View style={{ flexDirection: "column", maxWidth: column.matrix }}>
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.md,
                height: BOOK_FIELD_HEIGHT_PX,
                borderBottomWidth: 1,
                borderBottomColor: color.border,
              }}
            >
              <Text style={{ flex: 1, fontFamily: font.mono, fontSize: typeScale.key, letterSpacing: tracking.header, color: color.mutedForeground }}>{t("identity.bots.capabilities.column.capability")}</Text>
              <Text style={{ width: column.idWide, fontFamily: font.mono, fontSize: typeScale.key, letterSpacing: tracking.header, color: color.mutedForeground }}>{t("identity.bots.capabilities.column.risk")}</Text>
              <Text style={{ width: column.scope, fontFamily: font.mono, fontSize: typeScale.key, letterSpacing: tracking.header, color: color.mutedForeground }}>{t("identity.bots.capabilities.column.accountScope")}</Text>
              <Text style={{ width: column.botGrant, fontFamily: font.mono, fontSize: typeScale.key, letterSpacing: tracking.header, color: color.mutedForeground }}>{t("identity.bots.capabilities.column.botGrant")}</Text>
              <Text style={{ width: column.grant, fontFamily: font.mono, fontSize: typeScale.key, letterSpacing: tracking.header, color: color.mutedForeground }}>{t("identity.bots.capabilities.column.effective")}</Text>
            </View>
            <Each of={rows()} key={(row) => row.key}>
              {(row) => <BotCapabilityRow row={row()} canManage={canManage()} />}
            </Each>
          </View>
        </If>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap", maxWidth: column.matrix }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.bots.capabilities.rowCount", { count: rows().length })}
          </Text>
          <Button
            testID="bot-capability-all"
            variant="ghost"
            size="sm"
            label={botShowAll() ? t("identity.bots.capabilities.collapseAll") : t("identity.bots.capabilities.expandAll")}
            accessibilityLabel={botShowAll() ? t("identity.bots.capabilities.collapseAll") : t("identity.bots.capabilities.expandAll")}
            onPress={() => botShowAll.set(!botShowAll())}
            style={touchStyle()}
          />
        </View>
        <BotChanges />
        <If when={!canManage()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.bots.capabilities.readonly")}
          </Text>
        </If>
        <If when={canManage() && botAccess.unknownDraftKeys().length > 0}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.bots.capabilities.fixUnknown")}
          </Text>
        </If>
      </If>
    </View>
  );
}

function effectiveBadge(row: BotOption) {
  if (row.effective === "usable") return <Badge variant="success" icon="check" label={t("identity.bots.status.available")} />;
  if (row.effective === "narrowed") return <Badge variant="outline" icon="lock" label={t("identity.bots.effective.narrowed")} />;
  return <Badge variant="outline" icon="x" label={t("identity.bots.effective.unusable")} />;
}

function accountScopeText(row: BotOption): string {
  if (row.accountScope !== undefined) return scopeLabel(row.accountScope);
  return row.effective === "missing" ? t("identity.scope.none") : "—";
}

function BotCapabilityRow(props: { row: BotOption; canManage: boolean }) {
  const row = () => props.row;
  const changed = () =>
    botAccess
      .botChanges()
      .some((change) => change.field === "permission" && change.key === row().key);
  return (
    <View
      testID={`bot-capability-${row().key}`}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        minHeight: rowHeight.base,
        borderTopWidth: 1,
        borderTopColor: color.border,
        backgroundColor: changed() ? alpha(color.warning, 0.06) : undefined,
      }}
    >
      <View style={{ flex: 1, minWidth: 0 }}>
        <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {row().label}
          {changed() ? <Text style={{ color: color.warning }}>{t("identity.bots.grant.unsavedMark")}</Text> : null}
        </Text>
        <Text
          style={{
            fontFamily: font.mono,
            fontSize: typeScale.key,
            color: row().unknown ? color.danger : color.mutedForeground,
            numberOfLines: 1,
            textOverflow: "ellipsis",
          }}
        >
          {row().unknown ? t("identity.bots.grant.unknownTag", { key: row().key }) : row().key}
        </Text>
      </View>
      <View style={{ width: column.idWide }}>
        <RiskBadge risk={row().risk} />
      </View>
      <Text style={{ width: column.scope, fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
        {accountScopeText(row())}
      </Text>
      <View style={{ width: column.botGrant }}>
        <If when={props.canManage} else={<Badge variant="outline" label={row().allowed ? t("identity.bots.grant.allow") : t("identity.bots.grant.narrow")} />}>
          <Select
            testID={`bot-harness-${row().key}`}
            size="sm"
            items={[
              { value: "allow", title: t("identity.bots.grant.allow") },
              { value: "narrow", title: t("identity.bots.grant.narrow") },
            ]}
            value={row().allowed ? "allow" : "narrow"}
            onChange={(value) => botAccess.setHarnessAllowed(row().key, value === "allow")}
            accessibilityLabel={t("identity.bots.grant.controlLabel", { label: row().label })}
          />
        </If>
      </View>
      <View style={{ width: column.grant }}>{effectiveBadge(row())}</View>
    </View>
  );
}

function BotCapabilityRowsPhone(props: { rows: BotOption[]; canManage: boolean }) {
  return (
    <View style={{ flexDirection: "column", gap: 0 }}>
      <Each of={props.rows} key={(row) => row.key}>
        {(row) => (
          <View
            testID={`bot-capability-${row().key}`}
            style={{ flexDirection: "column", gap: space.sm, paddingVertical: space.sm, borderTopWidth: 1, borderTopColor: color.border }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                  {row().label}
                </Text>
                <Text
                  style={{
                    fontFamily: font.mono,
                    fontSize: typeScale.key,
                    color: row().unknown ? color.danger : color.mutedForeground,
                    numberOfLines: 1,
                    textOverflow: "ellipsis",
                  }}
                >
                  {row().key}
                </Text>
              </View>
              <RiskBadge risk={row().risk} />
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {t("identity.bots.capabilities.column.accountScope")}{" "}
                <Text style={{ color: color.foreground }}>{accountScopeText(row())}</Text>
              </Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.bots.capabilities.column.effective")}</Text>
              {effectiveBadge(row())}
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <Text style={{ width: column.idWide, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.bots.capabilities.column.botGrant")}</Text>
              <View style={{ flex: 1 }}>
                <If when={props.canManage} else={<Badge variant="outline" label={row().allowed ? t("identity.bots.grant.allow") : t("identity.bots.grant.narrow")} />}>
                  <Select
                    testID={`bot-harness-${row().key}`}
                    size="field"
                    items={[
                      { value: "allow", title: t("identity.bots.grant.allow") },
                      { value: "narrow", title: t("identity.bots.grant.narrow") },
                    ]}
                    value={row().allowed ? "allow" : "narrow"}
                    onChange={(value) => botAccess.setHarnessAllowed(row().key, value === "allow")}
                    accessibilityLabel={t("identity.bots.grant.controlLabel", { label: row().label })}
                    height={fieldHeightProp()}
                  />
                </If>
              </View>
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}

function BotChanges() {
  const changes = () => botAccess.botChanges();
  return (
    <If when={changes().length > 0}>
      <View testID="bot-changes" style={{ flexDirection: "column", gap: space.sm, maxWidth: column.matrix }}>
        <BandHead num="—" title={t("identity.bots.changes.title")} right={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.bots.changes.subtitle")}</Text>} />
        <Each of={changes()} key={(change) => `${change.field}-${change.key ?? ""}`}>
          {(change) => (
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: box.row, borderTopWidth: 1, borderTopColor: color.border }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>
                  {change().label}
                  {change().key ? <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}> {change().key}</Text> : null}
                </Text>
              </View>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {change().from} → <Text style={{ color: color.foreground }}>{change().to}</Text>
              </Text>
              <If when={change().highRisk}>
                <Badge variant="destructive" label={t("identity.bots.changes.highRisk")} />
              </If>
            </View>
          )}
        </Each>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.changes.note")}
        </Text>
      </View>
    </If>
  );
}

function BotSignoff() {
  const changes = () => botAccess.botChanges();
  const dirty = () => changes().length > 0;
  const high = () => changes().filter((change) => change.highRisk);
  const me = () => store.identity();
  return (
    <View
      testID="bot-signoff"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        paddingTop: space.md,
        borderTopWidth: 1,
        borderTopColor: color.border,
        flexWrap: "wrap",
      }}
    >
      <View style={{ flexDirection: "column", minWidth: 0 }}>
        <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
          {t("identity.bots.signoff.actor", { name: me()?.displayName || me()?.username || t("identity.bots.signoff.accountFallback") })}
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.bots.signoff.note")}</Text>
      </View>
      <If when={dirty()}>
        <Badge variant="warning" label={t("identity.bots.signoff.unsaved", { count: changes().length })} />
      </If>
      <If when={high().length > 0}>
        <Badge variant="destructive" label={t("identity.bots.signoff.highRisk", { count: high().length })} />
      </If>
      <View style={{ marginLeft: "auto", flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Button
          testID="bot-discard"
          variant="ghost"
          size="sm"
          label={t("identity.bots.action.discard")}
          accessibilityLabel={t("identity.bots.action.discardLabel")}
          disabled={!dirty()}
          onPress={() => botAccess.discardBotDraft()}
          style={touchStyle()}
        />
        <Button
          testID="bot-save"
          size="field"
          icon="check"
          label={t("identity.bots.action.register")}
          accessibilityLabel={t("identity.bots.action.register")}
          disabled={!dirty() || !can("bot.manage", { archived: botAccess.botDetail()?.archived === true })}
          onPress={() => {
            botConfirmHigh.set({});
            botLedgerOpen.set(true);
          }}
          style={touchStyle()}
        />
      </View>
    </View>
  );
}

// ---- keys -----------------------------------------------------------------

function BotKeysSection(props: { botId: string }) {
  const bot = () => botAccess.botDetail();
  const manage = () => can("bot.manage", { archived: bot()?.archived === true });
  effect(() => {
    if (manage() && !botAccess.botKeysLoaded() && !botAccess.botKeysLoading()) void botAccess.loadBotKeys(props.botId);
  });
  const keys = () => botAccess.botKeys();
  const active = () => keys().filter((key) => !key.revokedAt);
  const revoked = () => keys().filter((key) => key.revokedAt);
  return (
    <View testID="bot-keys" style={{ flexDirection: "column", gap: space.md, maxWidth: column.matrix }}>
      <If
        when={manage()}
        else={
          <StateNote
            tone="warning"
            icon="lock"
            text={t("identity.bots.keys.readonly")}
          />
        }
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.bots.keys.counts", { active: active().length, revoked: revoked().length })}
          </Text>
          <Button
            testID="bot-key-issue"
            size={isMobile() ? "lg" : "sm"}
            icon="key"
            label={t("identity.bots.keys.issue")}
            accessibilityLabel={t("identity.bots.keys.issue")}
            disabled={bot()?.archived === true}
            onPress={() => {
              botIssueLabel.set("");
              botIssueOpen.set(true);
            }}
            style={{ marginLeft: "auto", ...touchStyle() }}
          />
        </View>
        <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
          {t("identity.bots.keys.note")}
        </Text>
        <If when={botAccess.botKeysError() !== null}>
          <If when={botAccess.botKeysError()?.status === 403} else={<PageError
            title={t("identity.bots.keys.error")}
            message={botAccess.botKeysError()?.message ?? ""}
            requestId={botAccess.botKeysError()?.requestId}
            onRetry={() => void botAccess.loadBotKeys(props.botId)}
            retrying={botAccess.botKeysLoading()}
            testID="bot-keys-error"
          />}>
            <PagePermission
              capability={capabilityLabel(botAccess.botKeysError()?.requiredKey ?? "bot.manage")}
              capabilityKey={botAccess.botKeysError()?.requiredKey ?? "bot.manage"}
            />
          </If>
        </If>
        <If when={botAccess.botKeysLoading() && !botAccess.botKeysLoaded()}>
          <PageLoading rows={3} testID="bot-keys-loading" />
        </If>
        <If when={botAccess.botKeysLoaded() && botAccess.botKeysError() === null && keys().length === 0}>
          <PageEmpty
            icon="key"
            title={t("identity.bots.keys.emptyTitle")}
            description={t("identity.bots.keys.emptyBody")}
            primaryLabel={t("identity.bots.keys.issue")}
            onPrimary={() => {
              botIssueLabel.set("");
              botIssueOpen.set(true);
            }}
          />
        </If>
        <If when={keys().length > 0}>
          <View style={{ flexDirection: "column" }}>
            <Each of={keys()} key={(key) => key.keyId}>
              {(key) => <BotKeyRow keyView={key()} botId={props.botId} />}
            </Each>
          </View>
        </If>
      </If>
    </View>
  );
}

function BotKeyRow(props: { keyView: BotKeyView; botId: string }) {
  const revoked = () => !!props.keyView.revokedAt;
  return (
    <View
      testID={`bot-key-${props.keyView.keyId}`}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        minHeight: rowHeight.index,
        borderTopWidth: 1,
        borderTopColor: color.border,
        opacity: revoked() ? 0.6 : 1,
      }}
    >
      <Icon name="key" size={14} tint={color.mutedForeground} />
      <View style={{ flex: 1, minWidth: 0 }}>
        <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.keyView.label || t("identity.bots.keys.unnamed")}
        </Text>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.keyView.prefix}… · {t("identity.bots.keys.lastUsed", { when: formatWhen(props.keyView.lastUsedAt) })}
        </Text>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("identity.bots.keys.created", { when: formatWhen(props.keyView.createdAt) })}
      </Text>
      <If when={revoked()} else={
        <Button
          testID={`bot-key-revoke-${props.keyView.keyId}`}
          variant="ghost"
          size="sm"
          label={t("identity.bots.keys.revoke")}
          accessibilityLabel={t("identity.bots.keys.revokeLabel", { label: props.keyView.label })}
          onPress={() => botRevoke.set({ keyId: props.keyView.keyId, label: props.keyView.label })}
          style={touchStyle()}
        />
      }>
        <Badge variant="secondary" label={t("identity.bots.keys.revoked")} />
      </If>
    </View>
  );
}

// ---- sessions -------------------------------------------------------------

function BotSessionsSection(props: { botId: string; onOpenSession: (sessionId: string) => void }) {
  const bot = () => botAccess.botDetail();
  const canRead = () => can("session.read");
  const draftable = () =>
    !!bot() && bot()!.archived !== true && bot()!.modelKind !== "decision";
  const rows = () =>
    store.sessions()
      .filter((row) => row.bot?.id === props.botId && row.sharedWithMe !== true)
      .sort((a, b) => (b.updatedAt ?? b.lastMessageAt ?? "").localeCompare(a.updatedAt ?? a.lastMessageAt ?? ""));
  const togglePin = async (sessionId: string) => {
    try {
      if (workNavigation.isPinned(sessionId)) await workNavigation.unpin(sessionId);
      else await workNavigation.pinTo(sessionId, "top");
    } catch (error) {
      store.flash({ tone: "danger", text: `置顶失败：${error instanceof Error ? error.message : String(error)}` });
    }
  };
  return (
    <View testID="bot-sessions" style={{ flexDirection: "column", gap: space.md, maxWidth: column.prosePanel }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, color: color.mutedForeground }}>
          {canRead() ? t("identity.bots.sessions.count", { count: rows().length }) : t("identity.bots.sessions.permissionTitle")}
        </Text>
        <Button
          testID="bot-sessions-new"
          variant="outline"
          size="sm"
          icon="plus"
          label={t("identity.bots.sessions.new")}
          accessibilityLabel={t("identity.bots.sessions.new")}
          disabled={!draftable()}
          onPress={() => workDraft.open(props.botId)}
          style={touchStyle()}
        />
      </View>
      {!canRead() ? (
        <PageEmpty
          testID="bot-sessions-permission"
          icon="lock"
          title={t("identity.bots.sessions.permissionTitle")}
          description={t("identity.bots.sessions.permissionBody")}
        />
      ) : rows().length === 0 ? (
        <PageEmpty
          testID="bot-sessions-empty"
          icon="message"
          title={t("identity.bots.sessions.emptyTitle")}
          description={t("identity.bots.sessions.emptyBody")}
        />
      ) : (
        <View style={{ flexDirection: "column" }}>
          <Each of={rows()} key={(row) => row.sessionId}>
            {(row) => (
              <View
                testID={`bot-session-${row().sessionId}`}
                style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: rowHeight.index, borderTopWidth: 1, borderTopColor: color.border }}
              >
                <Button
                  testID={`bot-session-open-${row().sessionId}`}
                  variant="ghost"
                  label={sessionTitle(row())}
                  accessibilityLabel={t("work.row.openA11y", { title: sessionTitle(row()) })}
                  onPress={() => props.onOpenSession(row().sessionId)}
                  style={{ flex: 1, minWidth: 0, justifyContent: "flex-start" }}
                />
                <Text testID={`bot-session-status-${row().sessionId}`} style={{ flexShrink: 0, fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {runStateText(row().pendingDecision === true || store.waiting(row().sessionId) ? "waiting" : sessionState(row().runStatus))}
                </Text>
                <Text style={{ flexShrink: 0, fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: ["tabular-nums"] }}>
                  {formatWhen(row().updatedAt ?? row().lastMessageAt)}
                </Text>
                <IconButton
                  testID={`bot-session-pin-${row().sessionId}`}
                  icon="arrow-up"
                  label={workNavigation.isPinned(row().sessionId) ? t("work.row.unpin") : t("work.row.pinTop")}
                  disabled={!can("session.pin")}
                  onPress={() => void togglePin(row().sessionId)}
                  style={touchStyle()}
                />
              </View>
            )}
          </Each>
        </View>
      )}
    </View>
  );
}

// ---- dialogs and sheets ---------------------------------------------------

export function BotDialogs() {
  return (
    <>
      <BotTrySheet />
      <BotLedgerSheet />
      <BotIssueDialog />
      <IssuedKeyDialog />
      <BotRevokeDialog />
      <BotArchiveDialog />
      <BotRebindDialog />
      <BotCreateDialog />
    </>
  );
}

function BotTrySheet() {
  const bot = () => botAccess.botDetail();
  const phase = () => botAccess.tryRunPhase();
  const close = () => {
    botTryOpen.set(false);
    botAccess.resetTryRun();
  };
  return (
    <Sheet
      testID="bot-try-sheet"
      open={botTryOpen()}
      side="right"
      title={bot() ? t("identity.bots.try.title", { name: bot()!.name }) : t("identity.bots.try.titleBare")}
      description={t("identity.bots.try.description")}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      footer={
        <>
          <Button variant="outline" label={t("common.close")} accessibilityLabel={t("identity.bots.try.closeLabel")} onPress={close} style={touchStyle()} />
          <Button
            testID="bot-try-run"
            label={phase() === "running" ? t("identity.bots.try.starting") : t("identity.bots.try.start")}
            accessibilityLabel={t("identity.bots.try.start")}
            loading={phase() === "running"}
            disabled={botTryText().trim() === "" || phase() === "running"}
            onPress={() => void botAccess.tryRun(bot()?.botId ?? "", botTryText())}
            style={touchStyle()}
          />
        </>
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <View style={{ flexDirection: "column", gap: space.md }}>
          <Textarea
            testID="bot-try-input"
            value={botTryText()}
            onChange={botTryText.set}
            rows={4}
            placeholder={t("identity.bots.try.placeholder")}
            accessibilityLabel={t("identity.bots.try.inputLabel")}
          />
          <View style={{ flexDirection: "row", gap: space.xs, flexWrap: "wrap" }}>
            <Button
              variant="ghost"
              size="sm"
              label={t("identity.bots.try.sampleOrderLabel")}
              accessibilityLabel={t("identity.bots.try.sampleOrderFill")}
              onPress={() => botTryText.set(t("identity.bots.try.sampleOrder"))}
            />
            <Button
              variant="ghost"
              size="sm"
              label={t("identity.bots.try.sampleRefundLabel")}
              accessibilityLabel={t("identity.bots.try.sampleRefundFill")}
              onPress={() => botTryText.set(t("identity.bots.try.sampleRefund"))}
            />
          </View>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
            {t("identity.bots.try.receipt", { id: bot()?.botId || "{id}" })}
          </Text>
          <If when={phase() === "done" && botAccess.tryRunResult() !== null}>
            <StateNote tone="success" icon="check" text={t("identity.bots.try.success")} testID="bot-try-success">
              <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>
                {t("identity.bots.try.session", { id: botAccess.tryRunResult()?.sessionId ?? "" })}
                {botAccess.tryRunResult()?.deduped ? t("identity.bots.try.deduped") : ""}
              </Text>
              <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.xs, flexWrap: "wrap" }}>
                <Button
                  testID="bot-try-open"
                  size="sm"
                  icon="external"
                  label={t("identity.bots.try.open")}
                  accessibilityLabel={t("identity.bots.try.openLabel")}
                  onPress={() => {
                    const sessionId = botAccess.tryRunResult()?.sessionId;
                    if (!sessionId) return;
                    close();
                    store.openChapter("workspace");
                    void store.openSession(sessionId);
                  }}
                />
                <Button
                  variant="outline"
                  size="sm"
                  label={t("identity.bots.try.again")}
                  accessibilityLabel={t("identity.bots.try.again")}
                  onPress={() => botAccess.resetTryRun()}
                />
              </View>
            </StateNote>
          </If>
          <If when={phase() === "error" && botAccess.tryRunError() !== null}>
            <StateNote tone="danger" icon="alert" text={botAccess.tryRunError() ?? ""} testID="bot-try-error" />
          </If>
        </View>
      </ScrollArea>
    </Sheet>
  );
}

function BotLedgerSheet() {
  const changes = () => botAccess.botChanges();
  const high = () => changes().filter((change) => change.highRisk);
  const allTicked = () => high().every((change) => botConfirmHigh()[change.key ?? ""] === true);
  const unknown = () => botAccess.unknownDraftKeys();
  const me = () => store.identity();
  const close = () => botLedgerOpen.set(false);
  const submit = async () => {
    const result = await botAccess.saveBotDraft();
    if (result.ok) {
      botLedgerOpen.set(false);
      botConfirmHigh.set({});
    }
  };
  return (
    <Sheet
      testID="bot-ledger-sheet"
      open={botLedgerOpen()}
      side={isMobile() ? "bottom" : "right"}
      style={isMobile() ? { height: overlayHeight.create, maxHeight: "88%" } : undefined}
      title={`确认 ${changes().length} 项变更`}
      description="登记前核对：这次变更会影响这个 Bot 的下一次会话。"
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      footer={
        <>
          <Button variant="outline" label="取消" accessibilityLabel="取消登记" onPress={close} style={touchStyle()} />
          <Button
            testID="bot-ledger-confirm"
            label={botAccess.botSaving() ? "登记中…" : "确认并登记"}
            accessibilityLabel="确认并登记"
            loading={botAccess.botSaving()}
            disabled={!allTicked() || unknown().length > 0 || botAccess.botSaving()}
            onPress={() => void submit()}
            style={touchStyle()}
          />
        </>
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <View style={{ flexDirection: "column", gap: space.md }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <If when={high().length > 0} else={<Badge variant="outline" label="无高危" />}>
              <Badge variant="destructive" label={`${high().length} 项高危 · 需确认`} />
            </If>
            <If when={unknown().length > 0}>
              <Badge variant="destructive" label={`${unknown().length} 个未知 key`} />
            </If>
          </View>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            本次登记人：{me()?.displayName || me()?.username || "你的账号"}
          </Text>
          <Each of={changes()} key={(change) => `${change.field}-${change.key ?? ""}`}>
            {(change) => (
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: rowHeight.line, borderTopWidth: 1, borderTopColor: color.border }}>
                <View style={{ flex: 1, minWidth: 0 }}>
                  <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{change().label}</Text>
                  <If when={change().key}>
                    <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>{change().key}</Text>
                  </If>
                </View>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {change().from} → <Text style={{ color: color.foreground }}>{change().to}</Text>
                </Text>
                <If when={change().highRisk}>
                  <Badge variant="destructive" label="高危" />
                </If>
              </View>
            )}
          </Each>
          <StateNote tone="info" icon="info" text="影响下一次会话 · 写入记录 05。" />
          <If when={unknown().length > 0}>
            <StateNote
              tone="danger"
              icon="alert"
              text={`这些 key 不在当前能力目录里，服务端会拒绝登记：${unknown().join("、")}。先把对应行改为「收窄」移除。`}
            />
          </If>
          <Each of={high()} key={(change) => change.key ?? ""}>
            {(change) => (
              <Checkbox
                testID={`bot-high-risk-${change().key}`}
                checked={botConfirmHigh()[change().key ?? ""] === true}
                onChange={(checked) => botConfirmHigh.update((map) => ({ ...map, [change().key ?? ""]: checked }))}
                label={`我确认「${change().label}」的「${change().to}」（高危）`}
                style={touchStyle()}
              />
            )}
          </Each>
          <If when={high().length > 0 && !allTicked()}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>勾选后才能登记。</Text>
          </If>
          <If when={botAccess.botSaveError() !== null}>
            <StateNote tone="danger" icon="alert" text={botAccess.botSaveError() ?? ""} />
          </If>
        </View>
      </ScrollArea>
    </Sheet>
  );
}

function BotIssueDialog() {
  return (
    <Dialog
      testID="bot-issue-dialog"
      open={botIssueOpen()}
      title={t("identity.bots.keys.issueTitle")}
      description={t("identity.bots.keys.issueDescription")}
      onOpenChange={(event) => {
        if (!event.open) botIssueOpen.set(false);
      }}
      footer={
        <>
          <Button variant="outline" label={t("common.cancel")} accessibilityLabel={t("common.cancel")} onPress={() => botIssueOpen.set(false)} style={touchStyle()} />
          <Button
            testID="bot-issue-confirm"
            label={botAccess.keyBusy() === "issue" ? t("identity.bots.keys.issueBusy") : t("identity.bots.keys.issueSubmit")}
            accessibilityLabel={t("identity.bots.keys.issue")}
            loading={botAccess.keyBusy() === "issue"}
            onPress={() => {
              void botAccess.issueBotKey(botAccess.botDetail()?.botId ?? "", botIssueLabel()).then((ok) => {
                if (ok) botIssueOpen.set(false);
              });
            }}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.bots.keys.issueLabel")}</Text>
        <Input
          testID="bot-issue-label"
          value={botIssueLabel()}
          onChange={botIssueLabel.set}
          placeholder={t("identity.bots.keys.issueLabelPlaceholder")}
          accessibilityLabel={t("identity.bots.keys.issueLabelA11y")}
          size="field"
          height={fieldHeightProp()}
        />
        <If when={botAccess.botActionError() !== null}>
          <StateNote tone="danger" icon="alert" text={botAccess.botActionError() ?? ""} />
        </If>
      </View>
    </Dialog>
  );
}

function IssuedKeyDialog() {
  const issued = () => botAccess.issuedKey();
  const copied = () => botKeyCopied();
  return (
    <Dialog
      testID="bot-issued-dialog"
      open={issued() !== null}
      title={t("identity.bots.keys.issuedTitle")}
      description={t("identity.bots.keys.issuedDescription")}
      onOpenChange={(event) => {
        if (!event.open) {
          botAccess.closeIssuedKey();
          botKeyCopied.set(false);
        }
      }}
      footer={
        <Button
          testID="bot-issued-done"
          label={t("identity.bots.keys.issuedSaved")}
          accessibilityLabel={t("identity.bots.keys.issuedSavedLabel")}
          onPress={() => {
            botAccess.closeIssuedKey();
            botKeyCopied.set(false);
          }}
          style={touchStyle()}
        />
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.bots.keys.issuedMeta", {
            label: issued()?.key.label || t("identity.bots.keys.unnamed"),
            prefix: issued()?.key.prefix ?? "",
          })}
        </Text>
        <InputGroup size="field">
          <InputGroupInput
            testID="bot-issued-plaintext"
            value={issued()?.plaintext ?? ""}
            readonly
            accessibilityLabel={t("identity.bots.keys.issuedTitle")}
            style={{ fontFamily: font.mono, fontSize: typeScale.key }}
          />
          <InputGroupAddon align="inline-end">
            <InputGroupButton
              testID="bot-issued-copy"
              icon="copy"
              label={t("identity.bots.keys.copy")}
              accessibilityLabel={t("identity.bots.keys.copy")}
              onPress={() => {
                void copyText(issued()?.plaintext ?? "").then((ok) => botKeyCopied.set(ok));
              }}
            />
          </InputGroupAddon>
        </InputGroup>
        <If when={copied()}>
          <Text style={{ fontSize: typeScale.sm, color: color.success }}>{t("identity.bots.keys.copied")}</Text>
        </If>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{issued()?.notice}</Text>
      </View>
    </Dialog>
  );
}

function BotRevokeDialog() {
  const target = () => botRevoke();
  return (
    <AlertDialog
      testID="bot-revoke-dialog"
      open={target() !== null}
      title={t("identity.bots.keys.revokeTitle")}
      description={t("identity.bots.keys.revokeDescription", { label: target()?.label || t("identity.bots.keys.unnamed") })}
      confirmLabel={t("identity.bots.keys.revoke")}
      cancelLabel={t("common.cancel")}
      destructive
      onConfirm={() => {
        const current = target();
        if (!current) return;
        void botAccess.revokeBotKey(botAccess.botDetail()?.botId ?? "", current.keyId).then((ok) => {
          if (ok) botRevoke.set(null);
        });
      }}
      onCancel={() => botRevoke.set(null)}
    />
  );
}

function BotArchiveDialog() {
  return (
    <AlertDialog
      testID="bot-archive-dialog"
      open={botArchiveOpen()}
      title="归档这个 Bot？"
      description="归档后它不能再新建会话或签发密钥；历史会话仍然可读。归档不能在这个页面撤销。"
      confirmLabel="归档"
      cancelLabel="取消"
      destructive
      onConfirm={() => {
        void botAccess.archiveBot(botAccess.botDetail()?.botId ?? "").then((ok) => {
          if (ok) botArchiveOpen.set(false);
        });
      }}
      onCancel={() => botArchiveOpen.set(false)}
    />
  );
}

function BotRebindDialog() {
  const accounts = () => identityAccess.accounts();
  const profiles = () => botAccess.profiles();
  const account = () => botRebindAccount();
  const accountProfiles = () => profiles().filter((profile) => profile.accountId === account());
  const labelOf = (profileId: string): string => {
    const profile = profiles().find((entry) => entry.profileId === profileId);
    const role = profile ? botAccess.roleOf(profile) : undefined;
    const owner = profile ? botAccess.accountNameOf(profile.accountId) : "";
    return [owner || "账号", role?.name || "人设未读取"].join(" · ");
  };
  effect(() => {
    if (!botRebindOpen()) return;
    if (accounts().length === 0 && can("account.read")) void identityAccess.loadAccounts();
    botAccess.ensureProfiles();
  });
  return (
    <Dialog
      testID="bot-rebind-dialog"
      open={botRebindOpen()}
      title="改绑身份档案"
      description="Bot 的归属账号由身份档案决定；改绑后它按新账号的范围执行。"
      onOpenChange={(event) => {
        if (!event.open) botRebindOpen.set(false);
      }}
      footer={
        <>
          <Button variant="outline" label="取消" accessibilityLabel="取消改绑" onPress={() => botRebindOpen.set(false)} style={touchStyle()} />
          <Button
            testID="bot-rebind-confirm"
            label="改绑"
            accessibilityLabel="确认改绑"
            disabled={botRebindProfile() === "" || !can("bot.bind")}
            onPress={() => {
              void botAccess.rebindProfile(botAccess.botDetail()?.botId ?? "", botRebindProfile()).then((ok) => {
                if (ok) botRebindOpen.set(false);
              });
            }}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>归属账号</Text>
        <Select
          testID="bot-rebind-account"
          size="field"
          items={accounts().map((entry) => ({
            value: entry.accountId,
            title: `${entry.displayName || entry.username} · ${entry.kind === "bot" ? "Bot" : "人"}`,
          }))}
          value={account()}
          searchable
          onChange={(value) => {
            botRebindAccount.set(value ?? "");
            botRebindProfile.set("");
          }}
          accessibilityLabel="归属账号"
          height={fieldHeightProp()}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>身份档案（账号 + 人设）</Text>
        <Select
          testID="bot-rebind-profile"
          size="field"
          items={accountProfiles().map((profile) => ({ value: profile.profileId, title: labelOf(profile.profileId) }))}
          value={botRebindProfile()}
          disabled={accountProfiles().length === 0}
          onChange={(value) => botRebindProfile.set(value ?? "")}
          accessibilityLabel="身份档案"
          height={fieldHeightProp()}
        />
        <If when={accountProfiles().length === 0}>
          <StateNote
            tone="info"
            icon="info"
            text="这个账号还没有身份档案。请先让管理员为它建立身份档案（账号 + 人设），再回来改绑。"
          />
        </If>
        <If when={!can("bot.bind")}>
          <StateNote tone="warning" icon="lock" text="改绑需要「绑定 Bot 密钥」能力。" />
        </If>
        <If when={botAccess.botActionError() !== null}>
          <StateNote tone="danger" icon="alert" text={botAccess.botActionError() ?? ""} />
        </If>
      </View>
    </Dialog>
  );
}

/** A Bot's default username when the reader leaves the field empty: a slug of
 * the name, or a stable-looking sprite handle for a non-Latin name. The server
 * still owns uniqueness; a collision is shown beside the field. The value is
 * memoized per name so the placeholder and the submitted username cannot drift
 * across renders. */
let botUsernameName = "";
let botUsernameValue = "";
const botUsernameFor = (name: string): string => {
  if (name === botUsernameName && botUsernameValue) return botUsernameValue;
  const slug = name
    .trim()
    .toLowerCase()
    .replace(/\s+/g, "-")
    .replace(/[^a-z0-9._:-]+/g, "")
    .replace(/^[-._:]+|[-._:]+$/g, "")
    .slice(0, 40);
  if (/[a-z0-9]/.test(slug)) {
    botUsernameName = name;
    botUsernameValue = slug;
    return slug;
  }
  const bytes = new Uint8Array(3);
  const cryptoAny = globalThis.crypto as { getRandomValues?: (array: Uint8Array) => Uint8Array } | undefined;
  if (cryptoAny?.getRandomValues) cryptoAny.getRandomValues(bytes);
  else for (let index = 0; index < bytes.length; index += 1) bytes[index] = Math.floor(Math.random() * 256);
  botUsernameName = name;
  botUsernameValue = `sprite-${Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("")}`;
  return botUsernameValue;
};

/** Attribute a create failure from the server's structured facts, not prose:
 * a 409 username_taken is not an invalid username, and a bot_id_taken is not a
 * duplicate Bot name. */
const botCreateErrorText = (failure: AccessFailure | null): string => {
  if (!failure) return t("identity.account.create.error.generic");
  const usernameIssue = failure.issues?.find((issue) => issue.field === "username");
  if (failure.code === "username_taken") return t("identity.bot.create.usernameTaken");
  if (failure.code === "bot_id_taken") return t("identity.bot.create.duplicateBotId");
  if (failure.code === "bot_name_taken") return t("identity.bot.create.duplicateName");
  if (failure.status === 403) {
    const key = failure.requiredKey;
    if (key) {
      return t("identity.bot.create.missingCapability", {
        capability: capabilityLabel(key),
        key,
      });
    }
    return failure.serverMessage || failure.message || t("identity.account.create.error.generic");
  }
  if (failure.status === 409) return t("identity.bot.create.staleEdit");
  if (usernameIssue) return t("identity.bot.create.usernameInvalid");
  const issue = failure.issues?.[0];
  return issue?.message || failure.serverMessage || failure.message || t("identity.account.create.error.generic");
};

/** The create dialog: name, account username, Markdown persona and model. The
 * identity (account + role + profile) is created by the same server request,
 * so there is no profile Select and no second step. */
function BotCreateDialog() {
  effect(() => {
    if (!botCreateOpen()) return;
    if (!store.registryLoaded() && !store.modelsError()) void store.loadRegistry();
  });
  // Opening starts a clean form: a previous attempt's draft or error must not
  // reappear behind a new Bot.
  let wasOpen = false;
  effect(() => {
    const now = botCreateOpen();
    if (now && !wasOpen) {
      botCreateName.set("");
      botCreateUsername.set("");
      botCreatePersona.set("");
      botCreateKind.set("text");
      botCreateModel.set("");
      botCreateFormError.set(null);
      botCreateBusy.set(false);
      botAccess.botActionError.set(null);
    }
    wasOpen = now;
  });
  const modelItems = () =>
    store
      .models()
      .filter((model) => model.selectable !== false && model.executable !== false)
      .map((model) => ({
        value: `${model.providerId}/${model.modelId}`,
        title: `${displayNameOf(model.modelId) || model.modelId} · ${model.providerId}`,
        group: model.providerId,
      }));
  const effectiveUsername = () => botCreateUsername().trim() || botUsernameFor(botCreateName());
  // A pending create owns the dialog: closing and reopening it could start a
  // second request with the same account identity. Only settle first.
  const close = () => {
    if (botCreateBusy()) return;
    botCreateOpen.set(false);
  };
  const canSubmit = () =>
    canCreateBotIdentity() &&
    !botCreateBusy() &&
    botCreateName().trim() !== "" &&
    botCreatePersona().trim() !== "" &&
    modelOfKey(botCreateModel()) !== undefined;
  const submit = () => {
    if (botCreateBusy()) return;
    const name = botCreateName().trim();
    if (!name) {
      botCreateFormError.set(t("identity.bot.create.error.nameRequired"));
      return;
    }
    if (!botCreatePersona().trim()) {
      botCreateFormError.set(t("identity.bot.create.error.personaRequired"));
      return;
    }
    const model = modelOfKey(botCreateModel());
    if (!model) {
      botCreateFormError.set(t("identity.bot.create.error.modelRequired"));
      return;
    }
    botCreateFormError.set(null);
    botCreateBusy.set(true);
    void botAccess
      .createBot({
        name,
        account: { username: effectiveUsername(), displayName: name },
        persona: { name, instruction: botCreatePersona().trim() },
        modelKind: botCreateKind(),
        defaultModel: model,
      })
      .then((created) => {
        if (!created) {
          botCreateBusy.set(false);
          botCreateFormError.set(botCreateErrorText(botAccess.botActionFailure()));
          return;
        }
        botCreateBusy.set(false);
        // The success turn closes the Dialog and opens the new Bot. Closing a
        // Dialog removes its NSH history entry; Player.syncHistory answers that
        // with history.go(-1), which would pop the address pushed in the same
        // turn and send the route back to the index. Let the close settle
        // first, then navigate to the created Bot.
        botCreateOpen.set(false);
        navigateAfterDialogClose(() => store.openBot(created.botId));
      });
  };
  return (
    <Dialog
      testID="bot-create-dialog"
      open={botCreateOpen()}
      title={t("identity.bot.create.title")}
      description={t("identity.bot.create.description")}
      size="lg"
      maxHeight={isMobile() ? overlay.sheet : overlay.dialog}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      footer={
        <>
          <Button
            variant="outline"
            label={t("identity.bot.create.cancel")}
            accessibilityLabel={t("identity.bot.create.cancel")}
            disabled={botCreateBusy()}
            onPress={close}
            style={touchStyle()}
          />
          <Button
            testID="bot-create-confirm"
            label={t("identity.bot.create.submit")}
            accessibilityLabel={t("identity.bot.create.submit")}
            disabled={!canSubmit()}
            onPress={submit}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Field label={t("identity.bot.create.name")}>
          <Input
            testID="bot-create-name"
            value={botCreateName()}
            onChange={botCreateName.set}
            placeholder={t("identity.bot.create.namePlaceholder")}
            accessibilityLabel={t("identity.bot.create.name")}
            disabled={botCreateBusy()}
            size="field"
            height={fieldHeightProp()}
          />
        </Field>
        <Field label={t("identity.bot.create.username")} hint={t("identity.bot.create.usernameHint")}>
          <Input
            testID="bot-create-username"
            value={botCreateUsername()}
            onChange={botCreateUsername.set}
            placeholder={effectiveUsername()}
            accessibilityLabel={t("identity.bot.create.username")}
            disabled={botCreateBusy()}
            size="field"
            height={fieldHeightProp()}
          />
        </Field>
        <Field label={t("identity.bot.create.persona")} hint={t("identity.bot.create.personaHint")}>
          <PersonaEditor
            value={botCreatePersona}
            onChange={botCreatePersona.set}
            placeholder={t("identity.bot.create.personaPlaceholder")}
            testID="bot-create-persona"
            disabled={botCreateBusy()}
          />
        </Field>
        <Field label={t("identity.bot.create.modelKind")}>
          <Select
            testID="bot-create-kind"
            size="field"
            items={modelKindItems()}
            value={botCreateKind()}
            disabled={botCreateBusy()}
            onChange={(value) => botCreateKind.set(value ?? "text")}
            accessibilityLabel={t("identity.bot.create.modelKind")}
            height={fieldHeightProp()}
          />
        </Field>
        <Field
          label={t("identity.bot.create.defaultModel")}
          hint={modelItems().length === 0 ? t("identity.bot.create.defaultModelHint") : undefined}
        >
          <Select
            testID="bot-create-model"
            size="field"
            items={modelItems()}
            value={botCreateModel()}
            searchable
            disabled={modelItems().length === 0 || botCreateBusy()}
            triggerLeading={
              <ProviderLogo
                providerId={modelOfKey(botCreateModel())?.providerId}
                size="sm"
                testID="bot-create-model-logo"
              />
            }
            renderItemLeading={(entry) => (
              <ProviderLogo
                providerId={modelOfKey(entry.value)?.providerId}
                size="sm"
                testID={`bot-create-model-option-logo-${entry.value}`}
              />
            )}
            onChange={(value) => botCreateModel.set(value ?? "")}
            accessibilityLabel={t("identity.bot.create.defaultModel")}
            height={fieldHeightProp()}
          />
        </Field>
        <StateNote tone="info" icon="info" text={t("identity.bot.create.emptyListNote")} />
        <If when={botCreateFormError() !== null}>
          <StateNote tone="danger" icon="alert" text={botCreateFormError() ?? ""} />
        </If>
      </View>
    </Dialog>
  );
}
