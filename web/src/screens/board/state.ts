// Compatibility surface: the board Weight transient UI state lives in
// `web/src/weights/board/ui-state.ts` (issue #717, Keel-Weight: the Weight may
// not import a screen module). The machine-owned overlay/dialog surfaces
// (`overlay-state.ts`, `dialog-state.ts`) are re-exported here so existing
// callers (page route adapter, harnesses) keep their import path.
export * from "../../weights/board/ui-state";
export * from "../../weights/board/overlay-state";
export * from "../../weights/board/dialog-state";
