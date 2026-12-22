// C4 · Tooltip — issue #528 S3 B4: Solid Glass `Tooltip` behind a thin Keel
// adapter.
//
// The face (glass bubble, placement, pointer delay / keyboard-focus showing,
// reduced-motion popup) is the pinned Solid Glass component as-is. Keel keeps
// only the call-site vocabulary.
//
// sg's shape is the anchor form: `<Tooltip content="…">{anchor}</Tooltip>`.
// The old Keel `tooltip={<Tooltip label="…" />}` slot form is migrated at the
// call sites to this anchor form (a `Tooltip` element is a view, not a native
// tooltip bubble).
//
// Kept adapter surface
// - `content` (sg-native) and the legacy `label` (mapped to `content` when
//   `content` is absent), `children` (the anchor), `placement`, `align`,
//   `offset`, `delay`, `disabled`, `open`, `accessibilityLabel`, `testID` are
//   forwarded; `onOpenChange` takes the sg boolean.
//
// Deleted (no sg prop; recorded gaps)
// - `defaultOpen`: sg's native tooltip is controlled or self-driven; no product
//   call site used it.
// - `style`: no Keel paint on the bubble (the teams mission hint's maxWidth is
//   dropped; sg caps the bubble at 280).
// - `TooltipText`: no product caller; `content` (or `label`) is the same thing
//   without a second export.
import type { JSX } from "nsh";
import { Tooltip as GlassTooltip } from "../../solid-glass";

export function Tooltip(props: {
  content?: string | JSX.Element;
  /** Legacy name for `content`; kept so existing hints read the same. */
  label?: string;
  children?: JSX.Element;
  placement?: "top" | "bottom" | "left" | "right";
  align?: "start" | "center" | "end";
  delay?: number;
  offset?: number;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  disabled?: boolean;
  accessibilityLabel?: string;
  testID?: string;
}) {
  return (
    <GlassTooltip
      content={props.content ?? props.label ?? ""}
      open={props.open}
      onOpenChange={(open) => props.onOpenChange?.(open)}
      placement={props.placement}
      align={props.align}
      offset={props.offset}
      delay={props.delay}
      disabled={props.disabled}
      accessibilityLabel={props.accessibilityLabel}
      testID={props.testID}
    >
      {props.children}
    </GlassTooltip>
  );
}
