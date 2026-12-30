// C4 · Sheet — issue #528 S3 B4: Solid Glass `Sheet` behind a thin Keel
// adapter.
//
// The face (panel at an edge, grabber, header, close control, body padding,
// footer band, backdrop and the native sheet's slide/Escape/swipe) is the
// pinned Solid Glass component as-is. Keel keeps only the call-site vocabulary.
//
// Kept adapter surface
// - `open`, `side`, `title`, `description`, `icon`, `children`, `footer`,
//   `width`, `fullscreen`, `accessibilityLabel`, `closeLabel`, `testID` are
//   forwarded; `onOpenChange` takes the sg boolean.
// - `layer` (additive sg-v2.12.0 `DialogLayer`, default `"window"`): forwarded
//   to the sg Sheet; `"container"` renders the sheet in-tree inside the caller's
//   positioned container (no desktop title-bar band).
//
// Deleted (no sg prop; recorded gaps)
// - `showClose`: sg always renders its own close control (`closeLabel` names it).
// - `onClose`: `onOpenChange(false)` is the close notification.
// - `closeOnEscape` / `closeOnBackdropPress` / `closeOnSwipe`: sg keeps nsh's
//   native sheet policy (no product sheet call site needed a busy guard).
// - `style`: no Keel surface/geometry override on an sg component. The product's
//   `height`/`maxHeight`/`minHeight` sheet styles are dropped; sg's own panel
//   sizing (bottom content-sized, side 360/fullscreen, `width`) is accepted.
//
// `Drawer` evaluation (B4.3 / design §3.1): sg's released `Drawer` is `Sheet`
// with a right-edge default. Every Keel sheet names its side explicitly (and
// switches bottom/right by viewport), so no Keel use case is replaced; B4 keeps
// the Sheet migration and does not duplicate `Drawer`.
import type { JSX } from "nsh";
import { Sheet as GlassSheet, type DialogLayer, type OverlayPlacement } from "../../solid-glass";
import { glassIconName } from "./icon-alias";
import type { IconName } from "../../icons";

export type SheetSide = "top" | "bottom" | "left" | "right";

export function Sheet(props: {
  open?: boolean;
  side?: SheetSide;
  onOpenChange?: (open: boolean) => void;
  title?: string;
  description?: string;
  icon?: IconName;
  children?: JSX.Element;
  footer?: JSX.Element;
  width?: number;
  fullscreen?: boolean;
  closeLabel?: string;
  accessibilityLabel?: string;
  layer?: DialogLayer;
  testID?: string;
}) {
  return (
    <GlassSheet
      open={props.open ?? true}
      side={props.side as OverlayPlacement | undefined}
      onOpenChange={(open) => props.onOpenChange?.(open)}
      title={props.title}
      description={props.description}
      icon={props.icon ? glassIconName(props.icon) : undefined}
      footer={props.footer}
      width={props.width}
      fullscreen={props.fullscreen}
      closeLabel={props.closeLabel ?? "关闭"}
      accessibilityLabel={props.accessibilityLabel}
      layer={props.layer}
      testID={props.testID}
    >
      {props.children}
    </GlassSheet>
  );
}
