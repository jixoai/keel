// Pure state machine for the AttachmentRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type AttachmentRowEffect = "retry" | "download" | "note";

export type AttachmentRowState = 'loading' | 'forbidden' | 'error' | 'file-forbidden' | 'thumb-pending' | 'thumb-ready' | 'thumb-failed' | 'thumb-none' | 'ready';

export type AttachmentRowEvent = { readonly type: "facts"; readonly status: "loading" | "ready" | "forbidden" | "error", readonly access: "checking" | "ok" | "forbidden" | "error", readonly isImage: boolean, readonly hasThumbSource: boolean, readonly thumbLoaded: boolean, readonly thumbFailed: boolean } | { readonly type: "retry" } | { readonly type: "download"; readonly fileId: string } | { readonly type: "open-result"; readonly opened: boolean; readonly note?: string };

export const machine: WeightMachine<AttachmentRowState, AttachmentRowEvent> = {
  id: "workspace-chat.attachment-row",
  initial: "loading",
  states: ['loading', 'forbidden', 'error', 'file-forbidden', 'thumb-pending', 'thumb-ready', 'thumb-failed', 'thumb-none', 'ready'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (event.status === "loading") return { state: "loading" };
        if (event.status === "forbidden") return { state: "forbidden" };
        if (event.status === "error") return { state: "error" };
        if (event.access === "forbidden") return { state: "file-forbidden" };
        if (event.hasThumbSource) {
          if (event.access === "checking") return { state: "thumb-pending" };
          if (event.thumbFailed) return { state: "thumb-failed" };
          if (event.thumbLoaded) return { state: "thumb-ready" };
          return { state: "thumb-pending" };
        }
        if (event.isImage) return { state: event.thumbFailed ? "thumb-failed" : "thumb-none" };
        return { state: "ready" };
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
