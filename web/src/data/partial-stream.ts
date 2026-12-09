// The partial side channel: the server's token deltas → the engine's cumulative
// text (issue #117).
//
// `keel serve` publishes one frame per token suffix on the SSE stream:
//
//   event: partial
//   data: {"type":"assistant.delta","delta":"<suffix>","at":"…"}
//
// (`internal/harnessext/streamtee.go` `publishDelta`; `thinking.delta` and
// `mcp.progress` share the channel). The renderer's contract is different:
// `onPartial({text})` is the *whole* text so far
// (`packages/chat-surface/src/types.ts` `EventSource.stream`), and
// `MessageResponse` re-renders that document every frame. A delta copied into
// `text` verbatim makes each frame its own document — the reader sees only the
// newest fragment, and the full answer appears when the committed
// `assistant.message` lands.
//
// So the transport owns the reduction: append `delta`, let a frame that already
// carries `text` replace the accumulation (a BFF or a fixture sends cumulative
// text through the same event), and drop frames that are not assistant text.
// `thinking.delta` has its own committed segment; `mcp.progress` carries no
// text at all and would otherwise blank the preview mid-run.
//
// The accumulation lives for one subscription and resets at every committed
// boundary (`assistant.message`, `run.finished`, `run.failed`): a multi-step
// turn restarts its text after each tool call, and a new turn must not inherit
// the old text.

export interface PartialFramePayload {
  /** The server's frame kind: `assistant.delta`, `thinking.delta`,
   * `mcp.progress`. Absent on a plain-text frame. */
  type?: string;
  /** The token suffix this frame adds (the server's shape), or the whole text
   * when `replace` is set. */
  delta?: string;
  /** The whole text so far (a cumulative source; replaces the accumulation). */
  text?: string;
  /** The frame carries the whole current text rather than a suffix: a provider
   * rewrote its partial (`internal/harnessext/streamtee.go` publishDelta) or
   * the server resumed this stream with its snapshot. */
  replace?: boolean;
  turnId?: string;
  turn_id?: string;
}

export interface AccumulatedPartial {
  text: string;
  turnId?: string;
}

export class PartialAccumulator {
  private text = "";

  /** Forget the accumulated text: the next delta starts a new message. */
  reset(): void {
    this.text = "";
  }

  /** The frame the engine should see, or `undefined` when this frame is not
   * assistant text (thinking, MCP progress, an empty suffix). */
  apply(frame: PartialFramePayload): AccumulatedPartial | undefined {
    const turnId = frame.turnId ?? frame.turn_id;
    const attributed = turnId ? { turnId } : {};
    if (typeof frame.text === "string") {
      // Already cumulative: the source is authoritative for the whole text.
      this.text = frame.text;
      return { text: this.text, ...attributed };
    }
    const type = typeof frame.type === "string" ? frame.type : "assistant.delta";
    if (type !== "assistant.delta" && type !== "assistant.partial") return undefined;
    const delta = typeof frame.delta === "string" ? frame.delta : "";
    if (frame.replace === true) {
      // A rewrite or a resume snapshot carries the whole text: appending it
      // would glue two drafts together (`draft` + `corrected full`). A rewrite
      // to an empty text clears the draft, so the next delta does not append
      // to text the provider has withdrawn.
      this.text = delta;
      return { text: this.text, ...attributed };
    }
    if (!delta) return undefined;
    this.text += delta;
    return { text: this.text, ...attributed };
  }
}
