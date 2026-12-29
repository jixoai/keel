// Compatibility surface: the Weight implementation lives in
// `web/src/weights/workspace-chat/composer-completion-weight.tsx` (issue #717, Keel-Weight).
// Consumers keep their existing import path; no screen state lives here.
export * from "../weights/workspace-chat/composer-completion-weight";
