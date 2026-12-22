// C3 · ScrollArea — issue #528 S3 B3: Solid Glass `ScrollArea` re-exported
// from the pinned `sg-v1.11.1`, consumed as-is.
//
// sg's contract: `ScrollArea({ children?, height?, maxHeight?, contentStyle?,
// accessibilityLabel?, testID?, style? })` — vertical only; the native
// indicator is off and the kit's rounded thumb follows the scroll handle;
// `height` fixes the viewport, `maxHeight` caps it, and with neither the view
// fills its parent's height: sg sets the wrapper and inner Scroll to
// `height: 100%`, so the parent MUST give it a height (a flex track or a fixed
// height). A ScrollArea under an auto-height parent does not scroll.
//
// Deleted: the `nsh` `Scroll` wrapper and its `horizontal`, `scrollbar` and
// `fade` props. `horizontal` had one product call site (the books bot segment
// strip), which now uses `nsh`'s `Scroll` directly for that horizontal row;
// `fade` had one (model picker) and is dropped (sg's thumb overlays the
// content); no product site passed `scrollbar`. `maxHeight`, `contentStyle`,
// `testID`, `style` and `accessibilityLabel` are preserved by sg.
export { ScrollArea } from "../../solid-glass";
export type { ScrollAreaProps } from "../../solid-glass";
