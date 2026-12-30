// The page face painted *inside* the floating content card (#602).
//
// Pinned sg's `floatingSurface()` paints the card as the theme background with
// the card tint laid over it (`materials.ts`, `floatingSurface`): an opaque
// background under a `card`-token linear gradient. Under `floatingCanvas` the
// route roots sit directly under the shell's FilledContent and are transparent,
// so that face and the card's ambient light show through.
//
// A page-local element that must stay opaque over the page (the transcript
// top veil, a sticky row's mask, an edge label's mask) therefore reads this
// face instead of the window `color.background` — a flat background strip on
// the card would read as a dark band at the top of the card. It reads the Keel
// tokens only; no sg component is restyled.
//
// Intentional domain-local copy of `web/src/screens/page-surface.ts` (same
// 7 lines minus the import path): a Weight may not import screens
// (`weights-reverse-import`), and the screen and this Weight both need the
// same floating-card face. Keep the two in sync when the card material changes.
import type { StyleProp, ViewStyle } from "nsh";
import { color } from "../../ui/kit";

export const pageSurface = (): StyleProp<ViewStyle> => ({
  backgroundColor: color.background,
  // ui-doctrine: allow-no-decorative-gradient the floating card face is an sg material (floatingSurface: background under the card-token tint), not decoration; page masks read the same face
  backgroundImage: `linear-gradient(${color.card}, ${color.card})`,
});
