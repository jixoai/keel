// C3 · Alert — issue #528 S3 B1: Solid Glass `Alert` behind a thin Keel adapter.
//
// The face (pane, tone edge, icon tile, title/description type and motion) is
// the pinned Solid Glass component as-is. Keel keeps only the call-site
// vocabulary the product already speaks.
//
// Kept adapter surface
// - `variant` → sg `tone`: `default`/`destructive` are the legacy names; the
//   sg-native tones (`info`/`success`/`warning`) pass through under the same
//   prop so a caller can use the released palette without a second component.
// - `title ?? ""` (sg requires a string and renders the title row), `description`,
//   `children`, `action`, `accessibilityLabel ?? title` (sg's own label prop —
//   never promoted to the visible title) and `testID` are forwarded.
// - `icon` maps through `glassIconName`; with no icon, sg draws the tone's
//   native glyph (info / triangle-alert / circle-check).
// - `style` is caller-owned placement (layout only) and is forwarded verbatim.
//
// Deleted
// - `AlertTitle` / `AlertDescription`: sg renders the title and description
//   from props (or `children` for richer body content). The only callers were
//   the gallery demo, updated in `web/kit/kit-manifest.tsx` in the same batch.
import type { JSX, ViewStyle } from "nsh";
import { Alert as GlassAlert, type AlertTone } from "../../solid-glass";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";

export type AlertVariant = "default" | "destructive" | "info" | "success" | "warning";

const TONE: Record<AlertVariant, AlertTone> = {
  default: "default",
  destructive: "destructive",
  info: "info",
  success: "success",
  warning: "warning",
};

export function Alert(props: {
  variant?: AlertVariant;
  icon?: IconName;
  title?: string;
  description?: string;
  children?: JSX.Element;
  action?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: ViewStyle;
}) {
  const tone = () => TONE[props.variant ?? "default"];
  return (
    <GlassAlert
      tone={tone()}
      title={props.title ?? ""}
      description={props.description}
      icon={props.icon ? glassIconName(props.icon) : undefined}
      action={props.action}
      accessibilityLabel={props.accessibilityLabel ?? props.title}
      testID={props.testID}
      style={props.style}
    >
      {props.children}
    </GlassAlert>
  );
}
