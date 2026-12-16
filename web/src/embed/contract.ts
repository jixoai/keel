// The public contract of the embeddable chat view — change
// keel-embeddable-chat-view.
//
// `KeelHarnessChatView` renders one session's chat surface for a host that
// compiles Keel source. This module is the contract only: types with no
// runtime body, so a downstream app can import them for its own props/state
// without pulling the screen graph in.
//
// Rules the types encode:
//   · navigation is an event, never a route read (the host may ignore it);
//   · every optional surface (team, subagents, board, plugins, settings,
//     account, bot) is off unless the host asks for it;
//   · the composer's affordances are independent switches;
//   · a handled action returns `true`; anything else falls through to the
//     Keel store's default write.
import type { FetchLike } from "../data/http";
import type { JSX } from "nsh";

/** The conversation only, or the conversation plus the collaboration rail. */
export type ChatViewMode = "captain-only" | "collaboration";

/** How the view picks its compact layout. `auto` measures the view itself (an
 * embedded view is often narrower than the window). */
export type ChatViewLayout = "auto" | "wide" | "compact";

/** The density of the view's own chrome (navigation row, host slots and the
 * collaboration rail's width). `comfortable` keeps the kit's default spacing;
 * `compact` narrows the rail and its rows. The conversation's own compact form
 * follows `layout`, not this switch. */
export type ChatViewDensity = "comfortable" | "compact";

export type ChatViewTheme = "light" | "dark" | "system";

/** Where the list starts when its session first lands. `saved` restores the
 * app's per-session scroll memory (the Keel behavior). */
export type ChatViewInitialScroll = "saved" | "bottom" | "top" | { offset: number };

/** One navigation intent. The view emits these; it never opens a Keel route
 * itself. A host without the named Keel view simply omits `onNavigate`. */
export type ChatViewNavigationIntent =
  | { kind: "session"; sessionId: string; taskId?: string }
  | { kind: "bot"; botId?: string }
  | { kind: "team"; teamId?: string; runId?: string }
  | { kind: "account"; accountId?: string }
  | { kind: "settings" }
  | { kind: "board"; taskId?: string }
  | { kind: "plugin"; pluginId?: string };

/** The surfaces a host may opt into. `subagents`, `team`, `board`, `settings`,
 * `account` and `bot` are off by default; `plugins` defaults on because plugin
 * contributions are part of the transcript's own content (a host that renders
 * no plugin inventory simply gets none, and `capabilities.plugins: false` still
 * hides them). `team` and `subagents` only matter in `collaboration` mode;
 * `board`, `plugins`, `settings`, `account` and `bot` add their navigation
 * entry. */
export interface ChatViewVisibility {
  subagents?: boolean;
  team?: boolean;
  board?: boolean;
  plugins?: boolean;
  settings?: boolean;
  account?: boolean;
  bot?: boolean;
}

/** The composer's independent affordances. `enabled: false` hides the whole
 * composer; the rest default to true. */
export interface ChatViewComposerOptions {
  enabled?: boolean;
  send?: boolean;
  queue?: boolean;
  guide?: boolean;
  stop?: boolean;
  attachments?: boolean;
  /** Replaces the field's placeholder. */
  placeholder?: string;
}

/** A host-owned Keel Harness API origin and fetch. The fetch can add
 * credentials (cookies, bearer headers) and lets a native host use its own
 * session. Nothing else of the data layer changes. */
export interface ChatViewTransport {
  baseUrl?: string;
  fetch?: FetchLike;
}

export interface ChatViewDataOptions {
  transport?: ChatViewTransport;
}

/** What the surrounding native host can do. `openExternal` defaults to NSH's
 * own `openUrl`; `plugins` defaults to true (the app's plugin inventory). */
export interface ChatViewHostCapabilities {
  /** Return false to report the link as not opened; void/true means handled. */
  openExternal?: (url: string) => boolean | void | Promise<boolean | void>;
  /** Whether plugin-contributed transcript content may draw (default true). */
  plugins?: boolean;
}

/** Host-owned content. Every slot is optional; the built-in faces are used
 * when a slot is absent. */
export interface ChatViewSlots {
  /** Above the conversation, inside the view (not above the host's own
   * chrome). */
  header?: JSX.Element;
  /** Below the conversation/composer area. */
  footer?: JSX.Element;
  /** Replaces the greeting when the session has no rows. */
  empty?: JSX.Element;
  /** Above the composer's own banners, inside the composer dock. */
  composerBanner?: JSX.Element;
  /** Replaces the built-in collaboration rail. */
  collaboration?: JSX.Element;
}

/** The approval answer a host sees. */
export interface ChatViewDecisionAnswer {
  sessionId: string;
  decisionId: string;
  optionId: string;
  /** Free-text answer for prompt decisions. */
  text?: string;
  /** The question targeted in a multi-question decision. */
  questionId?: string;
  /** A deliberate skip (empty optionId/text). */
  skipped?: boolean;
  question: string;
}

/** A send attempt. `delivery` is the effective delivery (an idle session is
 * always `queue`). `mentions` are the `@handles` found in the text. */
export interface ChatViewSendInput {
  sessionId: string;
  text: string;
  delivery: "queue" | "guide";
  attachmentCount: number;
  mentions: string[];
}

export interface ChatViewStopInput {
  sessionId: string;
}

/** One error the view observed. `turn` is the store's failed-turn banner;
 * `connection` is the event stream; `send`/`stop`/`decision` are failed
 * actions. */
export interface ChatViewError {
  sessionId: string | null;
  phase: "turn" | "send" | "stop" | "decision" | "connection" | "session";
  message: string;
  retryable?: boolean;
}

export interface ChatViewMention {
  sessionId: string;
  text: string;
  /** Unique handle names, without the leading `@`. */
  mentions: string[];
}

export interface KeelHarnessChatViewProps {
  /** Open this session. Absent: render whatever session the Keel store has
   * open (the app's own workspace behavior). */
  sessionId?: string;
  /** The Keel transport this view reads/writes. Absent: the app's own. */
  data?: ChatViewDataOptions;
  /** Default `captain-only` (the conversation only). */
  mode?: ChatViewMode;
  /** Default all false. */
  visibility?: ChatViewVisibility;
  /** Default all true. */
  composer?: ChatViewComposerOptions;
  /** Default `auto`. */
  layout?: ChatViewLayout;
  /** Default: no scheme change (the host's theme stands). */
  theme?: ChatViewTheme;
  /** Default `comfortable`. */
  density?: ChatViewDensity;
  /** Hides the composer and locks approval options; history stays readable. */
  readOnly?: boolean;
  /** Default `saved` (the app's per-session scroll memory). */
  initialScroll?: ChatViewInitialScroll;
  /** Default: NSH `openUrl` for links, plugin slots drawn. */
  capabilities?: ChatViewHostCapabilities;
  slots?: ChatViewSlots;

  /** A navigation intent. **The view never navigates by itself.** No handler
   * means the press is a no-op. */
  onNavigate?: (intent: ChatViewNavigationIntent) => void;
  /** An external link or attachment download. Return false to report it as
   * not opened; no handler uses NSH `openUrl`. */
  onOpenExternal?: (url: string) => boolean | void | Promise<boolean | void>;
  /** An approval option was chosen. Return true to handle it yourself (the
   * Keel store then does not answer); any other return answers through Keel. */
  onDecision?: (answer: ChatViewDecisionAnswer) => boolean | void | Promise<boolean | void>;
  /** Alias of `onDecision`; both are called when both are provided, and either
   * may handle the answer. */
  onApproval?: (answer: ChatViewDecisionAnswer) => boolean | void | Promise<boolean | void>;
  /** A send is about to happen. Return true to handle it yourself; any other
   * return sends through the Keel store. */
  onSend?: (input: ChatViewSendInput) => boolean | void | Promise<boolean | void>;
  /** A stop was requested. Same handled/default rule as `onSend`. */
  onStop?: (input: ChatViewStopInput) => boolean | void | Promise<boolean | void>;
  /** An error the view observed (a notification; the view keeps its default
   * face). */
  onError?: (error: ChatViewError) => void;
  /** The open session changed (including the initial open). */
  onSessionChange?: (sessionId: string | null) => void;
  /** `@handles` found when a send is attempted. */
  onMention?: (mention: ChatViewMention) => void;
}
