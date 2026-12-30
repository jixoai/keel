// TUI harness for an unknown ?entry= id (#738): the mode module evaluates
// before App so ComponentsPreview reads the URL while building its catalog.
import "./unknown-entry-mode";
import "./App";
