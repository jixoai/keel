// C4 · NavStack — issue #528 S3 retained/PagerHeader migration: Solid Glass
// `NavStack` / `NavPage` / `createNavStack` (sg-v2.2.0 `kit/layout.tsx`) and
// `PageHeader` (sg-v2.2.0 `kit/consumer.tsx`, issue #135), direct re-exports.
//
// sg's contract:
// - `NavStack<R>({ state: NavStackState<R>, onChange?(event: { routes }), ... })`
//   — the native stack (routes stay in `state`; `createNavStack(routes)` makes
//   one); no `initialRoutes` convenience: build `createNavStack([...])` at the
//   call site.
// - `NavPage({ header?: JSX.Element, headerLeft?, headerRight?, headerTitle?,
//   headerStyle?, onBackPress?, popOnBack?, onDismiss?, testID?, style?,
//   children? })` — on desktop/web `header` is the app's own header element;
//   nsh draws no title or back button itself.
// - `PageHeader({ title, description?, eyebrow?: string | JSX.Element,
//   leading?, actions?, style?, testID?, titleTestID? })` — pure layout; stacks
//   its actions under the title below 520pt; title `role="header"` level 1.
//
// Deleted with the Keel implementation (alpha zero-compat, no facade):
// - the Keel `NavStack` wrapper (`initialRoutes` convenience, onChange route
//   array unwrapping, `NavPageSlotContext` depth/back provider, `flex: 1` +
//   background style), the Keel `NavPage` wrapper (`title`/`headerRight`
//   auto-header, `NavPageHeader` function slot, `popOnBack` back wiring), the
//   `NavPageSlot` / `NavPageHeader` / `NavStackProps` / `NavPageProps` types;
// - the Keel 48px painted `PageHeader` bar (`height: 48`, panel fill, bottom
//   border, `above`/`back`/`right`/`backLabel` props, chevron IconButton, kit
//   title Text) — sg `PageHeader` is the page title/description/eyebrow/leading/
//   actions layout and the caller owns any back control (the kit harness passes
//   an explicit leading `IconButton`).
// No product call sites existed (0 sites; kit harness/gallery/preview only).
export { NavStack, NavPage, createNavStack } from "../../solid-glass";
export type { NavPageProps, NavStackChangeEvent, NavStackProps, NavStackState } from "../../solid-glass";
export { PageHeader } from "../../solid-glass";
export type { PageHeaderProps } from "../../solid-glass";
