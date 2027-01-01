// TUI harness for the canvas top-layer key isolation contract (#738 P2-1): the
// mode module evaluates before the host entry so ComponentsCanvas reads the URL
// at mount. Lives at the web app root for the same reason as
// preview-canvas.harness.tsx (page wrappers import web/assets).
import "./preview-canvas-overlay-mode";
import "./preview-app";
