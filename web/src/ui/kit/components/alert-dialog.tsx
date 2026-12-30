// C4 · AlertDialog — issue #528 S3 B4: Solid Glass `ConfirmDialog` (exported
// as `AlertDialog`) behind a thin Keel adapter.
//
// The face (alertdialog role, popover pane, header/description, footer pair and
// the native dialog layer's motion/backdrop) is the pinned Solid Glass
// component as-is. Keel keeps only the call-site vocabulary.
//
// Kept adapter surface
// - `open` (default true), `title`, `description`, `children`,
//   `confirmLabel` / `cancelLabel` / `closeLabel`, `onConfirm`, `onCancel`,
//   `testID` are forwarded. sg exposes `testID`, `-cancel` and `-confirm` parts;
//   `-panel` / `-body` come from the Dialog it renders.
// - `destructive` → sg `tone="destructive"`.
// - `layer` (additive sg-v2.12.0 `DialogLayer`, default `"window"`): forwarded
//   to the sg ConfirmDialog; `"container"` renders the alert in-tree inside the
//   caller's positioned container.
// - `size` keeps the legacy `ButtonSize` vocabulary: `sm`/`lg` map to sg's
//   `sm`/`lg`, and `default`/`field`/`icon` ride sg's `md` (420) — a name
//   translation, not a metric override.
//
// Deleted (no sg prop; recorded gaps)
// - `closeOnEscape` / `closeOnBackdropPress`: sg keeps nsh's native defaults
//   (no product alert call site needed a busy guard).
// - `accessibilityLabel`: sg names the alert from its `title`; no product alert
//   passed a custom label.
// - `style`: no Keel surface/geometry override on an sg component.
// - `onOpenChange`: the old event shape is gone; sg reports a boolean, and the
//   cancel path stays on `onCancel` (sg calls it for the cancel control and for
//   any dialog dismissal; a confirm additionally passes through the dialog's
//   close notification, so `onCancel` handlers must stay idempotent).
import type { JSX } from "nsh";
import { ConfirmDialog as GlassConfirmDialog, type DialogLayer } from "../../solid-glass";
import type { ButtonSize } from "./button";

const alertSize = (size: ButtonSize | undefined): "sm" | "md" | "lg" =>
  size === "sm" ? "sm" : size === "lg" ? "lg" : "md";

export function AlertDialog(props: {
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  title: string;
  description?: string;
  children?: JSX.Element;
  confirmLabel?: string;
  cancelLabel?: string;
  closeLabel?: string;
  destructive?: boolean;
  size?: ButtonSize;
  onConfirm?: () => void;
  onCancel?: () => void;
  maxHeight?: number;
  layer?: DialogLayer;
  testID?: string;
}) {
  return (
    <GlassConfirmDialog
      open={props.open ?? true}
      onOpenChange={(open) => props.onOpenChange?.(open)}
      title={props.title}
      description={props.description}
      tone={props.destructive ? "destructive" : "default"}
      confirmLabel={props.confirmLabel}
      cancelLabel={props.cancelLabel}
      closeLabel={props.closeLabel ?? "关闭"}
      size={alertSize(props.size)}
      onConfirm={() => props.onConfirm?.()}
      onCancel={() => props.onCancel?.()}
      maxHeight={props.maxHeight}
      layer={props.layer}
      testID={props.testID}
    >
      {props.children}
    </GlassConfirmDialog>
  );
}
