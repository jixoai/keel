// Test-only query: the Weight deep-link contract for a variant/state pair
// (#738 P1-5: `?variant=submitting&state=loading` must keep rendering the
// submitting machine state after the Variant-only fix).
import { UrlScheme } from "nsh";

UrlScheme.setUrl("?entry=example.status-card&variant=submitting&state=loading");
