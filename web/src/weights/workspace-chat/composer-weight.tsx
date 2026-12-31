// The composer: queue/guide mode, attachments, send/stop. It only calls the
// store; the delivery decision (a mode applies while a run is active, an idle
// session always sends queue) is made in one place.
//
// Chrome belongs to the kit, not to this file. The shell is `ComposerSurface`
// (`rounded-2xl` 16px radius, 1px border, `p-3`, focus-within brand ring —
// kit/layout/composer-dock.tsx:165-213), the dock draws its own 16px insets and
// the conversation column's caps, so nothing here writes a column width. The
// toolbar's faces are kit Buttons / Tabs / Badges and every value below is a
// token read (`web/theme.solid-glass.json` through kit/tokens.ts).
//
// The web target edits with `nsh/base` RichEditor (Markdown shortcuts, HTML
// paste, formatted text); the terminal and native/phone hosts keep the plain
// Input. Both paths are chrome-less (the shell's p-3 is the box) and auto-grow,
// and everything either draws with is a token.
import { cleanup, effect, host, Picker, platform, Text, type InputRef, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import {
  composerAttachments as sharedAttachments,
  composerCommandErrors,
  composerCommandFormCommand,
  composerCommandFormError,
  composerCommandSubmitting,
  composerCommandValues,
  composerCompletionDismissedAt,
  composerDraft as sharedDraft,
  composerInputHeight,
  composerMode,
  composerPrefillTick,
  composerSending,
  composerWidth as measuredComposerWidth,
  composerRuntime,
  composerMenuRuntime,
  composerEditorRuntime,
  createDerivedController,
} from "./runtime";
import { tCount } from "../../ui/locale";
import { createRichEditor, Input, markdown, RichEditor, type RichEditorSession, starterKit } from "nsh/base";
import type { CommandRunOutcome, CommandView, ConversationView, Delivery, QueueItemView } from "../../data/contract";
import type { CommandValues } from "../../data/commands";
import {
  buildCommandArgs,
  commandAvailabilityText,
  commandFields,
  commandMenuQuery,
  commandNeedsForm,
  commandUsesFreeText,
  commandWord,
  initialCommandValues,
} from "../../data/commands";
import type { PendingAttachment } from "../../data/store";
import { store } from "../../data/store";
import {
  chatViewComposer,
  chatViewError,
  chatViewMention,
  chatViewReadOnly,
  chatViewSend,
  chatViewStop,
} from "../../embed/runtime";
import {
  alpha,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  color,
  ComposerSurface,
  font,
  IconButton,
  Kbd,
  lineHeight,
  rowHeight,
  box,
  space,
  Tabs,
  Tooltip,
  typeScale,
  weight,
  touchTargetStyle,
} from "../../ui/kit";
import { ComposerFooter, ComposerFooterEnd, Tag } from "../../ui/solid-glass";
import {
  machine as composerMachine,
  composerCanSend,
  composerEffectiveMode,
  composerHintKey,
  composerPlaceholderKey,
  composerStateOf,
  type ComposerEvent,
  type ComposerFacts,
  type ComposerState,
} from "./composer.machine";
import {
  machine as queueMachine,
  queueStateOf,
  type QueuePreviewState,
} from "./queue-preview.machine";

import {
  buildLearnInstruction,
  completionTrigger,
  CompletionMenu,
  insertCompletion,
  parseLearnCommand,
} from "./composer-completion-weight";
import { CommandForm, CommandMenu, commandLaunch } from "./composer-commands-weight";
import { ComposerDockControls } from "./composer-dock-controls-weight";

// The composer's view values live in the domain runtime seam (`runtime.ts`),
// shared with the draft page and the empty-state suggestion prefill; this
// Weight component declares no local signal.
const draft = sharedDraft;
const mode = composerMode;
const attachments = sharedAttachments;
/** The field's content height in px, as the field itself reports it (0 before
 * the first measure; the floor below covers that first frame). */
const inputHeight = composerInputHeight;
/** True while a submit is in flight: attachment uploads are not instant. */
const sending = composerSending;
/** Bumped when the account changes; an old request must not clear the new
 * account's sending flag or write its words back. */
const composerEpoch = () => composerRuntime.epoch;
/** Bumped when text is placed into the draft from outside (the empty-state
 * suggestion chips): the input takes the caret, nothing is sent (C8). */
const prefillTick = composerPrefillTick;
/** The composer's own measured width. The toolbar's hint is a convenience; on
 * a narrow column (the side pane open at 1440 leaves the column ~290px) it
 * pushed the send button outside the composer shell. Measured on the root so
 * the hint drops before the primary control does. */
const composerWidth = measuredComposerWidth;
/** The editor revision at which a picked completion should stay closed. The
 * editor's Markdown normalisation drops the trailing space the plain input
 * used to end a token, so the revision (not the text) is the close signal. */
const completionDismissedAt = composerCompletionDismissedAt;
/** The command whose args_schema form is open (the catalog row itself), the
 * form's values, its field errors and a whole-command failure. */
const commandFormCommand = composerCommandFormCommand;
const commandValues = composerCommandValues;
const commandErrors = composerCommandErrors;
const commandFormError = composerCommandFormError;
/** True while a command invocation is in flight (its own button/row state). */
const commandSubmitting = composerCommandSubmitting;
/** Menu-open tracking, the rich-editor write echo guard and the editor
 * session live in the domain runtime seam (`runtime.ts`); no module-level
 * mutable flags remain here. */
/** A fresh empty document (setContent("") can leave a zero-width block). */
const EMPTY_DOC = { type: "doc", content: [{ type: "paragraph" }] };
function richEditor(): RichEditorSession | null {
  // This slice ships the web target; the terminal and native/phone hosts keep
  // the plain Input (its Enter/submit behavior is already correct there).
  if (platform.os !== "web" || platform.idiom === "terminal") return null;
  if (!composerEditorRuntime.session) {
    composerEditorRuntime.session = createRichEditor({ plugins: [starterKit(), markdown()] });
  }
  return composerEditorRuntime.session;
}

export const composerDraft = draft;
export const composerAttachments = attachments;

/** Fill the composer with text — never send it. `pending` replaces the
 * attachment chips when provided (a draft owns its own attachment list). */
/** Logout / account switch / session takeover: forget not only the words and
 * chips but the in-flight flag, or the next account's send stays disabled. */
export function clearComposerForAccount() {
  composerRuntime.epoch += 1;
  draft.set("");
  attachments.set([]);
  sending.set(false);
  inputHeight.set(0);
  prefillTick.update((value) => value + 1);
}

export function prefillComposer(text: string, pending?: PendingAttachment[]) {
  draft.set(text);
  if (pending !== undefined) attachments.set(pending);
  prefillTick.update((value) => value + 1);
}

/** One relaxed line of the field's own type, plus a hair of cushion so a
 * descender never clips: the field's floor. */
const oneLine = () => Math.round(typeScale.base * lineHeight.relaxed) + space.xs;
/** Five lines: past that the field scrolls instead of eating the column. */
const fieldCeiling = () => oneLine() * 5;

/** A chip is one line: a longer name is ellipsised, and the full name stays
 * reachable through the chip's and the remove button's accessibility labels.
 * The cap also keeps the sg `Tag`'s remove control inside its fixed 176 pt
 * max width (icon + label + remove), so a long file name never clips the
 * remove action out of reach. */
const CHIP_NAME_MAX = 16;
const chipName = (name: string) =>
  name.length > CHIP_NAME_MAX ? `${name.slice(0, CHIP_NAME_MAX - 1)}…` : name;

/** The pending sends, above the shell. Guide deliveries are not here: they show
 * at the stream's tail (C12), where they will be injected.
 *
 * The list is the server projection (`GET /v1/sessions/{id}` → `pendingInputs[]`)
 * when the transport serves it: that read is the single queue source
 * (change keel-message-cards). A transport that predates the route falls back to
 * the conversation view's queue, which the projection converges from live
 * events. The frozen marker is the server's derivation; the composer refuses a
 * send while any card is frozen and never invents the state itself. */
export function QueueCard(props: { queue: QueueItemView[] }) {
  const items = () => props.queue.filter((item) => item.delivery !== "guide");
  const queueController = createDerivedController(queueMachine, () => queueStateOf({ items: props.queue }));
  const state = (): QueuePreviewState => queueController.state();
  return (
    <If when={state() !== "hidden"}>
      <Card
        testID="composer-queue"
        accessibilityLabel={t("composer.queueA11y")}
        style={{
          gap: space.md,
          padding: space.none,
        }}
      >
        <CardHeader
          title={t("composer.queueTitle")}
          description={t("composer.queueDescription")}
          action={
            <Badge
              variant="secondary"
              label={tCount("composer.queueCount", "composer.queueCountOne", items().length)}
              accessibilityLabel={tCount("composer.queueCountA11y", "composer.queueCountA11yOne", items().length)}
              testID="composer-queue-count"
            />
          }
        />
        <CardContent style={{ gap: space.sm }}>
          {items().map((item, index) => (
            <View
              testID={`composer-queue-item-${index + 1}`}
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.md,
                minHeight: rowHeight.sessionTall,
                paddingVertical: space.xs,
              }}
            >
              <Text
                style={{
                  width: box.tile,
                  fontSize: typeScale.key,
                  color: color.mutedForeground,
                  fontVariant: ["tabular-nums"],
                }}
              >
                {String(index + 1).padStart(2, "0")}
              </Text>
              <Text
                style={{
                  flex: 1,
                  minWidth: 0,
                  numberOfLines: 2,
                  fontSize: typeScale.base,
                  lineHeight: Math.round(typeScale.base * lineHeight.normal),
                  color: color.foreground,
                }}
              >
                {item.text}
              </Text>
              <If when={!!item.immediate}>
                <Badge variant="info" label={t("composer.queueImmediate")} accessibilityLabel={t("composer.queueImmediateA11y")} />
              </If>
            </View>
          ))}
        </CardContent>
      </Card>
    </If>
  );
}

/** The submit control's hint. The reference (`ChatPromptEditor.tsx`) attaches
 * the shortcut to the send button instead of writing it into the toolbar: the
 * keycaps show on hover/focus, and on a phone (where Return is a newline) there
 * is nothing to show. */
const sendHint = () => (
  <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
    <Kbd keys={["Enter"]} />
    <Text style={{ fontSize: typeScale.sm, color: color.popoverForeground }}>{t("composer.sendHint.send")}</Text>
    <Kbd keys={["Shift", "Enter"]} />
    <Text style={{ fontSize: typeScale.sm, color: color.popoverForeground }}>{t("composer.sendHint.newline")}</Text>
  </View>
);

/** The `@handle`s a send carries (the pure extractor lives in the embed
 * module so a unit test can pin it without the composer's host seams). */
export { extractMentions } from "../../embed/mentions";
import { extractMentions } from "../../embed/mentions";

export function Composer(props: {
  view: ConversationView | null;
  compact?: boolean;
  /** Draft mode: a Bot's first message, before a Session exists. The composer
   * owns the text editor and attachment chip; the draft page owns the create +
   * send lifecycle and returns false so a failure restores both. */
  onSubmit?: (text: string, pending: PendingAttachment[]) => Promise<boolean>;
  /** Draft mode's current target. A failed submit only restores its words if
   * this still names the Bot that sent them; switching drafts (or closing the
   * page) never lets one Bot's text land in another's composer. */
  onSubmitTarget?: () => string | null;
}) {
  let input: InputRef | undefined;
  let alive = true;
  cleanup(() => { alive = false; });
  const rich = richEditor();
  // The session listener and the view's onChange both land here. The web host
  // turns Enter into `keel.send` (host.js owns that keydown: the native rich
  // editor consumes Enter itself); the draft is the Markdown text.
  const syncRichDraft = () => {
    if (!rich || composerRuntime.applyingRichDraft) return;
    draft.set(rich.getMarkdown().replace(/\u200b/g, "").replace(/\n$/, ""));
  };
  effect(() => {
    if (prefillTick() === 0) return;
    untracked(() => {
      if (rich) rich.focus();
      else input?.focus();
    });
  });
  // The session's own listener is the source of truth for editor-origin
  // changes; the view's onChange is not the only path a programmatic change
  // can take (and a test host may deliver it a turn later).
  effect(() => {
    if (!rich) return;
    const off = rich.on("update", syncRichDraft);
    cleanup(off);
  });
  // External draft writes (empty-state prefills, a completion, a failed send's
  // restore, the clear after a send) reach the rich editor here; editor-origin
  // changes already match and do nothing.
  effect(() => {
    const text = draft();
    if (!rich) return;
    untracked(() => {
      if (composerRuntime.applyingRichDraft) return;
      const current = rich.getMarkdown().replace(/\n+$/, "");
      if (current === text.replace(/\n+$/, "")) return;
      composerRuntime.applyingRichDraft = true;
      rich.setContent(text, "markdown");
      composerRuntime.applyingRichDraft = false;
    });
  });
  const view = () => props.view;
  const busy = () => !!view()?.busy;
  const stopping = () => !!view()?.stopping;
  // The embedding options: the app's defaults when no ChatView wraps this
  // component (the composer harnesses). Every switch is independent.
  const options = () => chatViewComposer();
  const sendEnabled = () => options().enabled && options().send && !chatViewReadOnly();
  // An idle session has no run to steer: queue is the effective mode by
  // definition, so the mode control shows 队列 and 引导 is disabled. A host
  // that hid the guide tab cannot leave a stale guide selection behind.
  const facts = (): ComposerFacts => ({
    enabled: options().enabled,
    send: options().send,
    readOnly: chatViewReadOnly(),
    busy: busy(),
    stopping: stopping(),
    sending: sending() || commandSubmitting(),
    commandSubmitting: commandSubmitting(),
    hasContent: !!draft().trim() || attachments().length > 0,
    guide: options().guide,
    mode: mode(),
  });
  const composerController = createDerivedController(
    composerMachine,
    () => composerStateOf(facts()),
    {
      "set-mode": (effect) => {
        mode.set((effect.detail === "guide" ? "guide" : "queue") as Delivery);
      },
      submit: () => {
        void send();
      },
      stop: () => {
        void stop();
      },
    },
  );
  const state = (): ComposerState => composerController.state();
  const effectiveMode = (): Delivery => composerEffectiveMode(facts());
  // Mode is a control for an active run only. Do not carry a hidden Guide
  // selection across the idle period into the next run.
  effect(() => {
    if (!busy() && mode() !== "queue") composerController.dispatch({ type: "mode", mode: "queue" });
  });
  const canSend = () => composerCanSend(facts());
  const submitOnEnter = () => platform.idiom !== "phone";
  // The shell reports its single-column layout (≤767px) as `compact`: with a
  // toolbar this dense, the state hint is the first thing it drops. The
  // shortcut hint stays reachable through the send button's tooltip. The
  // column can also be narrow while the window is not (the right status pane
  // is open), so the measured width drops the hint too.
  // The busy placeholder already says where the message goes ("sends after
  // the current task" / "guides the current run"); a hint repeating it in the
  // toolbar is noise. Keep the hint only for a host-supplied placeholder that
  // does not carry the delivery fact itself.
  const showHint = () => !props.compact && (composerWidth() === 0 || composerWidth() >= 460) && !!options().placeholder;
  /** A narrow composer (the right status pane open at 1280/1440, or a 768
   * column while a run is active) keeps ONE action row: the mode tabs are the
   * pinned sg `Tabs` as-is with their labels and no extra icon (sg Tabs always
   * renders the label; the old "icon-only" narrow mode added a 14 pt icon per
   * tab and no longer fits inside sg `ComposerFooter`'s 10/9 pt padding +
   * 4 pt gap — removing the icon keeps the row on one line at 768, asserted
   * by conversation.web.test.tsx at 768 and the 1280 side-pane case).
   * `stackedToolbar` still drives Stop's icon-only size. */
  const stackedToolbar = () => busy() && composerWidth() > 0 && composerWidth() < 420;
  const fieldHeight = () => Math.min(Math.max(inputHeight(), oneLine()), fieldCeiling());
  const touchLayout = () => props.compact === true || platform.idiom === "phone";

  // `$` opens the grouped menu once per session: the first activation loads
  // skills/files/tasks, later keystrokes reuse the answer. The load leaves the
  // effect's turn (a signal write inside the first render is not allowed).
  effect(() => {
    if (!completionTrigger(draft())) return;
    const sessionId = store.activeId();
    if (!sessionId) return;
    if (store.completionSession() === sessionId) return;
    const timer = setTimeout(() => void store.loadCompletion(sessionId), 0);
    cleanup(() => clearTimeout(timer));
  });

  // ---- chat commands (change keel-plugin-commands) -----------------------

  const catalogCommands = (): CommandView[] => store.commandCatalog()?.commands ?? [];
  const findCommand = (name: string): CommandView | null =>
    catalogCommands().find((command) => command.name === name) ?? null;
  const formCommand = (): CommandView | null => commandFormCommand();

  /** One programmatic draft write, the rich editor included (the editor does
   * not hear the signal). Empty text uses the fresh-document form. */
  const setDraftText = (text: string) => {
    draft.set(text);
    if (!rich) return;
    untracked(() => {
      composerRuntime.applyingRichDraft = true;
      rich.setContent(text ? text : EMPTY_DOC, text ? "markdown" : "json");
      composerRuntime.applyingRichDraft = false;
    });
  };
  const focusComposer = () => {
    untracked(() => {
      if (rich) rich.focus();
      else input?.focus();
    });
  };

  const closeCommandForm = () => {
    commandFormCommand.set(null);
    commandValues.set({});
    commandErrors.set({});
    commandFormError.set("");
  };

  const openCommandForm = (command: CommandView) => {
    commandFormCommand.set(command);
    commandValues.set(initialCommandValues(commandFields(command)));
    commandErrors.set({});
    commandFormError.set("");
    setDraftText("");
  };

  /** Submit one command through the store; the form's field errors and a
   * whole-command failure are kept visible. Returns the outcome so the caller
   * can restore a draft after a failure. */
  const submitCommand = async (
    command: CommandView,
    args: Record<string, unknown>,
  ): Promise<CommandRunOutcome | null> => {
    if (commandSubmitting()) return null;
    commandSubmitting.set(true);
    commandErrors.set({});
    commandFormError.set("");
    const outcome = await store.runCommand(command.name, args);
    commandSubmitting.set(false);
    if (outcome.status === "error") {
      if (outcome.fields) commandErrors.set(outcome.fields);
      if (commandFormCommand()?.name === command.name) {
        commandFormError.set(outcome.message ?? t("composer.command.executionFailed"));
      } else {
        store.flash({ tone: "danger", text: outcome.message ?? t("composer.command.executionFailed") });
      }
      return outcome;
    }
    if (commandFormCommand()?.name === command.name) closeCommandForm();
    // A pending invocation needs no toast: its command row says 等待审批 and the
    // approval card is the action. A toast here would outlive the answer and
    // keep claiming "waiting" after the refusal/result.
    return outcome;
  };

  /** Choose a catalog row: run it, take its free text, or open its form. */
  const activateCommand = (command: CommandView) => {
    if (!command.available) {
      store.flash({
        tone: "warn",
        text: t("composer.command.unavailable", {
          name: command.name,
          reason: commandAvailabilityText(command),
        }),
      });
      return;
    }
    if (commandUsesFreeText(command)) {
      setDraftText(`/${command.name} `);
      focusComposer();
      return;
    }
    if (commandNeedsForm(command)) {
      openCommandForm(command);
      return;
    }
    setDraftText("");
    void submitCommand(command, {});
  };

  const executeCommandForm = () => {
    const command = formCommand();
    if (!command || !sendEnabled()) return;
    const built = buildCommandArgs(commandFields(command), commandValues());
    if (Object.keys(built.errors).length > 0) {
      commandErrors.set(built.errors);
      commandFormError.set("");
      return;
    }
    void submitCommand(command, built.args);
  };

  // The menu opening (not every keystroke) reads the catalog. A forced read
  // keeps a plugin installed elsewhere in step; the old rows stay visible while
  // it lands.
  effect(() => {
    const query = commandMenuQuery(draft());
    const sessionId = store.activeId();
    if (query === null || !sessionId) {
      composerMenuRuntime.lastOpen = false;
      return;
    }
    if (composerMenuRuntime.lastOpen && composerMenuRuntime.loadSession === sessionId) return;
    composerMenuRuntime.lastOpen = true;
    composerMenuRuntime.loadSession = sessionId;
    if (composerMenuRuntime.loadTimer !== undefined) clearTimeout(composerMenuRuntime.loadTimer);
    composerMenuRuntime.loadTimer = setTimeout(() => {
      composerMenuRuntime.loadTimer = undefined;
      void store.loadCommands({ force: true });
    }, 0) as unknown as number;
  });

  // The Mod+K palette hands a form/free-text command here. The catalog is
  // already loaded (the palette lists it); a row that vanished closes.
  effect(() => {
    const request = commandLaunch();
    if (!request) return;
    const command = findCommand(request.name);
    if (!command) {
      // A command that left the catalog before the Composer could act on it:
      // drop the hand-off instead of firing it if the name ever returns.
      if (store.commandCatalog()) {
        untracked(() => commandLaunch.set(null));
        store.flash({ tone: "warn", text: t("composer.command.notInCatalog", { name: request.name }) });
      }
      return;
    }
    untracked(() => commandLaunch.set(null));
    setTimeout(() => activateCommand(command), 0) as unknown as number;
  });

  // A form whose command left the catalog (a plugin was disabled) closes
  // instead of running a stale name.
  effect(() => {
    const form = commandFormCommand();
    if (!form) return;
    if (!store.commandCatalog()) return;
    if (findCommand(form.name)) return;
    setTimeout(() => closeCommandForm(), 0) as unknown as number;
  });

  /** Replace the active `$token` with the chosen row; never send it. */
  const pickCompletion = (insert: string) => {
    const active = completionTrigger(draft());
    if (!active) return;
    const next = insertCompletion(draft(), active.start, insert);
    draft.set(next);
    untracked(() => {
      if (rich) {
        composerRuntime.applyingRichDraft = true;
        rich.setContent(next, "markdown");
        composerRuntime.applyingRichDraft = false;
        completionDismissedAt.set(rich.revision + 1);
        rich.focus();
      } else {
        input?.focus();
      }
    });
  };

  const addPicked = async () => {
    try {
      const picked = await Picker.pickImages({ maxDimension: 2048, quality: 0.85 });
      if (!picked.length) return;
      const next = [...attachments()];
      for (const item of picked) {
        const file = item.file;
        next.push({
          name: file.name || "image.png",
          mime: file.type || "image/png",
          size: file.size,
          preview: URL.createObjectURL(file),
          file,
        });
      }
      attachments.set(next);
    } catch (error) {
      store.flash({
        tone: "warn",
        text: t("composer.command.attachmentPicker", {
          message: error instanceof Error ? error.message : String(error),
        }),
      });
    }
  };

  const removeAttachment = (index: number) => {
    const next = [...attachments()];
    const [removed] = next.splice(index, 1);
    if (removed?.preview) {
      try {
        URL.revokeObjectURL(removed.preview);
      } catch {
        /* already gone */
      }
    }
    attachments.set(next);
  };

  const send = async () => {
    if (!sendEnabled() || state() === "disabled" || state() === "sending" || state() === "stopping" || !canSend()) return;
    const raw = draft();
    // Draft mode (a Bot's first message): no Session, no commands, no frozen
    // card. The page's own lifecycle creates the Session and writes the
    // message; a false answer restores the writer's words and attachments.
    if (props.onSubmit) {
      const target = props.onSubmitTarget?.() ?? null;
      const pending = attachments();
      draft.set("");
      if (rich) {
        composerRuntime.applyingRichDraft = true;
        rich.setContent(EMPTY_DOC, "json");
        composerRuntime.applyingRichDraft = false;
        rich.focus();
      }
      attachments.set([]);
      inputHeight.set(0);
      const epoch = composerEpoch();
      sending.set(true);
      const ok = await props.onSubmit(raw, pending);
      if (epoch !== composerEpoch()) return;
      sending.set(false);
      const sameTarget = alive && target !== null && props.onSubmitTarget?.() === target;
      if (!ok && sameTarget) {
        draft.set(raw);
        if (rich) {
          composerRuntime.applyingRichDraft = true;
          rich.setContent(raw, "markdown");
          composerRuntime.applyingRichDraft = false;
        }
        attachments.set(pending);
      }
      return;
    }
    // `/learn` is a client prompt template, deliberately NOT a catalog command:
    // it keeps the ordinary-message path below.
    const learn = parseLearnCommand(raw);
    // A first token starting with '/' is a command ATTEMPT, never a prompt:
    // the draft must resolve through the catalog, and a catalog that is still
    // loading, failed, or does not know the name blocks the send instead of
    // turning `/compact ` into a user message. `/learn` is handled first as
    // the one client template.
    const word = learn ? null : commandWord(raw);
    if (word) {
      const catalog = store.commandCatalog();
      if (!catalog) {
        if (store.commandCatalogLoading()) {
          store.flash({ tone: "info", text: t("composer.command.catalogLoading") });
          return;
        }
        if (store.commandCatalogError()) {
          store.flash({
            tone: "danger",
            text: t("composer.command.catalogUnavailable", { message: store.commandCatalogError() ?? "" }),
          });
          return;
        }
        void store.loadCommands({ force: true });
        store.flash({ tone: "info", text: t("composer.command.catalogLoading") });
        return;
      }
      const command = catalog.commands.find((candidate) => candidate.name === word.name);
      if (!command) {
        store.flash({ tone: "warn", text: t("composer.command.notInCatalog", { name: word.name || "?" }) });
        return;
      }
      if (!command.available) {
        store.flash({
          tone: "warn",
          text: t("composer.command.unavailable", {
          name: command.name,
          reason: commandAvailabilityText(command),
        }),
        });
        return;
      }
      if (commandNeedsForm(command)) {
        openCommandForm(command);
        if (word.rest) {
          store.flash({ tone: "info", text: t("composer.command.fillForm", { name: command.name }) });
        }
        return;
      }
      const fields = commandFields(command);
      if (fields.length === 0) {
        if (word.rest) {
          store.flash({ tone: "warn", text: t("composer.command.noArgs", { name: command.name }) });
          return;
        }
        sending.set(true);
        setDraftText("");
        const outcome = await submitCommand(command, {});
        sending.set(false);
        if (outcome?.status === "error") setDraftText(raw);
        return;
      }
      // The sole schema property is `text`: the rest of the line is that
      // argument. A bare name with a REQUIRED text puts the command in the
      // input for the writer to type; an optional one may run empty.
      const field = fields[0]!;
      if (!word.rest && field.required) {
        setDraftText(`/${command.name} `);
        focusComposer();
        return;
      }
      const args: Record<string, unknown> = word.rest ? { [field.name]: word.rest } : {};
      const epoch = composerEpoch();
      sending.set(true);
      setDraftText("");
      const outcome = await submitCommand(command, args);
      if (epoch !== composerEpoch()) return;
      sending.set(false);
      if (outcome?.status === "error") setDraftText(raw);
      return;
    }
    // A frozen card (being edited, or sitting after one) refuses the next
    // card: the freeze is the server's projection fact, so the composer asks
    // the store instead of guessing. A command above is an idle action, not a
    // card, and keeps its own path.
    const refusal = store.frozenSendRefusal();
    if (refusal) {
      store.flash({ tone: "warn", text: refusal });
      return;
    }
    // `/learn` is one message that asks the agent for a skills.manage create;
    // the tool result is the only success signal, so the composer says what it
    // sent, never "learned".
    const text = learn ? buildLearnInstruction(learn.prompt) : raw;
    const pending = attachments();
    const sessionId = store.activeId() ?? "";
    const delivery = effectiveMode();
    const mentions = extractMentions(text);
    draft.set("");
    if (rich) {
      composerRuntime.applyingRichDraft = true;
      rich.setContent(EMPTY_DOC, "json");
      composerRuntime.applyingRichDraft = false;
      rich.focus();
    }
    attachments.set([]);
    inputHeight.set(0);
    const epoch = composerEpoch();
    sending.set(true);
    if (learn) {
      store.flash({ tone: "info", text: t("composer.command.learnSent") });
    }
    if (sessionId) chatViewMention({ sessionId, text, mentions });
    const hostHandled =
      !!sessionId &&
      (await chatViewSend({
        sessionId,
        text,
        delivery,
        attachmentCount: pending.length,
        mentions,
      }));
    const ok = hostHandled ? true : await store.send(text, delivery, pending);
    if (epoch !== composerEpoch()) return;
    sending.set(false);
    if (!ok) {
      // Nothing was committed: give the writer their words back (attachment
      // previews included). The reason is in the turn-error banner.
      draft.set(raw);
      if (rich) {
        composerRuntime.applyingRichDraft = true;
        rich.setContent(raw, "markdown");
        composerRuntime.applyingRichDraft = false;
      }
      attachments.set(pending);
    }
  };

  const stop = async () => {
    if (state() === "disabled" || state() === "stopping" || state() === "sending" || !options().stop) return;
    const sessionId = store.activeId();
    if (sessionId && (await chatViewStop({ sessionId }))) return;
    const ok = await store.stop();
    if (!ok && sessionId) {
      chatViewError({ sessionId, phase: "stop", message: store.notice()?.text ?? t("composer.command.stopFailed") });
    }
  };

  // The web host turns Enter in this composer into `keel.send` (host.js): the
  // rich editor consumes Enter internally, so a DOM keydown is the reliable
  // interception point. Other hosts use the send button.
  effect(() => {
    if (!rich || !host.available()) return;
    const off = host.on("keel.send", () => {
      composerController.dispatch({ type: "submit" });
    });
    cleanup(off);
  });

  const placeholder = () => {
    const custom = options().placeholder;
    if (custom) return custom;
    switch (composerPlaceholderKey(state(), stackedToolbar(), undefined)) {
      case "stoppingNarrow":
        return t("composer.placeholder.stoppingNarrow");
      case "stopping":
        return t("composer.placeholder.stopping");
      case "guideNarrow":
        return t("composer.placeholder.guideNarrow");
      case "guide":
        return t("composer.placeholder.guide");
      case "queueNarrow":
        return t("composer.placeholder.queueNarrow");
      case "queue":
        return t("composer.placeholder.queue");
      default:
        return t("composer.placeholder.idle");
    }
  };
  const hint = () => {
    switch (composerHintKey(state())) {
      case "stopping":
        return t("composer.hint.stopping");
      case "guide":
        return t("composer.hint.guide");
      case "queue":
        return t("composer.hint.queue");
      default:
        return t("composer.hint.idle");
    }
  };

  return (
    <View
      style={{ gap: space.sm }}
      onLayout={(event) => {
        const next = event.bounds.size.width;
        if (Math.abs(next - composerWidth()) < 0.5) return;
        composerWidth.set(next);
      }}
    >
      <If when={options().queue}>
        <QueueCard queue={view()?.queue ?? []} />
      </If>
      {/* Owner #604: pending attachment chips are the pinned sg `Tag` as-is
          (icon, name, `onRemove` + localized `removeLabel`); no upload progress
          until an upload state exists. The list wrapper is layout-only: it
          carries the group's accessible name, and each chip wrapper carries
          Keel's per-attachment label (`Tag` has no label prop). */}
      <If when={options().attachments && attachments().length > 0}>
        <View
          testID="composer-attachments"
          style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}
          accessibilityLabel={t("composer.attachmentsA11y")}
        >
          {attachments().map((item, index) => (
            <View accessibilityLabel={t("composer.attachmentA11y", { name: item.name })}>
              <Tag
                testID={`composer-attachment-${index + 1}`}
                icon="image"
                onRemove={() => removeAttachment(index)}
                removeLabel={t("composer.removeAttachmentA11y", { name: item.name })}
              >
                {chipName(item.name)}
              </Tag>
            </View>
          ))}
        </View>
      </If>
      {/* The command form replaces the composer's own input for a schema
          command: the arguments are a form, never guessed prose. */}
      <If when={!!formCommand()}>
        <CommandForm
          command={formCommand()!}
          values={commandValues()}
          errors={commandErrors()}
          error={commandFormError() || undefined}
          executing={commandSubmitting() || sending()}
          onChange={(field, value) => {
            commandValues.update((map) => ({ ...map, [field]: value }));
            if (commandErrors()[field]) {
              commandErrors.update((map) => {
                const next = { ...map };
                delete next[field];
                return next;
              });
            }
            if (commandFormError()) commandFormError.set("");
          }}
          onExecute={() => executeCommandForm()}
          onCancel={() => {
            closeCommandForm();
            focusComposer();
          }}
        />
      </If>
      <If when={commandMenuQuery(draft()) !== null && !formCommand()}>
        <CommandMenu
          query={commandMenuQuery(draft()) ?? ""}
          busy={commandSubmitting()}
          onPick={(command) => activateCommand(command)}
        />
      </If>
      <If
        when={
          !!completionTrigger(draft()) &&
          (!rich || rich.revision > completionDismissedAt())
        }
      >
        <CompletionMenu
          query={completionTrigger(draft())?.query ?? ""}
          sessionId={store.activeId()}
          onPick={pickCompletion}
        />
      </If>
      <ComposerSurface testID="composer-surface">
        {/* The dialog's own controls (change keel-composer-model-context-access,
            #745): model entry, context capacity and access mode sit inside the
            writing surface, not the top header. The draft page's composer has
            no session yet, so it renders none. */}
        <If when={!props.onSubmit}>
          <ComposerDockControls />
        </If>
        <If
          when={!!rich}
          else={
            <Input
              ref={(node) => {
                input = node;
              }}
              testID="composer-input"
              accessibilityLabel={t("composer.inputA11y")}
              value={draft()}
              onChange={({ value }) => draft.set(value)}
              multiline
              submitBehavior={submitOnEnter() ? "submit" : "newline"}
              onSubmit={() => {
                if (!stopping()) void send();
              }}
              placeholder={placeholder()}
              onContentSizeChange={({ size }) => inputHeight.set(size.height)}
              style={{
                // The shell owns the box: no border, no fill, no padding of its
                // own (the shell's p-3 is the only padding around the text).
                height: fieldHeight(),
                borderWidth: 0,
                backgroundColor: "transparent",
                paddingHorizontal: space.none,
                paddingVertical: space.none,
                fontSize: typeScale.base,
                lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
                color: color.foreground,
                placeholderColor: color.mutedForeground,
                caretColor: color.brand,
                selectionColor: alpha(color.brand, 0.3),
              }}
            />
          }
        >
          <View style={{ position: "relative" }}>
            <RichEditor
              editor={rich!}
              testID="composer-input"
              accessibilityLabel={t("composer.inputA11y")}
              placeholder={null}
            onChange={syncRichDraft}
            onContentSizeChange={({ contentSize }) => inputHeight.set(contentSize.height)}
            styles={{
              root: {
                height: fieldHeight(),
                backgroundColor: "transparent",
              },
              content: {
                paddingHorizontal: space.none,
                paddingVertical: space.none,
                fontSize: typeScale.base,
                lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
                color: color.foreground,
              },
              placeholder: { color: color.mutedForeground },
              caret: { backgroundColor: color.brand },
              selection: { backgroundColor: alpha(color.brand, 0.3) },
              nodes: {
                paragraph: {
                  fontSize: typeScale.base,
                  lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
                },
                heading: { fontWeight: weight.semibold },
                "heading[level=1]": {
                  fontSize: typeScale["2xl"],
                  lineHeight: Math.round(typeScale["2xl"] * lineHeight.tight),
                  fontWeight: weight.semibold,
                },
                "heading[level=2]": {
                  fontSize: typeScale.section,
                  lineHeight: Math.round(typeScale.section * lineHeight.tight),
                  fontWeight: weight.semibold,
                },
                "heading[level=3]": {
                  fontSize: typeScale.xl,
                  lineHeight: Math.round(typeScale.xl * lineHeight.snug),
                  fontWeight: weight.semibold,
                },
                bulletList: { paddingLeft: space.lg },
                orderedList: { paddingLeft: space.lg },
                listItem: { paddingLeft: space.none },
                blockquote: {
                  borderLeftWidth: 2,
                  borderLeftColor: color.border,
                  paddingLeft: space.sm,
                  color: color.mutedForeground,
                },
                codeBlock: {
                  fontFamily: font.mono,
                  fontSize: typeScale.caption,
                  lineHeight: Math.round(typeScale.caption * lineHeight.relaxed),
                  backgroundColor: alpha(color.muted, 0.35),
                },
              },
              bulletMarker: { color: color.foreground, fontSize: typeScale.base },
              orderedMarker: { color: color.foreground, fontSize: typeScale.base },
              marks: {
                bold: { fontWeight: weight.bold },
                italic: { fontStyle: "italic" },
                strike: { textDecorationLine: "line-through" },
                code: {
                  fontFamily: font.mono,
                  fontSize: typeScale.caption,
                  backgroundColor: alpha(color.muted, 0.35),
                },
                link: { color: color.brand, textDecorationLine: "underline" },
              },
            }}
          />
            {/* The editor's own placeholder disappears after a programmatic
                clear in some hosts; this overlay follows the same empty state. */}
            <If when={!draft().trim()}>
              <Text
                testID="composer-placeholder"
                style={{
                  position: "absolute",
                  left: 0,
                  top: 0,
                  right: 0,
                  fontSize: typeScale.base,
                  lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
                  color: color.mutedForeground,
                  numberOfLines: 1,
                  textOverflow: "ellipsis",
                  pointerEvents: "none",
                }}
              >
                {placeholder()}
              </Text>
            </If>
          </View>
        </If>
        {/* Owner #604: the toolbar row is the pinned sg `ComposerFooter` as-is
            with `ComposerFooterEnd` for the trailing cluster; the controls
            inside stay kit Buttons/Tabs and their `composer-*` testIDs. The
            inner Views are layout-only wrappers (row/nowrap/flex-end). */}
        <ComposerFooter testID="composer-footer">
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "nowrap", flexShrink: 0 }}>
          <If when={options().attachments}>
            {/* A terminal draws no icon-only action: the same attach action
                becomes a short text button there. */}
            <If
              when={platform.idiom === "terminal"}
              else={
                <IconButton
                  testID="composer-attach"
                  icon="paperclip"
                  label={t("composer.attach")}
                  style={touchTargetStyle(touchLayout())}
                  onPress={() => void addPicked()}
                />
              }
            >
              <Button
                testID="composer-attach"
                variant="ghost"
                size="sm"
                label={t("composer.attach")}
                accessibilityLabel={t("composer.attach")}
                style={touchTargetStyle(touchLayout())}
                onPress={() => void addPicked()}
              />
            </If>
          </If>
          <If when={busy() && (options().queue || options().guide)}>
            <Tabs
              accessibilityLabel={t("composer.deliveryMode")}
              testID="composer-mode"
              value={effectiveMode()}
              onChange={(id) => composerController.dispatch({ type: "mode", mode: id as Delivery })}
              items={[
                ...(options().queue
                  ? [{
                      id: "queue",
                      label: t("composer.mode.queue"),
                      testID: "composer-mode-queue",
                    }]
                  : []),
                ...(options().guide
                  ? [{
                      id: "guide",
                      label: t("composer.mode.guide"),
                      disabled: !busy(),
                      testID: "composer-mode-guide",
                    }]
                  : []),
              ]}
            />
          </If>
          </View>
          <ComposerFooterEnd testID="composer-footer-end">
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, justifyContent: "flex-end", flex: 1, minWidth: 0 }}>
          <If when={showHint() && busy()}>
            <Text
              testID="composer-hint"
              style={{ numberOfLines: 1, fontSize: typeScale.sm, color: color.mutedForeground }}
            >
              {hint()}
            </Text>
          </If>
          <If when={busy() && options().stop}>
            <Button
              testID="composer-stop"
              variant="outline"
              size={stackedToolbar() ? "icon" : "sm"}
              icon="stop"
              label={stackedToolbar() ? undefined : stopping() ? t("composer.stopping") : t("composer.stop")}
              loading={stopping()}
              disabled={stopping()}
              accessibilityLabel={stopping() ? t("composer.stoppingA11y") : t("composer.stopA11y")}
              style={touchTargetStyle(touchLayout())}
              onPress={() => composerController.dispatch({ type: "stop" })}
            />
          </If>
          <If when={options().send}>
            <If
              when={platform.idiom === "terminal"}
              else={
                // sg's tooltip is the anchor form: the send control is the
                // anchor and the shortcut hint is its content.
                <If
                  when={submitOnEnter()}
                  else={
                    <Button
                      testID="composer-send"
                      variant="default"
                      size="icon"
                      icon="arrow-up"
                      loading={sending()}
                      disabled={!canSend() || stopping() || sending() || commandSubmitting()}
                      accessibilityLabel={t("composer.send")}
                      style={touchTargetStyle(touchLayout())}
                      onPress={() => composerController.dispatch({ type: "submit" })}
                    />
                  }
                >
                  <Tooltip content={sendHint()} accessibilityLabel={t("composer.sendHint.a11y")}>
                    <Button
                      testID="composer-send"
                      variant="default"
                      size="icon"
                      icon="arrow-up"
                      loading={sending()}
                      disabled={!canSend() || stopping() || sending() || commandSubmitting()}
                      accessibilityLabel={t("composer.send")}
                      style={touchTargetStyle(touchLayout())}
                      onPress={() => composerController.dispatch({ type: "submit" })}
                    />
                  </Tooltip>
                </If>
              }
            >
              <Button
                testID="composer-send"
                variant="default"
                size="sm"
                label={sending() ? t("composer.sending") : t("composer.send")}
                loading={sending()}
                disabled={!canSend() || stopping() || sending() || commandSubmitting()}
                accessibilityLabel={t("composer.send")}
                style={touchTargetStyle(touchLayout())}
                onPress={() => composerController.dispatch({ type: "submit" })}
              />
            </If>
          </If>
          </View>
          </ComposerFooterEnd>
        </ComposerFooter>
      </ComposerSurface>
    </View>
  );
}
