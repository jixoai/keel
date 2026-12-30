// Compatibility surface: the credential field lives in
// `web/src/weights/settings/credential.tsx` (issue #717, Keel-Weight cleanup).
// Consumers keep their existing import path; no screen state lives here.
export * from "../weights/settings/credential";
