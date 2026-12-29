// C2 · Select — issue #528 S3 B2: Solid Glass `Select` behind a thin Keel
// adapter. The trigger glass, the popup, the rows and the keys are sg's
// as-is; the old Keel trigger/popup/menu-row paint is deleted.
//
// Legacy API → sg Select mapping:
// - `items`: Keel item `{ value, title, detail?, icon?, disabled?, group? }`
//   → sg `{ value, title, detail?, icon?, disabled? }`. `icon` maps through
//   `glassIconName`. sg-v2.1.0+ (unchanged in sg-v2.1.1/v2.2.0/v2.3.0/v2.4.0/v2.4.1/v2.4.2/v2.9.1/v2.9.3/v2.9.5/v2.9.6/v2.9.7/v2.9.8/v2.9.9/v2.9.10/v2.9.11/v2.9.12/v2.9.13/v2.10.0) `SelectItem` has `group?: string | null` and
//   sg Select draws its section heading, but this adapter still drops
//   `group` (accepted delta; only the searchable model selectors carried
//   group headings — those use the frozen Keel `Combobox` which still renders
//   group titles). Wire `group` through in a follow-up; no Keel paint.
// - `value`/`onChange` forward (`null` = none); sg Select is controlled.
// - `placeholder` defaults to the legacy "请选择".
// - `size`: `sm` → sg `sm`; everything else (`default`/`field`/`lg`/`md`)
//   → sg `md` (36pt). The old height ladder and the 44px touch `height`
//   override are dropped (accepted phone delta, verified in evidence).
// - `width` is an sg numeric prop; layout widths in caller `style`
//   (`width: column.x`, `flex: 1`) stay caller-owned layout only.
// - `error`: a string paints sg's destructive edge; `invalid` boolean maps to
//   sg `error` when no message is given (edge only — sg Select renders no
//   error text row; the enclosing Field renders the message). The edge-only
//   sentinel is a single space (sg tests `Boolean(props.error)`, so the edge
//   paints without rendering any text; no hardcoded English "Invalid").
// - `disabled`/`open`/`onOpenChange` (sg boolean)/`testID`/`style` forward.
// - `accessibilityLabel` is required by sg (all 54 product call sites pass
//   one).
// - Removed (no product call sites or migrated): `defaultValue`, `defaultOpen`,
//   `searchable`/`searchPlaceholder` (7 call sites moved to `Combobox`),
//   `variant="ghost"` (the credential-field `env`/`secret` picker is composed
//   at the call site), `height`, `triggerLeading`/`renderItemLeading`
//   (provider logos recorded residual/upstream request), `placement`/`align`.
//
// Deleted: glassField/popupSurface/menuRow, the manual trigger shell, search
// style, check glyph and the native clear button wrapper.
import type { ViewStyle } from "nsh";
import {
  Select as GlassSelect,
  type SelectItem as GlassSelectItem,
} from "../../solid-glass";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";
import type { ControlSize } from "./styles";

export type SelectItem = {
  value: string;
  title: string;
  detail?: string;
  icon?: IconName;
  disabled?: boolean;
  group?: string | null;
};

export function Select(props: {
  items?: SelectItem[];
  value?: string | null;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  onChange?: (value: string | null) => void;
  placeholder?: string;
  size?: ControlSize | "md";
  disabled?: boolean;
  invalid?: boolean;
  error?: string;
  accessibilityLabel: string;
  testID?: string;
  style?: ViewStyle;
}) {
  const items = (): GlassSelectItem[] =>
    (props.items ?? []).map((item) => ({
      value: item.value,
      title: item.title,
      detail: item.detail,
      icon: item.icon ? glassIconName(item.icon) : undefined,
      disabled: item.disabled,
    }));
  return (
    <GlassSelect
      items={items()}
      value={props.value ?? null}
      onChange={(value) => props.onChange?.(value)}
      placeholder={props.placeholder ?? "请选择"}
      accessibilityLabel={props.accessibilityLabel}
      error={props.error ?? (props.invalid ? " " : undefined)}
      disabled={props.disabled}
      size={props.size === "sm" ? "sm" : "md"}
      open={props.open}
      onOpenChange={(open) => props.onOpenChange?.(open)}
      testID={props.testID}
      style={props.style}
    />
  );
}
