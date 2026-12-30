// TUI harness for the Weight deep-link contract (#717): a Weight id paired with
// a `?section=` value must stay selected. The mode module evaluates before App
// so ComponentsPreview reads the URL while building its catalog.
import "./weight-deep-link-mode";
import "./App";
