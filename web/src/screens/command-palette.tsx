// The global command palette (change keel-harness-shell, task S2): Mod+K —
// Command on Apple platforms, Control elsewhere (nsh's `keymap`) — opens one
// search over the four things the app acts on from anywhere: the sessions, the
// open session's model picker, the settings page and the plugin page.
//
// The rows are ONE data source. `paletteActions()` builds a `PaletteAction` per
// row — the `CommandItem` it shows and the handler it runs — so the list the
// kit draws and what a choice does cannot drift apart. Session rows come from
// the store's own list (their titles through `sessionTitle`, their previews as
// keywords, never a raw session id); the model, settings and plugin rows are
// the three route commands. `items` is that source mapped to `CommandItem`s and
// `onSelect` looks the same id up in it.
//
// All chrome is the kit's: sg `Dialog` draws the modal card with its own
// titled header and close control (the palette takes that native face; no Keel
// modal paint), and sg `Command` is the search field, the section headers and
// the rows. This file draws no list, no search box and no row, and writes no
// colour: it sizes the dialog to the Command pane and gives each row its
// section icon so sg's `circle-check` fallback never reads as a selection.
//
// Rows are the kit's one-line command rows — a long session title ellipsizes
// instead of wrapping under its neighbour (issue #186). The states stay the
// kit's: idle (every group), typing (the native filter), results, empty (the
// query matches nothing, sg's localized `emptyText`), and the command
// catalog's loading/error faces as rows in the 命令 group.
//
// S3 B4 moved the palette onto the pinned Solid Glass `Command` + `Dialog`.
// The upstream gap that the first rounds recorded (nsh-solid-glass#100) is
// closed in sg-v1.11.1 and consumed here on the pinned sg-v2.1.0: Escape with an empty query
// closes the palette through `Command.onCancel`, the field takes the keys on
// open (`autoFocus`), and a catalog read shows the busy list plus the spinner
// in the search bar (`loading` + `searchSuffix`). The JSX `empty` slot remains
// sg's localized `emptyText`; `header`/`searchable`/`filterable` stay sg-side.
import { cleanup, effect, keymap, openUrl, platform, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { isMobile } from "./books/common";
import type { CommandAction } from "../ui/kit";
import { Command, Dialog, Spinner } from "../ui/kit";
import { store } from "../data/store";
import { can } from "../data/permissions";
import { commandAvailabilityText, commandNeedsForm, commandUsesFreeText } from "../data/commands";
import { sessionTitle } from "../ui/session-title";
import { pluginPaletteEntries, pluginSlots, type PluginActionHandlers } from "../plugins";
import { openModelPicker } from "./model-picker";
import { launchCommand } from "./composer-commands";
import { commandPaletteStateOf } from "../weights/books/command-palette.machine";
import { closePalette, openPalette, paletteOpen, paletteQuery } from "../weights/books/palette-state";

/** Whether the palette is up: the `books.panel` machine through the domain
 * state seam (`weights/books/palette-state`), shared by the shortcut, the
 * toolbar action and the harness. The filter text is a controller input (a
 * value, not a face), so opening always starts from an empty query. */
export { paletteOpen, openPalette, closePalette };

/** The filter text lives in `weights/books/palette-state` (one controller
 * input cell, cleared by `openPalette()`/`closePalette()`), so opening always
 * starts from an empty query and a reopen never inherits the last search.
 * Test/preview seam (#733): set the visible search text through the same
 * single cell the field writes. */
export { setPaletteQuery } from "../weights/books/palette-state";

/** How long a chosen action waits after the palette closes before it runs, on
 * platforms whose modal owns a browser history entry: the runtime's modal exit
 * (350 ms) plus its history step. */
const CLOSE_SETTLE_MS = 400;

/** The section headings, in the order the rows appear. */
const GROUP = {
  get sessions() { return t("palette.group.sessions"); },
  get tasks() { return t("palette.group.tasks"); },
  get commands() { return t("palette.group.commands"); },
  get model() { return t("palette.group.model"); },
  get settings() { return t("palette.group.settings"); },
  get plugins() { return t("palette.group.plugins"); },
} as const;

/** A row and what choosing it does: the one record both the items and the
 * selection read. */
interface PaletteAction {
  item: CommandAction;
  run: () => void;
}

/** Back to the workspace before a workspace action. The settings and plugin
 * routes replace the shell, and both the session switch and the model picker
 * belong to the workspace (the picker's own Dialog only shows there). */
const toWorkspace = () => store.closeSettings();

/** How a session row opens its session. The app root passes its own
 * `selectSession` (it also moves the ≤767 single column from the list to the
 * conversation); without one the store's open alone is the action. */
export type OpenPaletteSession = (sessionId: string) => void;

const defaultOpenSession: OpenPaletteSession = (sessionId) => {
  void store.openSession(sessionId);
};

const chooseSession = (openSession: OpenPaletteSession, sessionId: string) => {
  toWorkspace();
  openSession(sessionId);
};

const chooseModel = () => {
  toWorkspace();
  // The same entry the header's model chip uses (`model-picker.tsx`): one
  // picker, two doors.
  openModelPicker();
};

const chooseSettings = () => store.openSettings();

/** The plugin page (`/plugins`): the store's own route, with the page URL and
 * the back button in step (the same entry the settings page uses). */
const choosePlugins = () => store.openPlugins();

/** What a plugin nav/action row may do: the host's own vocabulary. A bridge
 * call is the plugin's declared tool only; the bridge refuses anything else. */
const pluginHandlers = (): PluginActionHandlers => ({
  navigate: (path) => {
    if (path.startsWith("/plugins")) choosePlugins();
    else if (path.startsWith("/settings")) chooseSettings();
    else store.closeSettings();
  },
  openUrl: (url) => {
    void openUrl(url).catch(() => {
      store.flash({ tone: "danger", text: t("palette.plugin.openError", { url }) });
    });
  },
  callTool: (entry, tool, args) => {
    void pluginSlots
      .bridgeFor(entry.declaration.pluginId)
      .callTool(tool, args)
      .then(() => store.flash({ tone: "info", text: t("palette.plugin.done", { tool }) }))
      .catch((error) => {
        store.flash({
          tone: "danger",
          text: t("palette.plugin.failed", { message: error instanceof Error ? error.message : String(error) }),
        });
      });
  },
  notice: (text) => store.flash({ tone: "info", text }),
});

/** The command section: the same session catalog the Composer's `/` menu
 * reads. A command with arguments hands off to the Composer (its generated
 * form); a no-argument command runs through the same store route here. */
const commandActions = (): PaletteAction[] => {
  const status = (label: string): PaletteAction[] => [
    {
      item: {
        id: "command:status",
        label,
        keywords: ["命令", "command", "斜杠", "slash", "/"],
        group: GROUP.commands,
        disabled: true,
      },
      run: () => {},
    },
  ];
  if (!store.activeId() || store.route() !== "workspace") {
    return status(t("palette.command.pickSession"));
  }
  const catalog = store.commandCatalog();
  if (!catalog) {
    if (store.commandCatalogError()) {
      return status(t("palette.command.catalogError"));
    }
    return status(store.commandCatalogLoading() ? t("palette.command.catalogLoading") : t("palette.command.catalogHint"));
  }
  if (catalog.commands.length === 0) return status(t("palette.command.none"));
  return catalog.commands.map((command) => ({
    item: {
      id: `command:${command.name}`,
      label: command.available
        ? `/${command.name}  ${command.summary}`
        : t("palette.command.unavailable", { name: command.name, reason: commandAvailabilityText(command) }),
      keywords: [command.summary, command.source, "命令", "command", "slash"],
      group: GROUP.commands,
      disabled: !command.available,
    },
    run: () => {
      if (!command.available) return;
      if (commandNeedsForm(command) || commandUsesFreeText(command)) {
        launchCommand(command.name);
        return;
      }
      void store.runCommand(command.name, {});
    },
  }));
};

/** Every row, from the one source: the store's sessions first (its own order),
 * then the model picker, the settings page and the plugin page. */
const paletteActions = (openSession: OpenPaletteSession): PaletteAction[] => {
  const sessions: PaletteAction[] = store.sessions().map((row) => ({
    item: {
      id: `session:${row.sessionId}`,
      label: sessionTitle(row),
      // The preview is how a session is searched besides its title (two
      // untitled sessions both read「新会话 · …」; their previews tell them
      // apart). A raw id never enters the UI, label or keyword.
      keywords: [row.lastMessage ?? ""].filter((text) => text.length > 0),
      group: GROUP.sessions,
    },
    run: () => chooseSession(openSession, row.sessionId),
  }));
  return [
    ...sessions,
    ...commandActions(),
    {
      item: {
        id: "model:session",
        label: t("palette.switchModel"),
        keywords: ["模型", "model", "provider", "思考档", "reasoning"],
        group: GROUP.model,
        // No open session, no session model: the row reads dimmed and the
        // keys pass over it.
        disabled: !store.activeId(),
      },
      run: chooseModel,
    },
    // The 任务 chapter exists for `board.read`; a legacy `task.read` account
    // still sees the section and its migration page.
    ...(can("board.read") || can("task.read")
      ? [
          {
            item: {
              id: "route:board",
              label: t("palette.openTasks"),
              keywords: ["任务", "队列", "看板", "board", "task", "queue", "同步", "sync", "自动化", "automation"],
              group: GROUP.tasks,
            },
            run: () => store.openBoard("queue"),
          },
        ]
      : []),
    {
      item: {
        id: "route:settings",
        label: t("palette.openSettings"),
        keywords: ["设置", "settings", "偏好", "preferences", "外观", "appearance"],
        group: GROUP.settings,
      },
      run: chooseSettings,
    },
    {
      item: {
        id: "route:plugins",
        label: t("palette.openPlugins"),
        keywords: ["插件", "plugins", "plugin", "扩展", "extension"],
        group: GROUP.plugins,
      },
      run: choosePlugins,
    },
    // The plugin nav/action slots: rows a plugin contributed as `data`, or a
    // chunk whose module exposes `activate`. Both are validated by the
    // registry before they reach this list.
    ...pluginPaletteEntries().map((entry) => ({
      item: {
        id: entry.id,
        label: entry.label,
        keywords: entry.keywords,
        group: entry.group,
      },
      run: () => entry.run(pluginHandlers()),
    })),
  ];
};

/** sg draws an icon slot on every Command row and falls back to its
 * `circle-check` glyph (which reads as "selected"); rows without their own icon
 * take their section's icon instead, so the palette never shows a fake check. */
const SECTION_ICON: Record<string, CommandAction["icon"]> = {
  [GROUP.sessions]: "message",
  [GROUP.commands]: "terminal",
  [GROUP.model]: "spark",
  [GROUP.tasks]: "layers",
  [GROUP.settings]: "settings",
  [GROUP.plugins]: "tool",
};

/** The `Command`'s rows: the same actions, without their handlers. */
const paletteItems = (openSession: OpenPaletteSession): CommandAction[] =>
  paletteActions(openSession).map((action) => ({
    ...action.item,
    icon: action.item.icon ?? SECTION_ICON[action.item.group ?? ""],
  }));

/** The Command pane's own width (sg's default); the Dialog is this plus its
 * 18px body padding on each side, so the pane fills the body and no dead
 * column or second seam shows beside it. */
const PALETTE_COMMAND_WIDTH = 420;
const PALETTE_DIALOG_WIDTH = PALETTE_COMMAND_WIDTH + 18 * 2;

export function CommandPalette(props: {
  /** How a session row opens its session; the app root passes `selectSession`
   * so the ≤767 single column follows the choice into the conversation. */
  onOpenSession?: OpenPaletteSession;
} = {}) {
  const openSession = props.onOpenSession ?? defaultOpenSession;

  /** The list's height cap: the palette grows until every row shows and only
   * then scrolls. A fixed 320px cap cut the last row against the card's rounded
   * bottom edge; the window's own height is the honest ceiling here (the card
   * is centred with `margin: auto`). */
  const listCap = () => Math.max(240, Math.min(560, windowSize().height - 200));

  // The palette's face (closed / open-loading / open-error / open-empty /
  // open-results) is derived by the pure CommandPaletteMachine (#717).
  const faceState = () =>
    commandPaletteStateOf({
      open: paletteOpen(),
      loading: store.commandCatalogLoading(),
      hasError: store.commandCatalogError() !== null,
      hasMatches: paletteItems(openSession).length > 0,
    });

  // The app's shortcut. Bound while this component renders (nsh removes a
  // binding with the component that made it); `mod` is Command on Apple
  // platforms and Control elsewhere.
  keymap.bind("mod+k", () => openPalette());

  // Opening the palette refreshes the session's command catalog: a plugin
  // installed/disabled meanwhile is in step on the next open. The Composer's
  // `/` menu reads the same signal.
  effect(() => {
    if (!paletteOpen()) return;
    const sessionId = store.activeId();
    if (!sessionId) return;
    const timer = setTimeout(() => void store.loadCommands({ force: true }), 0);
    cleanup(() => clearTimeout(timer));
  });

  // The row chosen while the modal goes. On the web a modal owns a browser
  // history entry, and the close steps back over it — the host reports the
  // previous URL, and the store's route listener follows it. A route action
  // (settings, plugins, a session) run in that breath is undone by it, so the
  // action waits here until the close has settled (the runtime's modal exit,
  // 350 ms, plus its history step); its `pushState` is then the last word on
  // the URL. A terminal has no history entry to step over, so its action runs
  // at once.
  const select = (id: string) => {
    const action = paletteActions(openSession).find((entry) => entry.item.id === id);
    const run = action?.run ?? null;
    closePalette();
    if (platform.idiom === "terminal") {
      run?.();
      return;
    }
    if (run) setTimeout(run, CLOSE_SETTLE_MS);
  };

  return (
    <Dialog
      testID="command-palette-dialog"
      open={faceState() !== "closed"}
      onOpenChange={(open) => {
        if (!open) closePalette();
      }}
      // sg Dialog takes width from `width`/`size`; `lg` (640) left a dead
      // column beside the 420 Command pane. This width is the pane plus the
      // dialog body's 18px gutters (design §3.2 palette spike).
      width={PALETTE_DIALOG_WIDTH}
      // sg Dialog names itself from its title and always renders its own header
      // and close control; the palette takes that native face (design B4.1's
      // spike: no Keel modal paint around the palette).
      title={t("palette.a11y")}
      // The list's own cap: sg bounds the dialog body and scrolls past it.
      maxHeight={listCap()}
    >
      <Command
        // `id:` also finds the search field for `type` in tests.
        testID="command-palette"
        items={paletteItems(openSession)}
        query={paletteQuery()}
        onQueryChange={(query) => paletteQuery.set(query)}
        onSelect={select}
        // pinned sg-v2.1.0 (props shipped in v1.11.1): Escape with an empty query closes the palette, the field
        // takes the keys on open, and a catalog read shows the busy list with
        // its spinner in the bar.
        onCancel={closePalette}
        autoFocus
        loading={faceState() === "open-loading"}
        searchSuffix={
          store.commandCatalogLoading() ? <Spinner size={14} accessibilityLabel={t("palette.loading")} testID="command-palette-loading" /> : undefined
        }
        placeholder={isMobile() ? t("palette.searchPlaceholderShort") : t("palette.searchPlaceholder")}
        accessibilityLabel={t("palette.a11y")}
        searchAccessibilityLabel={t("palette.searchA11y")}
        // sg takes a localized line for the no-match state (it has no JSX slot).
        emptyText={t("palette.emptyTitle")}
      />
    </Dialog>
  );
}
