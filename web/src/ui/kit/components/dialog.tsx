// C4 · Dialog — issue #528 S3 B4: Solid Glass `Dialog` behind a thin Keel
// adapter.
//
// The face (popover pane, header, close control, body padding, footer band and
// the native dialog layer's motion/backdrop) is the pinned Solid Glass
// component as-is. Keel keeps only the call-site vocabulary the product already
// speaks.
//
// Kept adapter surface
// - `open` (default true), `title`, `description`, `children`, `footer`, `icon`,
//   `closeLabel`, `testID` are forwarded; `onOpenChange` takes the sg boolean
//   (the old `{ open, reason }` event is gone).
// - `size`: `"default"` maps to sg `md` (420); `sm` (360) and `lg` (640) pass
//   through, and sg's `md` is accepted directly.
// - `width` / `maxWidth` / `maxHeight` are sg-native sizing props (a caller may
//   size its own dialog; no paint).
//
// Deleted (no sg prop; recorded gaps)
// - `nav` / `navWidth`: no product use (the two B0 planning hits were the
//   gallery only); sg Dialog has no left-nav column.
// - `fill`: sg Dialog has no fullscreen form; the one product use (the MCP app
//   fullscreen surface) passes sg `width`/`maxWidth`/`maxHeight` instead and
//   records the accepted delta.
// - `showClose`: sg always renders its own close control (`closeLabel` names it).
// - `onClose`: `onOpenChange(false)` is the close notification.
// - `closeOnEscape` / `closeOnBackdropPress`: sg keeps nsh's native defaults; the
//   busy provider-add flow guards its own close instead (accepted delta).
// - `accessibilityLabel`: sg names the dialog from its `title` and has no
//   label override; the three custom-label sites (command-palette,
//   model-picker, MCP app view) are recorded Owner residuals.
// - `style`: no Keel surface/geometry override on an sg component.
import type { JSX, ViewStyle } from "nsh";
import { Dialog as GlassDialog } from "../../solid-glass";
import { glassIconName } from "./icon-alias";
import type { IconName } from "../../icons";

/** Keel's size names plus sg's native `md`; `default` is the legacy `md`. */
export type DialogSize = "sm" | "default" | "md" | "lg";

const dialogSize = (size: DialogSize | undefined): "sm" | "md" | "lg" =>
  size === "sm" ? "sm" : size === "lg" ? "lg" : "md";

export function Dialog(props: {
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  title: string;
  description?: string;
  icon?: IconName;
  children?: JSX.Element;
  footer?: JSX.Element;
  size?: DialogSize;
  width?: number;
  maxWidth?: ViewStyle["maxWidth"];
  maxHeight?: number;
  closeLabel?: string;
  testID?: string;
}) {
  return (
    <GlassDialog
      open={props.open ?? true}
      onOpenChange={(open) => props.onOpenChange?.(open)}
      title={props.title}
      description={props.description}
      icon={props.icon ? glassIconName(props.icon) : undefined}
      size={dialogSize(props.size)}
      width={props.width}
      maxWidth={props.maxWidth}
      maxHeight={props.maxHeight}
      closeLabel={props.closeLabel ?? "关闭"}
      testID={props.testID}
      footer={props.footer}
    >
      {props.children}
    </GlassDialog>
  );
}
