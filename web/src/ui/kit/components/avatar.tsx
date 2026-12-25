// C1 · Avatar — issue #528 S3 B1: Solid Glass `Avatar` behind a thin Keel
// adapter.
//
// The picture, the 24/32/40/52 ladder, the initials fallback, the ring and the
// motion are the pinned Solid Glass component; Keel no longer draws a second
// face. Keel keeps only the legacy size vocabulary:
//
// - `size` accepts the old names (`sm`/`default`/`lg`) and numbers; named
//   sizes map to sg (`default` → `md`), numbers map to the nearest sg token
//   (≤28 → 24 `sm`, ≤36 → 32 `md`, ≤46 → 40 `lg`, else 52 `xl`). The numeric
//   page sizes (20/24/26/28/32/40) therefore shift by at most one step; the
//   accepted delta is recorded in the change docs.
// - `src`/`name` accept `null` (the old API) and become `undefined`.
// - `ring` is sg's native surface ring; `fallback`, `children`,
//   `accessibilityLabel` and `testID` are forwarded. An empty
//   `accessibilityLabel` stays empty (a decorative avatar), as before.
// - `style` is caller-owned placement (layout only).
//
// Deleted
// - `initialsOf` (no caller outside this module; sg's `nsh/base` avatar
//   derives the same initials), and the Keel fallback/paint layer.
import type { JSX, ViewStyle } from "nsh";
import { Avatar as GlassAvatar, type AvatarSize as GlassAvatarSize } from "../../solid-glass";

export type AvatarSize = "sm" | "default" | "md" | "lg" | "xl" | number;

/** Keel's size vocabulary → sg's 24/32/40/52 token ladder. */
const glassSize = (size: AvatarSize): GlassAvatarSize => {
  if (size === "default") return "md";
  if (size === "sm") return "sm";
  if (size === "md") return "md";
  if (size === "lg") return "lg";
  if (size === "xl") return "xl";
  if (size <= 28) return "sm";
  if (size <= 36) return "md";
  if (size <= 46) return "lg";
  return "xl";
};

export function Avatar(props: {
  src?: string | null;
  name?: string | null;
  size?: AvatarSize;
  ring?: boolean;
  fallback?: JSX.Element;
  accessibilityLabel?: string;
  children?: JSX.Element;
  testID?: string;
  style?: ViewStyle;
}) {
  return (
    <GlassAvatar
      name={props.name ?? undefined}
      src={props.src ?? undefined}
      size={glassSize(props.size ?? "default")}
      ring={props.ring}
      accessibilityLabel={props.accessibilityLabel ?? props.name ?? undefined}
      fallback={props.fallback}
      testID={props.testID}
      style={props.style}
    >
      {props.children}
    </GlassAvatar>
  );
}
