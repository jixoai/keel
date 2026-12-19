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
import { signal } from "nsh";
import { store } from "./store";

interface DraftEntry {
  text: string;
  /** A Session already created by a first attempt whose message write failed.
   * The retry MUST reuse it. */
  createdSessionId: string | null;
  error: string | null;
}

const emptyEntry = (): DraftEntry => ({ text: "", createdSessionId: null, error: null });

class WorkDraftStore {
  /** The Bot whose draft page is open (null = no draft page). */
  readonly botId = signal<string | null>(null);
  /** Per-Bot entries; one Bot has one draft. */
  readonly entries = signal<Record<string, DraftEntry>>({});
  /** The Bot currently creating/sending (the in-flight guard). */
  readonly submitting = signal<string | null>(null);

  entry(botId: string): DraftEntry {
    return this.entries()[botId] ?? emptyEntry();
  }

  open(botId: string): void {
    this.botId.set(botId);
    if (!this.entries()[botId]) {
      this.entries.update((map) => ({ ...map, [botId]: emptyEntry() }));
    }
  }

  close(): void {
    this.botId.set(null);
  }

  setText(botId: string, text: string): void {
    const entry = this.entry(botId);
    if (entry.text === text) return;
    this.entries.update((map) => ({ ...map, [botId]: { ...entry, text } }));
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

  /** Throw the account's drafts away (logout / account switch). */
  clearAccount(): void {
    this.entries.set({});
    this.botId.set(null);
    this.submitting.set(null);
  }

  /** Send the draft's first message. Returns the created Session id on the
   * complete success; otherwise an error the draft page keeps beside the
   * composer. A rejected create leaves `createdSessionId` untouched. */
  async submit(botId: string): Promise<{ sessionId?: string; error?: string }> {
    if (this.submitting() === botId) return {};
    const entry = this.entry(botId);
    const text = entry.text.trim();
    if (!text) return {};
    this.submitting.set(botId);
    this.setError(botId, null);
    try {
      let sessionId = entry.createdSessionId;
      if (!sessionId) {
        const created = await store.createBotSession(botId);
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
      const sent = await store.sendFirstMessage(sessionId, text);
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
}

export const workDraft = new WorkDraftStore();
store.registerSessionClearer(() => workDraft.clearAccount());
