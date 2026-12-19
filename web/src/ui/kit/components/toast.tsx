// C4 · Toast — slice 2A: `Toast` is Solid Glass's toast; `ToastViewport` is a
// thin Keel adapter (issue #519, change keel-ui-sg-migration-slice2).
//
// Solid Glass's `Toast`/`ToastCard` covers the card, tone, action, close and
// the native stack lifecycle, so the single toast is a direct re-export. The
// viewport keeps the list shape the product's notice layer, the kit harness and
// the gallery already feed (`toasts: ToastItem[]`, `onDismiss(id)`), while sg's
// viewport takes `children` of `ToastCard`s. The adapter maps that list onto
// sg's viewport and cards; it adds no face of its own. The old danger-toast
// "copy error" icon button is gone with the old Keel face (zero product call
// sites; recorded in the change spec).
import type { ViewStyle } from "nsh";
import { Toast as GlassToast, ToastViewport as GlassToastViewport, type ToastPlacement } from "../../solid-glass";

export { Toast } from "../../solid-glass";

/** The kit's tone names stay the product's (`web/App.tsx` feeds notices
 * through them); the viewport maps them onto Solid Glass's four tones. */
export type ToastTone = "default" | "success" | "warning" | "danger";

export interface ToastItem {
  id: string;
  title: string;
  description?: string;
  tone?: ToastTone;
}

/** The kit tone names stay the product's (`web/App.tsx` feeds notices
 * through them); the viewport maps them onto Solid Glass's four tones. Exported
 * so the TUI suite proves the mapping, not just the rendered card. */
export const glassToastTone = (tone: ToastTone | undefined): "success" | "info" | "warning" | "error" =>
  tone === "success" ? "success" : tone === "warning" ? "warning" : tone === "danger" ? "error" : "info";

/** A toast layer fed by a list: the shape the kit's callers already use. */
export function ToastViewport(props: {
  toasts?: ToastItem[];
  onDismiss?: (id: string) => void;
  placement?: ToastPlacement;
  width?: number;
  testID?: string;
  style?: ViewStyle;
}) {
  return (
    <GlassToastViewport placement={props.placement} width={props.width} testID={props.testID} style={props.style}>
      <Each of={props.toasts ?? []} key={(item) => item.id}>
        {(item) => (
          <GlassToast
            title={item().title}
            description={item().description}
            tone={glassToastTone(item().tone)}
            closeLabel="关闭提示"
            onClose={() => props.onDismiss?.(item().id)}
            testID={`toast-${item().id}`}
          />
        )}
      </Each>
    </GlassToastViewport>
  );
}
