// TUI harness for the Weight state panel (#717): open the standalone
// ComponentsPreview App at `?entry=example.status-card&variant=ready&state=default`
// so a test drives the real sg PreviewPanel catalog, its pickers and the
// generic Weight state face through the URL contract.
import { UrlScheme } from "nsh";

UrlScheme.setUrl("?entry=example.status-card&variant=ready&state=default");
import "./App";
