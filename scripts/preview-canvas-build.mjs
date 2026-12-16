// Builds the canonical no-iframe three-player ComponentsPreview canvas:
// - Chrome player: untransformed Layers / toolbar / Inspector
// - World player: card world whose whole root is CSS-transformed by this page
// - Presentation World player: lazily mounted top-layer isolated component stage
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const outArg = process.argv[2];
const out = path.resolve(outArg ?? `/tmp/keel-preview-canvas-${new Date().toISOString().replace(/[-:.TZ]/g, "").slice(0, 14)}-${process.pid}`);
const nshBin = process.env.NSH_BIN || "nsh";

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "keel-canvas-build-"));
const staging = fs.mkdtempSync(path.join(os.tmpdir(), "keel-canvas-out-"));
const appConfigs = {};
const runtimeFiles = {};

function findAppDir(base) {
  const entries = fs.readdirSync(base, { withFileTypes: true }).filter((entry) => entry.isDirectory());
  for (const entry of entries) {
    const dir = path.join(base, entry.name);
    if (fs.existsSync(path.join(dir, "index.html"))) return dir;
  }
  throw new Error(`No packaged app directory under ${base}`);
}

function readAppConfig(dir) {
  const html = fs.readFileSync(path.join(dir, "index.html"), "utf8");
  const match = html.match(/<script type="application\/json" id="nsh-app">([\s\S]*?)<\/script>/);
  if (!match) throw new Error(`No nsh-app config in ${dir}`);
  return JSON.parse(match[1]);
}

for (const role of ["chrome", "world", "presentation", "shell", "apple"]) {
  const entry = path.join(root, "web/kit/preview/canvas", role, "App.tsx");
  const pkgRoot = path.join(tmp, role);
  execFileSync(nshBin, ["package", "--target", "web", entry, "-o", pkgRoot], { cwd: path.join(root, "web/kit"), stdio: "inherit" });
  const appDir = findAppDir(pkgRoot);
  const config = readAppConfig(appDir);
  appConfigs[role] = config;
  runtimeFiles[role] = config.runtime.replace(/^\.\//, "");
  fs.cpSync(appDir, path.join(staging, role), { recursive: true });
}

const boot = `const chromeApp = ${JSON.stringify(appConfigs.chrome)};
const worldApp = ${JSON.stringify(appConfigs.world)};
const presentationApp = ${JSON.stringify(appConfigs.presentation)};
const shellApp = ${JSON.stringify(appConfigs.shell)};
const appleApp = ${JSON.stringify(appConfigs.apple)};
const shellEl = document.getElementById("shell-root");
const appleRoot = document.getElementById("apple-root");
const chromeEl = document.getElementById("chrome");
const worldEl = document.getElementById("world");
const viewportEl = document.getElementById("viewport");
const presentationLayer = document.getElementById("presentation-layer");
const presentationEl = document.getElementById("presentation");
const errorEl = document.getElementById("error");
let chromePlayer = null;
let worldPlayer = null;
let presentationPlayer = null;
let presentationLoading = null;
let pendingPresent = null;
let latestSync = null;
let latestCamera = null;
let presentationReturnFocus = null;
let canvasLayout = { left: 0, top: 0, right: 0, bottom: 0 };

const closePresentation = () => {
  if (presentationLayer && presentationLayer.open) presentationLayer.close();
  const target = presentationReturnFocus;
  presentationReturnFocus = null;
  if (target && typeof target.focus === "function") {
    requestAnimationFrame(() => {
      if (target.isConnected) target.focus();
    });
  }
};
if (presentationLayer) {
  presentationLayer.addEventListener("cancel", (event) => { event.preventDefault(); closePresentation(); });
  presentationLayer.addEventListener("click", (event) => { if (event.target === presentationLayer) closePresentation(); });
}

const abs = (role, file) => new URL(\`./\${role}/\${String(file).replace(/^\\.\\//, "")}\`, location.href).href;

const applyCamera = (camera) => {
  if (!camera) return;
  latestCamera = camera;
  worldEl.style.transform = \`translate(\${camera.panX}px, \${camera.panY}px) scale(\${camera.scale})\`;
  if (chromePlayer) chromePlayer.hostEvent("preview.camera", camera);
};

const sendSync = (sync) => {
  if (!sync) return;
  latestSync = sync;
  document.documentElement.dataset.theme = sync.theme === "light" ? "light" : "dark";
  if (worldPlayer) worldPlayer.hostEvent("preview.sync", sync);
};

const updateViewport = () => {
  document.documentElement.style.setProperty("--canvas-left", \`\${canvasLayout.left}px\`);
  document.documentElement.style.setProperty("--canvas-top", \`\${canvasLayout.top}px\`);
  document.documentElement.style.setProperty("--canvas-right", \`\${canvasLayout.right}px\`);
  document.documentElement.style.setProperty("--canvas-bottom", \`\${canvasLayout.bottom}px\`);
  if (!worldPlayer) return;
  worldPlayer.hostEvent("preview.viewport", {
    width: Math.max(1, window.innerWidth - canvasLayout.left - canvasLayout.right),
    height: Math.max(1, window.innerHeight - canvasLayout.top - canvasLayout.bottom),
  });
};

const setCanvasLayout = (next) => {
  if (!next) return;
  const left = typeof next.left === "number" && next.left >= 0 ? next.left : 0;
  const top = typeof next.top === "number" && next.top >= 0 ? next.top : 0;
  const right = typeof next.right === "number" && next.right >= 0 ? next.right : 0;
  const bottom = typeof next.bottom === "number" && next.bottom >= 0 ? next.bottom : 0;
  if (left === canvasLayout.left && top === canvasLayout.top && right === canvasLayout.right && bottom === canvasLayout.bottom) return;
  canvasLayout = { left, top, right, bottom };
  updateViewport();
};

const initTheme = new URLSearchParams(location.search).get("theme") === "light" ? "light" : "dark";
const viewParam = new URLSearchParams(location.search).get("mode");
const isShellView = viewParam === "shell";
const isAppleView = viewParam === "apple";
document.documentElement.dataset.theme = initTheme;
document.documentElement.dataset.view = isShellView ? "shell" : isAppleView ? "apple" : "canvas";
const shellRuntime = new URL("./shell/" + ${JSON.stringify(runtimeFiles.shell)} + "", location.href).href;
const appleRuntime = new URL("./apple/" + ${JSON.stringify(runtimeFiles.apple)} + "", location.href).href;
window.addEventListener("resize", updateViewport);

const worldGesture = (gesture) => {
  if (worldPlayer) worldPlayer.hostEvent("preview.gesture", gesture);
};
const isScrollOwner = (target, dy, dx) => {
  if (!(target instanceof Element)) return false;
  if (target.closest("[role=dialog],[role=alertdialog],[role=listbox],[role=menu]")) return true;
  const scroll = target.closest(".nsh-scroll");
  if (!scroll) return false;
  const canY = scroll.scrollHeight > scroll.clientHeight + 1;
  const canX = scroll.scrollWidth > scroll.clientWidth + 1;
  return Math.abs(dy) >= Math.abs(dx) ? canY : canX;
};
viewportEl.addEventListener("wheel", (event) => {
  const rect = viewportEl.getBoundingClientRect();
  const anchor = { x: event.clientX - rect.left, y: event.clientY - rect.top };
  const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? rect.height : 1;
  const dx = event.deltaX * unit;
  const dy = event.deltaY * unit;
  if (isScrollOwner(event.target, dy, dx)) return;
  event.preventDefault();
  if (event.ctrlKey || event.metaKey) {
    const clamped = Math.max(-80, Math.min(80, dy));
    worldGesture({ type: "zoom", anchor, factor: Math.exp(-clamped * 0.0015) });
  } else {
    worldGesture({ type: "pan", dx: -dx, dy: -dy });
  }
}, { passive: false });

const activePointers = new Map();
let dragOrigin = null;
let pinchState = null;
const isPointerOwner = (target) => {
  if (!(target instanceof Element)) return false;
  // The world surface is the canvas background itself (focusable for keyboard),
  // not an interactive control: dragging from empty canvas must pan.
  if (target.closest('[data-testid="canvas-world-surface"]')) return false;
  return Boolean(target.closest("input, textarea, select, [contenteditable=true], [role=button], [role=combobox], [role=option], [role=menuitem], [role=tab], [role=slider], .nsh-scroll, a, label"));
};
const localPoint = (event) => {
  const rect = viewportEl.getBoundingClientRect();
  return { x: event.clientX - rect.left, y: event.clientY - rect.top };
};
const pinchInfo = () => {
  const pts = [...activePointers.values()];
  if (pts.length < 2) return null;
  const a = pts[0];
  const b = pts[1];
  return { distance: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
};
viewportEl.addEventListener("pointerdown", (event) => {
  if (isPointerOwner(event.target)) return;
  if (event.pointerType === "mouse" && event.button !== 0 && event.button !== 1) return;
  const p = localPoint(event);
  activePointers.set(event.pointerId, p);
  if (activePointers.size === 1) {
    dragOrigin = p;
    pinchState = null;
  } else if (activePointers.size === 2) {
    dragOrigin = null;
    pinchState = pinchInfo();
  }
  viewportEl.classList.add("dragging");
  event.preventDefault();
});
window.addEventListener("pointermove", (event) => {
  if (!activePointers.has(event.pointerId)) return;
  const p = localPoint(event);
  activePointers.set(event.pointerId, p);
  if (activePointers.size >= 2) {
    const next = pinchInfo();
    if (next && pinchState) {
      worldGesture({ type: "pinch", anchor: { x: next.x, y: next.y }, ratio: pinchState.distance > 0 ? next.distance / pinchState.distance : 1, dx: next.x - pinchState.x, dy: next.y - pinchState.y });
    }
    pinchState = next;
    event.preventDefault();
    return;
  }
  if (dragOrigin) {
    const dx = p.x - dragOrigin.x;
    const dy = p.y - dragOrigin.y;
    if (dx || dy) worldGesture({ type: "pan", dx, dy });
    dragOrigin = p;
    event.preventDefault();
  }
});
const endPointer = (event) => {
  if (!activePointers.has(event.pointerId)) return;
  activePointers.delete(event.pointerId);
  if (activePointers.size === 1) {
    dragOrigin = [...activePointers.values()][0];
    pinchState = null;
  } else if (activePointers.size === 0) {
    dragOrigin = null;
    pinchState = null;
    viewportEl.classList.remove("dragging");
  }
};
window.addEventListener("pointerup", endPointer);
window.addEventListener("pointercancel", endPointer);

const reportError = (role, message) => {
  console.error(\`[canvas \${role}]\`, message);
  errorEl.textContent = \`\${role}: \${message}\`;
};

try {
  const options = (role, app, host) => ({
    wasm: abs(role, app.wasm),
    data: { syntaxes: abs(role, app.data.syntaxes), math: abs(role, app.data.math) },
    history: true,
    dialogs: "viewport",
    onError: (message) => reportError(role, message),
    host,
  });

  if (isAppleView) {
    const { createPlayer: createApplePlayer } = await import(appleRuntime);
    const applePlayer = await createApplePlayer(appleRoot, options("apple", appleApp, {
      call: async () => null,
      post: (name, args) => {
        if (name === "preview.exitApple") {
          const target = new URL("./", location.href);
          const theme = document.documentElement.dataset.theme === "light" ? "light" : "dark";
          target.search = "?mode=canvas&theme=" + theme;
          location.href = target.href;
        } else if (name === "preview.setTheme" && args && (args.theme === "light" || args.theme === "dark")) {
          document.documentElement.dataset.theme = args.theme;
        }
      },
    }));
    await applePlayer.runModule(abs("apple", appleApp.code), { capabilities: appleApp.capabilities, appId: appleApp.id, chunks: appleApp.chunks, nativeExports: appleApp.nativeExports, linked: appleApp.linked });
  } else if (isShellView) {
    const { createPlayer: createShellPlayer } = await import(shellRuntime);
    const shellPlayer = await createShellPlayer(shellEl, options("shell", shellApp, {
      call: async () => null,
      post: (name) => {
        if (name === "preview.exitShell") {
          const target = new URL("./", location.href);
          const theme = document.documentElement.dataset.theme === "light" ? "light" : "dark";
          target.search = "?mode=canvas&theme=" + theme;
          location.href = target.href;
        }
      },
    }));
    await shellPlayer.runModule(abs("shell", shellApp.code), { capabilities: shellApp.capabilities, appId: shellApp.id, chunks: shellApp.chunks, nativeExports: shellApp.nativeExports, linked: shellApp.linked });
  } else {
  const { createPlayer: createChromePlayer } = await import(\`./chrome/\${${JSON.stringify(runtimeFiles.chrome)}}\`);
  const { createPlayer: createWorldPlayer } = await import(\`./world/\${${JSON.stringify(runtimeFiles.world)}}\`);

  const openPresentation = async (raw) => {
    const entryId = raw && raw.entryId;
    if (!entryId) return;
    pendingPresent = { entryId, theme: document.documentElement.dataset.theme === "light" ? "light" : "dark", open: Boolean(raw && raw.open) };
    if (!presentationLayer.open) {
      const active = document.activeElement;
      presentationReturnFocus = active && active !== document.body
        ? active
        : (document.querySelector('[data-testid="canvas-card-present-' + entryId + '"]') || document.querySelector('[data-testid="canvas-present-' + entryId + '"]') || document.querySelector('[data-testid="canvas-present"]'));
      presentationLayer.showModal();
    }
    try {
      if (!presentationPlayer) {
        if (!presentationLoading) {
          presentationLoading = (async () => {
            const { createPlayer: createPresentationPlayer } = await import(\`./presentation/\${${JSON.stringify(runtimeFiles.presentation)}}\`);
            const p = await createPresentationPlayer(presentationEl, options("presentation", presentationApp, {
              call: async () => null,
              post: (name, args) => {
                if (name === "preview.presentClose") closePresentation();
                else if (name === "preview.setTheme" && args && (args.theme === "light" || args.theme === "dark")) {
                  document.documentElement.dataset.theme = args.theme;
                  if (latestSync) latestSync = { ...latestSync, theme: args.theme };
                  if (worldPlayer && latestSync) worldPlayer.hostEvent("preview.sync", latestSync);
                  if (chromePlayer) chromePlayer.hostEvent("preview.setTheme", { theme: args.theme });
                }
              },
            }));
            await p.runModule(abs("presentation", presentationApp.code), { capabilities: presentationApp.capabilities, appId: presentationApp.id, chunks: presentationApp.chunks, nativeExports: presentationApp.nativeExports, linked: presentationApp.linked });
            presentationPlayer = p;
            return p;
          })();
        }
        await presentationLoading;
      }
      if (presentationPlayer && pendingPresent) presentationPlayer.hostEvent("preview.present", pendingPresent);
    } catch (error) {
      reportError("presentation", String(error && error.message ? error.message : error));
    }
  };

  chromePlayer = await createChromePlayer(chromeEl, options("chrome", chromeApp, {
    call: async () => null,
    post: (name, args) => {
      if (name === "preview.sync") sendSync(args);
      else if (name === "preview.layout") setCanvasLayout(args);
      else if (name === "preview.openShell") {
        const target = new URL("./", location.href);
        const theme = args && args.theme === "light" ? "light" : (document.documentElement.dataset.theme === "light" ? "light" : "dark");
        target.search = "?mode=shell&theme=" + theme;
        location.href = target.href;
      }
      else if (name === "preview.openApple") {
        const target = new URL("./", location.href);
        const theme = args && args.theme === "light" ? "light" : (document.documentElement.dataset.theme === "light" ? "light" : "dark");
        target.search = "?mode=apple&theme=" + theme;
        location.href = target.href;
      }
      else if (name === "preview.command" && worldPlayer) worldPlayer.hostEvent("preview.command", args);
      else if (name === "preview.copyOverlayUrl" && args && args.url) {
        const absolute = new URL(args.url, location.href).href;
        navigator.clipboard?.writeText(absolute).catch(() => {});
      }
      else if (name === "preview.presentRequest") openPresentation(args);
    },
  }));
  worldPlayer = await createWorldPlayer(worldEl, options("world", worldApp, {
    call: async () => null,
    post: (name, args) => {
      if (name === "preview.camera") applyCamera(args);
      else if (name === "preview.worldSize" && args && args.height) {
        worldEl.style.height = \`\${args.height}px\`;
        updateViewport();
      } else if (name === "preview.focusRequest" && chromePlayer) chromePlayer.hostEvent("preview.focusRequest", args);
      else if (name === "preview.presentRequest") openPresentation(args);
    },
  }));

  await Promise.all([
    chromePlayer.runModule(abs("chrome", chromeApp.code), { capabilities: chromeApp.capabilities, appId: chromeApp.id, chunks: chromeApp.chunks, nativeExports: chromeApp.nativeExports, linked: chromeApp.linked }),
    worldPlayer.runModule(abs("world", worldApp.code), { capabilities: worldApp.capabilities, appId: worldApp.id, chunks: worldApp.chunks, nativeExports: worldApp.nativeExports, linked: worldApp.linked }),
  ]);
  if (latestSync) worldPlayer.hostEvent("preview.sync", latestSync);
  if (latestCamera) chromePlayer.hostEvent("preview.camera", latestCamera);
  updateViewport();
  }
} catch (error) {
  reportError("boot", String(error && error.message ? error.message : error));
}
`;

const html = `<!doctype html>
<html lang="en" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<link rel="icon" href="data:,">
<title>Components Preview · Canvas</title>
<style>
  :root { --canvas-left: 0px; --canvas-top: 0px; --canvas-right: 0px; --canvas-bottom: 0px; }
  html, body { margin: 0; height: 100%; overflow: hidden; background: #191d1b; }
  html[data-theme="light"], html[data-theme="light"] body { background: #f7f8f5; }
  #chrome { position: fixed; inset: 0; z-index: 20; pointer-events: none; }
  #chrome [role="listbox"], #chrome [role="option"] { pointer-events: auto; }
  #viewport { position: fixed; left: var(--canvas-left); right: var(--canvas-right); top: var(--canvas-top); bottom: var(--canvas-bottom); overflow: hidden; background: #191d1b; cursor: grab; touch-action: none; user-select: none; }
  #viewport.dragging { cursor: grabbing; }
  html[data-theme="light"] #viewport { background: #f7f8f5; }
  #world { position: absolute; left: 0; top: 0; width: 1600px; height: 4200px; transform-origin: top left; will-change: transform; }
  #presentation-layer { position: fixed; inset: 0; width: 100vw; height: 100vh; max-width: none; max-height: none; margin: 0; padding: 24px; border: 0; background: transparent; box-sizing: border-box; align-items: center; justify-content: center; }
  #presentation-layer:not([open]) { display: none; }
  #presentation-layer[open] { display: flex; }
  #presentation-layer::backdrop { background: rgba(8, 12, 10, 0.68); backdrop-filter: blur(6px); }
  #presentation { position: relative; width: min(1200px, calc(100vw - 48px)); height: min(860px, calc(100vh - 48px)); max-width: 100%; max-height: 100%; overflow: hidden; border-radius: 16px; border: 1px solid rgba(255, 255, 255, 0.12); background: #191d1b; box-shadow: 0 24px 80px rgba(0, 0, 0, 0.45); }
  html[data-theme="light"] #presentation { border-color: rgba(0, 0, 0, 0.1); background: #f7f8f5; }
  @media (max-width: 640px) { #presentation-layer { padding: 8px; } #presentation { width: calc(100vw - 16px); height: calc(100vh - 16px); border-radius: 12px; } }
  #shell-root { position: fixed; inset: 0; z-index: 30; display: none; background: #191d1b; }
  html[data-theme="light"] #shell-root { background: #f7f8f5; }
  html[data-view="shell"] #shell-root { display: block; }
  html[data-view="shell"] #viewport, html[data-view="shell"] #chrome, html[data-view="shell"] #presentation-layer, html[data-view="shell"] #apple-root { display: none; }
  #apple-root { position: fixed; inset: 0; z-index: 30; display: none; background: #191d1b; }
  html[data-theme="light"] #apple-root { background: #f7f8f5; }
  html[data-view="apple"] #apple-root { display: flex; flex-direction: column; }
  html[data-view="apple"] #viewport, html[data-view="apple"] #chrome, html[data-view="apple"] #presentation-layer, html[data-view="apple"] #shell-root { display: none; }
  #error { position: fixed; left: 8px; bottom: 8px; z-index: 50; color: #f88; font: 12px/1.4 ui-monospace, monospace; white-space: pre-wrap; pointer-events: none; }
</style>
</head>
<body>
<div id="viewport"><div id="world"></div></div>
<div id="chrome"></div>
<div id="shell-root"></div>
<div id="apple-root"></div>
<dialog id="presentation-layer"><div id="presentation"></div></dialog>
<div id="error"></div>
<script type="module" src="./boot.js"></script>
</body>
</html>`;

fs.writeFileSync(path.join(staging, "boot.js"), boot);
fs.writeFileSync(path.join(staging, "index.html"), html);
fs.rmSync(out, { recursive: true, force: true });
fs.mkdirSync(path.dirname(out), { recursive: true });
fs.cpSync(staging, out, { recursive: true });
fs.rmSync(tmp, { recursive: true, force: true });
fs.rmSync(staging, { recursive: true, force: true });
console.log(JSON.stringify({ out, chromeRuntime: runtimeFiles.chrome, worldRuntime: runtimeFiles.world, presentationRuntime: runtimeFiles.presentation, shellRuntime: runtimeFiles.shell, appleRuntime: runtimeFiles.apple, chromeCode: appConfigs.chrome.code, worldCode: appConfigs.world.code, presentationCode: appConfigs.presentation.code, shellCode: appConfigs.shell.code, appleCode: appConfigs.apple.code }, null, 2));
