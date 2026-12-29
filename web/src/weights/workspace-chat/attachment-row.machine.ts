// Pure state machine for the AttachmentRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type AttachmentRowState =
  | "loading"
  | "forbidden"
  | "error"
  | "file-forbidden"
  | "thumb-pending"
  | "thumb-ready"
  | "thumb-failed"
  | "thumb-none"
  | "ready";

export interface AttachmentRowFacts {
  readonly status: "loading" | "ready" | "forbidden" | "error";
  readonly access: "checking" | "ok" | "forbidden" | "error";
  readonly isImage: boolean;
  readonly hasThumbSource: boolean;
  readonly thumbStatus: "ready" | "pending" | "failed" | "none" | undefined;
  readonly thumbLoaded: boolean;
  readonly thumbFailed: boolean;
}

export type AttachmentRowEvent =
  | { readonly type: "facts"; readonly facts: AttachmentRowFacts }
  | { readonly type: "retry" }
  | { readonly type: "download"; readonly fileId: string }
  | { readonly type: "open-result"; readonly opened: boolean; readonly note?: string };

export type AttachmentRowEffectType = "retry" | "download" | "note";

export function attachmentStateOf(facts: AttachmentRowFacts): AttachmentRowState {
  if (facts.status === "loading") return "loading";
  if (facts.status === "forbidden") return "forbidden";
  if (facts.status === "error") return "error";
  if (facts.access === "forbidden") return "file-forbidden";
  if (facts.hasThumbSource) {
    if (facts.access === "checking") return "thumb-pending";
    if (facts.thumbFailed) return "thumb-failed";
    if (facts.thumbLoaded) return "thumb-ready";
    return "thumb-pending";
  }
  if (facts.isImage) return facts.thumbStatus === "failed" ? "thumb-failed" : "thumb-none";
  return "ready";
}

export const machine: WeightMachine<AttachmentRowState, AttachmentRowEvent> = {
  id: "workspace-chat.attachment-row",
  initial: "loading",
  states: [
    "loading",
    "forbidden",
    "error",
    "file-forbidden",
    "thumb-pending",
    "thumb-ready",
    "thumb-failed",
    "thumb-none",
    "ready",
  ],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: attachmentStateOf(event.facts) };
      case "retry":
        return { state, effects: [{ type: "retry" }] };
      case "download":
        if (state === "file-forbidden" || state === "forbidden") return { state, error: "denied" };
        return { state, effects: [{ type: "download", detail: event.fileId }] };
      case "open-result":
        return event.opened ? { state } : { state, effects: [{ type: "note", detail: event.note ?? "open failed" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
