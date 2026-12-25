// The per-employee draft (#530 / #371).
//
// A draft is view state, never a record: one in-memory entry per Bot, cleared
// by the registered session clearers (logout / account switch), never written
// to localStorage or the server. The Session appears only when the reader
// sends the first message:
//
//   POST /v1/sessions {botId}  ->  POST /v1/sessions/{id}/events (user.message)
//
// Failure rules (design/IA.md §2.3):
//   · create failure  -> no Session; the draft text/attachments stay with the
//     reader, the reason sits above the composer and 重试 repeats the create.
//   · create ok, send failed -> the Session stays (it exists); the draft keeps
//     its id and 重试 writes the same message into that Session, never a new one.
//   · double press -> one create and one message: one in-flight guard per Bot.
//
// Every submit also carries the account epoch and its target Bot. A result
// that lands after logout, an account switch, or a move to another draft is
// discarded: it must never write one Bot's words into another's composer.
import { signal } from "nsh";
import { store, type PendingAttachment } from "./store";

interface DraftEntry {
  text: string;
  /** The first message's attachments; a retry reuses exactly these. */
  pending: PendingAttachment[];
  /** A Session already created by a first attempt whose message write failed.
   * The retry MUST reuse it. */
  createdSessionId: string | null;
  error: string | null;
}

const emptyEntry = (): DraftEntry => ({ text: "", pending: [], createdSessionId: null, error: null });

/** Registered by the draft panel: logout must also purge the one shared
 * composer, or the next open would restore the previous account's words. */
let purgeComposer: (() => void) | null = null;
let restoreComposer: ((text: string, pending: PendingAttachment[]) => void) | null = null;
let captureComposer: (() => { text: string; pending: PendingAttachment[] }) | null = null;

export function registerDraftComposerPurge(purge: () => void): void {
  purgeComposer = purge;
}

export function registerDraftComposerRestore(restore: (text: string, pending: PendingAttachment[]) => void): void {
  restoreComposer = restore;
}

export function registerDraftComposerCapture(capture: () => { text: string; pending: PendingAttachment[] }): void {
  captureComposer = capture;
}

class WorkDraftStore {
  /** The Bot whose draft page is open (null = no draft page). */
  readonly botId = signal<string | null>(null);
  /** Per-Bot entries; one Bot has one draft. */
  readonly entries = signal<Record<string, DraftEntry>>({});
  /** The Bot currently creating/sending (the in-flight guard). */
  readonly submitting = signal<string | null>(null);
  /** Bumped by clearAccount; a submit resolves only into its own epoch. */
  private epoch = 0;
  /** The conversation composer as it was before a draft page opened. It is
   * restored only on close; a successful first message belongs to the new
   * Session, so the panel discards it instead. */
  private suspended: { text: string; pending: PendingAttachment[] } | null = null;
  /** The mounted panel's save callback. Store transitions that leave or
   * switch a draft flush the editor BEFORE clearing the target. */
  private activeFlusher: (() => void) | null = null;

  entry(botId: string): DraftEntry {
    return this.entries()[botId] ?? emptyEntry();
  }

  has(botId: string): boolean {
    return this.entries()[botId] !== undefined;
  }

  open(botId: string): void {
    const previous = this.botId();
    if (previous === botId) return;
    if (previous !== null) this.flushActive();
    // A draft is a main-pane face, not a layer over a Bot address: leaving a
    // detail route here is what lets the detail's 「新会话」 open the draft.
    if (store.routeObjectId() !== null) store.closeBot();
    // Capture the conversation composer exactly once, when entering a draft
    // from a non-draft face. A remount after a chapter detour finds `suspended`
    // already set and must not overwrite it with the draft's own text.
    if (previous === null && this.suspended === null) {
      const captured = captureComposer?.();
      if (captured) this.suspended = { text: captured.text, pending: captured.pending };
    }
    this.botId.set(botId);
    if (!this.entries()[botId]) {
      this.entries.update((map) => ({ ...map, [botId]: emptyEntry() }));
    }
  }

  registerActiveFlusher(flush: () => void): void {
    this.activeFlusher = flush;
  }

  clearActiveFlusher(flush: () => void): void {
    if (this.activeFlusher === flush) this.activeFlusher = null;
  }

  private flushActive(): void {
    this.activeFlusher?.();
  }

  close(): void {
    // Save the editor while the draft is still the active target, then leave.
    this.flushActive();
    this.botId.set(null);
    // The panel unmounts in the same reactive turn, so the suspended
    // conversation draft is restored here rather than in a panel effect.
    const prior = this.takeSuspendedComposer();
    if (prior) restoreComposer?.(prior.text, prior.pending);
  }

  /** An external session entry (Cmd+K, records, a run link, a desktop URL)
   * takes over the main pane: drop the draft, never restore the old
   * conversation's suspended words into the target session, and clear the
   * shared composer. */
  exitToSession(): void {
    if (this.botId() === null) return;
    this.flushActive();
    // Any in-flight submit belonged to the draft face we are leaving.
    this.epoch += 1;
    this.botId.set(null);
    this.suspended = null;
    purgeComposer?.();
  }

  suspendComposer(text: string, pending: PendingAttachment[]): void {
    this.suspended = { text, pending };
  }

  takeSuspendedComposer(): { text: string; pending: PendingAttachment[] } | null {
    const suspended = this.suspended;
    this.suspended = null;
    return suspended;
  }

  discardSuspendedComposer(): void {
    this.suspended = null;
  }

  setText(botId: string, text: string): void {
    const entry = this.entries()[botId];
    if (!entry || entry.text === text) return;
    this.entries.update((map) => ({ ...map, [botId]: { ...entry, text } }));
  }

  /** Persist the shared composer into the draft. A missing entry means the
   * draft was sent, abandoned, or logged out: never resurrect it here. */
  setDraft(botId: string, text: string, pending: PendingAttachment[]): void {
    const entry = this.entries()[botId];
    if (!entry) return;
    if (entry.text === text && entry.pending === pending) return;
    this.entries.update((map) => ({ ...map, [botId]: { ...entry, text, pending } }));
  }

  setError(botId: string, error: string | null): void {
    const entry = this.entry(botId);
    this.entries.update((map) => ({ ...map, [botId]: { ...entry, error } }));
  }

  clear(botId: string): void {
    this.entries.update((map) => {
      const next = { ...map };
      delete next[botId];
      return next;
    });
    if (this.botId() === botId) this.botId.set(null);
  }

  /** Throw the account's drafts (and the shared composer) away. */
  clearAccount(): void {
    this.epoch += 1;
    this.entries.set({});
    this.botId.set(null);
    this.submitting.set(null);
    this.suspended = null;
    purgeComposer?.();
  }

  /** Send the draft's first message. Returns the created Session id on the
   * complete success; otherwise an error the draft page keeps beside the
   * composer. A rejected create leaves `createdSessionId` untouched. A result
   * whose account epoch or draft entry has gone is `stale`: the caller must
   * not restore its text anywhere. */
  async submit(
    botId: string,
    text: string,
    pending: PendingAttachment[],
  ): Promise<{ sessionId?: string; error?: string; stale?: boolean }> {
    if (this.submitting() === botId) return {};
    const entry = this.entries()[botId];
    if (!entry) return { stale: true };
    const trimmed = text.trim();
    if (!trimmed && pending.length === 0) return {};
    const epoch = this.epoch;
    this.setDraft(botId, text, pending);
    this.setError(botId, null);
    this.submitting.set(botId);
    try {
      let sessionId = entry.createdSessionId;
      if (!sessionId) {
        const created = await store.createBotSession(botId);
        if (epoch !== this.epoch || !this.has(botId)) return { stale: true };
        if (!created.sessionId) {
          const message = created.error ?? "创建会话失败";
          this.setError(botId, `创建会话失败：${message}`);
          return { error: message };
        }
        sessionId = created.sessionId;
        // Record the Session immediately: if the message write below fails,
        // the retry must reuse this id instead of creating a twin.
        this.entries.update((map) => ({
          ...map,
          [botId]: { ...(map[botId] ?? emptyEntry()), createdSessionId: sessionId },
        }));
      }
      const sent = await store.sendFirstMessage(sessionId, trimmed, pending);
      if (epoch !== this.epoch || !this.has(botId)) return { stale: true };
      if (!sent.ok) {
        const message = sent.error ?? "消息发送失败";
        this.setError(
          botId,
          `会话已创建，但第一条消息没有发出去：${message}。重试会复用这条会话。`,
        );
        return { error: message };
      }
      this.clear(botId);
      store.flash({ tone: "success", text: "会话已创建" });
      return { sessionId };
    } finally {
      if (this.submitting() === botId) this.submitting.set(null);
    }
  }

  /** Give up a draft whose Session was created but whose first message never
   * landed: delete that empty Session and forget the draft. */
  async abandon(botId: string): Promise<boolean> {
    const sessionId = this.entry(botId).createdSessionId;
    if (sessionId) {
      const deleted = await store.deleteSession(sessionId);
      if (!deleted) {
        this.setError(botId, "放弃失败：空会话没有删除，草稿仍保留。");
        return false;
      }
    }
    this.clear(botId);
    return true;
  }
}

export const workDraft = new WorkDraftStore();
store.registerSessionClearer(() => workDraft.clearAccount());
store.registerSessionEntryClearer(() => workDraft.exitToSession());
