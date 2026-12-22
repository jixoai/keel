// C4 · DropdownMenu — issue #528 S3 B4: Solid Glass `DropdownMenu` behind a
// thin Keel adapter, plus sg's own `MenuItem` / `MenuSeparator` rows.
//
// The face (popover pane, popup motion, row height/ink, check/destructive
// states, placement, keyboard and sheet-on-phone behaviour) is the pinned
// Solid Glass component as-is. Keel keeps only the call-site vocabulary.
//
// Kept adapter surface
// - `trigger`, `items` (`MenuAction[]`), `children` (custom sg `MenuItem` rows),
//   `open`, `defaultOpen`, `placement`, `align`, `offset`, `testID` are
//   forwarded; `onOpenChange` takes the sg boolean (the old
//   `{ open, reason }` event is gone — design §3.1's accepted residual: a
//   boolean cannot recover escape/outside/selection reasons).
// - `accessibilityLabel` and `testID` sit on a no-paint wrapper View around the
//   menu (sg `DropdownMenu` has no menu-level label prop; design §3.1 records
//   that as the accepted residual / upstream `MenuSectionHeading`-family
//   request). Item rows keep their label as the accessible name; per-item
//   `testID`/`accessibilityLabel` are carried by custom sg `MenuItem` children
//   (`MenuItem` supports both).
//
// Deleted (no sg export; no dual export)
// - `DropdownMenuItem`: rows are `items: MenuAction[]` (sg-styled rows) or sg
//   `MenuItem` children.
// - `DropdownMenuLabel`: a section heading is a non-interactive `Text` child
//   (sg text roles + literal type values, design §3.1) — never a fake action.
// - `DropdownMenuSeparator`: sg `MenuSeparator`, or `separatorBefore` on the
//   row after the break.
// - `margin`: no prop. Spacing is the caller's trigger-wrapper or sg `offset`
//   (toolbar's overflow keeps `offset={sideOffset ?? 6}`).
import type { JSX } from "nsh";
import { View } from "nsh";
import {
  DropdownMenu as GlassDropdownMenu,
  MenuItem as GlassMenuItem,
  MenuSeparator as GlassMenuSeparator,
  type MenuAction as GlassMenuAction,
} from "../../solid-glass";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";

/** sg's own row components; custom children use them with the caller's
 * content, `testID` and `accessibilityLabel`. */
export { GlassMenuItem as MenuItem, GlassMenuSeparator as MenuSeparator };

/** A row of the menu: sg's `MenuAction` with Keel's icon names (mapped through
 * `glassIconName`). `separatorBefore` draws sg's hairline above the row. */
export type MenuAction = Omit<GlassMenuAction, "icon"> & { icon?: IconName };

const toGlass = (items: MenuAction[]): GlassMenuAction[] =>
  items.map((item) => ({ ...item, icon: item.icon ? glassIconName(item.icon) : undefined }));

export function DropdownMenu(props: {
  trigger: JSX.Element;
  items?: MenuAction[];
  children?: JSX.Element;
  open?: boolean | null;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  placement?: "top" | "bottom" | "left" | "right";
  align?: "start" | "center" | "end";
  offset?: number;
  accessibilityLabel?: string;
  testID?: string;
}) {
  return (
    <View accessibilityLabel={props.accessibilityLabel} testID={props.testID} style={{ flexDirection: "column" }}>
      <GlassDropdownMenu
        trigger={props.trigger}
        items={props.items ? toGlass(props.items) : undefined}
        open={props.open ?? undefined}
        defaultOpen={props.defaultOpen}
        onOpenChange={(open) => props.onOpenChange?.(open)}
        placement={props.placement}
        align={props.align}
        offset={props.offset}
      >
        {props.children}
      </GlassDropdownMenu>
    </View>
  );
}
