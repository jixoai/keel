// C3 · Accordion — slice 2A: re-exported from Solid Glass (issue #519).
//
// Solid Glass's Accordion is a data API (`items`, `open`, `onOpenChange`,
// `multiple`, `reveal`) rather than the old compound `AccordionItem` children.
// The kit had zero product call sites; the gallery now renders the data API
// (web/kit/kit-manifest.tsx). `AccordionItem` / `AccordionTrigger` /
// `AccordionHeader` / `AccordionPanel` are gone with the old implementation —
// a caller that needs a custom row uses the native `nsh/base` parts, not a
// second Keel copy.
export { Accordion } from "../../solid-glass";
