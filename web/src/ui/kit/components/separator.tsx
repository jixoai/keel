// C1 · Separator — issue #528 S3 B1: Solid Glass's `Separator`, direct.
//
// The rule, the optional centered label and the vertical orientation are the
// pinned sg component as-is (theme `border` hairline, 11pt muted label). Keel's
// old props `decorative` / `accessibilityLabel` / `children` / `testID` are
// deleted: the audit found no product call sites for any of them; the gallery
// demo's `testID` was dropped (no selector used it) and the a11y delta recorded
// in the change docs (sg's Separator is a decorative rule with no role/name).
export { Separator } from "../../solid-glass";
