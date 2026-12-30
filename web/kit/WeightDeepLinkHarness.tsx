// TUI harness for the Weight deep-link contract (#717): a Weight id paired with
// a `?section=` value must stay selected (the section filter is for the
// manifest pages/composites; a Weight entry is not in COMPONENTS_MANIFEST).
import { UrlScheme } from "nsh";

UrlScheme.setUrl("?entry=example.status-card&section=pages&variant=ready&state=default");
import "./App";
