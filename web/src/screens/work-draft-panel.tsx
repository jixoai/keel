// The draft conversation page (#530 / #371): one Bot, no Session yet.
//
// The reader can think, type and attach before a single byte is recorded. The
// page owns only the shell; `workDraft` owns the per-Bot text and the create +
// first-message lifecycle, and `Composer` stays the one editor.
import { cleanup, effect, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { botAccess } from "../data/bots";
import { can } from "../data/permissions";
import { store } from "../data/store";
import { workDraft } from "../data/work-draft";
import {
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
import { Composer, composerDraft, prefillComposer } from "./composer";
import { EmptyConversation } from "./messages";
import { BotMark } from "./books/bot-mark";
import { StateNote, isMobile, touchStyle } from "./books/common";

export function WorkDraftPanel(props: {
  botId: string;
  onOpenSession: (sessionId: string) => void;
}) {
  const bot = () => botAccess.bots().find((row) => row.botId === props.botId);
  const name = () => bot()?.name ?? t("work.row.untitled");
  const entry = () => workDraft.entry(props.botId);
  const busy = () => workDraft.submitting() === props.botId;
  const writable = () => can("session.write") && can("bot.invoke", { archived: false });
  effect(() => {
    if (can("bot.read")) void botAccess.ensureBots();
  });
  // The composer is one editor shared by every surface, so the draft page
  // saves the reader's text per Bot when the target changes (or the page
  // unmounts) and restores that Bot's text when it opens.
  let active: string | null = null;
  const save = () => {
    if (active) workDraft.setText(active, composerDraft());
  };
  effect(() => {
    const botId = workDraft.botId();
    if (botId === active) return;
    untracked(() => {
      save();
      active = botId;
      if (botId) prefillComposer(workDraft.entry(botId).text);
    });
  });
  cleanup(save);

  const submit = async (text: string): Promise<boolean> => {
    workDraft.setText(props.botId, text);
    const result = await workDraft.submit(props.botId);
    if (result.sessionId) {
      props.onOpenSession(result.sessionId);
      return true;
    }
    return false;
  };
  return (
    <View testID="work-draft-page" style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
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
          label={isMobile() ? undefined : t("work.draft.detail")}
          accessibilityLabel={t("work.draft.detail")}
          onPress={() => store.openBot(props.botId)}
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
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("work.draft.badge")}</Text>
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
              <Button
                testID="work-draft-retry"
                variant="outline"
                size="sm"
                icon="refresh"
                label={t("work.draft.retry")}
                accessibilityLabel={t("work.draft.retry")}
                onPress={() => void submit(composerDraft())}
              />
            )}
          </StateNote>
        ) : null}
        {writable() ? (
          <Composer view={null} compact={isMobile()} onSubmit={submit} />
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
              {t("work.draft.permission", {
                keys: [!can("session.write") ? "session.write" : "", !can("bot.invoke", { archived: false }) ? "bot.invoke" : ""]
                  .filter(Boolean)
                  .join(" · "),
              })}
            </Text>
          </View>
        )}
      </ComposerDock>
    </View>
  );
}
