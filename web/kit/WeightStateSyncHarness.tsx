// TUI harness for Weight state/variant alignment (#738 P1-3): the mode module
// must evaluate before App (ES module import order) so ComponentsPreview reads
// the URL when its catalog is built.
import "./weight-state-sync-mode";
import "./App";
