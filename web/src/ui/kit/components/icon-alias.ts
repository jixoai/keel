// Keel icon names → Solid Glass icon names, for the Button/Badge/IconButton
// facades (issue #519, change keel-ui-sg-migration-slice2, batch 2B-1).
//
// Solid Glass's `IconName` is generated from its own Lucide table. Keel's
// hand-drawn set is a subset plus 29 names that table does not carry yet
// (upstream jixoai/nsh-solid-glass#43 is not merged). Two of those names have
// the same Solid Glass glyph under another spelling; the other 27 have no
// equivalent and the facade falls back to Keel's own `Icon` so every existing
// name still renders with the shape it shipped with. This module is internal:
// it is not exported from the kit barrel.
import type { IconName } from "../../icons";
import type { IconName as GlassIconName } from "../../solid-glass";

/** Keel names that Solid Glass spells differently but draws the same glyph.
 * Only exact/near-exact matches live here; a merely similar shape (alert's
 * circle vs sg's triangle, message's square bubble vs message-circle, the
 * single-arrow refresh vs refresh-cw) stays on Keel's own drawing so the
 * existing screens keep the icon they shipped with. */
const GLASS_ALIASES: Partial<Record<IconName, GlassIconName>> = {
  dots: "ellipsis",
  external: "external-link",
};

/** Keel names with no equivalent Solid Glass glyph: the facade renders these
 * through Keel's `Icon` instead of asking sg for a name it does not have
 * (which would read `undefined` from its table). */
const KEEL_ONLY: ReadonlySet<IconName> = new Set<IconName>([
  "alert",
  "bot",
  "brain",
  "chevron-down",
  "chevron-up",
  "command",
  "eye",
  "eye-off",
  "file",
  "filter",
  "key",
  "keyboard",
  "message",
  "panel",
  "paperclip",
  "refresh",
  "shield",
  "spark",
  "square",
  "stop",
  "terminal",
  "tool",
  "users",
  "volume",
  "volume-off",
  "wifi",
  "wifi-off",
]);

/** The Solid Glass name to draw, or `undefined` when the Keel icon must be
 * drawn by Keel. Every `IconName` resolves one way or the other. */
export const glassIconName = (name: IconName): GlassIconName | undefined => {
  const alias = GLASS_ALIASES[name];
  if (alias !== undefined) return alias;
  return KEEL_ONLY.has(name) ? undefined : (name as GlassIconName);
};
