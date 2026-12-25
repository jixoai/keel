// S2-D review-mode harness: `?mode=canvas` on the standalone App so the canvas
// review mode is observed inside the sg AppShell (no NativeShell, no nested
// AppShell). The side-effect import runs before App reads its top-level query.
import "./kit-canvas-mode";
import "./App";
