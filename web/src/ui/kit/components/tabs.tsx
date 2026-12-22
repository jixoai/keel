// C3 · Tabs — issue #528 S3 B3: Solid Glass `Tabs` / `Tab` (data API)
// re-exported from the pinned `sg-v1.11.1`, consumed as-is.
//
// sg's contract: `Tabs({ items: NavItem[], value, onChange(id), variant?:
// "pill" | "underline", orientation?, scrollable?, accessibilityLabel?,
// testID?, style? })`. The list owns the native tab semantics, the arrow-key
// movement, the spring-placed indicator and the item testIDs; the caller owns
// the selected id and renders the active panel conditionally (sg owns no
// content). `Tab` is sg's low-level tab for a tab the `items` list cannot
// describe; it must stay inside an `nsh/base` `Tabs` for list semantics.
//
// Deleted: the old list shell/trigger paint (`glassTabsTray`,
// `glassTabsActive`, radius/height/typeScale faces), the `variant` mapping
// file type (`TabsVariant`; call sites now pass sg's `pill`/`underline`),
// `wrap` + per-tab `underline`/`selectedStyle` (sg has `scrollable` and one
// native indicator), and `TabsContent` (callers render panels with `<If>`).
// Call sites migrated: default → `pill`, line → `underline`; `onPress` →
// `onChange(id)`; `selected` → `value`; `label`/`icon`/`count`/`disabled`/
// `testID` move into the item. sg's tab renders its label even in the
// composer's former icon-only mode (accepted delta); the 44pt touch-height
// style override is dropped (sg tab is 30pt — accepted delta).
export { Tabs } from "../../solid-glass";
export type { NavItem, TabOrientation, TabsProps } from "../../solid-glass";
