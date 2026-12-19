// C4 · Link — slice 2A: the kit now re-exports Solid Glass's `Link` instead of
// keeping a second implementation (issue #519, change
// keel-ui-sg-migration-slice2).
//
// The old Keel link carried `openWith`/`onOpen` (app-owned opening), `quiet` /
// `visited` / `inline` ink variants and the external arrow. Solid Glass's Link
// exposes `href`, `label`, `tone` ("default" | "muted" | "brand"), `current`,
// `disabled`, `onPress` and the accessibility props. The kit had zero product
// call sites, so the gallery is the only consumer and it renders sg's API
// directly (web/kit/kit-manifest.tsx). The removed behaviours are recorded in
// the change spec; nothing is silently kept.
export { Link } from "../../solid-glass";
