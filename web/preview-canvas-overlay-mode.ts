// Test-only query (#738 P2-1): the canvas with the Dialog overlay forced open
// — camera shortcuts must not pan/zoom the canvas behind an open modal/popup
// layer, and must re-arm once it closes.
import { UrlScheme } from "nsh";

UrlScheme.setUrl("?mode=canvas&overlay=Dialog:open");
