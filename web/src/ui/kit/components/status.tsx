// C1 · Status — issue #528 S3 retained migration: Solid Glass `Status`
// (sg-v2.2.0 `kit/consumer.tsx`, issue #135), direct re-export.
//
// sg's contract: `Status({ label, tone?: "ok"|"warn"|"bad"|"muted"|"busy",
// detail?, size?: "sm"|"md", accessibilityLabel?, testID?, style? })` — a
// `role="status"` row with a decorative tone dot (`testID-dot`, hidden from
// assistive technology), the label and an optional quieter detail. `busy`
// reports `accessibilityState={{ busy: true }}` and a polite live region.
//
// Deleted with the Keel implementation (alpha zero-compat, no facade):
// - the Keel tone alias set (`neutral`/`primary`/`success`/`warning`/
//   `destructive`/`info`) — call sites/harness use sg's `ok`/`warn`/`bad`/
//   `muted`/`busy`;
// - the Keel 6px dot geometry and tint table (`statusTint`), the
//   `dotStyle`/`labelStyle` paint overrides and the Keel row/label paint;
// - the `label=""` "状态" fallback name (sg names the row from `label`, and an
//   explicit `accessibilityLabel` stays the caller's).
// No product call sites existed (0 sites; kit harness/gallery/preview only).
export { Status } from "../../solid-glass";
export type { StatusProps, StatusTone } from "../../solid-glass";
