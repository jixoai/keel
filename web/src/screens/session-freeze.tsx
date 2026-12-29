// Compatibility surface: the Weight implementation lives in
// `web/src/weights/workspace-chat/session-freeze-weight.tsx` (issue #717,
// Keel-Weight). The root `FreezeDialog`, the session list and the conversation
// all read this one module, so the freeze dialog's request signal has one
// owner (the domain runtime seam).
export * from "../weights/workspace-chat/session-freeze-weight";
