// C4 · ContextMenu — issue #528 S3 B4: Solid Glass `ContextMenu` behind a thin
// Keel adapter.
//
// The face (popover pane, rows, placement at the pointer / keyboard path, the
// sheet form on touch screens) is the pinned Solid Glass component as-is. Keel
// keeps only the call-site vocabulary.
//
// Kept adapter surface
// - `trigger`, `items` (`MenuAction[]`), `children` (custom sg `MenuItem` rows),
//   `open`, `onOpenChange` (sg boolean), `offset`, `testID` are forwarded.
// - `disabled`: sg `ContextMenu` has no `disabled` prop. The adapter suppresses
//   the menu entirely (it renders the trigger alone, no popup and no context
//   handler), so a disabled area cannot open a menu — the old behaviour.
// - `accessibilityLabel` / `testID`: a no-paint wrapper View carries them (sg
//   `ContextMenu` has no menu-level label; B0 recorded 6 custom-label sites).
//
// Deleted (no sg export; no dual export; the old ones re-exported from
// dropdown-menu)
// - `ContextMenuItem` / `ContextMenuSeparator`: rows are `items: MenuAction[]`
//   (sg-styled) or custom sg `MenuItem` children, which keep `testID` and
//   `accessibilityLabel`. The 9 product item testIDs migrate to
//   `role:menuitem[<label>]` selectors (sg's data rows expose no per-item id).
// - `menu`: pass `items` or `children`. `style`: no paint.
import type { JSX } from "nsh";
import { View } from "nsh";
import {
  ContextMenu as GlassContextMenu,
  type MenuAction as GlassMenuAction,
} from "../../solid-glass";
import type { MenuAction } from "./dropdown-menu";
import { glassIconName } from "./icon-alias";

const toGlass = (items: MenuAction[]): GlassMenuAction[] =>
  items.map((item) => ({ ...item, icon: item.icon ? glassIconName(item.icon) : undefined }));

export function ContextMenu(props: {
  trigger: JSX.Element;
  items?: MenuAction[];
  children?: JSX.Element;
  open?: boolean | null;
  onOpenChange?: (open: boolean) => void;
  offset?: number;
  disabled?: boolean;
  accessibilityLabel?: string;
  testID?: string;
}) {
  const area = (
    <View accessibilityLabel={props.accessibilityLabel} testID={props.testID} style={{ flexDirection: "column" }}>
      {props.trigger}
    </View>
  );
  if (props.disabled) return area;
  return (
    <View accessibilityLabel={props.accessibilityLabel} testID={props.testID} style={{ flexDirection: "column" }}>
      <GlassContextMenu
        trigger={props.trigger}
        items={props.items ? toGlass(props.items) : undefined}
        open={props.open ?? undefined}
        onOpenChange={(open) => props.onOpenChange?.(open)}
        offset={props.offset}
      >
        {props.children}
      </GlassContextMenu>
    </View>
  );
}
