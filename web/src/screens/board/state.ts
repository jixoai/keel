// Compatibility surface: the board UI state module lives in
// `web/src/data/board-ui-state.ts` (issue #717, Keel-Weight: the Weight cannot
// import a screen module). Consumers keep their existing import path.
export * from "../../data/board-ui-state";
