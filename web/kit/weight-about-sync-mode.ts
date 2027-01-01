// Test-only query: the review panel on a Weight whose first declared machine
// state (loading) maps to `loading` while `online` maps to the default tab
// (#738 P1-5 Variant-only pick: loading → loading must render loading even
// though the State tab stays default).
import { UrlScheme } from "nsh";

UrlScheme.setUrl("?entry=settings.about");
