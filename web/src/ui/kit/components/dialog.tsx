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
// - `closeOnEscape` / `closeOnBackdropPress`: sg keeps nsh's native defaults.
//   A caller that must refuse a close while a flow is busy passes the optional
//   `layer?: DialogLayer`: additive sg-v2.12.0 opt-in (default `"window"` on
//   the native dialog layer; `"container"` draws the same glass pane as an
//   in-tree absolute layer inside the caller's positioned container).
// - `closeGuard?: () => boolean`: a refused close keeps the sg component and
//   re-opens its controlled layer (`open` false -> true) so the flow, draft and
//   dialog stay in sync (no sg fork, no paint). Only the provider-add flow uses
//   it (the base dialog's `closeOnEscape={!busy}` guard).
// - `accessibilityLabel`: sg names the dialog from its `title` and has no
//   label override; the three custom-label sites (command-palette,
//   model-picker, MCP app view) are recorded Owner residuals.
// - `style`: no Keel surface/geometry override on an sg component.
import { cleanup, signal, type JSX, type ViewStyle } from "nsh";
import { Dialog as GlassDialog, type DialogLayer } from "../../solid-glass";
import { glassIconName } from "./icon-alias";
import type { IconName } from "../../icons";

/** Keel's size names plus sg's native `md`; `default` is the legacy `md`. */
export type DialogSize = "sm" | "default" | "md" | "lg";

const dialogSize = (size: DialogSize | undefined): "sm" | "md" | "lg" =>
  size === "sm" ? "sm" : size === "lg" ? "lg" : "md";

export function Dialog(props: {
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Refuse a user close (Escape, backdrop, close control) while true. */
  closeGuard?: () => boolean;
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
  layer?: DialogLayer;
  testID?: string;
}) {
  // nsh's controlled Dialog closes its native layer on onOpenChange(false)
  // even while `open` stays true, and opens again when `open` goes false ->
  // true. A refused close pulses this local flag so the same sg Dialog re-opens
  // without painting or forking it.
  const refused = signal(false);
  let reopenTimer: ReturnType<typeof setTimeout> | null = null;
  cleanup(() => {
    if (reopenTimer) clearTimeout(reopenTimer);
  });
  const isOpen = () => (props.open ?? true) && !refused();
  const change = (open: boolean) => {
    if (!open && props.closeGuard?.()) {
      refused.set(true);
      if (reopenTimer) clearTimeout(reopenTimer);
      reopenTimer = setTimeout(() => {
        reopenTimer = null;
        refused.set(false);
      }, 0);
      return;
    }
    props.onOpenChange?.(open);
  };
  return (
    <GlassDialog
      open={isOpen()}
      onOpenChange={change}
      title={props.title}
      description={props.description}
      icon={props.icon ? glassIconName(props.icon) : undefined}
      size={dialogSize(props.size)}
      width={props.width}
      maxWidth={props.maxWidth}
      maxHeight={props.maxHeight}
      closeLabel={props.closeLabel ?? "关闭"}
      layer={props.layer}
      testID={props.testID}
      footer={props.footer}
    >
      {props.children}
    </GlassDialog>
  );
}
