// The active chat view's options — change keel-embeddable-chat-view.
//
// NSH components run once and read their props through getters. The chat
// pipeline is made of several components (conversation, message rows, the
// composer, attachment rows, plugin slots); this module is the one seam they
// all read the embedding options from, so the component tree stays the app's
// existing one instead of growing a parallel prop path.
//
// Scope: one ChatView per NSH engine. An embedded NSH view is its own engine,
// so this module-level slot is per host view. Two ChatViews mounted in the
// same engine would share the store and the options; the change documents that
// as unsupported rather than pretending to isolate them.
import { openUrl } from "nsh";
import type {
  ChatViewComposerOptions,
  ChatViewDecisionAnswer,
  ChatViewError,
  ChatViewMention,
  ChatViewNavigationIntent,
  ChatViewSendInput,
  ChatViewStopInput,
  ChatViewVisibility,
  KeelHarnessChatViewProps,
} from "./contract";

export interface NormalizedComposerOptions {
  enabled: boolean;
  send: boolean;
  queue: boolean;
  guide: boolean;
  stop: boolean;
  attachments: boolean;
  placeholder?: string;
}

export interface OpenExternalResult {
  opened: boolean;
  reason?: string;
}

export interface ChatViewRuntime {
  readOnly: () => boolean;
  visibility: (key: keyof ChatViewVisibility) => boolean;
  composer: () => NormalizedComposerOptions;
  pluginsVisible: () => boolean;
  openExternal: (url: string) => Promise<OpenExternalResult>;
  navigate: (intent: ChatViewNavigationIntent) => void;
  decision: (answer: ChatViewDecisionAnswer) => Promise<boolean>;
  send: (input: ChatViewSendInput) => Promise<boolean>;
  stop: (input: ChatViewStopInput) => Promise<boolean>;
  error: (error: ChatViewError) => void;
  mention: (mention: ChatViewMention) => void;
  sessionChange: (sessionId: string | null) => void;
}

const normalizedComposer = (options: ChatViewComposerOptions | undefined): NormalizedComposerOptions => ({
  enabled: options?.enabled !== false,
  send: options?.send !== false,
  queue: options?.queue !== false,
  guide: options?.guide !== false,
  stop: options?.stop !== false,
  attachments: options?.attachments !== false,
  placeholder: options?.placeholder,
});

/** `true` only for an explicit `true`; `void`, `false` and a thrown handler all
 * fall through to the Keel default. */
const handled = async (
  call: (() => boolean | void | Promise<boolean | void>) | undefined,
): Promise<boolean> => {
  if (!call) return false;
  try {
    return (await call()) === true;
  } catch {
    return false;
  }
};

/**
 * Build the runtime for one ChatView mount. Every getter reads the props at
 * call time, so a host that changes a prop (for example readOnly) sees it
 * without rebuilding the tree.
 */
export function createChatViewRuntime(props: KeelHarnessChatViewProps): ChatViewRuntime {
  const capabilities = () => props.capabilities ?? {};
  const external = () => props.onOpenExternal ?? capabilities().openExternal;
  return {
    readOnly: () => props.readOnly === true,
    // Plugins belong to the transcript itself; their contributions default on
    // so a host that renders no plugin inventory is the only reason they miss.
    visibility: (key) => (key === "plugins" ? props.visibility?.plugins !== false : props.visibility?.[key] === true),
    composer: () => normalizedComposer(props.composer),
    pluginsVisible: () => props.visibility?.plugins !== false && capabilities().plugins !== false,
    openExternal: async (url) => {
      const handler = external();
      if (handler) {
        try {
          const result = await handler(url);
          return result === false ? { opened: false } : { opened: true };
        } catch (error) {
          return { opened: false, reason: error instanceof Error ? error.message : String(error) };
        }
      }
      try {
        const result = await openUrl(url);
        return { opened: result.opened === true, reason: result.opened ? undefined : "没有应用能打开这个链接" };
      } catch (error) {
        return { opened: false, reason: error instanceof Error ? error.message : String(error) };
      }
    },
    navigate: (intent) => {
      try {
        props.onNavigate?.(intent);
      } catch {
        /* a host handler must never break the chat */
      }
    },
    decision: async (answer) => {
      const byDecision = await handled(props.onDecision ? () => props.onDecision!(answer) : undefined);
      const byApproval = await handled(props.onApproval ? () => props.onApproval!(answer) : undefined);
      return byDecision || byApproval;
    },
    send: async (input) => handled(props.onSend ? () => props.onSend!(input) : undefined),
    stop: async (input) => handled(props.onStop ? () => props.onStop!(input) : undefined),
    error: (error) => {
      try {
        props.onError?.(error);
      } catch {
        /* a host reporter must never break the chat */
      }
    },
    mention: (mention) => {
      if (!mention.mentions.length) return;
      try {
        props.onMention?.(mention);
      } catch {
        /* a host reporter must never break the chat */
      }
    },
    sessionChange: (sessionId) => {
      try {
        props.onSessionChange?.(sessionId);
      } catch {
        /* a host reporter must never break the chat */
      }
    },
  };
}

let active: ChatViewRuntime | null = null;

/** The mounted ChatView's runtime; `null` outside a ChatView (the app's own
 * screens and the composer harnesses keep their old defaults). */
export const chatViewRuntime = (): ChatViewRuntime | null => active;

export function setChatViewRuntime(runtime: ChatViewRuntime | null): void {
  active = runtime;
}

/** Convenience reads for the existing components. Every one has the app's
 * pre-embedding behavior as its default. */
export const chatViewReadOnly = (): boolean => active?.readOnly() === true;
export const chatViewComposer = (): NormalizedComposerOptions =>
  active?.composer() ?? normalizedComposer(undefined);
export const chatViewVisibility = (key: keyof ChatViewVisibility): boolean =>
  active?.visibility(key) ?? key === "plugins";
export const chatViewPluginsVisible = (): boolean => active?.pluginsVisible() !== false;
export const chatViewOpenExternal = async (url: string): Promise<OpenExternalResult> => {
  if (active) return active.openExternal(url);
  // Outside a ChatView (the app's own harnesses before this change): keep the
  // platform's own behavior instead of making the row unusable.
  try {
    const result = await openUrl(url);
    return { opened: result.opened === true, reason: result.opened ? undefined : "没有应用能打开这个链接" };
  } catch (error) {
    return { opened: false, reason: error instanceof Error ? error.message : String(error) };
  }
};
export const chatViewNavigate = (intent: ChatViewNavigationIntent): void => active?.navigate(intent);
export const chatViewDecision = (answer: ChatViewDecisionAnswer): Promise<boolean> =>
  active?.decision(answer) ?? Promise.resolve(false);
export const chatViewSend = (input: ChatViewSendInput): Promise<boolean> =>
  active?.send(input) ?? Promise.resolve(false);
export const chatViewStop = (input: ChatViewStopInput): Promise<boolean> =>
  active?.stop(input) ?? Promise.resolve(false);
export const chatViewError = (error: ChatViewError): void => active?.error(error);
export const chatViewMention = (mention: ChatViewMention): void => active?.mention(mention);
export const chatViewSessionChange = (sessionId: string | null): void => active?.sessionChange(sessionId);
