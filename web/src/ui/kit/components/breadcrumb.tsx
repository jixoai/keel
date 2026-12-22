// C4 · Breadcrumb — issue #528 S3 B3: Solid Glass `Breadcrumb` (data API)
// re-exported from the pinned `sg-v1.11.1`, consumed as-is.
//
// sg's contract: `Breadcrumb({ items: { label, icon?, onPress? }[],
// separatorIcon?, accessibilityLabel?, testID?, style? })`. The last item is
// the current page (muted, non-pressable, announced as the current location);
// every earlier item takes a press and renders the separator after it.
//
// Deleted with the old compound: `BreadcrumbList` / `BreadcrumbItem` /
// `BreadcrumbLink` / `BreadcrumbPage` / `BreadcrumbSeparator` /
// `BreadcrumbEllipsis` and their row/link/page paint (`glassStateFill`,
// `radius`, `space`, `typeScale`, `materialInk`, size ladder, disabled press
// rejection, custom separator children and the ellipsis mark). sg has no
// non-pressable arbitrary crumb, no per-crumb testID and no ellipsis; call
// sites build `items` instead (image preview chain, kit overlay harness).
export { Breadcrumb } from "../../solid-glass";
export type { BreadcrumbItem, BreadcrumbProps } from "../../solid-glass";
